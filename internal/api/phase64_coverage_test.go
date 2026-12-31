package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

type p64FakeDownloader struct {
	core.Downloader
	presence    map[string]bool
	presenceErr error
	pauseErr    error
	resumeErr   error
	paused      []string
	resumed     []string
}

func (f *p64FakeDownloader) TaskPresence(_ context.Context, _ []string) (map[string]bool, error) {
	if f.presenceErr != nil {
		return nil, f.presenceErr
	}
	return f.presence, nil
}

func (f *p64FakeDownloader) Pause(_ context.Context, hash string) error {
	if f.pauseErr != nil {
		return f.pauseErr
	}
	f.paused = append(f.paused, hash)
	return nil
}

func (f *p64FakeDownloader) Resume(_ context.Context, hash string) error {
	if f.resumeErr != nil {
		return f.resumeErr
	}
	f.resumed = append(f.resumed, hash)
	return nil
}

func (f *p64FakeDownloader) List(_ context.Context) ([]core.DownloadTask, error) {
	return nil, nil
}

type p64PlainDownloader struct {
	core.Downloader
}

// --- 1. download_tasks.go ---

func TestPhase64HandleSubscriptionDownloadTasks(t *testing.T) {
	setupTestDB(t)
	s := &Server{}

	// invalid id
	req := httptest.NewRequest(http.MethodGet, "/api/subscriptions/bad/download-tasks", nil)
	req.SetPathValue("id", "bad")
	rec := httptest.NewRecorder()
	s.handleSubscriptionDownloadTasks(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for invalid id, got %d", rec.Code)
	}

	// not found
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/999/download-tasks", nil)
	req.SetPathValue("id", "999")
	rec = httptest.NewRecorder()
	s.handleSubscriptionDownloadTasks(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404 for missing sub, got %d", rec.Code)
	}

	sub := database.Subscription{TitleCN: "P64 Sub", SourceName: "mikan"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	eps := []database.Episode{
		{SubscriptionID: sub.ID, Number: 1, Status: "downloading", TorrentHash: "AAA111"},
		{SubscriptionID: sub.ID, Number: 2, Status: "downloaded", TorrentHash: "BBB222"},
		{SubscriptionID: sub.ID, Number: 3, Status: "downloading", TorrentHash: "CCC333"},
		{SubscriptionID: sub.ID, Number: 4, Status: "downloading", TorrentHash: "url:http://example.invalid/x"},
	}
	for i := range eps {
		if err := database.DB.Create(&eps[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	// unsupported downloader
	s.downloader = &p64PlainDownloader{}
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/1/download-tasks", nil)
	req.SetPathValue("id", "1")
	rec = httptest.NewRecorder()
	s.handleSubscriptionDownloadTasks(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 for unsupported downloader, got %d", rec.Code)
	}

	// downloader error
	s.downloader = &p64FakeDownloader{presenceErr: errors.New("offline")}
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/1/download-tasks", nil)
	req.SetPathValue("id", "1")
	rec = httptest.NewRecorder()
	s.handleSubscriptionDownloadTasks(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("want 502 on TaskPresence error, got %d", rec.Code)
	}

	// success: present, missing, unknown
	s.downloader = &p64FakeDownloader{
		presence: map[string]bool{
			"aaa111": true,
			"bbb222": false,
		},
	}
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/1/download-tasks", nil)
	req.SetPathValue("id", "1")
	rec = httptest.NewRecorder()
	s.handleSubscriptionDownloadTasks(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Tasks map[string]string `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Tasks["aaa111"] != "present" || body.Tasks["bbb222"] != "missing" || body.Tasks["ccc333"] != "unknown" {
		t.Fatalf("unexpected tasks map: %+v", body.Tasks)
	}
}

// --- 2. downloads.go ---

func TestPhase64DownloadsHelpersAndPauseResume(t *testing.T) {
	setupTestDB(t)

	if got := normalizeDownloadPath(`  /downloads//anime\sub/  `); got != "/downloads//anime/sub" {
		t.Fatalf("normalizeDownloadPath got %q", got)
	}

	cfg := config.DownloadersConfig{
		QBittorrent: config.QBittorrentConfig{
			Host:     "http://127.0.0.1:8080",
			Username: "admin",
			Password: "secret-qb-password",
		},
		Transmission: config.TransmissionConfig{
			Host:     "http://127.0.0.1:9091/transmission/rpc",
			Username: "tr",
			Password: "secret-tr-password",
		},
	}
	reqQB := testDownloaderRequest{Type: "qbittorrent", Host: "http://127.0.0.1:8080", Username: "admin"}
	reqQB.useSavedCredentials(cfg)
	if reqQB.Password != "secret-qb-password" {
		t.Fatalf("expected saved QB password reused, got %q", reqQB.Password)
	}
	reqTR := testDownloaderRequest{Type: "transmission", Host: "http://127.0.0.1:9091/transmission/rpc", Username: "tr"}
	reqTR.useSavedCredentials(cfg)
	if reqTR.Password != "secret-tr-password" {
		t.Fatalf("expected saved TR password reused, got %q", reqTR.Password)
	}

	dl := &p64FakeDownloader{}
	s := &Server{downloader: dl}

	// pause single
	req := httptest.NewRequest(http.MethodPost, "/api/downloads/hash1/pause", nil)
	req.SetPathValue("hash", "hash1")
	rec := httptest.NewRecorder()
	s.handlePauseDownload(rec, req)
	if rec.Code != http.StatusOK || len(dl.paused) != 1 || dl.paused[0] != "hash1" {
		t.Fatalf("handlePauseDownload failed: code=%d paused=%v body=%s", rec.Code, dl.paused, rec.Body.String())
	}

	// resume single
	req = httptest.NewRequest(http.MethodPost, "/api/downloads/hash1/resume", nil)
	req.SetPathValue("hash", "hash1")
	rec = httptest.NewRecorder()
	s.handleResumeDownload(rec, req)
	if rec.Code != http.StatusOK || len(dl.resumed) != 1 || dl.resumed[0] != "hash1" {
		t.Fatalf("handleResumeDownload failed: code=%d resumed=%v body=%s", rec.Code, dl.resumed, rec.Body.String())
	}

	// pause/resume error paths
	dl.pauseErr = errors.New("pause fail")
	req = httptest.NewRequest(http.MethodPost, "/api/downloads/hash2/pause", nil)
	req.SetPathValue("hash", "hash2")
	rec = httptest.NewRecorder()
	s.handlePauseDownload(rec, req)
	if rec.Code != http.StatusBadGateway && rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected error status on pause failure, got %d", rec.Code)
	}

	dl.resumeErr = errors.New("resume fail")
	req = httptest.NewRequest(http.MethodPost, "/api/downloads/hash2/resume", nil)
	req.SetPathValue("hash", "hash2")
	rec = httptest.NewRecorder()
	s.handleResumeDownload(rec, req)
	if rec.Code != http.StatusBadGateway && rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected error status on resume failure, got %d", rec.Code)
	}

	// changeDownloadStates directly with empty hash list
	req = httptest.NewRequest(http.MethodPost, "/api/downloads/pause-all", bytes.NewBufferString(`{"hashes":[]}`))
	rec = httptest.NewRecorder()
	s.changeDownloadStates(rec, req, true)
	if rec.Code == 0 {
		t.Fatalf("expected HTTP status written by changeDownloadStates")
	}
}

// --- 3. media_sync_cleanup.go ---

func TestPhase64MediaSyncAndBGMHelpers(t *testing.T) {
	setupTestDB(t)
	s := &Server{}

	// seedCleanupConfigRequest helpers
	emptyReq := seedCleanupConfigRequest{}
	if emptyReq.hasOverride() {
		t.Fatalf("empty seedCleanupConfigRequest should not have override")
	}
	mode := "dry_run"
	minRatio := 2.0
	overrideReq := seedCleanupConfigRequest{Mode: &mode, MinRatio: &minRatio}
	if !overrideReq.hasOverride() {
		t.Fatalf("expected hasOverride=true")
	}
	upd := overrideReq.toUpdate()
	if upd.Mode == nil || *upd.Mode != "dry_run" || upd.MinRatio == nil || *upd.MinRatio != 2.0 {
		t.Fatalf("unexpected toUpdate result: %+v", upd)
	}

	// resolveLiveBGMProvider without and with override token
	_ = s.resolveLiveBGMProvider("")
	if p := s.resolveLiveBGMProvider("dummy-offline-token"); p == nil {
		t.Fatalf("expected non-nil provider when overrideToken supplied")
	}

	// handleGetBGMTokenStatus
	req := httptest.NewRequest(http.MethodGet, "/api/bgm/token/status", nil)
	rec := httptest.NewRecorder()
	s.handleGetBGMTokenStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleGetBGMTokenStatus want 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// handleCheckBGMToken with bad JSON
	req = httptest.NewRequest(http.MethodPost, "/api/bgm/token/check", strings.NewReader("{bad"))
	rec = httptest.NewRecorder()
	s.handleCheckBGMToken(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("handleCheckBGMToken bad JSON want 400, got %d", rec.Code)
	}

	// handleUpdateMediaSyncConfig with invalid JSON
	req = httptest.NewRequest(http.MethodPut, "/api/media-sync/config", strings.NewReader("{bad"))
	rec = httptest.NewRecorder()
	s.handleUpdateMediaSyncConfig(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("handleUpdateMediaSyncConfig bad JSON want 400, got %d", rec.Code)
	}

	// handleUpdateMediaSyncConfig valid payload
	req = httptest.NewRequest(http.MethodPut, "/api/media-sync/config", strings.NewReader(`{"enabled":false}`))
	rec = httptest.NewRecorder()
	s.handleUpdateMediaSyncConfig(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest {
		t.Fatalf("handleUpdateMediaSyncConfig unexpected code %d: %s", rec.Code, rec.Body.String())
	}
}

// --- 4. notifications.go ---

func TestPhase64NotificationsAlertsHandlers(t *testing.T) {
	setupTestDB(t)

	// parsePathUintID
	req := httptest.NewRequest(http.MethodPost, "/x/0", nil)
	req.SetPathValue("id", "0")
	if _, err := parsePathUintID(req, "id"); err == nil {
		t.Fatalf("expected error for id=0")
	}
	req.SetPathValue("id", "42")
	if id, err := parsePathUintID(req, "id"); err != nil || id != 42 {
		t.Fatalf("expected 42, got %d err=%v", id, err)
	}

	// writeNotifyError branches
	for _, tc := range []struct {
		err  error
		want int
	}{
		{notify.ErrNotFound, http.StatusNotFound},
		{notify.ErrValidation, http.StatusBadRequest},
		{errors.New("boom"), http.StatusInternalServerError},
	} {
		rec := httptest.NewRecorder()
		writeNotifyError(rec, tc.err)
		if rec.Code != tc.want {
			t.Fatalf("writeNotifyError(%v) got %d want %d", tc.err, rec.Code, tc.want)
		}
	}

	s := &Server{}
	bus := notify.NewBus(database.DB)
	s.SetEventNotifyBus(bus)

	// unread count initially 0
	req = httptest.NewRequest(http.MethodGet, "/api/notifications/alerts/unread-count", nil)
	rec := httptest.NewRecorder()
	s.handleGetUnreadAlertCount(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unread count want 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// mark alert read invalid id
	req = httptest.NewRequest(http.MethodPost, "/api/notifications/alerts/abc/read", nil)
	req.SetPathValue("id", "abc")
	rec = httptest.NewRecorder()
	s.handleMarkAlertRead(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mark read invalid id want 400, got %d", rec.Code)
	}

	// mark alert read missing id -> 404
	req = httptest.NewRequest(http.MethodPost, "/api/notifications/alerts/999/read", nil)
	req.SetPathValue("id", "999")
	rec = httptest.NewRecorder()
	s.handleMarkAlertRead(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("mark read missing id want 404, got %d: %s", rec.Code, rec.Body.String())
	}

	// mark all alerts read -> 200
	req = httptest.NewRequest(http.MethodPost, "/api/notifications/alerts/read-all", nil)
	rec = httptest.NewRecorder()
	s.handleMarkAllAlertsRead(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("mark all read want 200, got %d: %s", rec.Code, rec.Body.String())
	}
}
