package relay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func openPhase13TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	setupRelayTestDB(t)
	return database.DB
}

type fakeRemoteQBStub struct {
	getErr error
	task   core.DownloadTask
}

func (f *fakeRemoteQBStub) TestConnection(context.Context) (string, error) { return "v5.0.0", nil }
func (f *fakeRemoteQBStub) AddTorrent(context.Context, string, string, string, []string) error {
	return nil
}
func (f *fakeRemoteQBStub) GetTorrent(context.Context, string) (core.DownloadTask, error) {
	if f.getErr != nil {
		return core.DownloadTask{}, f.getErr
	}
	return f.task, nil
}
func (f *fakeRemoteQBStub) ListTorrents(context.Context) ([]core.DownloadTask, error) {
	return nil, nil
}
func (f *fakeRemoteQBStub) ListFiles(context.Context, string) ([]TransferFile, error) {
	return nil, nil
}
func (f *fakeRemoteQBStub) StopTorrent(context.Context, string) error        { return nil }
func (f *fakeRemoteQBStub) DeleteTorrent(context.Context, string, bool) error { return nil }

func TestPhase13HTTPAndWebDAVAuthAndErrors(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/ok.mkv":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("anime-data"))
		case "/fail.mkv":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		case "/slow.mkv":
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	httpAdapter, err := NewHTTPPullAdapter(Config{
		TransferMode:    TransferModeHTTPPull,
		TransferBaseURL: srv.URL,
		TransferUser:    "alice",
		TransferPass:    "secret",
	})
	if err != nil {
		t.Fatalf("NewHTTPPullAdapter failed: %v", err)
	}
	res, err := httpAdapter.Transfer(context.Background(), TransferRequest{
		LocalStageDir: t.TempDir(),
		Files:         []TransferFile{{RelPath: "ok.mkv", Size: 10}},
	})
	if err != nil || res.TransferredBytes != 10 {
		t.Fatalf("Transfer ok failed: res=%+v err=%v", res, err)
	}
	if !strings.HasPrefix(seenAuth, "Basic ") {
		t.Fatalf("expected Basic auth header, got %q", seenAuth)
	}

	seenAuth = ""
	noAuthAdapter, err := NewWebDAVAdapter(Config{
		TransferMode:    TransferModeWebDAV,
		TransferBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewWebDAVAdapter failed: %v", err)
	}
	if _, err := noAuthAdapter.Transfer(context.Background(), TransferRequest{
		LocalStageDir: t.TempDir(),
		Files:         []TransferFile{{RelPath: "ok.mkv", Size: 10}},
	}); err != nil {
		t.Fatalf("WebDAV Transfer ok failed: %v", err)
	}
	if seenAuth != "" {
		t.Fatalf("expected empty Authorization header, got %q", seenAuth)
	}

	if _, err := httpAdapter.Transfer(context.Background(), TransferRequest{
		LocalStageDir: t.TempDir(),
		Files:         []TransferFile{{RelPath: "fail.mkv", Size: 4}},
	}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, err := httpAdapter.Transfer(ctx, TransferRequest{
		LocalStageDir: t.TempDir(),
		Files:         []TransferFile{{RelPath: "slow.mkv", Size: 10}},
	}); err == nil {
		t.Fatal("expected context timeout error, got nil")
	}

	if _, err := transferOverHTTP(context.Background(), srv.Client(), srv.URL, "", nil, TransferRequest{
		LocalStageDir: t.TempDir(),
	}); err == nil {
		t.Fatal("expected error for empty file list")
	}
}

func TestPhase13SSHAndRsyncBoundaries(t *testing.T) {
	a, err := NewSFTPRsyncAdapter(Config{
		TransferMode: TransferModeSFTPRsync,
		SSHHost:      "127.0.0.1",
		SSHPort:      1,
		TransferUser: "tester",
		TransferPass: "pw",
		RemoteDir:    "/remote/anime",
	})
	if err != nil {
		t.Fatalf("NewSFTPRsyncAdapter failed: %v", err)
	}
	if got := a.resolveRemoteFilePath("/remote/anime/", `sub\ep01.mkv`); got != "/remote/anime/sub/ep01.mkv" {
		t.Fatalf("unexpected resolved remote path: %q", got)
	}

	badUser := *a
	badUser.username = "-oProxyCommand=bad"
	if _, err := badUser.buildRsyncRemoteSpec("/remote", "ep01.mkv"); err == nil {
		t.Fatal("expected error for username starting with '-'")
	}
	badHost := *a
	badHost.sshHost = "-badhost"
	if _, err := badHost.buildRsyncRemoteSpec("/remote", "ep01.mkv"); err == nil {
		t.Fatal("expected error for host starting with '-'")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := a.dialSSH(ctx); err == nil || !strings.Contains(err.Error(), "SSH") {
		t.Fatalf("expected wrapped SSH dial error, got %v", err)
	}

	fakeRsync := filepath.Join(t.TempDir(), "fake-rsync.sh")
	script := "#!/bin/sh\necho 'simulated rsync failure' >&2\nexit 23\n"
	if err := os.WriteFile(fakeRsync, []byte(script), 0755); err != nil {
		t.Fatalf("write fake rsync script failed: %v", err)
	}
	stageDir := t.TempDir()
	_, err = a.transferViaRsync(context.Background(), fakeRsync, TransferRequest{
		LocalStageDir:  stageDir,
		RemoteSavePath: "/remote/anime",
		Files:          []TransferFile{{RelPath: "ep01.mkv", Size: 12}},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated rsync failure") {
		t.Fatalf("expected rsync stderr in error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(stageDir, "ep01.mkv.anigo-relay.part")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected .part file cleaned up, statErr=%v", statErr)
	}

	if _, err := a.transferViaRsync(context.Background(), fakeRsync, TransferRequest{
		LocalStageDir:  stageDir,
		RemoteSavePath: "/remote/anime",
		Files:          []TransferFile{{RelPath: "../escape.mkv", Size: 12}},
	}); err == nil {
		t.Fatal("expected path traversal rejection")
	}
}

func TestPhase13ConfigRedactedMergeValidate(t *testing.T) {
	base := DefaultConfig()
	base.RemoteQBURL = "https://example.invalid:8080/"
	base.RemoteQBUser = "admin"
	base.RemoteQBPass = "qb-secret"
	base.TransferBaseURL = "https://files.example.invalid/dav/"
	base.TransferUser = "davuser"
	base.TransferPass = "dav-secret"

	view := base.Redacted()
	if view.RemoteQBPass != RedactedSecret || !view.RemoteQBPassConfigured {
		t.Fatalf("unexpected redacted qb pass: %+v", view)
	}
	if view.TransferPass != RedactedSecret || !view.TransferPassConfigured {
		t.Fatalf("unexpected redacted transfer pass: %+v", view)
	}

	empty := ""
	masked := RedactedSecret
	merged := MergeConfig(base, ConfigUpdate{
		RemoteQBPass: &empty,
		TransferPass: &masked,
	})
	if merged.RemoteQBPass != "qb-secret" || merged.TransferPass != "dav-secret" {
		t.Fatalf("expected passwords preserved, got qb=%q tx=%q", merged.RemoteQBPass, merged.TransferPass)
	}

	cleared := MergeConfig(base, ConfigUpdate{ClearRemoteQBPass: true, ClearTransferPass: true})
	if cleared.RemoteQBPass != "" || cleared.TransferPass != "" {
		t.Fatal("expected passwords cleared")
	}

	invalidCases := []struct {
		name string
		cfg  func() Config
	}{
		{"ftp scheme", func() Config { c := DefaultConfig(); c.RemoteQBURL = "ftp://example.invalid"; return c }},
		{"empty host", func() Config { c := DefaultConfig(); c.TransferBaseURL = "https:///path"; return c }},
		{"negative speed", func() Config { c := DefaultConfig(); c.MinSpeedKBps = -1; return c }},
		{"zero stall", func() Config { c := DefaultConfig(); c.StallMinutes = 0; return c }},
		{"max concurrent high", func() Config { c := DefaultConfig(); c.MaxConcurrent = 99; return c }},
		{"invalid ssh port", func() Config { c := DefaultConfig(); c.SSHPort = 70000; return c }},
		{"unknown transfer mode", func() Config { c := DefaultConfig(); c.TransferMode = "carrier_pigeon"; return c }},
	}
	for _, tc := range invalidCases {
		if err := tc.cfg().Validate(); err == nil {
			t.Errorf("case %q: expected Validate error, got nil", tc.name)
		}
	}
}

func TestPhase13LifecycleRaceWaitTimeoutAndFailTask(t *testing.T) {
	db := openPhase13TestDB(t)
	now := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
	m := NewManager(db, nil, nil, WithClock(func() time.Time { return now }))

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, release, ok := m.registerRunningTask(42, context.Background())
			if ok {
				m.cancelRunningTask(42)
				select {
				case <-ctx.Done():
				default:
					t.Error("expected task context cancelled")
				}
				release()
			}
		}()
	}
	wg.Wait()

	dispatched := now.Add(-6 * time.Minute)
	row := database.RelayTask{
		LocalHash:    "abc123",
		RemoteHash:   "def456",
		TorrentName:  "Test Show 01",
		State:        StateDispatchedRemote,
		DispatchedAt: &dispatched,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create task failed: %v", err)
	}
	if m.isTaskCancelled(db, row.ID) {
		t.Fatal("expected task not cancelled initially")
	}

	stub := &fakeRemoteQBStub{getErr: errors.New("not found")}
	_, ready, err := m.stepWaitRemote(context.Background(), db, DefaultConfig(), stub, &row)
	if err == nil || ready {
		t.Fatalf("expected timeout failure, ready=%v err=%v", ready, err)
	}
	var refreshed database.RelayTask
	if err := db.First(&refreshed, row.ID).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if refreshed.State != StateFailed || !strings.Contains(refreshed.LastError, "not found") {
		t.Fatalf("unexpected failed row: state=%q err=%q", refreshed.State, refreshed.LastError)
	}

	if err := db.Model(&database.RelayTask{}).Where("id = ?", row.ID).Update("state", StateCancelled).Error; err != nil {
		t.Fatalf("update cancelled failed: %v", err)
	}
	if !m.isTaskCancelled(db, row.ID) {
		t.Fatal("expected isTaskCancelled=true")
	}
}

func TestPhase13PathsSymlinkAndCleanup(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	escapeLink := filepath.Join(root, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Fatalf("create symlink failed: %v", err)
	}
	if err := ensureNoSymlinkEscape(root, "escape/file.mkv"); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
	if _, err := safeStagePath(root, "../outside.mkv"); err == nil {
		t.Fatal("expected relative traversal to be rejected")
	}
	if got := resolveRemoteRelativePath("/remote/dir", "/remote/dir/sub/season", "ep01.mkv"); got != "sub/season/ep01.mkv" {
		t.Fatalf("unexpected remote relative path: %q", got)
	}
	removeTempFileWithLog(filepath.Join(root, "does-not-exist.part"), "test-part")
}

func TestPhase13RemoteQBReloginNoCredsAndParse(t *testing.T) {
	var loginCalls atomic.Int32
	var apiCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			loginCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			if apiCalls.Add(1) == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case "/api/v2/app/version":
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	client, err := NewRemoteQBClient(srv.URL, "user", "pass")
	if err != nil {
		t.Fatalf("NewRemoteQBClient failed: %v", err)
	}
	tasks, err := client.ListTorrents(context.Background())
	if err != nil || len(tasks) != 0 {
		t.Fatalf("expected relogin success and empty list, tasks=%v err=%v", tasks, err)
	}
	if loginCalls.Load() != 2 {
		t.Fatalf("expected 2 login calls (initial + 1 relogin), got %d", loginCalls.Load())
	}

	if _, err := client.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error on persistent 403")
	}

	noCredCalls := loginCalls.Load()
	noCred, err := NewRemoteQBClient(srv.URL, "", "")
	if err != nil {
		t.Fatalf("NewRemoteQBClient no creds failed: %v", err)
	}
	if err := noCred.ensureLogin(context.Background()); err != nil {
		t.Fatalf("ensureLogin no creds failed: %v", err)
	}
	if loginCalls.Load() != noCredCalls {
		t.Fatal("expected no login request when credentials empty")
	}

	if _, err := parseRemoteQBTorrents(strings.NewReader("{invalid")); err == nil {
		t.Fatal("expected JSON parse error")
	}
	empty, err := parseRemoteQBTorrents(strings.NewReader("[]"))
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice, got %v err=%v", empty, err)
	}
}
