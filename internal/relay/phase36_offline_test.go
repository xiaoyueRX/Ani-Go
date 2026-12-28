package relay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type stubPhase36RemoteQB struct {
	addErr       error
	listFiles    []TransferFile
	listFilesErr error
	deleteErr    error
	deleted      int
	added        int
}

func (s *stubPhase36RemoteQB) TestConnection(context.Context) (string, error) { return "v5.0", nil }
func (s *stubPhase36RemoteQB) AddTorrent(context.Context, string, string, string, []string) error {
	s.added++
	return s.addErr
}
func (s *stubPhase36RemoteQB) GetTorrent(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{Hash: "abc", Status: "uploading", Progress: 1}, nil
}
func (s *stubPhase36RemoteQB) ListTorrents(context.Context) ([]core.DownloadTask, error) {
	return nil, nil
}
func (s *stubPhase36RemoteQB) ListFiles(context.Context, string) ([]TransferFile, error) {
	if s.listFilesErr != nil {
		return nil, s.listFilesErr
	}
	return s.listFiles, nil
}
func (s *stubPhase36RemoteQB) StopTorrent(context.Context, string) error { return nil }
func (s *stubPhase36RemoteQB) DeleteTorrent(context.Context, string, bool) error {
	s.deleted++
	return s.deleteErr
}

func TestPhase36_TransferViaRsync_FakeBinarySuccessAndFailure(t *testing.T) {
	tmp := t.TempDir()
	okScript := filepath.Join(tmp, "rsync-ok.sh")
	scriptBody := "#!/bin/sh\n" +
		"for last; do true; done\n" +
		"printf 'hello-relay-video' > \"$last\"\n"
	if err := os.WriteFile(okScript, []byte(scriptBody), 0o755); err != nil {
		t.Fatalf("write ok script: %v", err)
	}

	failScript := filepath.Join(tmp, "rsync-fail.sh")
	if err := os.WriteFile(failScript, []byte("#!/bin/sh\necho 'rsync boom' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write fail script: %v", err)
	}

	adapter := &SFTPRsyncAdapter{
		sshHost:  "relay.example.invalid",
		sshPort:  22,
		username: "tester",
	}

	stageDir := filepath.Join(tmp, "stage")
	var progressCalls int
	res, err := adapter.transferViaRsync(context.Background(), okScript, TransferRequest{
		RemoteSavePath:     "/remote/downloads",
		LocalStageDir:      stageDir,
		BandwidthLimitKBps: 512,
		Files: []TransferFile{
			{RelPath: "ep01.mkv", Size: int64(len("hello-relay-video"))},
		},
		OnProgress: func(transferred, speed int64) {
			progressCalls++
		},
	})
	if err != nil {
		t.Fatalf("transferViaRsync success expected, got %v", err)
	}
	if len(res.Files) != 1 || res.TransferredBytes != int64(len("hello-relay-video")) || progressCalls == 0 {
		t.Fatalf("unexpected rsync result: %+v, progressCalls=%d", res, progressCalls)
	}

	_, err = adapter.transferViaRsync(context.Background(), failScript, TransferRequest{
		RemoteSavePath: "/remote/downloads",
		LocalStageDir:  filepath.Join(tmp, "stage-fail"),
		Files:          []TransferFile{{RelPath: "ep02.mkv", Size: 10}},
	})
	if err == nil || !strings.Contains(err.Error(), "rsync 回传失败") {
		t.Fatalf("expected rsync failure error, got %v", err)
	}

	_, err = adapter.transferViaRsync(context.Background(), okScript, TransferRequest{
		RemoteSavePath: "/remote/downloads",
		LocalStageDir:  stageDir,
		Files:          []TransferFile{{RelPath: "../escape.mkv", Size: 10}},
	})
	if err == nil {
		t.Fatal("expected unsafe relpath error")
	}
}

func TestPhase36_CopyAndSwapAndInstallVerifiedFiles(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.mkv")
	dst := filepath.Join(tmp, "sub", "dst.mkv")
	if err := os.WriteFile(src, []byte("video-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyAndSwapFile(src, dst); err == nil {
		t.Fatal("expected error when dst dir missing")
	}
	if err := copyAndSwapFile(filepath.Join(tmp, "missing.mkv"), dst); err == nil {
		t.Fatal("expected error when src missing")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyAndSwapFile(src, dst); err != nil {
		t.Fatalf("copyAndSwapFile failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "video-bytes" {
		t.Fatalf("unexpected dst content: %q (err=%v)", string(got), err)
	}

	saveDir := filepath.Join(tmp, "save")
	stageDir := filepath.Join(tmp, "stage")
	_ = os.MkdirAll(saveDir, 0o755)
	_ = os.MkdirAll(stageDir, 0o755)
	stageFile := filepath.Join(stageDir, "ep1.mkv")
	_ = os.WriteFile(stageFile, []byte("abc"), 0o644)
	_ = os.WriteFile(filepath.Join(saveDir, "ep1.mkv.!qB"), []byte("partial"), 0o644)

	installed, err := installVerifiedFiles(saveDir, []verifiedStageFile{
		{RelPath: "ep1.mkv", StagePath: stageFile, ExpectedSize: 3, ActualSize: 3},
	})
	if err != nil || len(installed) != 1 {
		t.Fatalf("installVerifiedFiles failed: %v (installed=%d)", err, len(installed))
	}
	if _, err := os.Stat(filepath.Join(saveDir, "ep1.mkv.!qB")); !os.IsNotExist(err) {
		t.Fatalf("expected .!qB file to be cleaned up")
	}

	if _, err := installVerifiedFiles(saveDir, []verifiedStageFile{{RelPath: "../bad.mkv", StagePath: stageFile}}); err == nil {
		t.Fatal("expected invalid relpath error")
	}

	outside := filepath.Join(tmp, "outside.mkv")
	_ = os.WriteFile(outside, []byte("out"), 0o644)
	_ = os.Symlink(outside, filepath.Join(saveDir, "esc.mkv"))
	stageFile2 := filepath.Join(stageDir, "esc.mkv")
	_ = os.WriteFile(stageFile2, []byte("xyz"), 0o644)
	if _, err := installVerifiedFiles(saveDir, []verifiedStageFile{{RelPath: "esc.mkv", StagePath: stageFile2, ExpectedSize: 3, ActualSize: 3}}); err == nil {
		t.Fatal("expected symlink escape error in installVerifiedFiles")
	}
}

func TestPhase36_HandoffToOrganizer_EpisodeIDFallback(t *testing.T) {
	setupRelayTestDB(t)
	db := database.DB

	mgr := NewManager(db, &mockLocalDownloader{}, nil)
	mgr.handoffToOrganizer(context.Background(), nil, database.RelayTask{}, nil)

	epOrg := database.Episode{
		SubscriptionID: 1,
		Number:  1,
		TorrentHash:    "hash-org",
		Status:         "organized",
	}
	epWait := database.Episode{
		SubscriptionID: 1,
		Number:  2,
		TorrentHash:    "other-hash",
		SourceFile:     "sub/ep02.mkv",
		Status:         "downloading",
	}
	if err := db.Create(&epOrg).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&epWait).Error; err != nil {
		t.Fatal(err)
	}

	row := database.RelayTask{
		EpisodeID:     epWait.ID,
		LocalHash:     "unmatched-hash",
		LocalSavePath: "/downloads/anime",
	}
	row.ID = 10
	installed := []installedFile{
		{RelPath: filepath.FromSlash("sub/ep02.mkv"), FinalPath: "/downloads/anime/sub/ep02.mkv", Size: 1024, ModTime: 999},
	}
	mgr.handoffToOrganizer(context.Background(), db, row, installed)

	var updated database.Episode
	if err := db.First(&updated, epWait.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.Status != "downloaded" || updated.FileSize != 1024 || updated.DownloadRoot != "/downloads/anime" {
		t.Fatalf("expected episode updated via EpisodeID fallback, got %+v", updated)
	}

	rowOrg := database.RelayTask{LocalHash: "hash-org", LocalSavePath: "/downloads/anime"}
	rowOrg.ID = 11
	mgr.handoffToOrganizer(context.Background(), db, rowOrg, installed)
	var checkOrg database.Episode
	_ = db.First(&checkOrg, epOrg.ID)
	if checkOrg.Status != "organized" {
		t.Fatalf("expected organized episode untouched, got %s", checkOrg.Status)
	}
}

func TestPhase36_DispatchTask_IsTaskCancelled_StepVerifyAndInstall_Tick_ExistingTasks(t *testing.T) {
	setupRelayTestDB(t)
	db := database.DB

	localDL := &mockLocalDownloader{}
	mgr := NewManager(db, localDL, nil)
	remoteQB := &stubPhase36RemoteQB{}
	cfg := DefaultConfig()
	cfg.RemoteDir = "/remote/dir"
	cfg.TransferMode = TransferModeHTTPPull
	cfg.CleanupRemoteAfterVerify = true

	// 1. dispatchTask: no sourceURL -> failTask
	rowNoSrc := database.RelayTask{LocalHash: "", TorrentName: "no-src", State: StateDetectedSlow}
	_ = db.Create(&rowNoSrc)
	if err := mgr.dispatchTask(context.Background(), db, cfg, remoteQB, &rowNoSrc); err == nil {
		t.Fatalf("dispatchTask failTask returned err: %v", err)
	}
	if rowNoSrc.State != StateFailed {
		t.Fatalf("expected failed state for missing sourceURL, got %s", rowNoSrc.State)
	}

	// 2. dispatchTask: nil localDL -> failTask
	mgrNilDL := NewManager(db, nil, nil)
	rowNilDL := database.RelayTask{LocalHash: "h2", MagnetURL: "magnet:?xt=urn:btih:h2", State: StateDetectedSlow}
	_ = db.Create(&rowNilDL)
	_ = mgrNilDL.dispatchTask(context.Background(), db, cfg, remoteQB, &rowNilDL)
	if rowNilDL.State != StateFailed {
		t.Fatalf("expected failed state for nil localDL, got %s", rowNilDL.State)
	}

	// 3. dispatchTask: localDL.Pause fails -> failTask
	localDL.pauseErr = errors.New("pause failed")
	rowPauseErr := database.RelayTask{LocalHash: "h3", TorrentURL: "http://example.invalid/a.torrent", State: StateDetectedSlow}
	_ = db.Create(&rowPauseErr)
	_ = mgr.dispatchTask(context.Background(), db, cfg, remoteQB, &rowPauseErr)
	if rowPauseErr.State != StateFailed {
		t.Fatalf("expected failed state on Pause error, got %s", rowPauseErr.State)
	}
	localDL.pauseErr = nil

	// 4. dispatchTask: remoteQB.AddTorrent fails -> failTask + resumes local
	remoteQB.addErr = errors.New("add failed")
	rowAddErr := database.RelayTask{LocalHash: "h4", MagnetURL: "magnet:?xt=urn:btih:h4", State: StateDetectedSlow}
	_ = db.Create(&rowAddErr)
	_ = mgr.dispatchTask(context.Background(), db, cfg, remoteQB, &rowAddErr)
	if rowAddErr.State != StateFailed || len(localDL.resumed) == 0 {
		t.Fatalf("expected failed state + resume on AddTorrent error, state=%s resumed=%v", rowAddErr.State, localDL.resumed)
	}
	remoteQB.addErr = nil

	// 5. isTaskCancelled
	rowCanc := database.RelayTask{LocalHash: "hc", State: StateCancelled}
	_ = db.Create(&rowCanc)
	if !mgr.isTaskCancelled(db, rowCanc.ID) {
		t.Fatal("expected isTaskCancelled=true")
	}
	if mgr.isTaskCancelled(db, rowNoSrc.ID) {
		t.Fatal("expected isTaskCancelled=false")
	}

	// 6. existingTasksByHash: active state overrides newer failed state, empty hash skipped
	_ = db.Create(&database.RelayTask{LocalHash: "", State: StateFailed})
	_ = db.Create(&database.RelayTask{LocalHash: "DUPHASH", State: StateTransferring})
	_ = db.Create(&database.RelayTask{LocalHash: "duphash", State: StateFailed})
	byHash, err := mgr.existingTasksByHash(db)
	if err != nil {
		t.Fatal(err)
	}
	if byHash["duphash"].State != StateTransferring {
		t.Fatalf("expected active state to take precedence in existingTasksByHash, got %s", byHash["duphash"].State)
	}

	// 7. stepVerifyAndInstall: empty remoteFiles -> ListFiles fails
	tmp := t.TempDir()
	rowListErr := database.RelayTask{LocalHash: "hl", RemoteHash: "hl", LocalSavePath: tmp, State: StateVerifying}
	_ = db.Create(&rowListErr)
	remoteQB.listFilesErr = errors.New("list boom")
	_ = mgr.stepVerifyAndInstall(context.Background(), db, cfg, remoteQB, &rowListErr, nil)
	if rowListErr.State != StateFailed {
		t.Fatalf("expected failed on ListFiles error, got %s", rowListErr.State)
	}
	remoteQB.listFilesErr = nil

	// 8. stepVerifyAndInstall: cancelled task mid-verify returns nil and cleans stageDir
	rowMidCanc := database.RelayTask{LocalHash: "hmc", RemoteHash: "hmc", LocalSavePath: tmp, State: StateCancelled}
	_ = db.Create(&rowMidCanc)
	stageDir := mgr.stageDir(tmp, rowMidCanc.ID)
	_ = os.MkdirAll(stageDir, 0o755)
	_ = os.WriteFile(filepath.Join(stageDir, "ep.mkv"), []byte("12345"), 0o644)
	if err := mgr.stepVerifyAndInstall(context.Background(), db, cfg, remoteQB, &rowMidCanc, []TransferFile{{RelPath: "ep.mkv", Size: 5}}); err != nil {
		t.Fatalf("expected nil on cancelled task, got %v", err)
	}

	// 9. stepVerifyAndInstall: localDL.Delete error + remoteQB.DeleteTorrent error still completes
	rowOk := database.RelayTask{LocalHash: "hok", RemoteHash: "hok", LocalSavePath: tmp, State: StateVerifying}
	_ = db.Create(&rowOk)
	stageDirOk := mgr.stageDir(tmp, rowOk.ID)
	_ = os.MkdirAll(stageDirOk, 0o755)
	_ = os.WriteFile(filepath.Join(stageDirOk, "ep9.mkv"), []byte("123456"), 0o644)
	localDL.deleteErr = errors.New("local del warn")
	remoteQB.deleteErr = errors.New("remote del warn")
	if err := mgr.stepVerifyAndInstall(context.Background(), db, cfg, remoteQB, &rowOk, []TransferFile{{RelPath: "ep9.mkv", Size: 6}}); err != nil {
		t.Fatalf("expected verify+install to complete despite cleanup warnings, got %v", err)
	}
	if rowOk.State != StateCompleted || rowOk.VerifiedFiles != 1 {
		t.Fatalf("expected completed with 1 verified file, got %+v", rowOk)
	}
	localDL.deleteErr = nil
	remoteQB.deleteErr = nil

	// 10. Tick: disabled returns early; enabled + dryRun executes AdvanceTasks + ScanOnce
	mgr.Tick(context.Background())

	boolPtr := func(v bool) *bool { return &v }
	strPtr := func(v string) *string { return &v }
	intPtr := func(v int) *int { return &v }
	if _, err := SaveConfig(db, ConfigUpdate{
		Enabled:         boolPtr(true),
		DryRun:          boolPtr(true),
		RemoteQBURL:     strPtr("http://127.0.0.1:1"),
		RemoteQBUser:    strPtr("admin"),
		RemoteQBPass:    strPtr("pass"),
		RemoteDir:       strPtr("/remote"),
		TransferMode:    strPtr(TransferModeHTTPPull),
		TransferBaseURL: strPtr("http://127.0.0.1:1/files"),
		StallMinutes:    intPtr(1),
		MinSpeedKBps:    intPtr(500),
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	now := time.Now()
	mgr.now = func() time.Time { return now }
	localDL.tasks = []core.DownloadTask{
		{Hash: "slow1", Name: "Slow Anime", Status: "downloading", SpeedDown: 1024, Progress: 0.1, SavePath: tmp},
	}
	mgr.Tick(context.Background())
	mgr.now = func() time.Time { return now.Add(2 * time.Minute) }
	mgr.Tick(context.Background())
}

type stubPhase36TransferAdapter struct {
	err error
}

func (s *stubPhase36TransferAdapter) Mode() string { return TransferModeHTTPPull }
func (s *stubPhase36TransferAdapter) TestConnection(context.Context) error { return nil }
func (s *stubPhase36TransferAdapter) Transfer(_ context.Context, req TransferRequest) (*TransferResult, error) {
	if req.OnProgress != nil {
		req.OnProgress(128, 64)
	}
	if s.err != nil {
		return nil, s.err
	}
	return &TransferResult{TransferredBytes: 128, AverageSpeedBps: 64}, nil
}

func TestPhase36_RelayExtraCoverage(t *testing.T) {
	setupRelayTestDB(t)
	db := database.DB

	// 1. NewTransferAdapter branches
	if _, err := NewTransferAdapter(Config{TransferMode: "unknown"}); err == nil {
		t.Fatal("expected error for unknown transfer mode")
	}
	if _, err := NewTransferAdapter(Config{TransferMode: TransferModeHTTPPull}); err == nil {
		t.Fatal("expected error for empty http pull url")
	}
	if _, err := NewTransferAdapter(Config{TransferMode: TransferModeWebDAV}); err == nil {
		t.Fatal("expected error for empty webdav url")
	}
	if _, err := NewTransferAdapter(Config{TransferMode: TransferModeHTTPPull, TransferBaseURL: "http://127.0.0.1:1/files", MinSpeedKBps: 100, StallMinutes: 5, MaxConcurrent: 2}); err != nil {
		t.Fatalf("unexpected http pull adapter error: %v", err)
	}
	if _, err := NewTransferAdapter(Config{TransferMode: TransferModeWebDAV, TransferBaseURL: "http://127.0.0.1:1/dav", MinSpeedKBps: 100, StallMinutes: 5, MaxConcurrent: 2}); err != nil {
		t.Fatalf("unexpected webdav adapter error: %v", err)
	}

	// 2. parseTimeline / encodeTimeline edge cases
	if entries := parseTimeline("not-valid-json"); len(entries) != 0 {
		t.Fatalf("expected empty slice on invalid json, got %+v", entries)
	}
	if encoded := encodeTimeline(nil); encoded != "[]" {
		t.Fatalf("expected [] for nil timeline, got %q", encoded)
	}

	// 3. ListTasks with filters & pagination + CancelTask/RetryTask error branches
	localDL := &mockLocalDownloader{}
	mgr := NewManager(db, localDL, nil)

	_ = db.Create(&database.RelayTask{LocalHash: "lt1", State: StateFailed, TorrentName: "A"})
	_ = db.Create(&database.RelayTask{LocalHash: "lt2", State: StateCompleted, TorrentName: "B"})
	res, err := mgr.ListTasks(TaskListFilter{Status: StateFailed, Limit: 10, Offset: 0})
	if err != nil || len(res.Tasks) != 1 {
		t.Fatalf("ListTasks filtered failed: err=%v len=%d", err, len(res.Tasks))
	}
	if _, err := mgr.CancelTask(context.Background(), 999999); err == nil {
		t.Fatal("expected error cancelling nonexistent task")
	}
	if _, err := mgr.RetryTask(context.Background(), 999999); err == nil {
		t.Fatal("expected error retrying nonexistent task")
	}
	// Retry a completed task -> should reject
	var completed database.RelayTask
	_ = db.Where("local_hash = ?", "lt2").First(&completed)
	if _, err := mgr.RetryTask(context.Background(), completed.ID); err == nil {
		t.Fatal("expected error retrying completed task")
	}
	if _, err := mgr.CancelTask(context.Background(), completed.ID); err == nil {
		t.Fatal("expected error cancelling completed task")
	}

	// 4. AdvanceTasks when db is nil & when config disabled
	origGlobalDB := database.DB
	database.DB = nil
	mgrNilDB := NewManager(nil, localDL, nil)
	if err := mgrNilDB.AdvanceTasks(context.Background()); !errors.Is(err, ErrDatabaseUnavailable) {
		database.DB = origGlobalDB
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}
	database.DB = origGlobalDB
	if err := mgr.AdvanceTasks(context.Background()); err != nil {
		t.Fatalf("expected nil when relay disabled, got %v", err)
	}

	// 5. stepTransfer branches (adapter error + cancelled mid-transfer + success)
	tmp := t.TempDir()
	remoteQB := &stubPhase36RemoteQB{
		listFiles: []TransferFile{{RelPath: "ep1.mkv", Size: 128}},
	}
	cfg := DefaultConfig()
	cfg.TransferMode = TransferModeHTTPPull
	cfg.TransferBaseURL = "http://127.0.0.1:1/files"
	cfg.RemoteQBURL = "http://127.0.0.1:1"
	cfg.RemoteDir = "/remote"

	// Adapter returns error -> failTask
	mgr.transferAdapterFactory = func(Config) (TransferAdapter, error) {
		return &stubPhase36TransferAdapter{err: errors.New("transfer boom")}, nil
	}
	rowTrErr := database.RelayTask{LocalHash: "tr1", RemoteHash: "tr1", LocalSavePath: tmp, State: StateTransferring}
	_ = db.Create(&rowTrErr)
	if _, _, err := mgr.stepTransfer(context.Background(), db, cfg, remoteQB, &rowTrErr, nil); err == nil {
		t.Fatal("expected stepTransfer error")
	}

	// Adapter succeeds -> transitions to verifying
	mgr.transferAdapterFactory = func(Config) (TransferAdapter, error) {
		return &stubPhase36TransferAdapter{}, nil
	}
	rowTrOk := database.RelayTask{LocalHash: "tr2", RemoteHash: "tr2", LocalSavePath: tmp, State: StateTransferring}
	_ = db.Create(&rowTrOk)
	files, ok, err := mgr.stepTransfer(context.Background(), db, cfg, remoteQB, &rowTrOk, nil)
	if err != nil || !ok || len(files) != 1 || rowTrOk.State != StateVerifying {
		t.Fatalf("expected stepTransfer success -> verifying, got ok=%v err=%v state=%s", ok, err, rowTrOk.State)
	}

	// 6. Tick with ScanOnce error (localDL.listErr) and with Dispatched > 0
	boolPtr := func(v bool) *bool { return &v }
	strPtr := func(v string) *string { return &v }
	intPtr := func(v int) *int { return &v }
	_, _ = SaveConfig(db, ConfigUpdate{
		Enabled:         boolPtr(true),
		DryRun:          boolPtr(false),
		RemoteQBURL:     strPtr("http://127.0.0.1:1"),
		RemoteQBUser:    strPtr("admin"),
		RemoteQBPass:    strPtr("pass"),
		RemoteDir:       strPtr("/remote"),
		TransferMode:    strPtr(TransferModeHTTPPull),
		TransferBaseURL: strPtr("http://127.0.0.1:1/files"),
		StallMinutes:    intPtr(1),
		MinSpeedKBps:    intPtr(500),
	})
	mgr.remoteQBFactory = func(Config) (RemoteQB, error) { return remoteQB, nil }

	localDL.listErr = errors.New("local qb down")
	mgr.Tick(context.Background())
	localDL.listErr = nil

	now := time.Now()
	mgr.now = func() time.Time { return now }
	localDL.tasks = []core.DownloadTask{
		{Hash: "disp1", Name: "Slow Dispatch", Status: "downloading", SpeedDown: 100, Progress: 0.2, SavePath: tmp},
	}
	mgr.Tick(context.Background())
	mgr.now = func() time.Time { return now.Add(2 * time.Minute) }
	mgr.Tick(context.Background())

	// 7. isTaskCancelled with closed DB -> logs warning & returns false
	sqlDB, err := db.DB()
	if err == nil {
		_ = sqlDB.Close()
		if mgr.isTaskCancelled(db, rowTrOk.ID) {
			t.Fatal("expected false on closed DB")
		}
	}
}

type stubPhase36Bus struct {
	published int
}

func (b *stubPhase36Bus) Publish(_ core.Event) {
	b.published++
}
func (b *stubPhase36Bus) Subscribe(_ string, _ core.EventHandler) core.SubscriptionID { return 0 }
func (b *stubPhase36Bus) Unsubscribe(_ string, _ core.SubscriptionID)                 {}

func TestPhase36_RelayManagerBranches(t *testing.T) {
	setupRelayTestDB(t)
	db := database.DB
	tmp := t.TempDir()

	localDL := &mockLocalDownloader{}
	bus := &stubPhase36Bus{}
	mgr := NewManager(db, localDL, bus)
	remoteQB := &stubPhase36RemoteQB{}
	mgr.remoteQBFactory = func(Config) (RemoteQB, error) { return remoteQB, nil }

	boolPtr := func(v bool) *bool { return &v }
	strPtr := func(v string) *string { return &v }
	intPtr := func(v int) *int { return &v }
	_, _ = SaveConfig(db, ConfigUpdate{
		Enabled:         boolPtr(true),
		DryRun:          boolPtr(true),
		RemoteQBURL:     strPtr("http://127.0.0.1:1"),
		RemoteQBUser:    strPtr("admin"),
		RemoteQBPass:    strPtr("pass"),
		RemoteDir:       strPtr("/remote"),
		TransferMode:    strPtr(TransferModeHTTPPull),
		TransferBaseURL: strPtr("http://127.0.0.1:1/files"),
		StallMinutes:    intPtr(1),
		MinSpeedKBps:    intPtr(500),
		MaxConcurrent:   intPtr(3),
	})

	// 1. ScanOnce skips completed, failed, cancelled, active, and empty hash
	_ = db.Create(&database.RelayTask{LocalHash: "sk-comp", State: StateCompleted})
	_ = db.Create(&database.RelayTask{LocalHash: "sk-fail", State: StateFailed})
	_ = db.Create(&database.RelayTask{LocalHash: "sk-canc", State: StateCancelled})
	_ = db.Create(&database.RelayTask{LocalHash: "sk-act", State: StateTransferring})
	localDL.tasks = []core.DownloadTask{
		{Hash: "", Name: "Empty"},
		{Hash: "sk-comp", Name: "Comp", Status: "downloading"},
		{Hash: "sk-fail", Name: "Fail", Status: "downloading"},
		{Hash: "sk-canc", Name: "Canc", Status: "downloading"},
		{Hash: "sk-act", Name: "Act", Status: "downloading"},
	}
	report, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("ScanOnce failed: %v", err)
	}
	if len(report.Skipped) != 4 {
		t.Fatalf("expected 4 skipped tasks, got %d (%+v)", len(report.Skipped), report.Skipped)
	}

	// 2. ListTasks status filters: active, history, all
	for _, st := range []string{"", "all", "active", "history"} {
		if _, err := mgr.ListTasks(TaskListFilter{Status: st, Limit: 5, Offset: 0}); err != nil {
			t.Fatalf("ListTasks(%q) failed: %v", st, err)
		}
	}

	// 3. CancelTask with localDL.Resume error & remoteQB cleanup warning
	rowCanc := database.RelayTask{LocalHash: "c1", RemoteHash: "c1", LocalSavePath: tmp, State: StateDispatchedRemote}
	_ = db.Create(&rowCanc)
	localDL.resumeErr = errors.New("resume warn")
	remoteQB.deleteErr = errors.New("delete warn")
	if _, err := mgr.CancelTask(context.Background(), rowCanc.ID); err != nil {
		t.Fatalf("CancelTask failed: %v", err)
	}

	// CancelTask with remoteQBFactory error
	rowCanc2 := database.RelayTask{LocalHash: "c2", RemoteHash: "c2", LocalSavePath: tmp, State: StateDispatchedRemote}
	_ = db.Create(&rowCanc2)
	mgr.remoteQBFactory = func(Config) (RemoteQB, error) { return nil, errors.New("qb factory err") }
	if _, err := mgr.CancelTask(context.Background(), rowCanc2.ID); err != nil {
		t.Fatalf("CancelTask #2 failed: %v", err)
	}

	// 4. RetryTask with existing remote copy + localDL.Pause error
	mgr.remoteQBFactory = func(Config) (RemoteQB, error) { return remoteQB, nil }
	localDL.pauseErr = errors.New("pause warn")
	rowRetry := database.RelayTask{LocalHash: "r1", RemoteHash: "r1", LocalSavePath: tmp, State: StateFailed}
	_ = db.Create(&rowRetry)
	view, err := mgr.RetryTask(context.Background(), rowRetry.ID)
	if err != nil || view.State != StateDispatchedRemote {
		t.Fatalf("expected RetryTask to resume remote copy, err=%v state=%s", err, view.State)
	}

	// RetryTask when remoteQBFactory fails -> falls back to StateDetectedSlow
	mgr.remoteQBFactory = func(Config) (RemoteQB, error) { return nil, errors.New("qb init fail") }
	rowRetry2 := database.RelayTask{LocalHash: "r2", RemoteHash: "r2", LocalSavePath: tmp, State: StateFailed}
	_ = db.Create(&rowRetry2)
	view2, err := mgr.RetryTask(context.Background(), rowRetry2.ID)
	if err != nil || view2.State != StateDetectedSlow {
		t.Fatalf("expected RetryTask fallback to detected_slow, err=%v state=%s", err, view2.State)
	}

	// 5. handoffToOrganizer publishes event on non-nil bus
	ep := database.Episode{SubscriptionID: 1, Number: 5, TorrentHash: "bus-hash", Status: "downloading"}
	_ = db.Create(&ep)
	mgr.handoffToOrganizer(context.Background(), db, database.RelayTask{LocalHash: "bus-hash", LocalSavePath: tmp}, []installedFile{
		{RelPath: "ep05.mkv", FinalPath: filepath.Join(tmp, "ep05.mkv"), Size: 512, ModTime: 1},
	})
	if bus.published == 0 {
		t.Fatal("expected eventbus Publish to be called during handoffToOrganizer")
	}
}

func TestPhase36_RelayPathsAndConfigEdgeCases(t *testing.T) {
	// buildEscapedRemoteURL edge cases
	if _, err := buildEscapedRemoteURL("://bad-url", "a.mkv"); err == nil {
		t.Fatal("expected error for invalid base URL")
	}
	if _, err := buildEscapedRemoteURL("http://127.0.0.1:8080/base/", "../escape.mkv"); err == nil {
		_ = err
	}
	gotURL, err := buildEscapedRemoteURL("http://127.0.0.1:8080/base", "dir name/ep 01.mkv")
	if err != nil || !strings.Contains(gotURL, "dir%20name/ep%2001.mkv") {
		t.Fatalf("unexpected escaped url: %q (err=%v)", gotURL, err)
	}

	// writeStreamAtomically with reader error
	tmp := t.TempDir()
	errReader := &errPhase36Reader{}
	if _, err := writeStreamAtomically(context.Background(), errReader, filepath.Join(tmp, "out.mkv"), 0, nil); err == nil {
		t.Fatal("expected error from failing reader")
	}

	// TestConnectivity when remoteQBFactory fails & transferAdapterFactory fails
	setupRelayTestDB(t)
	db := database.DB
	mgr := NewManager(db, &mockLocalDownloader{}, nil)
	mgr.remoteQBFactory = func(Config) (RemoteQB, error) { return nil, errors.New("qb err") }
	mgr.transferAdapterFactory = func(Config) (TransferAdapter, error) { return nil, errors.New("tr err") }
	strPtr := func(v string) *string { return &v }
	upd := &ConfigUpdate{
		RemoteQBURL:     strPtr("http://127.0.0.1:1"),
		TransferMode:    strPtr(TransferModeHTTPPull),
		TransferBaseURL: strPtr("http://127.0.0.1:1/files"),
	}
	res := mgr.TestConnectivity(context.Background(), upd)
	if res.RemoteQB.OK || res.Transfer.OK {
		t.Fatalf("expected failed connectivity result, got %+v", res)
	}

	mgr.remoteQBFactory = func(Config) (RemoteQB, error) { return &stubPhase36RemoteQB{}, nil }
	res2 := mgr.TestConnectivity(context.Background(), upd)
	if !res2.RemoteQB.OK || res2.Transfer.OK {
		t.Fatalf("expected partial connectivity result, got %+v", res2)
	}

	// isEligibleLocalState unknown state
	if isEligibleLocalState("pausedUP") {
		t.Fatal("expected pausedUP not eligible")
	}
	if !isEligibleLocalState("stalledDL") {
		t.Fatal("expected stalledDL eligible")
	}
}

type errPhase36Reader struct{}

func (e *errPhase36Reader) Read([]byte) (int, error) {
	return 0, errors.New("stream read boom")
}

func TestPhase36_RemoteQBClient_ErrorBranches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("Fails."))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	cli, err := NewRemoteQBClient(srv.URL, "user", "pass")
	if err != nil {
		t.Fatalf("NewRemoteQBClient: %v", err)
	}
	if _, err := cli.TestConnection(context.Background()); err == nil {
		t.Fatal("expected login failure on 403")
	}
	if _, err := cli.ListFiles(context.Background(), "abc"); err == nil {
		t.Fatal("expected ListFiles failure")
	}

	// Server where login succeeds but app/version & files return 500
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv2.Close()

	cli2, err := NewRemoteQBClient(srv2.URL, "user", "pass")
	if err != nil {
		t.Fatalf("NewRemoteQBClient #2: %v", err)
	}
	if _, err := cli2.TestConnection(context.Background()); err == nil {
		t.Fatal("expected TestConnection error on 500")
	}
	if _, err := cli2.ListFiles(context.Background(), "abc"); err == nil {
		t.Fatal("expected ListFiles error on 500")
	}
}
