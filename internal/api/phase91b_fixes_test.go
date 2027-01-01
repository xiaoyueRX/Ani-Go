package api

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
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

type p91bFakeDL struct {
	name      string
	mu        sync.Mutex
	tasks     []core.DownloadTask
	paused    []string
	resumed   []string
	deleted   []string
	pauseErr  error
	resumeErr error
	deleteErr error
}

func (f *p91bFakeDL) Name() string { return f.name }
func (f *p91bFakeDL) Add(ctx context.Context, item core.TorrentItem, savePath string) error {
	return nil
}
func (f *p91bFakeDL) List(ctx context.Context) ([]core.DownloadTask, error) {
	return append([]core.DownloadTask(nil), f.tasks...), nil
}
func (f *p91bFakeDL) GetStatus(ctx context.Context, hash string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (f *p91bFakeDL) Delete(ctx context.Context, hash string, deleteFiles bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, hash)
	return nil
}
func (f *p91bFakeDL) Pause(ctx context.Context, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pauseErr != nil {
		return f.pauseErr
	}
	f.paused = append(f.paused, hash)
	return nil
}
func (f *p91bFakeDL) Resume(ctx context.Context, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.resumeErr != nil {
		return f.resumeErr
	}
	f.resumed = append(f.resumed, hash)
	return nil
}
func (f *p91bFakeDL) IsAvailable(ctx context.Context) bool { return true }

// P1-1: changeDownloadStates 默认仅操作受管任务，显式 ?scope=all 操作全量任务。
func TestPhase91B_ChangeDownloadStatesManagedScope(t *testing.T) {
	origDB := database.DB
	defer func() { database.DB = origDB }()
	if err := database.Init(":memory:"); err != nil {
		t.Fatalf("init sqlite: %v", err)
	}

	dl := &p91bFakeDL{
		name: "transmission",
		tasks: []core.DownloadTask{
			{Hash: "managed-active", Name: "Managed", Status: "downloading", Category: "ani-go", Tags: []string{"ani-go"}},
			{Hash: "foreign-active", Name: "Foreign", Status: "downloading", Category: "movies"},
			{Hash: "managed-paused", Name: "ManagedPaused", Status: "paused", Category: "ani-go", Tags: []string{"ani-go"}},
			{Hash: "foreign-paused", Name: "ForeignPaused", Status: "paused", Category: "movies"},
		},
	}
	srv := &Server{downloader: dl}

	// Default pause-all -> only managed-active
	rec := httptest.NewRecorder()
	srv.handlePauseAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/pause-all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("default pause-all got %d: %s", rec.Code, rec.Body.String())
	}
	if len(dl.paused) != 1 || dl.paused[0] != "managed-active" {
		t.Fatalf("default pause-all paused = %v, want [managed-active]", dl.paused)
	}

	// Default resume-all -> only managed-paused
	rec = httptest.NewRecorder()
	srv.handleResumeAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/resume-all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("default resume-all got %d: %s", rec.Code, rec.Body.String())
	}
	if len(dl.resumed) != 1 || dl.resumed[0] != "managed-paused" {
		t.Fatalf("default resume-all resumed = %v, want [managed-paused]", dl.resumed)
	}

	// Explicit ?scope=all pause-all -> both active tasks
	dl.paused = nil
	rec = httptest.NewRecorder()
	srv.handlePauseAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/pause-all?scope=all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scope=all pause-all got %d: %s", rec.Code, rec.Body.String())
	}
	if len(dl.paused) != 2 {
		t.Fatalf("scope=all pause-all paused = %v, want 2 tasks", dl.paused)
	}

	// Explicit ?scope=all resume-all -> both paused tasks
	dl.resumed = nil
	rec = httptest.NewRecorder()
	srv.handleResumeAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/resume-all?scope=all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scope=all resume-all got %d: %s", rec.Code, rec.Body.String())
	}
	if len(dl.resumed) != 2 {
		t.Fatalf("scope=all resume-all resumed = %v, want 2 tasks", dl.resumed)
	}
}

// P2-3: handleTestDownloader 校验非法 JSON -> 400，DB==nil + use_saved_credentials -> 503。
func TestPhase91B_HandleTestDownloaderValidation(t *testing.T) {
	origDB := database.DB
	defer func() { database.DB = origDB }()

	srv := &Server{}
	// Invalid JSON -> 400
	rec := httptest.NewRecorder()
	srv.handleTestDownloader(rec, httptest.NewRequest(http.MethodPost, "/api/downloader/test", strings.NewReader("{bad-json")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid json got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON content-type, got %q", rec.Header().Get("Content-Type"))
	}

	// DB == nil with reuse credentials -> 503
	database.DB = nil
	rec = httptest.NewRecorder()
	body := `{"type":"qbittorrent","host":"http://127.0.0.1:8080","use_saved_credentials":true}`
	srv.handleTestDownloader(rec, httptest.NewRequest(http.MethodPost, "/api/downloader/test", strings.NewReader(body)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil DB got %d: %s", rec.Code, rec.Body.String())
	}

	// Default qB port in code is 8080 (not 8081)
	raw, err := os.ReadFile("downloads.go")
	if err != nil {
		t.Fatalf("read downloads.go: %v", err)
	}
	if strings.Contains(string(raw), "http://localhost:8081") {
		t.Fatalf("downloads.go still contains legacy default port 8081")
	}
	if !strings.Contains(string(raw), "http://localhost:8080") {
		t.Fatalf("downloads.go missing default port 8080")
	}
}

// P2-4: 单任务 Pause/Resume/Delete 失败统一返回 502（不再返回 500）。
func TestPhase91B_SingleDownloadActionsReturn502(t *testing.T) {
	dl := &p91bFakeDL{
		name:      "qBittorrent",
		pauseErr:  errors.New("qbittorrent connection refused"),
		resumeErr: errors.New("qbittorrent connection refused"),
		deleteErr: errors.New("qbittorrent connection refused"),
	}
	srv := &Server{downloader: dl}

	reqPause := httptest.NewRequest(http.MethodPost, "/api/downloads/abc/pause", nil)
	reqPause.SetPathValue("hash", "abc")
	recPause := httptest.NewRecorder()
	srv.handlePauseDownload(recPause, reqPause)
	if recPause.Code != http.StatusBadGateway {
		t.Fatalf("pause error got %d, want 502: %s", recPause.Code, recPause.Body.String())
	}

	reqResume := httptest.NewRequest(http.MethodPost, "/api/downloads/abc/resume", nil)
	reqResume.SetPathValue("hash", "abc")
	recResume := httptest.NewRecorder()
	srv.handleResumeDownload(recResume, reqResume)
	if recResume.Code != http.StatusBadGateway {
		t.Fatalf("resume error got %d, want 502: %s", recResume.Code, recResume.Body.String())
	}

	reqDel := httptest.NewRequest(http.MethodDelete, "/api/downloads/abc", nil)
	reqDel.SetPathValue("hash", "abc")
	recDel := httptest.NewRecorder()
	srv.handleDeleteDownload(recDel, reqDel)
	if recDel.Code != http.StatusBadGateway {
		t.Fatalf("delete error got %d, want 502: %s", recDel.Code, recDel.Body.String())
	}

	// DynamicDownloader nil error check via CooldownRemainingSeconds helper signature
	var dyn downloader.DynamicDownloader
	recHelper := httptest.NewRecorder()
	writeDownloadActionError(recHelper, &dyn, "暂停任务", errors.New("upstream down"))
	if recHelper.Code != http.StatusBadGateway {
		t.Fatalf("writeDownloadActionError got %d, want 502", recHelper.Code)
	}
}

// P2-5: loadCloud115StrmConfig 缺失键静默返回默认；oauth.go DB==nil -> 503 JSON；无 claims -> 401 JSON。
func TestPhase91B_Cloud115AndOAuthGuards(t *testing.T) {
	origDB := database.DB
	defer func() { database.DB = origDB }()

	// OAuth DB==nil -> 503 JSON
	database.DB = nil
	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handleBangumiAuthLink(rec, httptest.NewRequest(http.MethodGet, "/api/auth/bangumi/link", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("handleBangumiAuthLink nil DB got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON content-type, got %q", rec.Header().Get("Content-Type"))
	}

	recCB := httptest.NewRecorder()
	srv.handleBangumiAuthCallback(recCB, httptest.NewRequest(http.MethodGet, "/api/auth/bangumi/callback", nil))
	if recCB.Code != http.StatusServiceUnavailable {
		t.Fatalf("handleBangumiAuthCallback nil DB got %d: %s", recCB.Code, recCB.Body.String())
	}

	// With DB + ClientID, missing claims -> 401 JSON
	if err := database.Init(":memory:"); err != nil {
		t.Fatalf("init sqlite: %v", err)
	}
	t.Setenv("BANGUMI_CLIENT_ID", "test-client-id")
	recUnauth := httptest.NewRecorder()
	srv.handleBangumiAuthLink(recUnauth, httptest.NewRequest(http.MethodGet, "/api/auth/bangumi/link", nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("missing claims got %d: %s", recUnauth.Code, recUnauth.Body.String())
	}
	var errPayload errorResponse
	if err := json.Unmarshal(recUnauth.Body.Bytes(), &errPayload); err != nil || errPayload.Error == "" {
		t.Fatalf("expected JSON error body, got %q (err=%v)", recUnauth.Body.String(), err)
	}

	// loadCloud115StrmConfig missing key returns default config cleanly
	cfg := loadCloud115StrmConfig()
	if cfg != cloud115.DefaultStrmConfig() {
		t.Fatalf("expected default strm config when key absent, got %+v", cfg)
	}
}

// P2-7: GET /api/logs 对非法 lines 返回 400 JSON，合法与超上限（>500 钳制）返回 200。
func TestPhase91B_GetLogsInvalidLinesReturns400(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "ani-go.log")
	if err := os.WriteFile(logPath, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatalf("write log: %v", err)
	}
	srv := &Server{logPath: logPath}

	for _, bad := range []string{"abc", "0", "-5", "1.5"} {
		rec := httptest.NewRecorder()
		srv.handleGetLogs(rec, httptest.NewRequest(http.MethodGet, "/api/logs?lines="+bad, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("lines=%s got %d, want 400: %s", bad, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("lines=%s expected JSON content-type, got %q", bad, rec.Header().Get("Content-Type"))
		}
	}

	// Valid and >500 clamped
	for _, good := range []string{"", "2", "600"} {
		url := "/api/logs"
		if good != "" {
			url += "?lines=" + good
		}
		rec := httptest.NewRecorder()
		srv.handleGetLogs(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("lines=%q got %d, want 200: %s", good, rec.Code, rec.Body.String())
		}
	}
}
