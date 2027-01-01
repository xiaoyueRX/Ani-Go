package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/update"
)

type phase36StubDownloader struct {
	pauseErr  error
	resumeErr error
	deleteErr error
	addErr    error
	paused    []string
	resumed   []string
	deleted   []string
}

func (d *phase36StubDownloader) Name() string                                          { return "stub-dl" }
func (d *phase36StubDownloader) IsAvailable(context.Context) bool                      { return true }
func (d *phase36StubDownloader) Add(context.Context, core.TorrentItem, string) error    { return d.addErr }
func (d *phase36StubDownloader) List(context.Context) ([]core.DownloadTask, error)      { return nil, nil }
func (d *phase36StubDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (d *phase36StubDownloader) Pause(_ context.Context, h string) error {
	d.paused = append(d.paused, h)
	return d.pauseErr
}
func (d *phase36StubDownloader) Resume(_ context.Context, h string) error {
	d.resumed = append(d.resumed, h)
	return d.resumeErr
}
func (d *phase36StubDownloader) Delete(_ context.Context, h string, _ bool) error {
	d.deleted = append(d.deleted, h)
	return d.deleteErr
}

type phase36StubMetadata struct {
	covers map[string]string
}

func (m *phase36StubMetadata) Name() string { return "stub-tmdb" }
func (m *phase36StubMetadata) SearchAnime(_ context.Context, title string) ([]core.Anime, error) {
	if u, ok := m.covers[title]; ok {
		return []core.Anime{{TitleCN: title, CoverURL: u}}, nil
	}
	return nil, nil
}
func (m *phase36StubMetadata) GetAnime(context.Context, string) (core.Anime, error) {
	return core.Anime{}, nil
}
func (m *phase36StubMetadata) GetEpisodes(context.Context, string, int) ([]core.Episode, error) {
	return nil, nil
}
func (m *phase36StubMetadata) GetCollections(context.Context, string) ([]core.Anime, error) {
	return nil, nil
}

func setupPhase36APIDB(t *testing.T) {
	t.Helper()
	if err := database.Init(":memory:"); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}
}

func TestPhase36_VersionUpdateHandlersOffline(t *testing.T) {
	origMgr := update.DefaultManager
	defer func() { update.DefaultManager = origMgr }()
	update.DefaultManager = nil

	s := &Server{version: "v1.2.3"}

	// handleCheckUpdate with canceled context -> returns 200 with error field (zero real network)
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/system/update/check", nil).WithContext(cCtx)
	rec := httptest.NewRecorder()
	s.handleCheckUpdate(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleCheckUpdate status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"has_update":false`) {
		t.Fatalf("unexpected handleCheckUpdate body: %s", rec.Body.String())
	}

	// handleGetUpdateProgress
	recProg := httptest.NewRecorder()
	s.handleGetUpdateProgress(recProg, httptest.NewRequest(http.MethodGet, "/api/system/update/progress", nil))
	if recProg.Code != http.StatusOK {
		t.Fatalf("handleGetUpdateProgress status = %d, want 200", recProg.Code)
	}

	// handleExecuteUpdate with canceled context (fails fast without network / without mutating binary)
	reqExec := httptest.NewRequest(http.MethodPost, "/api/system/update/execute", nil).WithContext(cCtx)
	recExec := httptest.NewRecorder()
	s.handleExecuteUpdate(recExec, reqExec)
	if recExec.Code != http.StatusBadRequest && recExec.Code != http.StatusOK {
		t.Fatalf("unexpected handleExecuteUpdate status = %d", recExec.Code)
	}
}

func TestPhase36_SupplementAllAndSubscriptionsOffline(t *testing.T) {
	setupPhase36APIDB(t)

	// 1. nil triggerSupplement -> 500
	sNil := &Server{}
	rec := httptest.NewRecorder()
	sNil.handleSupplementAll(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/supplement-all", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when triggerSupplement is nil, got %d", rec.Code)
	}

	// 2. With active + completed/skip subs
	subActive := database.Subscription{TitleCN: "Active Anime", Enabled: func() *bool { b := true; return &b }()}
	subSkip := database.Subscription{TitleCN: "Done Anime", Enabled: func() *bool { b := true; return &b }(), Completed: true, SkipBulkUpdate: true}
	_ = database.DB.Create(&subActive)
	_ = database.DB.Create(&subSkip)

	var called atomic.Int32
	doneCh := make(chan struct{}, 2)
	s := &Server{
		triggerSupplement: func(ctx context.Context, subID uint) error {
			called.Add(1)
			doneCh <- struct{}{}
			return errors.New("simulated supplement warning")
		},
	}

	rec2 := httptest.NewRecorder()
	s.handleSupplementAll(rec2, httptest.NewRequest(http.MethodPost, "/api/subscriptions/supplement-all", nil))
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec2.Code, rec2.Body.String())
	}
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for triggerSupplement goroutine")
	}
	if called.Load() != 1 {
		t.Fatalf("expected triggerSupplement called once (skipping completed), got %d", called.Load())
	}

	// 3. handleTriggerSupplement error & happy branches
	recTS1 := httptest.NewRecorder()
	reqTS1 := httptest.NewRequest(http.MethodPost, "/api/subscriptions/1/supplement", nil); reqTS1.SetPathValue("id", "1"); sNil.handleTriggerSupplement(recTS1, reqTS1)
	if recTS1.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for nil triggerSupplement, got %d", recTS1.Code)
	}
	reqBadID := httptest.NewRequest(http.MethodPost, "/api/subscriptions/abc/supplement", nil)
	reqBadID.SetPathValue("id", "abc")
	recTS2 := httptest.NewRecorder()
	s.handleTriggerSupplement(recTS2, reqBadID)
	if recTS2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid id, got %d", recTS2.Code)
	}

	// 4. handleBatchDeleteSubscriptions validation & success
	recBD1 := httptest.NewRecorder()
	s.handleBatchDeleteSubscriptions(recBD1, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-delete", strings.NewReader("{bad")))
	if recBD1.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad json, got %d", recBD1.Code)
	}
	recBD2 := httptest.NewRecorder()
	s.handleBatchDeleteSubscriptions(recBD2, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-delete", strings.NewReader(`{"ids":[]}`)))
	if recBD2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty ids, got %d", recBD2.Code)
	}
	body, _ := json.Marshal(map[string]any{"ids": []uint{subSkip.ID}})
	recBD3 := httptest.NewRecorder()
	s.handleBatchDeleteSubscriptions(recBD3, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-delete", bytes.NewReader(body)))
	if recBD3.Code != http.StatusOK {
		t.Fatalf("expected 200 on batch delete, got %d: %s", recBD3.Code, recBD3.Body.String())
	}
}

func TestPhase36_HealMissingSubscriptionCoversOffline(t *testing.T) {
	setupPhase36APIDB(t)
	s := &Server{
		md: &phase36StubMetadata{
			covers: map[string]string{
				"Cache Hit Anime":   "https://lain.bgm.tv/pic/cover/l/test_hd.jpg",
				"Mikan Cover Anime": "https://lain.bgm.tv/pic/cover/l/mikan_healed.jpg",
			},
		},
	}
	setCachedHDCover("Cache Hit Anime", "https://lain.bgm.tv/pic/cover/l/test_hd.jpg", "bangumi")

	subEmpty := database.Subscription{TitleCN: "Cache Hit Anime", CoverURL: "", Enabled: func() *bool { b := true; return &b }()}
	subMikan := database.Subscription{TitleJP: "Mikan Cover Anime", CoverURL: "https://mikanani.me/images/Bangumi/1.jpg", Enabled: func() *bool { b := true; return &b }()}
	subGood := database.Subscription{TitleCN: "Already Good", CoverURL: "https://lain.bgm.tv/pic/cover/l/ok.jpg", Enabled: func() *bool { b := true; return &b }()}
	_ = database.DB.Create(&subEmpty)
	_ = database.DB.Create(&subMikan)
	_ = database.DB.Create(&subGood)

	// Direct HealMissingSubscriptionCovers with forceMikan=false -> heals only subEmpty
	checked, healed := s.HealMissingSubscriptionCovers(context.Background(), false)
	if checked != 1 || healed != 1 {
		t.Fatalf("HealMissingSubscriptionCovers(false) = (%d, %d), want (1, 1)", checked, healed)
	}

	// HTTP handleHealSubscriptionCovers with include_mikan=true -> heals subMikan
	rec := httptest.NewRecorder()
	s.handleHealSubscriptionCovers(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/heal-covers?include_mikan=true", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleHealSubscriptionCovers status = %d, want 200", rec.Code)
	}
	var resp struct {
		Checked   int  `json:"checked"`
		Healed    int  `json:"healed"`
		Failed    int  `json:"failed"`
		Remaining int  `json:"remaining"`
		TimedOut  bool `json:"timed_out"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if resp.Checked != 1 || resp.Healed != 1 || resp.TimedOut {
		t.Fatalf("unexpected heal response: %+v", resp)
	}

	// nil DB guard
	origDB := database.DB
	database.DB = nil
	c, h := s.HealMissingSubscriptionCovers(context.Background(), true)
	database.DB = origDB
	if c != 0 || h != 0 {
		t.Fatalf("expected (0,0) on nil DB, got (%d,%d)", c, h)
	}
}

func TestPhase36_ProxyImageOfflineCacheAndGuards(t *testing.T) {
	s := &Server{logPath: filepath.Join(t.TempDir(), "anigo.log")}

	// 1. Missing url -> 400
	rec1 := httptest.NewRecorder()
	s.handleProxyImage(rec1, httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil))
	if rec1.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing url, got %d", rec1.Code)
	}

	// 2. Disallowed host -> 403
	rec2 := httptest.NewRecorder()
	s.handleProxyImage(rec2, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url=http://127.0.0.1/secret.png", nil))
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for private host, got %d", rec2.Code)
	}

	// 3. Cached allowed URL -> 200 and 304 (zero network!)
	imgURL := "https://lain.bgm.tv/pic/cover/l/phase36_cached.jpg"
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	saveCachedImage(s.cacheDir(), imgURL, "image/jpeg", fakeJPEG)

	rec3 := httptest.NewRecorder()
	s.handleProxyImage(rec3, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+imgURL, nil))
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 from disk cache, got %d", rec3.Code)
	}
	etag := rec3.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header on cached image")
	}

	// Conditional request with matching ETag -> 304
	req304 := httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+imgURL, nil)
	req304.Header.Set("If-None-Match", etag)
	rec4 := httptest.NewRecorder()
	s.handleProxyImage(rec4, req304)
	if rec4.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for matching ETag, got %d", rec4.Code)
	}

	// Empty cache dir no-op
	saveCachedImage("", imgURL, "image/jpeg", fakeJPEG)
}

func TestPhase36_TestExtendedNotifierOfflineAllChannels(t *testing.T) {
	setupPhase36APIDB(t)
	s := &Server{}
	ctx := context.Background()

	// 1. All unconfigured channels fail immediately without network
	channels := []string{
		"bark", "serverchan", "discord", "slack", "gotify", "ntfy",
		"pushover", "email", "smtp", "matrix", "line", "whatsapp",
		"signal", "wechat", "unknown_channel",
	}
	for _, ch := range channels {
		if err := s.testExtendedNotifier(ctx, ch, "Title", "Body"); err == nil {
			t.Fatalf("expected config error for unconfigured channel %q", ch)
		}
	}

	// 2. Local httptest server for webhook/push channels -> covers New* + Send!
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"event_id":"$1"}`))
	}))
	defer okSrv.Close()

	setKV := func(k, v string) {
		_ = database.DB.Save(&database.Setting{Key: k, Value: v}).Error
	}
	setKV("BARK_SERVER_URL", okSrv.URL)
	setKV("BARK_DEVICE_KEY", "devkey")
	setKV("DISCORD_WEBHOOK", okSrv.URL+"/discord")
	setKV("SLACK_WEBHOOK", okSrv.URL+"/slack")
	setKV("GOTIFY_URL", okSrv.URL)
	setKV("GOTIFY_TOKEN", "gtok")
	setKV("NTFY_URL", okSrv.URL)
	setKV("NTFY_TOPIC", "anigo")
	setKV("MATRIX_HOMESERVER", okSrv.URL)
	setKV("MATRIX_TOKEN", "mtok")
	setKV("MATRIX_ROOM_ID", "!room:local")
	setKV("SIGNAL_API_URL", okSrv.URL)
	setKV("SIGNAL_SENDER", "+10000000001")
	setKV("SIGNAL_RECIPIENTS", "+10000000002, +10000000003")

	for _, ch := range []string{"bark", "discord", "slack", "gotify", "ntfy", "matrix", "signal"} {
		if err := s.testExtendedNotifier(ctx, ch, "Phase 36", "Offline test"); err != nil {
			t.Fatalf("expected offline success for channel %q, got %v", ch, err)
		}
	}
}

func TestPhase36_NotificationAlertsAndCloud115AndDownloadsOffline(t *testing.T) {
	setupPhase36APIDB(t)
	s := &Server{}

	// 1. handleListNotificationAlerts validation & happy path
	recBadLim := httptest.NewRecorder()
	s.handleListNotificationAlerts(recBadLim, httptest.NewRequest(http.MethodGet, "/api/notifications/alerts?limit=0", nil))
	if recBadLim.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for limit=0, got %d", recBadLim.Code)
	}
	recBadOff := httptest.NewRecorder()
	s.handleListNotificationAlerts(recBadOff, httptest.NewRequest(http.MethodGet, "/api/notifications/alerts?offset=-1", nil))
	if recBadOff.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for offset=-1, got %d", recBadOff.Code)
	}
	recOk := httptest.NewRecorder()
	s.handleListNotificationAlerts(recOk, httptest.NewRequest(http.MethodGet, "/api/notifications/alerts?limit=10&offset=0&unread_only=true&event_type=fault.qb", nil))
	if recOk.Code != http.StatusOK {
		t.Fatalf("expected 200 for alerts list, got %d: %s", recOk.Code, recOk.Body.String())
	}

	// nil DB -> 503 on alerts / unread-count / mark-all-read
	origDB := database.DB
	database.DB = nil
	sFresh := &Server{}
	for _, fn := range []http.HandlerFunc{
		sFresh.handleListNotificationAlerts,
		sFresh.handleGetUnreadAlertCount,
		sFresh.handleMarkAllAlertsRead,
	} {
		r := httptest.NewRecorder()
		fn(r, httptest.NewRequest(http.MethodGet, "/api/notifications/alerts", nil))
		if r.Code != http.StatusServiceUnavailable {
			database.DB = origDB
			t.Fatalf("expected 503 on nil DB, got %d", r.Code)
		}
	}
	database.DB = origDB

	// 2. writeCloud115UpstreamError all 4 branches
	cases := []struct {
		err  error
		want int
	}{
		{cloud115.ErrUnauthorized, http.StatusUnprocessableEntity},
		{cloud115.ErrRateLimited, http.StatusTooManyRequests},
		{context.Canceled, http.StatusConflict},
		{errors.New("upstream timeout"), http.StatusBadGateway},
	}
	for _, tc := range cases {
		r := httptest.NewRecorder()
		writeCloud115UpstreamError(r, tc.err)
		if r.Code != tc.want {
			t.Fatalf("writeCloud115UpstreamError(%v) = %d, want %d", tc.err, r.Code, tc.want)
		}
	}

	// 3. handlePauseDownload / handleResumeDownload / handleDeleteDownload
	// nil downloader -> 503
	for _, fn := range []http.HandlerFunc{s.handlePauseDownload, s.handleResumeDownload, s.handleDeleteDownload} {
		r := httptest.NewRecorder()
		fn(r, httptest.NewRequest(http.MethodPost, "/api/downloads/abc/pause", nil))
		if r.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 for nil downloader, got %d", r.Code)
		}
	}

	dl := &phase36StubDownloader{}
	sDL := &Server{downloader: dl}

	// Empty hash -> 400
	for _, fn := range []http.HandlerFunc{sDL.handlePauseDownload, sDL.handleResumeDownload, sDL.handleDeleteDownload} {
		r := httptest.NewRecorder()
		fn(r, httptest.NewRequest(http.MethodPost, "/api/downloads/", nil))
		if r.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for empty hash, got %d", r.Code)
		}
	}

	// Success -> 200
	for _, tc := range []struct {
		name string
		fn   http.HandlerFunc
	}{
		{"pause", sDL.handlePauseDownload},
		{"resume", sDL.handleResumeDownload},
		{"delete", sDL.handleDeleteDownload},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/downloads/hash123/"+tc.name+"?delete_files=true", nil)
		req.SetPathValue("hash", "hash123")
		r := httptest.NewRecorder()
		tc.fn(r, req)
		if r.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d: %s", tc.name, r.Code, r.Body.String())
		}
	}

	// Downloader error -> 500
	dl.pauseErr = errors.New("pause boom")
	dl.resumeErr = errors.New("resume boom")
	dl.deleteErr = errors.New("delete boom")
	for _, tc := range []struct {
		name string
		fn   http.HandlerFunc
	}{
		{"pause", sDL.handlePauseDownload},
		{"resume", sDL.handleResumeDownload},
		{"delete", sDL.handleDeleteDownload},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/downloads/hash123/"+tc.name, nil)
		req.SetPathValue("hash", "hash123")
		r := httptest.NewRecorder()
		tc.fn(r, req)
		if r.Code != http.StatusBadGateway {
			t.Fatalf("%s error expected 502, got %d", tc.name, r.Code)
		}
	}
}
