package relay

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type stubRemoteQBP60 struct {
	mu           sync.Mutex
	addErr       error
	getTask      core.DownloadTask
	getErr       error
	stopErr      error
	listFiles    []TransferFile
	listFilesErr error
	addedURLs    []string
	stopped      []string
}

func (s *stubRemoteQBP60) TestConnection(context.Context) (string, error) { return "4.6.5", nil }
func (s *stubRemoteQBP60) AddTorrent(_ context.Context, sourceURL, _, _ string, _ []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addedURLs = append(s.addedURLs, sourceURL)
	return s.addErr
}
func (s *stubRemoteQBP60) GetTorrent(context.Context, string) (core.DownloadTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getTask, s.getErr
}
func (s *stubRemoteQBP60) ListTorrents(context.Context) ([]core.DownloadTask, error) { return nil, nil }
func (s *stubRemoteQBP60) ListFiles(context.Context, string) ([]TransferFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listFiles, s.listFilesErr
}
func (s *stubRemoteQBP60) StopTorrent(_ context.Context, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = append(s.stopped, hash)
	return s.stopErr
}
func (s *stubRemoteQBP60) DeleteTorrent(context.Context, string, bool) error { return nil }

func TestPhase60_ConfigNormalizeAndValidateMatrix(t *testing.T) {
	raw := Config{
		RemoteQBURL:      "  https://remote-qb.example.local/// ",
		RemoteQBUser:     "  admin  ",
		RemoteQBCategory: "   ",
		TransferMode:     "  WEBDAV  ",
		TransferBaseURL:  " http://files.example.local/relay/ ",
		TransferUser:     "  puller ",
		SSHHost:          "  relay.example.local ",
		SSHPort:          0,
		SSHKeyPath:       "  /tmp/key  ",
		RemoteDir:        "  /downloads/relay  ",
		MinSpeedKBps:     100,
		StallMinutes:     5,
		MaxConcurrent:    2,
	}
	norm := raw.Normalize()
	if norm.RemoteQBURL != "https://remote-qb.example.local" {
		t.Fatalf("unexpected RemoteQBURL: %q", norm.RemoteQBURL)
	}
	if norm.RemoteQBUser != "admin" {
		t.Fatalf("unexpected RemoteQBUser: %q", norm.RemoteQBUser)
	}
	if norm.RemoteQBCategory != DefaultRemoteQBCategory {
		t.Fatalf("expected default category %q, got %q", DefaultRemoteQBCategory, norm.RemoteQBCategory)
	}
	if norm.TransferMode != TransferModeWebDAV {
		t.Fatalf("expected transfer mode %q, got %q", TransferModeWebDAV, norm.TransferMode)
	}
	if norm.TransferBaseURL != "http://files.example.local/relay" {
		t.Fatalf("unexpected TransferBaseURL: %q", norm.TransferBaseURL)
	}
	if norm.TransferUser != "puller" {
		t.Fatalf("unexpected TransferUser: %q", norm.TransferUser)
	}
	if norm.SSHHost != "relay.example.local" || norm.SSHPort != DefaultSSHPort {
		t.Fatalf("unexpected SSH host/port: %q:%d", norm.SSHHost, norm.SSHPort)
	}
	if norm.SSHKeyPath != "/tmp/key" || norm.RemoteDir != "/downloads/relay" {
		t.Fatalf("unexpected key/dir: %q / %q", norm.SSHKeyPath, norm.RemoteDir)
	}

	// Empty TransferMode defaults to http_pull
	emptyMode := Config{StallMinutes: 1, MaxConcurrent: 1}.Normalize()
	if emptyMode.TransferMode != TransferModeHTTPPull {
		t.Fatalf("expected default http_pull, got %q", emptyMode.TransferMode)
	}

	// Validate error cases
	cases := []struct {
		name string
		cfg  Config
		want string
	}{
		{
			name: "negative min_speed_kbps",
			cfg:  Config{MinSpeedKBps: -1, StallMinutes: 5, MaxConcurrent: 1},
			want: "min_speed_kbps",
		},
		{
			name: "stall_minutes zero",
			cfg:  Config{StallMinutes: 0, MaxConcurrent: 1},
			want: "stall_minutes",
		},
		{
			name: "max_concurrent too low",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 0},
			want: "max_concurrent",
		},
		{
			name: "max_concurrent too high",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 21},
			want: "max_concurrent",
		},
		{
			name: "negative bandwidth_limit_kbps",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 1, BandwidthLimitKBps: -10},
			want: "bandwidth_limit_kbps",
		},
		{
			name: "ssh_port out of range",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 1, SSHPort: 70000},
			want: "ssh_port",
		},
		{
			name: "unsupported transfer_mode",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 1, TransferMode: "ftp"},
			want: "transfer_mode",
		},
		{
			name: "invalid remote_qb_url scheme",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 1, RemoteQBURL: "ftp://qb.example.local"},
			want: "remote_qb_url",
		},
		{
			name: "invalid transfer_base_url missing host",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 1, TransferBaseURL: "https://"},
			want: "transfer_base_url",
		},
		{
			name: "ssh_host leading dash injection guard",
			cfg:  Config{StallMinutes: 5, MaxConcurrent: 1, SSHHost: "-oProxyCommand=evil"},
			want: "ssh_host",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %q", tc.want, err.Error())
			}
		})
	}
}

func TestPhase60_ValidateHTTPURLBoundaries(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:8080",
		"https://relay.example.local/path",
		"http://localhost/files",
	}
	for _, u := range valid {
		if err := validateHTTPURL(u, "test_field"); err != nil {
			t.Fatalf("expected valid URL %q, got error %v", u, err)
		}
	}

	invalid := []string{
		"",
		"   ",
		"ftp://example.com",
		"http://",
		"https://   ",
		"://missing-scheme",
		"file:///etc/passwd",
		"javascript:alert(1)",
	}
	for _, u := range invalid {
		err := validateHTTPURL(u, "remote_qb_url")
		if err == nil || !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for %q, got %v", u, err)
		}
	}
}

func TestPhase60_LoadConfigFromMemorySQLite(t *testing.T) {
	// Nil DB returns normalized DefaultConfig without error
	defCfg, err := LoadConfig(nil)
	if err != nil {
		t.Fatalf("LoadConfig(nil) returned error: %v", err)
	}
	if defCfg.TransferMode != TransferModeHTTPPull || defCfg.SSHPort != DefaultSSHPort {
		t.Fatalf("unexpected default config: %+v", defCfg)
	}

	setupRelayTestDB(t)
	db := database.DB

	// Empty DB returns defaults
	emptyCfg, err := LoadConfig(db)
	if err != nil {
		t.Fatalf("LoadConfig(empty) error: %v", err)
	}
	if emptyCfg.Enabled {
		t.Fatalf("expected Enabled=false on empty DB")
	}

	// Populate settings including valid values & malformed ints (should fallback to defaults)
	rows := []database.Setting{
		{Key: settingKeyEnabled, Value: "TRUE"},
		{Key: settingKeyDryRun, Value: "true"},
		{Key: settingKeyRemoteQBURL, Value: "http://127.0.0.1:8080/"},
		{Key: settingKeyRemoteQBUser, Value: "  qbuser  "},
		{Key: settingKeyRemoteQBPass, Value: "secret-pass"},
		{Key: settingKeyRemoteQBCategory, Value: "anime-relay"},
		{Key: settingKeyMinSpeedKBps, Value: "256"},
		{Key: settingKeyStallMinutes, Value: "not-a-number"},
		{Key: settingKeyMaxConcurrent, Value: "4"},
		{Key: settingKeyTransferMode, Value: "WEBDAV"},
		{Key: settingKeyTransferBaseURL, Value: "https://dav.example.local/"},
		{Key: settingKeyTransferUser, Value: "davuser"},
		{Key: settingKeyTransferPass, Value: "davpass"},
		{Key: settingKeySSHHost, Value: "box.example.local"},
		{Key: settingKeySSHPort, Value: "2222"},
		{Key: settingKeySSHKeyPath, Value: "/keys/id_ed25519"},
		{Key: settingKeyRemoteDir, Value: "/srv/relay"},
		{Key: settingKeyBandwidthLimitKBps, Value: "5120"},
		{Key: settingKeyCleanupRemoteAfterVerify, Value: "false"},
	}
	for _, r := range rows {
		if err := db.Create(&r).Error; err != nil {
			t.Fatalf("insert setting %s failed: %v", r.Key, err)
		}
	}

	loaded, err := LoadConfig(db)
	if err != nil {
		t.Fatalf("LoadConfig(populated) error: %v", err)
	}
	if !loaded.Enabled || !loaded.DryRun {
		t.Fatalf("expected Enabled=true DryRun=true, got %+v", loaded)
	}
	if loaded.RemoteQBURL != "http://127.0.0.1:8080" || loaded.RemoteQBUser != "qbuser" || loaded.RemoteQBPass != "secret-pass" {
		t.Fatalf("unexpected remote qb fields: %+v", loaded)
	}
	if loaded.RemoteQBCategory != "anime-relay" || loaded.MinSpeedKBps != 256 {
		t.Fatalf("unexpected category/speed: %+v", loaded)
	}
	// Malformed stall_minutes keeps default
	if loaded.StallMinutes != DefaultConfig().StallMinutes {
		t.Fatalf("expected default StallMinutes=%d on malformed int, got %d", DefaultConfig().StallMinutes, loaded.StallMinutes)
	}
	if loaded.MaxConcurrent != 4 || loaded.TransferMode != TransferModeWebDAV {
		t.Fatalf("unexpected concurrency/mode: %+v", loaded)
	}
	if loaded.TransferBaseURL != "https://dav.example.local" || loaded.SSHPort != 2222 || loaded.BandwidthLimitKBps != 5120 {
		t.Fatalf("unexpected transfer/ssh fields: %+v", loaded)
	}
	if loaded.CleanupRemoteAfterVerify {
		t.Fatalf("expected CleanupRemoteAfterVerify=false")
	}
}

func TestPhase60_MergeConfigSecretHandling(t *testing.T) {
	base := DefaultConfig()
	base.RemoteQBPass = "orig-qb-pass"
	base.TransferPass = "orig-tx-pass"

	redacted := RedactedSecret
	empty := ""
	newURL := "http://127.0.0.1:18080"
	enabled := true

	// Redacted or empty password preserves original secret
	merged := MergeConfig(base, ConfigUpdate{
		Enabled:      &enabled,
		RemoteQBURL:  &newURL,
		RemoteQBPass: &redacted,
		TransferPass: &empty,
	})
	if !merged.Enabled || merged.RemoteQBURL != newURL {
		t.Fatalf("expected updated enabled/url, got %+v", merged)
	}
	if merged.RemoteQBPass != "orig-qb-pass" || merged.TransferPass != "orig-tx-pass" {
		t.Fatalf("expected secrets preserved when redacted/empty, got qb=%q tx=%q", merged.RemoteQBPass, merged.TransferPass)
	}

	// Explicit clear flags wipe secrets
	cleared := MergeConfig(base, ConfigUpdate{
		ClearRemoteQBPass: true,
		ClearTransferPass: true,
	})
	if cleared.RemoteQBPass != "" || cleared.TransferPass != "" {
		t.Fatalf("expected secrets cleared, got qb=%q tx=%q", cleared.RemoteQBPass, cleared.TransferPass)
	}
}

func TestPhase60_HTTPPullAndWebDAVApplyAuthAndTestConnection(t *testing.T) {
	// 1. HTTPPullAdapter.applyAuth with no credentials leaves Authorization empty
	noAuthAdapter := &HTTPPullAdapter{baseURL: "http://127.0.0.1"}
	req1, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	noAuthAdapter.applyAuth(req1)
	if got := req1.Header.Get("Authorization"); got != "" {
		t.Fatalf("expected empty Authorization, got %q", got)
	}

	// 2. HTTPPullAdapter.applyAuth with user/pass sets Basic auth header
	authAdapter := &HTTPPullAdapter{baseURL: "http://127.0.0.1", username: "alice", password: "s3cr3t"}
	req2, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	authAdapter.applyAuth(req2)
	wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cr3t"))
	if got := req2.Header.Get("Authorization"); got != wantHeader {
		t.Fatalf("got Authorization %q, want %q", got, wantHeader)
	}

	// 3. WebDAVAdapter.applyAuth with password only still sets Basic auth
	davAdapter := &WebDAVAdapter{baseURL: "http://127.0.0.1", password: "token-only"}
	req3, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	davAdapter.applyAuth(req3)
	wantDav := "Basic " + base64.StdEncoding.EncodeToString([]byte(":token-only"))
	if got := req3.Header.Get("Authorization"); got != wantDav {
		t.Fatalf("got WebDAV Authorization %q, want %q", got, wantDav)
	}

	// 4. HTTPPullAdapter.TestConnection via httptest: HEAD 405 -> GET Range fallback 206
	var gotMethods []string
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethods = append(gotMethods, r.Method)
		gotAuth = r.Header.Get("Authorization")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Range") != "bytes=0-0" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()

	adapter, err := NewHTTPPullAdapter(Config{
		TransferBaseURL: srv.URL,
		TransferUser:    "alice",
		TransferPass:    "s3cr3t",
	})
	if err != nil {
		t.Fatalf("NewHTTPPullAdapter failed: %v", err)
	}
	if err := adapter.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection HEAD->GET fallback failed: %v", err)
	}
	if len(gotMethods) != 2 || gotMethods[0] != http.MethodHead || gotMethods[1] != http.MethodGet {
		t.Fatalf("expected [HEAD GET], got %v", gotMethods)
	}
	if gotAuth != wantHeader {
		t.Fatalf("server received auth %q, want %q", gotAuth, wantHeader)
	}

	// 5. HTTPPullAdapter.TestConnection fails on HTTP 401
	unauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer unauthSrv.Close()

	unauthAdapter, err := NewHTTPPullAdapter(Config{TransferBaseURL: unauthSrv.URL})
	if err != nil {
		t.Fatalf("NewHTTPPullAdapter failed: %v", err)
	}
	if err := unauthAdapter.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error on HTTP 401 from TestConnection")
	}
}

func TestPhase60_IsStalledStateMatrix(t *testing.T) {
	stalled := []string{
		"stalledDL",
		"stalleddl",
		"  STALLEDDL ",
		"metaDL",
		"forcedMetaDL",
		"stalled",
		" STALLED ",
	}
	for _, s := range stalled {
		if !isStalledState(s) {
			t.Fatalf("expected isStalledState(%q) == true", s)
		}
	}

	notStalled := []string{
		"",
		"downloading",
		"uploading",
		"stalledUP",
		"pausedDL",
		"queuedDL",
		"error",
		"completed",
	}
	for _, s := range notStalled {
		if isStalledState(s) {
			t.Fatalf("expected isStalledState(%q) == false", s)
		}
	}
}

func TestPhase60_EvaluateSlowCandidatePaths(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	cfg := DefaultConfig()
	cfg.MinSpeedKBps = 100 // 102400 B/s
	cfg.StallMinutes = 10

	m := NewManager(nil, &mockLocalDownloader{}, nil)
	m.now = func() time.Time { return now }

	// 1. Completed task clears slowSince tracker and returns false
	h1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	m.slowSince[h1] = now.Add(-20 * time.Minute)
	if _, ok := m.evaluateSlowCandidate(core.DownloadTask{Hash: h1, Progress: 1.0, Status: "completed"}, cfg, now); ok {
		t.Fatal("completed task must not be slow candidate")
	}
	if _, exists := m.slowSince[h1]; exists {
		t.Fatal("completed task should be pruned from slowSince")
	}

	// 2. Ineligible status (paused/uploading) returns false and clears tracker
	h2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	m.slowSince[h2] = now.Add(-20 * time.Minute)
	if _, ok := m.evaluateSlowCandidate(core.DownloadTask{Hash: h2, Status: "uploading", SpeedDown: 0}, cfg, now); ok {
		t.Fatal("uploading task must not be slow candidate")
	}
	if _, exists := m.slowSince[h2]; exists {
		t.Fatal("ineligible status should be pruned from slowSince")
	}

	// 3. Fast downloading task (above threshold) clears tracker and returns false
	h3 := "cccccccccccccccccccccccccccccccccccccccc"
	m.slowSince[h3] = now.Add(-15 * time.Minute)
	if _, ok := m.evaluateSlowCandidate(core.DownloadTask{Hash: h3, Status: "downloading", SpeedDown: 200 * 1024}, cfg, now); ok {
		t.Fatal("fast task must not be slow candidate")
	}
	if _, exists := m.slowSince[h3]; exists {
		t.Fatal("fast task should be pruned from slowSince")
	}

	// 4. Newly seen slow task below stall_minutes records firstSeen and returns false
	h4 := "dddddddddddddddddddddddddddddddddddddddd"
	if _, ok := m.evaluateSlowCandidate(core.DownloadTask{Hash: h4, Status: "downloading", SpeedDown: 10 * 1024}, cfg, now); ok {
		t.Fatal("freshly slow task without history should not trigger immediately")
	}
	if _, exists := m.slowSince[h4]; !exists {
		t.Fatal("expected slowSince to be recorded for newly slow task")
	}

	// 5. Stalled task with LastActivityAt older than StallMinutes triggers immediately even on fresh process
	h5 := "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	lastAct := now.Add(-15 * time.Minute)
	cand, ok := m.evaluateSlowCandidate(core.DownloadTask{
		Hash:           h5,
		Name:           "[Sub] Stalled Anime - 01.mkv",
		Status:         "stalledDL",
		SpeedDown:      0,
		LastActivityAt: &lastAct,
	}, cfg, now)
	if !ok || cand.Hash != h5 || cand.StalledMinutes < 15 {
		t.Fatalf("expected stalled candidate via LastActivityAt, got ok=%v cand=%+v", ok, cand)
	}

	// 6. Stalled task with nil LastActivityAt falls back to AddedAt
	h6 := "ffffffffffffffffffffffffffffffffffffffff"
	addedAt := now.Add(-12 * time.Minute)
	cand, ok = m.evaluateSlowCandidate(core.DownloadTask{
		Hash:      h6,
		Name:      "[Sub] AddedOld - 02.mkv",
		Status:    "metaDL",
		SpeedDown: 0,
		AddedAt:   &addedAt,
	}, cfg, now)
	if !ok || cand.StalledMinutes < 12 {
		t.Fatalf("expected stalled candidate via AddedAt fallback, got ok=%v cand=%+v", ok, cand)
	}

	// 7. Continuous slow crawler: AddedAt >= StallMinutes and average speed < threshold triggers
	h7 := "1111111111111111111111111111111111111111"
	crawlAdded := now.Add(-20 * time.Minute)
	cand, ok = m.evaluateSlowCandidate(core.DownloadTask{
		Hash:      h7,
		Name:      "[Sub] SlowCrawl - 03.mkv",
		Status:    "downloading",
		SpeedDown: 20 * 1024,          // below 100 KB/s
		Done:      10 * 1024 * 1024,   // ~8.5 KB/s average over 20m
		AddedAt:   &crawlAdded,
	}, cfg, now)
	if !ok || cand.StalledMinutes < 20 {
		t.Fatalf("expected slow crawler candidate, got ok=%v cand=%+v", ok, cand)
	}

	// 8. Zero threshold (MinSpeedKBps == 0) only considers SpeedDown <= 0 as slow
	zeroCfg := cfg
	zeroCfg.MinSpeedKBps = 0
	h8 := "2222222222222222222222222222222222222222"
	if _, ok := m.evaluateSlowCandidate(core.DownloadTask{
		Hash:      h8,
		Status:    "downloading",
		SpeedDown: 1,
		AddedAt:   &crawlAdded,
	}, zeroCfg, now); ok {
		t.Fatal("positive speed must not be slow when MinSpeedKBps == 0")
	}
}

func TestPhase60_StepDispatchFailureFallbacksAndStepWaitRemote(t *testing.T) {
	setupRelayTestDB(t)
	db := database.DB
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	cfg := DefaultConfig()
	cfg.RemoteDir = "/remote/downloads"
	cfg.RemoteQBCategory = "relay-cat"
	cfg.TransferMode = TransferModeHTTPPull

	// Case 1: Missing magnet & torrent URL -> fails without pausing or resuming local DL
	localDL1 := &mockLocalDownloader{}
	m1 := NewManager(db, localDL1, nil)
	m1.now = func() time.Time { return now }
	row1 := &database.RelayTask{
		LocalHash:   "",
		TorrentName: "NoSource.mkv",
		State:       StateDetectedSlow,
	}
	if err := db.Create(row1).Error; err != nil {
		t.Fatalf("create row1: %v", err)
	}
	if err := m1.stepDispatch(ctx, db, cfg, &stubRemoteQBP60{}, row1); err == nil {
		t.Fatal("expected error when magnet & torrent URL are empty")
	}
	if row1.State != StateFailed {
		t.Fatalf("expected row1 state failed, got %s", row1.State)
	}
	if len(localDL1.paused) != 0 || len(localDL1.resumed) != 0 {
		t.Fatalf("expected no pause/resume when source missing, paused=%v resumed=%v", localDL1.paused, localDL1.resumed)
	}

	// Case 2: Nil local downloader -> fails cleanly
	mNil := NewManager(db, nil, nil)
	mNil.now = func() time.Time { return now }
	rowNil := &database.RelayTask{
		LocalHash:   "2222222222222222222222222222222222222222",
		TorrentName: "NilLocal.mkv",
		MagnetURL:   "magnet:?xt=urn:btih:2222222222222222222222222222222222222222",
		State:       StateDetectedSlow,
	}
	_ = db.Create(rowNil).Error
	if err := mNil.stepDispatch(ctx, db, cfg, &stubRemoteQBP60{}, rowNil); err == nil {
		t.Fatal("expected error when localDL is nil")
	}
	if rowNil.State != StateFailed || !strings.Contains(rowNil.LastError, ErrDownloaderUnavailable.Error()) {
		t.Fatalf("unexpected rowNil state/error: %s / %q", rowNil.State, rowNil.LastError)
	}

	// Case 3: Local Pause error -> fails without touching remote QB or resuming local
	localDL3 := &mockLocalDownloader{pauseErr: errors.New("qb pause timeout")}
	m3 := NewManager(db, localDL3, nil)
	m3.now = func() time.Time { return now }
	remote3 := &stubRemoteQBP60{}
	row3 := &database.RelayTask{
		LocalHash:   "3333333333333333333333333333333333333333",
		TorrentName: "PauseFail.mkv",
		MagnetURL:   "magnet:?xt=urn:btih:3333333333333333333333333333333333333333",
		State:       StateDetectedSlow,
	}
	_ = db.Create(row3).Error
	if err := m3.stepDispatch(ctx, db, cfg, remote3, row3); err == nil {
		t.Fatal("expected error on local pause failure")
	}
	if row3.State != StateFailed || len(remote3.addedURLs) != 0 {
		t.Fatalf("expected failed state and 0 remote adds, state=%s adds=%d", row3.State, len(remote3.addedURLs))
	}

	// Case 4: Remote AddTorrent error -> pauses local, fails task, AND auto-resumes local fallback!
	localDL4 := &mockLocalDownloader{}
	m4 := NewManager(db, localDL4, nil)
	m4.now = func() time.Time { return now }
	remote4 := &stubRemoteQBP60{addErr: errors.New("remote disk full")}
	row4 := &database.RelayTask{
		LocalHash:   "4444444444444444444444444444444444444444",
		TorrentName: "RemoteAddFail.mkv",
		MagnetURL:   "magnet:?xt=urn:btih:4444444444444444444444444444444444444444",
		State:       StateDetectedSlow,
	}
	_ = db.Create(row4).Error
	if err := m4.stepDispatch(ctx, db, cfg, remote4, row4); err == nil {
		t.Fatal("expected error on remote AddTorrent failure")
	}
	if row4.State != StateFailed {
		t.Fatalf("expected row4 failed, got %s", row4.State)
	}
	if len(localDL4.paused) != 1 || len(localDL4.resumed) != 1 {
		t.Fatalf("expected local pause + fallback resume, paused=%v resumed=%v", localDL4.paused, localDL4.resumed)
	}

	// Case 5: Happy path stepDispatch transitions to dispatched_remote
	localDL5 := &mockLocalDownloader{}
	m5 := NewManager(db, localDL5, nil)
	m5.now = func() time.Time { return now }
	remote5 := &stubRemoteQBP60{}
	row5 := &database.RelayTask{
		LocalHash:   "5555555555555555555555555555555555555555",
		TorrentName: "HappyDispatch.mkv",
		TorrentURL:  "https://tracker.example.local/5555.torrent",
		State:       StateDetectedSlow,
	}
	_ = db.Create(row5).Error
	if err := m5.stepDispatch(ctx, db, cfg, remote5, row5); err != nil {
		t.Fatalf("unexpected stepDispatch error: %v", err)
	}
	if row5.State != StateDispatchedRemote || row5.RemoteSavePath != "/remote/downloads" || row5.DispatchedAt == nil {
		t.Fatalf("unexpected row5 after dispatch: %+v", row5)
	}

	// Case 6: stepWaitRemote grace window (<5m after dispatch tolerates GetTorrent not-found)
	remote5.getErr = errors.New("not indexed yet")
	files, ready, err := m5.stepWaitRemote(ctx, db, cfg, remote5, row5)
	if err != nil || ready || len(files) != 0 {
		t.Fatalf("expected grace-window wait without error, got files=%v ready=%v err=%v", files, ready, err)
	}

	// Case 7: stepWaitRemote past 5m grace window fails and resumes local fallback
	oldDispatch := now.Add(-6 * time.Minute)
	row5.DispatchedAt = &oldDispatch
	_, _, err = m5.stepWaitRemote(ctx, db, cfg, remote5, row5)
	if err == nil || row5.State != StateFailed {
		t.Fatalf("expected failure after grace window, state=%s err=%v", row5.State, err)
	}
	if len(localDL5.resumed) != 1 {
		t.Fatalf("expected local resume on wait timeout, resumed=%v", localDL5.resumed)
	}

	// Case 8: stepWaitRemote remote status "missingFiles" fails immediately
	localDL6 := &mockLocalDownloader{}
	m6 := NewManager(db, localDL6, nil)
	m6.now = func() time.Time { return now }
	row6 := &database.RelayTask{
		LocalHash:   "6666666666666666666666666666666666666666",
		RemoteHash:  "6666666666666666666666666666666666666666",
		TorrentName: "MissingRemote.mkv",
		State:       StateRemoteDownloading,
	}
	_ = db.Create(row6).Error
	remote6 := &stubRemoteQBP60{getTask: core.DownloadTask{Status: "missingFiles"}}
	_, _, err = m6.stepWaitRemote(ctx, db, cfg, remote6, row6)
	if err == nil || row6.State != StateFailed {
		t.Fatalf("expected failure on remote missingFiles, state=%s err=%v", row6.State, err)
	}
}
