package relay

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func openPhase8TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "phase8_relay.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatalf("init sqlite failed: %v", err)
	}
	return database.DB
}

func TestPhase8PathsTraversalAndQuoting(t *testing.T) {
	badPaths := []string{
		"",
		"   ",
		"/etc/passwd",
		"\\windows\\system32\\cmd.exe",
		"../secret.mkv",
		"a/../../secret.mkv",
		"a\\..\\..\\secret.mkv",
		"episode\x00.mkv",
		".",
		"..",
	}
	for _, p := range badPaths {
		if got := normalizeRelPath(p); got != "" {
			t.Errorf("normalizeRelPath(%q) = %q, want empty", p, got)
		}
		if _, err := safeStagePath(t.TempDir(), p); err == nil {
			t.Errorf("safeStagePath(%q) expected error, got nil", p)
		}
	}

	// 反斜杠应被规范化为正斜杠相对路径
	if got := normalizeRelPath(`Season 1\EP01 [1080p].mkv`); got != "Season 1/EP01 [1080p].mkv" {
		t.Fatalf("unexpected normalized path: %q", got)
	}

	// buildEscapedRemoteURL 特殊字符编码
	escapedURL, err := buildEscapedRemoteURL("https://relay.example.com/files/", "番剧 [100% #1]/EP 01?v=2.mkv")
	if err != nil {
		t.Fatalf("buildEscapedRemoteURL failed: %v", err)
	}
	for _, mustContain := range []string{"%25", "%23", "%3F", "%20"} {
		if !strings.Contains(escapedURL, mustContain) {
			t.Errorf("escaped URL %q missing expected escape %q", escapedURL, mustContain)
		}
	}

	// posixShellQuote 单引号与特殊字符转义
	quoted := posixShellQuote("it's $HOME `id`")
	if quoted != `'it'"'"'s $HOME `+"`id`'" {
		t.Errorf("unexpected posixShellQuote output: %s", quoted)
	}
}

func TestPhase8SymlinkEscapeProtection(t *testing.T) {
	outsideDir := t.TempDir()
	stageRoot := t.TempDir()
	escapeLink := filepath.Join(stageRoot, "sub")
	if err := os.Symlink(outsideDir, escapeLink); err != nil {
		t.Skipf("symlink not supported in this environment: %v", err)
	}

	if _, err := safeStagePath(stageRoot, "sub/evil.mkv"); err == nil {
		t.Fatalf("expected symlink escape error in safeStagePath, got nil")
	}

	// installVerifiedFiles 同样应拦截目标目录内指向根目录外的软链
	srcStage := t.TempDir()
	srcFile := filepath.Join(srcStage, "ep01.mkv")
	if err := os.WriteFile(srcFile, []byte("hello"), 0644); err != nil {
		t.Fatalf("write stage file: %v", err)
	}
	destRoot := t.TempDir()
	if err := os.Symlink(outsideDir, filepath.Join(destRoot, "linked")); err != nil {
		t.Fatalf("create dest symlink: %v", err)
	}
	_, err := installVerifiedFiles(destRoot, []verifiedStageFile{
		{
			RelPath:      "linked/ep01.mkv",
			StagePath:    srcFile,
			ExpectedSize: 5,
			ActualSize:   5,
		},
	})
	if err == nil {
		t.Fatalf("expected installVerifiedFiles to reject symlink escape, got nil")
	}
}

func TestPhase8RsyncHardening(t *testing.T) {
	adapterNoKey := &SFTPRsyncAdapter{
		sshHost:    "remote.example",
		sshPort:    2222,
		username:   "relay",
		sshKeyPath: "",
	}
	cmdNoKey := adapterNoKey.buildRsyncSSHCommand()
	if strings.Contains(cmdNoKey, "'-i'") {
		t.Errorf("buildRsyncSSHCommand should omit -i when sshKeyPath is empty, got: %s", cmdNoKey)
	}

	adapterWithKey := &SFTPRsyncAdapter{
		sshHost:    "remote.example",
		sshPort:    22,
		username:   "relay",
		sshKeyPath: "/tmp/id_ed25519",
	}
	cmdWithKey := adapterWithKey.buildRsyncSSHCommand()
	if !strings.Contains(cmdWithKey, "'-i' '/tmp/id_ed25519'") {
		t.Errorf("buildRsyncSSHCommand should include -i when sshKeyPath is set, got: %s", cmdWithKey)
	}

	// 前导 '-' 防注入校验
	badUserAdapter := &SFTPRsyncAdapter{
		sshHost:  "remote.example",
		username: "-oProxyCommand=evil",
	}
	if _, err := badUserAdapter.buildRsyncRemoteSpec("/downloads", "ep01.mkv"); err == nil {
		t.Errorf("expected error for leading '-' username")
	}
	badHostAdapter := &SFTPRsyncAdapter{
		sshHost:  "-remote.example",
		username: "relay",
	}
	if _, err := badHostAdapter.buildRsyncRemoteSpec("/downloads", "ep01.mkv"); err == nil {
		t.Errorf("expected error for leading '-' sshHost")
	}
}

type blockingReader struct {
	firstChunk []byte
	sentFirst  bool
	releaseCh  chan struct{}
}

func (b *blockingReader) Read(p []byte) (int, error) {
	if !b.sentFirst {
		b.sentFirst = true
		n := copy(p, b.firstChunk)
		return n, nil
	}
	<-b.releaseCh
	return 0, io.EOF
}

func TestPhase8WriteStreamAtomicallyCancelCleansPart(t *testing.T) {
	destDir := t.TempDir()
	destPath := filepath.Join(destDir, "ep01.mkv")
	partPath := destPath + ".anigo-relay.part"

	ctx, cancel := context.WithCancel(context.Background())
	br := &blockingReader{
		firstChunk: []byte("partial-content"),
		releaseCh:  make(chan struct{}),
	}

	// 读取完第一块后取消上下文
	_, err := writeStreamAtomically(ctx, br, destPath, 0, func(n int64) {
		cancel()
		close(br.releaseCh)
	})
	if err == nil {
		t.Fatalf("expected cancellation error from writeStreamAtomically")
	}
	if _, statErr := os.Stat(partPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected .part file to be cleaned up on cancel, stat err=%v", statErr)
	}
	if _, statErr := os.Stat(destPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected dest file not to exist on cancel, stat err=%v", statErr)
	}
}

func TestPhase8MoveFileAtomicallyAndCopySwap(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	payload := []byte("verified-media-payload")
	if err := os.WriteFile(src, payload, 0644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	if err := moveFileAtomically(src, dst); err != nil {
		t.Fatalf("moveFileAtomically failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("dst content mismatch: err=%v got=%q", err, string(got))
	}

	// 直接覆盖跨 FS fallback 路径 copyAndSwapFile
	src2 := filepath.Join(dir, "src2.mkv")
	dst2 := filepath.Join(dir, "dst2.mkv")
	if err := os.WriteFile(src2, payload, 0644); err != nil {
		t.Fatalf("write src2: %v", err)
	}
	if err := copyAndSwapFile(src2, dst2); err != nil {
		t.Fatalf("copyAndSwapFile failed: %v", err)
	}
	if _, err := os.Stat(src2); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected src2 removed after copyAndSwapFile, err=%v", err)
	}
	if _, err := os.Stat(dst2 + ".anigo-relay.swap"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected .swap removed after copyAndSwapFile, err=%v", err)
	}
}

func TestPhase8VerifyStagedFilesSizeMismatch(t *testing.T) {
	stageDir := t.TempDir()
	epPath := filepath.Join(stageDir, "ep01.mkv")
	if err := os.WriteFile(epPath, []byte("12345"), 0644); err != nil {
		t.Fatalf("write staged file: %v", err)
	}

	if _, err := verifyStagedFiles(stageDir, []TransferFile{{RelPath: "ep01.mkv", Size: 10}}); err == nil || !strings.Contains(err.Error(), "文件大小校验失败") {
		t.Fatalf("expected size mismatch error, got: %v", err)
	}

	verified, err := verifyStagedFiles(stageDir, []TransferFile{{RelPath: "ep01.mkv", Size: 5}})
	if err != nil || len(verified) != 1 || verified[0].ActualSize != 5 {
		t.Fatalf("expected valid verification, got verified=%v err=%v", verified, err)
	}
}

func TestPhase8HTTPAdapterStatusCodesAndRateLimitCancel(t *testing.T) {
	payload200 := []byte("full-200-payload")
	payload206 := []byte("partial-206")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.mkv":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload200)
		case "/partial.mkv":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload206)
		case "/missing.mkv":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not found"))
		case "/boom.mkv":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("server error"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter, err := NewHTTPPullAdapter(Config{
		TransferMode:    TransferModeHTTPPull,
		TransferBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewHTTPPullAdapter failed: %v", err)
	}

	// 200 & 206 均应成功
	stageDir := t.TempDir()
	res, err := adapter.Transfer(context.Background(), TransferRequest{
		LocalStageDir: stageDir,
		Files: []TransferFile{
			{RelPath: "ok.mkv", Size: int64(len(payload200))},
			{RelPath: "partial.mkv", Size: int64(len(payload206))},
		},
	})
	if err != nil {
		t.Fatalf("HTTP 200/206 transfer failed: %v", err)
	}
	if len(res.Files) != 2 || res.TransferredBytes != int64(len(payload200)+len(payload206)) {
		t.Fatalf("unexpected transfer result: %+v", res)
	}

	// 404 失败
	if _, err := adapter.Transfer(context.Background(), TransferRequest{
		LocalStageDir: t.TempDir(),
		Files:         []TransferFile{{RelPath: "missing.mkv", Size: 10}},
	}); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP 404 error, got: %v", err)
	}

	// 500 失败
	if _, err := adapter.Transfer(context.Background(), TransferRequest{
		LocalStageDir: t.TempDir(),
		Files:         []TransferFile{{RelPath: "boom.mkv", Size: 10}},
	}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got: %v", err)
	}

	// rateLimitedReader 取消应立即返回不泄漏等待
	ctx, cancel := context.WithCancel(context.Background())
	// 1 KB/s，读取 16KB 正常需要 ~16s，但我们在 30ms 后取消
	bigBuf := bytes.NewReader(bytes.Repeat([]byte("a"), 16*1024))
	rl := newRateLimitedReader(ctx, bigBuf, 1, nil)
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, readErr := io.Copy(io.Discard, rl)
	elapsed := time.Since(start)
	if !errors.Is(readErr, context.Canceled) {
		t.Fatalf("expected context.Canceled from rateLimitedReader, got: %v", readErr)
	}
	if elapsed > 1*time.Second {
		t.Fatalf("rateLimitedReader cancel took too long: %v", elapsed)
	}
}

type raceMockRemoteQB struct {
	mu      sync.Mutex
	deleted []string
}

func (q *raceMockRemoteQB) TestConnection(context.Context) (string, error) { return "v4.6", nil }
func (q *raceMockRemoteQB) AddTorrent(context.Context, string, string, string, []string) error {
	return nil
}
func (q *raceMockRemoteQB) GetTorrent(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{Hash: "racehash", Progress: 1.0, Status: "pausedUP"}, nil
}
func (q *raceMockRemoteQB) ListTorrents(context.Context) ([]core.DownloadTask, error) {
	return nil, nil
}
func (q *raceMockRemoteQB) StopTorrent(context.Context, string) error { return nil }
func (q *raceMockRemoteQB) ListFiles(context.Context, string) ([]TransferFile, error) {
	return []TransferFile{{RelPath: "ep01.mkv", Size: 1024}}, nil
}
func (q *raceMockRemoteQB) DeleteTorrent(_ context.Context, hash string, _ bool) error {
	q.mu.Lock()
	q.deleted = append(q.deleted, hash)
	q.mu.Unlock()
	return nil
}

type blockingTransferAdapter struct {
	startedCh chan struct{}
}

func (a *blockingTransferAdapter) Mode() string                         { return TransferModeHTTPPull }
func (a *blockingTransferAdapter) TestConnection(context.Context) error { return nil }
func (a *blockingTransferAdapter) Transfer(ctx context.Context, req TransferRequest) (*TransferResult, error) {
	close(a.startedCh)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestPhase8AdvanceOneTaskAndCancelTaskRace(t *testing.T) {
	db := openPhase8TestDB(t)
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.DryRun = false
	cfg.RemoteQBURL = "http://remote-qb.local:8080"
	cfg.TransferMode = TransferModeHTTPPull
	cfg.TransferBaseURL = "http://remote-files.local:8081"
	if _, err := SaveConfig(db, ConfigUpdate{
		Enabled:         &cfg.Enabled,
		DryRun:          &cfg.DryRun,
		RemoteQBURL:     &cfg.RemoteQBURL,
		TransferMode:    &cfg.TransferMode,
		TransferBaseURL: &cfg.TransferBaseURL,
	}); err != nil {
		t.Fatalf("save config: %v", err)
	}

	localDL := &mockLocalDownloader{}
	remoteQB := &raceMockRemoteQB{}
	adapter := &blockingTransferAdapter{startedCh: make(chan struct{})}

	mgr := NewManager(db, localDL, nil,
		WithRemoteQBFactory(func(Config) (RemoteQB, error) { return remoteQB, nil }),
		WithTransferAdapterFactory(func(Config) (TransferAdapter, error) { return adapter, nil }),
	)

	stageBase := t.TempDir()
	row := database.RelayTask{
		TorrentName:   "Race Test Anime",
		LocalHash:     "racehash",
		RemoteHash:    "racehash",
		LocalSavePath: stageBase,
		State:         StateTransferring,
		TotalBytes:    1024,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}

	var wg sync.WaitGroup
	var advanceErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		advanceErr = mgr.advanceOneTask(context.Background(), db, cfg, remoteQB, row)
	}()

	// 等待传输开始后并发触发 CancelTask
	select {
	case <-adapter.startedCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for transfer to start")
	}

	view, cancelErr := mgr.CancelTask(context.Background(), row.ID)
	if cancelErr != nil {
		t.Fatalf("CancelTask failed: %v", cancelErr)
	}
	if view.State != StateCancelled {
		t.Fatalf("expected cancelled state, got %s", view.State)
	}

	wg.Wait()
	if advanceErr != nil {
		t.Fatalf("advanceOneTask should exit cleanly after cancel, got: %v", advanceErr)
	}

	// 验证最终数据库状态仍为 cancelled（未被覆盖为 failed）
	var finalRow database.RelayTask
	if err := db.First(&finalRow, row.ID).Error; err != nil {
		t.Fatalf("reload row: %v", err)
	}
	if finalRow.State != StateCancelled {
		t.Fatalf("expected final DB state cancelled, got %s", finalRow.State)
	}
	localDL.mu.Lock()
	resumedCount := len(localDL.resumed)
	localDL.mu.Unlock()
	if resumedCount == 0 {
		t.Fatalf("expected local task to be resumed on cancel")
	}
}
