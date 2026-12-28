package downloader

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type stubBasicDownloader struct {
	name   string
	addErr error
}

func (s *stubBasicDownloader) Name() string { return s.name }
func (s *stubBasicDownloader) Add(context.Context, core.TorrentItem, string) error {
	return s.addErr
}
func (s *stubBasicDownloader) List(context.Context) ([]core.DownloadTask, error) { return nil, nil }
func (s *stubBasicDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (s *stubBasicDownloader) Delete(context.Context, string, bool) error { return nil }
func (s *stubBasicDownloader) Pause(context.Context, string) error        { return nil }
func (s *stubBasicDownloader) Resume(context.Context, string) error       { return nil }
func (s *stubBasicDownloader) IsAvailable(context.Context) bool           { return true }

func TestPhase45_DynamicDownloaderAndDiskGuard(t *testing.T) {
	ctx := context.Background()
	dyn := NewDynamicDownloader(nil)
	if dyn.Name() != "none" {
		t.Fatalf("expected none, got %q", dyn.Name())
	}
	if dyn.IsAvailable(ctx) {
		t.Fatalf("expected unavailable when nil")
	}
	if err := dyn.Add(ctx, core.TorrentItem{}, ""); err == nil {
		t.Fatalf("expected Add error when nil")
	}
	if _, err := dyn.AddWithID(ctx, core.TorrentItem{}, ""); err == nil {
		t.Fatalf("expected AddWithID error when nil")
	}
	if _, err := dyn.List(ctx); err == nil {
		t.Fatalf("expected List error when nil")
	}
	if _, err := dyn.GetStatus(ctx, "h"); err == nil {
		t.Fatalf("expected GetStatus error when nil")
	}
	if err := dyn.Delete(ctx, "h", false); err == nil {
		t.Fatalf("expected Delete error when nil")
	}
	if err := dyn.Pause(ctx, "h"); err == nil {
		t.Fatalf("expected Pause error when nil")
	}
	if err := dyn.Resume(ctx, "h"); err == nil {
		t.Fatalf("expected Resume error when nil")
	}

	// Disk guard branches
	for _, raw := range []string{"NaN", "Inf", "-Inf", "not-a-number"} {
		if _, ok := parseValidDiskThreshold(raw); ok {
			t.Fatalf("expected invalid threshold for %q", raw)
		}
	}
	if err := CheckDiskSpaceGuard("   "); err != nil {
		t.Fatalf("expected nil for empty path, got %v", err)
	}
	t.Setenv("DISK_MIN_FREE_GB", "0")
	if err := CheckDiskSpaceGuard(t.TempDir()); err != nil {
		t.Fatalf("expected disabled guard when 0, got %v", err)
	}
	t.Setenv("DISK_MIN_FREE_GB", "999999999")
	tmpDir := t.TempDir()
	if err := CheckDiskSpaceGuard(tmpDir); err == nil {
		t.Fatalf("expected circuit breaker error for huge threshold")
	}

	// DynamicDownloader.Add & AddWithID with disk guard trigger on non-TrackedDownloader
	dyn.Swap(&stubBasicDownloader{name: "stub"})
	if err := dyn.Add(ctx, core.TorrentItem{InfoHash: "abc"}, tmpDir); err == nil {
		t.Fatalf("expected Add disk guard error")
	}
	if _, err := dyn.AddWithID(ctx, core.TorrentItem{InfoHash: "abc"}, tmpDir); err == nil {
		t.Fatalf("expected AddWithID disk guard error")
	}

	// findExistingAncestor edge cases
	if got := findExistingAncestor(""); got == "" {
		t.Fatalf("expected non-empty ancestor for empty path")
	}
	fPath := filepath.Join(tmpDir, "file.txt")
	if err := os.WriteFile(fPath, []byte("hi"), 0600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if got := findExistingAncestor(fPath); got != tmpDir {
		t.Fatalf("expected parent dir %q for file, got %q", tmpDir, got)
	}
	if got := findExistingAncestor("definitely-nonexistent-rel-dir-45/sub"); got == "" {
		t.Fatalf("expected non-empty ancestor for missing relative path")
	}
}

func TestPhase45_TransmissionAndFilesBranches(t *testing.T) {
	ctx := context.Background()
	t.Setenv("DISK_MIN_FREE_GB", "0")

	// trStatusString all cases
	cases := map[int]string{
		trStatusStopped:      "stopped",
		trStatusCheckWait:    "checking",
		trStatusCheck:        "checking",
		trStatusDownloadWait: "downloading",
		trStatusDownload:     "downloading",
		trStatusSeedWait:     "seeding",
		trStatusSeed:         "seeding",
		99:                   "unknown",
	}
	for code, want := range cases {
		if got := trStatusString(code); got != want {
			t.Fatalf("trStatusString(%d)=%q want %q", code, got, want)
		}
	}

	// Empty host IsAvailable -> false
	if NewTransmission("   ", "", "").IsAvailable(ctx) {
		t.Fatalf("expected IsAvailable=false for empty host")
	}

	// 409 without session ID
	srv409 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
	}))
	defer srv409.Close()
	tr409 := NewTransmission(srv409.URL, "u", "p")
	if _, err := tr409.List(ctx); err == nil {
		t.Fatalf("expected 409 missing session id error")
	}

	// 502 transient retry -> succeeds on attempt 2
	var calls502 atomic.Int32
	srv502 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls502.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"result":"success","arguments":{"torrents":[{"hashString":"abcdef0123456789abcdef0123456789abcdef01","name":"Anime Ep01","downloadDir":"/dl","status":4,"percentDone":0.5,"totalSize":1000}]}}`))
	}))
	defer srv502.Close()
	tr502 := NewTransmission(srv502.URL, "", "")
	if task, err := tr502.GetStatus(ctx, "abcdef0123456789"); err != nil || task.Name != "Anime Ep01" {
		t.Fatalf("expected prefix match after 502 retry, got task=%+v err=%v", task, err)
	}
	if _, err := tr502.GetStatus(ctx, "   "); err == nil {
		t.Fatalf("expected empty hash error")
	}
	if _, err := tr502.GetStatus(ctx, "nonexistent-hash"); err == nil {
		t.Fatalf("expected not found error")
	}
	if err := tr502.Delete(ctx, "", false); err == nil {
		t.Fatalf("expected empty delete hash error")
	}
	if err := tr502.Pause(ctx, ""); err == nil {
		t.Fatalf("expected empty pause hash error")
	}
	if err := tr502.Resume(ctx, ""); err == nil {
		t.Fatalf("expected empty resume hash error")
	}

	// Tag mismatch, malformed JSON, non-success result, non-200 status
	var mode atomic.Int32
	srvErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("oops"))
		case 1:
			_, _ = w.Write([]byte("not-json"))
		case 2:
			_, _ = w.Write([]byte(`{"result":"success","tag":99999999}`))
		default:
			_, _ = w.Write([]byte(`{"result":"duplicate torrent"}`))
		}
	}))
	defer srvErr.Close()
	trErr := NewTransmission(srvErr.URL, "", "")
	for m := int32(0); m <= 3; m++ {
		mode.Store(m)
		if _, err := trErr.List(ctx); err == nil {
			t.Fatalf("expected error for mode %d", m)
		}
	}
	// callWithRetry attempt > 3
	if _, err := trErr.callWithRetry(ctx, "session-get", nil, 4); err == nil {
		t.Fatalf("expected max retry error")
	}

	// CompletedFiles error branches: QBittorrent, Transmission, Aria2
	qbMode := int32(0)
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "ok"})
			_, _ = w.Write([]byte("Ok."))
			return
		}
		switch atomic.LoadInt32(&qbMode) {
		case 0:
			w.WriteHeader(http.StatusInternalServerError)
		case 1:
			_, _ = w.Write([]byte("bad-json"))
		case 2:
			_, _ = w.Write([]byte(`[{"name":"ep1.mkv"}]`))
		default:
			_, _ = w.Write([]byte(`[{"name":"ep1.mkv","size":100,"priority":1,"progress":0.5}]`))
		}
	}))
	defer qbSrv.Close()
	qb := NewQBittorrent(qbSrv.URL, "u", "p", "")
	for m := int32(0); m <= 3; m++ {
		atomic.StoreInt32(&qbMode, m)
		if _, err := qb.CompletedFiles(ctx, core.DownloadTask{Hash: "h1", SavePath: "/dl"}); err == nil {
			t.Fatalf("expected QB CompletedFiles error for mode %d", m)
		}
	}

	// Transmission CompletedFiles error branches
	trFileMode := int32(0)
	trFileSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch atomic.LoadInt32(&trFileMode) {
		case 0:
			_, _ = w.Write([]byte(`{"result":"success","arguments":"not-obj"}`))
		case 1:
			_, _ = w.Write([]byte(`{"result":"success","arguments":{"torrents":[]}}`))
		case 2:
			_, _ = w.Write([]byte(`{"result":"success","arguments":{"torrents":[{"hashString":"other","files":[],"fileStats":[]}]}}`))
		case 3:
			_, _ = w.Write([]byte(`{"result":"success","arguments":{"torrents":[{"hashString":"h1","files":[{"name":"a.mkv"}],"fileStats":[{}]}]}}`))
		default:
			_, _ = w.Write([]byte(`{"result":"success","arguments":{"torrents":[{"hashString":"h1","files":[{"name":"a.mkv","length":100,"bytesCompleted":50}],"fileStats":[{"wanted":true}]}]}}`))
		}
	}))
	defer trFileSrv.Close()
	trFiles := NewTransmission(trFileSrv.URL, "", "")
	for m := int32(0); m <= 4; m++ {
		atomic.StoreInt32(&trFileMode, m)
		if _, err := trFiles.CompletedFiles(ctx, core.DownloadTask{Hash: "h1", SavePath: "/dl"}); err == nil {
			t.Fatalf("expected Transmission CompletedFiles error for mode %d", m)
		}
	}

	// Aria2 CompletedFiles error branches
	a2Mode := int32(0)
	a2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch atomic.LoadInt32(&a2Mode) {
		case 0:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":"bad-manifest"}`))
		case 1:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"gid":"other"}}`))
		case 2:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"gid":"g1","files":[{"path":"/dl/a.mkv"}]}}`))
		default:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"gid":"g1","files":[{"path":"/dl/a.mkv","selected":"true","length":"100","completedLength":"10"}]}}`))
		}
	}))
	defer a2Srv.Close()
	a2 := NewAria2(a2Srv.URL, "")
	if _, err := a2.CompletedFiles(ctx, core.DownloadTask{SavePath: "/dl"}); err == nil {
		t.Fatalf("expected missing GID error")
	}
	for m := int32(0); m <= 3; m++ {
		atomic.StoreInt32(&a2Mode, m)
		if _, err := a2.CompletedFiles(ctx, core.DownloadTask{ClientID: "g1", SavePath: "/dl"}); err == nil {
			t.Fatalf("expected Aria2 CompletedFiles error for mode %d", m)
		}
	}

	// QB timeout/refused error helpers
	if !isQBListTimeoutError(context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded to be list timeout")
	}
	if !isQBListTimeoutError(errors.New("Client.Timeout exceeded while awaiting headers")) {
		t.Fatalf("expected timeout string to be list timeout")
	}
	if isQBListTimeoutError(nil) || isQBListTimeoutError(errors.New("other")) {
		t.Fatalf("expected false for nil/unrelated error")
	}
	if isQBConnectionRefusedError(nil) || !isQBConnectionRefusedError(errors.New("connect: connection refused")) {
		t.Fatalf("unexpected isQBConnectionRefusedError result")
	}
}
