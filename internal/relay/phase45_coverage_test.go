package relay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("stream read boom") }

func TestPhase45_TypesAndPathsEdgeCases(t *testing.T) {
	if got := parseTimeline(""); len(got) != 0 {
		t.Fatalf("expected empty timeline for empty string")
	}
	if got := parseTimeline("{bad-json"); len(got) != 0 {
		t.Fatalf("expected empty timeline for bad json")
	}
	if got := parseTimeline("null"); len(got) != 0 {
		t.Fatalf("expected empty timeline for null")
	}
	if got := encodeTimeline(nil); got != "[]" {
		t.Fatalf("expected [], got %q", got)
	}
	for _, st := range ActiveStates() {
		if !IsActiveState(st) {
			t.Fatalf("expected active for %q", st)
		}
	}
	if IsActiveState(StateCompleted) || IsActiveState("unknown") {
		t.Fatalf("expected inactive state")
	}

	// paths.go: ensureNoSymlinkEscape & safeStagePath
	tmpDir := t.TempDir()
	nonExistentRoot := filepath.Join(tmpDir, "does-not-exist-yet")
	if err := ensureNoSymlinkEscape(nonExistentRoot, "a/b.mkv"); err != nil {
		t.Fatalf("expected nil for nonexistent root, got %v", err)
	}
	// Dangling symlink inside root
	dangling := filepath.Join(tmpDir, "dangling")
	if err := os.Symlink(filepath.Join(tmpDir, "missing-target"), dangling); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := ensureNoSymlinkEscape(tmpDir, "dangling/ep.mkv"); err == nil {
		t.Fatalf("expected error for dangling symlink")
	}
	// Escaping symlink pointing outside tmpDir
	outsideDir := t.TempDir()
	escapeLink := filepath.Join(tmpDir, "escape")
	if err := os.Symlink(outsideDir, escapeLink); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}
	if err := ensureNoSymlinkEscape(tmpDir, "escape/ep.mkv"); err == nil {
		t.Fatalf("expected error for escaping symlink")
	}
	if _, err := safeStagePath(tmpDir, "../bad.mkv"); err == nil {
		t.Fatalf("expected safeStagePath error for traversal")
	}

	// buildEscapedRemoteURL
	if _, err := buildEscapedRemoteURL("://bad-url", "a.mkv"); err == nil {
		t.Fatalf("expected invalid URL error")
	}
	if u, err := buildEscapedRemoteURL("https://example.invalid/files/", "Show Name/Ep 01.mkv"); err != nil || !strings.Contains(u, "Ep%2001.mkv") {
		t.Fatalf("unexpected escaped URL: %q err=%v", u, err)
	}

	// writeStreamAtomically error paths
	blocker := filepath.Join(tmpDir, "file-blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := writeStreamAtomically(context.Background(), strings.NewReader("abc"), filepath.Join(blocker, "a.mkv"), 0, nil); err == nil {
		t.Fatalf("expected mkdir error")
	}
	destErr := filepath.Join(tmpDir, "read-fail.mkv")
	if _, err := writeStreamAtomically(context.Background(), errReader{}, destErr, 0, nil); err == nil {
		t.Fatalf("expected read error")
	}
	if _, err := os.Stat(destErr + ".anigo-relay.part"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected .part cleaned up after read error")
	}
	// Destination is a non-empty directory -> os.Rename fails and cleans up .part
	dirDst := filepath.Join(tmpDir, "occupied-dir")
	if err := os.MkdirAll(dirDst, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dirDst, "keep"), []byte("1"), 0600); err != nil {
		t.Fatalf("write keep: %v", err)
	}
	if _, err := writeStreamAtomically(context.Background(), strings.NewReader("data"), dirDst, 0, nil); err == nil {
		t.Fatalf("expected rename error when dst is non-empty dir")
	}
}

func TestPhase45_StageAndHandoffEdgeCases(t *testing.T) {
	m := &Manager{}
	m.cleanupStageDir("   ", 1) // no-op

	tmpDir := t.TempDir()
	// verifyStagedFiles error branches
	if _, err := verifyStagedFiles(tmpDir, nil); err == nil {
		t.Fatalf("expected empty expected error")
	}
	if _, err := verifyStagedFiles(tmpDir, []TransferFile{{RelPath: "a.mkv", Size: 0}}); err == nil {
		t.Fatalf("expected invalid size error")
	}
	if _, err := verifyStagedFiles(tmpDir, []TransferFile{{RelPath: "../a.mkv", Size: 10}}); err == nil {
		t.Fatalf("expected bad path error")
	}
	if _, err := verifyStagedFiles(tmpDir, []TransferFile{{RelPath: "missing.mkv", Size: 10}}); err == nil {
		t.Fatalf("expected missing file error")
	}
	subDir := filepath.Join(tmpDir, "adir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := verifyStagedFiles(tmpDir, []TransferFile{{RelPath: "adir", Size: 10}}); err == nil {
		t.Fatalf("expected non-regular file error")
	}
	smallFile := filepath.Join(tmpDir, "small.mkv")
	if err := os.WriteFile(smallFile, []byte("123"), 0644); err != nil {
		t.Fatalf("write small: %v", err)
	}
	if _, err := verifyStagedFiles(tmpDir, []TransferFile{{RelPath: "small.mkv", Size: 99}}); err == nil {
		t.Fatalf("expected size mismatch error")
	}

	// copyAndSwapFile branches
	if err := copyAndSwapFile(filepath.Join(tmpDir, "no-src"), filepath.Join(tmpDir, "dst")); err == nil {
		t.Fatalf("expected open src error")
	}
	if err := copyAndSwapFile(smallFile, filepath.Join(tmpDir, "no-such-dir", "dst")); err == nil {
		t.Fatalf("expected open tmp error")
	}
	dstFile := filepath.Join(tmpDir, "swapped.mkv")
	if err := copyAndSwapFile(smallFile, dstFile); err != nil {
		t.Fatalf("copyAndSwapFile failed: %v", err)
	}
	if _, err := os.Stat(smallFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected src removed after copyAndSwapFile")
	}
	if b, err := os.ReadFile(dstFile); err != nil || string(b) != "123" {
		t.Fatalf("unexpected swapped content: %q err=%v", string(b), err)
	}

	// installVerifiedFiles error branch: localSavePath is a regular file
	if _, err := installVerifiedFiles(dstFile, []verifiedStageFile{{RelPath: "x.mkv", StagePath: dstFile, ExpectedSize: 3, ActualSize: 3}}); err == nil {
		t.Fatalf("expected mkdir error when localSavePath is a file")
	}

	// handoffToOrganizer: nil db no-op + EpisodeID fallback + organized skip + SourceFile match
	m.handoffToOrganizer(context.Background(), nil, database.RelayTask{}, nil)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.RelayTask{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sub := database.Subscription{TitleCN: "中转番剧"}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	ep1 := database.Episode{SubscriptionID: sub.ID, Number: 1, Status: "downloading", SourceFile: "ep01.mkv", Title: "Ep 1"}
	ep2 := database.Episode{SubscriptionID: sub.ID, Number: 2, Status: "organized", TorrentHash: "hash-org", Title: "Ep 2"}
	if err := db.Create(&ep1).Error; err != nil {
		t.Fatalf("create ep1: %v", err)
	}
	if err := db.Create(&ep2).Error; err != nil {
		t.Fatalf("create ep2: %v", err)
	}
	completedCalled := false
	m = &Manager{now: time.Now, onCompleted: func(context.Context) { completedCalled = true }}
	m.handoffToOrganizer(context.Background(), db, database.RelayTask{
		Model:         gorm.Model{ID: 10},
		EpisodeID:     ep1.ID,
		LocalHash:     "no-match-hash",
		LocalSavePath: tmpDir,
		TotalBytes:    1234,
	}, []installedFile{{RelPath: "ep01.mkv", FinalPath: filepath.Join(tmpDir, "ep01.mkv"), Size: 1234, ModTime: 100}})
	if !completedCalled {
		t.Fatalf("expected onCompleted callback called")
	}
	var refreshed database.Episode
	if err := db.First(&refreshed, ep1.ID).Error; err != nil || refreshed.Status != "downloaded" || refreshed.FileSize != 1234 {
		t.Fatalf("expected ep1 updated to downloaded, got %+v err=%v", refreshed, err)
	}

	// Already organized episode should be skipped
	m.handoffToOrganizer(context.Background(), db, database.RelayTask{
		Model:     gorm.Model{ID: 11},
		LocalHash: "hash-org",
	}, []installedFile{{RelPath: "ep02.mkv", FinalPath: filepath.Join(tmpDir, "ep02.mkv"), Size: 500}})
	var refreshed2 database.Episode
	if err := db.First(&refreshed2, ep2.ID).Error; err != nil || refreshed2.Status != "organized" {
		t.Fatalf("expected ep2 to stay organized, got %+v", refreshed2)
	}
	_ = io.EOF
}

func TestPhase45_RelayManagerAndRemoteQBBranches(t *testing.T) {
	if _, err := NewTransferAdapter(Config{TransferMode: "unknown_mode"}); err == nil {
		t.Fatalf("expected unknown transfer mode error")
	}
	if _, err := NewHTTPPullAdapter(Config{TransferBaseURL: ""}); err == nil {
		t.Fatalf("expected empty transfer_base_url error for http_pull")
	}
	if _, err := NewWebDAVAdapter(Config{TransferBaseURL: ""}); err == nil {
		t.Fatalf("expected empty transfer_base_url error for webdav")
	}
	if _, err := SaveConfig(nil, ConfigUpdate{}); err == nil {
		t.Fatalf("expected SaveConfig(nil) error")
	}
	if _, err := NewRemoteQBClient("", "", ""); err == nil {
		t.Fatalf("expected empty URL error for NewRemoteQBClient")
	}

	origDB := database.DB
	database.DB = nil
	mNil := NewManager(nil, nil, nil)
	if _, err := mNil.UpdateConfig(ConfigUpdate{}); err == nil {
		t.Fatalf("expected UpdateConfig error on nil db")
	}
	if err := mNil.AdvanceTasks(context.Background()); err == nil {
		t.Fatalf("expected AdvanceTasks error on nil db")
	}
	if _, err := mNil.ListTasks(TaskListFilter{}); err == nil {
		t.Fatalf("expected ListTasks error on nil db")
	}
	if _, err := mNil.CancelTask(context.Background(), 1); err == nil {
		t.Fatalf("expected CancelTask error on nil db")
	}
	if _, err := mNil.RetryTask(context.Background(), 1); err == nil {
		t.Fatalf("expected RetryTask error on nil db")
	}
	if _, err := mNil.ScanOnce(context.Background(), ScanOptions{}); err == nil {
		t.Fatalf("expected ScanOnce error on nil db")
	}

	database.DB = origDB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}, &database.DownloadRecord{}, &database.RelayTask{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	m := NewManager(db, nil, nil)

	badMode := "bad_mode"
	if _, err := m.UpdateConfig(ConfigUpdate{TransferMode: &badMode}); err == nil {
		t.Fatalf("expected invalid config error")
	}
	httpMode := TransferModeHTTPPull
	res := m.TestConnectivity(context.Background(), &ConfigUpdate{TransferMode: &httpMode})
	if res.Success {
		t.Fatalf("expected TestConnectivity failure for empty config")
	}

	t1 := database.RelayTask{TorrentName: "T1", LocalHash: "h1", State: StateCompleted}
	t2 := database.RelayTask{TorrentName: "T2", LocalHash: "h2", State: StateDispatchedRemote}
	_ = db.Create(&t1).Error
	_ = db.Create(&t2).Error

	for _, flt := range []TaskListFilter{
		{Status: "", Limit: 10, Offset: 0},
		{Status: "all", Limit: 10, Offset: 0},
		{Status: "active", Limit: 10, Offset: 0},
		{Status: "history", Limit: 10, Offset: 0},
		{Status: StateCompleted, Limit: 1, Offset: 0},
	} {
		resp, err := m.ListTasks(flt)
		if err != nil {
			t.Fatalf("ListTasks(%+v) failed: %v", flt, err)
		}
		if resp.MaxConcurrent <= 0 {
			t.Fatalf("expected positive MaxConcurrent")
		}
	}

	if _, err := m.CancelTask(context.Background(), 9999); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	if _, err := m.CancelTask(context.Background(), t1.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for completed cancel, got %v", err)
	}
	if _, err := m.RetryTask(context.Background(), 9999); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	if _, err := m.RetryTask(context.Background(), t2.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for active retry, got %v", err)
	}

	m.slowSince["stale-hash"] = time.Now().Add(-time.Hour)
	m.slowSince["keep-hash"] = time.Now()
	m.pruneSlowTracker(map[string]struct{}{"keep-hash": {}})
	if _, staleExists := m.slowSince["stale-hash"]; staleExists {
		t.Fatalf("expected stale-hash pruned")
	}
	if _, keepExists := m.slowSince["keep-hash"]; !keepExists {
		t.Fatalf("expected keep-hash retained")
	}

	if src, _ := m.resolveTorrentSource(db, "abcdef", ""); !strings.HasPrefix(src, "magnet:?xt=urn:btih:abcdef") {
		t.Fatalf("expected magnet fallback, got %q", src)
	}
	_ = db.Create(&database.DownloadRecord{TorrentHash: "deadbeef", TorrentURL: "https://example.invalid/a.torrent"}).Error
	if _, src := m.resolveTorrentSource(db, "DEADBEEF", ""); src != "https://example.invalid/a.torrent" {
		t.Fatalf("expected download record URL, got %q", src)
	}

	tmpDir := t.TempDir()
	srcF := filepath.Join(tmpDir, "s.mkv")
	_ = os.WriteFile(srcF, []byte("abc"), 0644)
	dirDst := filepath.Join(tmpDir, "nonempty")
	_ = os.MkdirAll(dirDst, 0755)
	_ = os.WriteFile(filepath.Join(dirDst, "x"), []byte("1"), 0644)
	if err := copyAndSwapFile(srcF, dirDst); err == nil {
		t.Fatalf("expected copyAndSwapFile rename error")
	}

	// remote_qb login & ListFiles error branches
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			if r.Header.Get("X-Test-Mode") == "403" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("Fails."))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer qbSrv.Close()
	rqb, err := NewRemoteQBClient(qbSrv.URL, "u", "p")
	if err != nil {
		t.Fatalf("NewRemoteQBClient: %v", err)
	}
	if err := rqb.login(context.Background()); err == nil {
		t.Fatalf("expected login failure on Fails.")
	}
	if _, err := rqb.ListFiles(context.Background(), "h1"); err == nil {
		t.Fatalf("expected ListFiles failure")
	}
	if _, err := rqb.GetTorrent(context.Background(), ""); err == nil {
		t.Fatalf("expected empty hash error")
	}
	if err := rqb.StopTorrent(context.Background(), ""); err == nil {
		t.Fatalf("expected empty hash error for StopTorrent")
	}
	if err := rqb.DeleteTorrent(context.Background(), "", false); err == nil {
		t.Fatalf("expected empty hash error for DeleteTorrent")
	}
}

func TestPhase45_RelayHTTPAndRemoteQBExtra(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad-status":
			w.WriteHeader(http.StatusForbidden)
		case "/not-found/ep1.mkv":
			w.WriteHeader(http.StatusNotFound)
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "sid45"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			w.WriteHeader(http.StatusInternalServerError)
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("not-json"))
		case "/api/v2/torrents/files":
			_, _ = w.Write([]byte("not-json"))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	// HTTPPullAdapter & WebDAVAdapter error branches
	hp, err := NewHTTPPullAdapter(Config{TransferMode: TransferModeHTTPPull, TransferBaseURL: srv.URL + "/bad-status"})
	if err != nil {
		t.Fatalf("NewHTTPPullAdapter: %v", err)
	}
	if err := hp.TestConnection(context.Background()); err == nil {
		t.Fatalf("expected HTTPPull TestConnection error on 403")
	}
	hp404, _ := NewHTTPPullAdapter(Config{TransferMode: TransferModeHTTPPull, TransferBaseURL: srv.URL + "/not-found"})
	if _, err := hp404.Transfer(context.Background(), TransferRequest{
		LocalStageDir: t.TempDir(),
		Files:    []TransferFile{{RelPath: "ep1.mkv", Size: 10}},
	}); err == nil {
		t.Fatalf("expected HTTPPull Transfer error on 404")
	}

	wd, err := NewWebDAVAdapter(Config{TransferMode: TransferModeWebDAV, TransferBaseURL: srv.URL + "/bad-status"})
	if err != nil {
		t.Fatalf("NewWebDAVAdapter: %v", err)
	}
	if err := wd.TestConnection(context.Background()); err == nil {
		t.Fatalf("expected WebDAV TestConnection error on 403")
	}

	// RemoteQBClient error branches after successful login
	rqb, err := NewRemoteQBClient(srv.URL, "u", "p")
	if err != nil {
		t.Fatalf("NewRemoteQBClient: %v", err)
	}
	if _, err := rqb.TestConnection(context.Background()); err == nil {
		t.Fatalf("expected TestConnection 500 error")
	}
	if err := rqb.AddTorrent(context.Background(), "", "", "", nil); err == nil {
		t.Fatalf("expected AddTorrent empty source error")
	}
	if _, err := rqb.ListTorrents(context.Background()); err == nil {
		t.Fatalf("expected ListTorrents invalid JSON error")
	}
	if _, err := rqb.ListFiles(context.Background(), "h1"); err == nil {
		t.Fatalf("expected ListFiles invalid JSON error")
	}
	if _, err := rqb.GetTorrent(context.Background(), "h1"); err == nil {
		t.Fatalf("expected GetTorrent invalid JSON error")
	}
}
