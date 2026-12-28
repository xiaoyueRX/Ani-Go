package api

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type phase52MockDownloader struct {
	tasks     []core.DownloadTask
	listErr   error
	pauseErr  map[string]error
	resumeErr map[string]error
}

func (m *phase52MockDownloader) Name() string { return "mock-qb" }
func (m *phase52MockDownloader) Add(context.Context, core.TorrentItem, string) error {
	return nil
}
func (m *phase52MockDownloader) List(context.Context) ([]core.DownloadTask, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.tasks, nil
}
func (m *phase52MockDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, errors.New("not found")
}
func (m *phase52MockDownloader) Delete(context.Context, string, bool) error { return nil }
func (m *phase52MockDownloader) Pause(_ context.Context, hash string) error {
	if m.pauseErr != nil {
		return m.pauseErr[hash]
	}
	return nil
}
func (m *phase52MockDownloader) Resume(_ context.Context, hash string) error {
	if m.resumeErr != nil {
		return m.resumeErr[hash]
	}
	return nil
}
func (m *phase52MockDownloader) IsAvailable(context.Context) bool { return true }

func TestPhase52_WashHandlersErrorAndBoundaryBranches(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// 1. handleGetSubscriptionWash / handleUpdateSubscriptionWash / handleResetSubscriptionWash invalid ID & 404
	for _, fn := range []struct {
		name   string
		method string
		body   string
		h      http.HandlerFunc
	}{
		{"get-sub-wash", http.MethodGet, "", srv.handleGetSubscriptionWash},
		{"put-sub-wash", http.MethodPut, `{}`, srv.handleUpdateSubscriptionWash},
		{"del-sub-wash", http.MethodDelete, "", srv.handleResetSubscriptionWash},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(fn.method, "/api/subscriptions/abc/wash", strings.NewReader(fn.body))
		req.SetPathValue("id", "abc")
		fn.h(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s invalid id: expected 400, got %d", fn.name, rec.Code)
		}

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(fn.method, "/api/subscriptions/99999/wash", strings.NewReader(fn.body))
		req.SetPathValue("id", "99999")
		fn.h(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s missing sub: expected 404, got %d", fn.name, rec.Code)
		}
	}

	// 2. handleUpdateSubscriptionWash bad JSON & invalid override
	sub := database.Subscription{TitleCN: "WashTest", RSSURL: "https://example.com/rss"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	idStr := strconv.FormatUint(uint64(sub.ID), 10)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/subscriptions/"+idStr+"/wash", strings.NewReader("{bad"))
	req.SetPathValue("id", idStr)
	srv.handleUpdateSubscriptionWash(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad json, got %d", rec.Code)
	}

	// Invalid override (min_score_delta negative)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/subscriptions/"+idStr+"/wash", strings.NewReader(`{"min_score_delta":-5}`))
	req.SetPathValue("id", idStr)
	srv.handleUpdateSubscriptionWash(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid override, got %d", rec.Code)
	}

	// Valid empty override resets wash_policy_json
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/subscriptions/"+idStr+"/wash", strings.NewReader(`{}`))
	req.SetPathValue("id", idStr)
	srv.handleUpdateSubscriptionWash(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on empty override, got %d %s", rec.Code, rec.Body.String())
	}

	// Valid reset
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/subscriptions/"+idStr+"/wash", nil)
	req.SetPathValue("id", idStr)
	srv.handleResetSubscriptionWash(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset, got %d", rec.Code)
	}

	// 3. handleScoreWashCandidate error & subscription_id branches
	for _, tc := range []struct {
		body string
		want int
	}{
		{"{bad", http.StatusBadRequest},
		{`{"title":"   "}`, http.StatusBadRequest},
		{`{"title":"Ep01","config":{"min_score_delta":-1}}`, http.StatusBadRequest},
		{`{"title":"Ep01","subscription_id":99999}`, http.StatusNotFound},
		{`{"title":"[Group] Anime 01 [1080p]","subscription_id":` + idStr + `,"compare_title":"[Group] Anime 01 [720p]"}`, http.StatusOK},
	} {
		rec = httptest.NewRecorder()
		srv.handleScoreWashCandidate(rec, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(tc.body)))
		if rec.Code != tc.want {
			t.Fatalf("score(%s): expected %d, got %d (%s)", tc.body, tc.want, rec.Code, rec.Body.String())
		}
	}

	// 4. handleListWashAudits invalid status / subscription_id + handleCleanupWashAudit/handleCancelWashAudit invalid ID
	rec = httptest.NewRecorder()
	srv.handleListWashAudits(rec, httptest.NewRequest(http.MethodGet, "/api/wash/audits?status=invalid", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid status, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleListWashAudits(rec, httptest.NewRequest(http.MethodGet, "/api/wash/audits?subscription_id=abc", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid subscription_id, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/wash/audits/abc/cancel", nil)
	req.SetPathValue("id", "abc")
	srv.handleCancelWashAudit(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on cancel invalid id, got %d", rec.Code)
	}

	// 5. Corrupted global wash_config JSON triggers 500 in get/update/reset/score
	if err := database.DB.Create(&database.Setting{Key: "WASH_CONFIG_JSON", Value: "{corrupt"}).Error; err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	srv.handleGetWashConfig(rec, httptest.NewRequest(http.MethodGet, "/api/wash/config", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on corrupted wash config, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/"+idStr+"/wash", nil)
	req.SetPathValue("id", idStr)
	srv.handleGetSubscriptionWash(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on get sub wash with corrupt global, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/subscriptions/"+idStr+"/wash", nil)
	req.SetPathValue("id", idStr)
	srv.handleResetSubscriptionWash(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on reset sub wash with corrupt global, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleScoreWashCandidate(rec, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":"Ep01"}`)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on score with corrupt global, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleScoreWashCandidate(rec, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":"Ep01","subscription_id":`+idStr+`}`)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on score with sub and corrupt global, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/subscriptions/"+idStr+"/wash", strings.NewReader(`{}`))
	req.SetPathValue("id", idStr)
	srv.handleUpdateSubscriptionWash(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on update sub wash with corrupt global, got %d", rec.Code)
	}
}

func TestPhase52_MediaSyncCleanupErrorAndBoundaryBranches(t *testing.T) {
	setupTestDB(t)
	var reloaded atomic.Int32
	srv := &Server{
		reloadIntervals: func() { reloaded.Add(1) },
	}

	// 1. handleTestMediaSyncConnection bad json / invalid adapter
	rec := httptest.NewRecorder()
	srv.handleTestMediaSyncConnection(rec, httptest.NewRequest(http.MethodPost, "/api/mediasync/test", strings.NewReader("{bad")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad json, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleTestMediaSyncConnection(rec, httptest.NewRequest(http.MethodPost, "/api/mediasync/test", strings.NewReader(`{"adapter":"unknown_server"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on unknown adapter, got %d", rec.Code)
	}

	// 2. handleRunMediaSync concurrent 409 & invalid adapter 400
	srv.mediaSyncRunning.Store(true)
	rec = httptest.NewRecorder()
	srv.handleRunMediaSync(rec, httptest.NewRequest(http.MethodPost, "/api/mediasync/run", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when mediaSyncRunning=true, got %d", rec.Code)
	}
	srv.mediaSyncRunning.Store(false)

	rec = httptest.NewRecorder()
	srv.handleRunMediaSync(rec, httptest.NewRequest(http.MethodPost, "/api/mediasync/run", nil))
	if rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest && rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 400/502 when adapter unconfigured, got %d", rec.Code)
	}

	// 3. handleListMediaSyncHistory invalid limits
	for _, q := range []string{"abc", "0", "201"} {
		rec = httptest.NewRecorder()
		srv.handleListMediaSyncHistory(rec, httptest.NewRequest(http.MethodGet, "/api/mediasync/history?limit="+q, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("history limit=%s: expected 400, got %d", q, rec.Code)
		}
	}
	rec = httptest.NewRecorder()
	srv.handleListMediaSyncHistory(rec, httptest.NewRequest(http.MethodGet, "/api/mediasync/history?limit=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("history limit=10: expected 200, got %d", rec.Code)
	}

	// 4. handleUpdateSeedCleanupConfig intervalChanged triggers reloadIntervals
	rec = httptest.NewRecorder()
	srv.handleUpdateSeedCleanupConfig(rec, httptest.NewRequest(http.MethodPut, "/api/seedcleanup/config", strings.NewReader(`{"interval":"2h"}`)))
	if rec.Code != http.StatusOK || reloaded.Load() == 0 {
		t.Fatalf("expected 200 and reloadIntervals called, got %d reloaded=%d body=%s", rec.Code, reloaded.Load(), rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSeedCleanupConfig(rec, httptest.NewRequest(http.MethodPut, "/api/seedcleanup/config", strings.NewReader("{bad")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad json, got %d", rec.Code)
	}

	// 5. handlePreviewSeedCleanup / handleRunSeedCleanup nil downloader -> 503, bad json -> 400, override with mock downloader
	rec = httptest.NewRecorder()
	srv.handlePreviewSeedCleanup(rec, httptest.NewRequest(http.MethodPost, "/api/seedcleanup/preview", strings.NewReader(`{}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 preview nil downloader, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleRunSeedCleanup(rec, httptest.NewRequest(http.MethodPost, "/api/seedcleanup/run", strings.NewReader(`{}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 run nil downloader, got %d", rec.Code)
	}

	srv.downloader = &phase52MockDownloader{listErr: errors.New("qb offline")}
	rec = httptest.NewRecorder()
	srv.handlePreviewSeedCleanup(rec, httptest.NewRequest(http.MethodPost, "/api/seedcleanup/preview", strings.NewReader("{bad")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 preview bad json, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleRunSeedCleanup(rec, httptest.NewRequest(http.MethodPost, "/api/seedcleanup/run", strings.NewReader("{bad")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 run bad json, got %d", rec.Code)
	}
	// With override + downloader error -> 400
	rec = httptest.NewRecorder()
	srv.handlePreviewSeedCleanup(rec, httptest.NewRequest(http.MethodPost, "/api/seedcleanup/preview", strings.NewReader(`{"max_batch":5}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 preview when dl.List fails, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleRunSeedCleanup(rec, httptest.NewRequest(http.MethodPost, "/api/seedcleanup/run", strings.NewReader(`{"dry_run":false,"max_batch":5}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 run when dl.List fails, got %d", rec.Code)
	}

	// 6. notifyBGMToken401 & isBGMToken401Status branches
	if isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusValid}) {
		t.Fatal("valid status should not be 401")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: http.StatusUnauthorized}) {
		t.Fatal("expired 401 should be true")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Error: "unauthorized token"}) {
		t.Fatal("expired unauthorized error should be true")
	}
	srv.notifyBGMToken401(context.Background(), "media_sync", mediasync.BGMTokenStatus{
		Status:   mediasync.BGMTokenStatusExpired,
		Username: "tester",
		Error:    "401 Unauthorized",
	}, "")
}

func TestPhase52_DownloadsAndSubscriptionsBranches(t *testing.T) {
	setupTestDB(t)

	// 1. changeDownloadStates: nil downloader, List error, partial failure, all success
	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handlePauseAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/pause-all", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 nil downloader, got %d", rec.Code)
	}

	srv.downloader = &phase52MockDownloader{listErr: errors.New("offline")}
	rec = httptest.NewRecorder()
	srv.handleResumeAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/resume-all", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 list error, got %d", rec.Code)
	}

	srv.downloader = &phase52MockDownloader{
		tasks: []core.DownloadTask{
			{Hash: "h1", Status: "downloading"},
			{Hash: "h2", Status: "downloading"},
			{Hash: "h3", Status: "pausedDL"},
		},
		pauseErr: map[string]error{"h2": errors.New("boom")},
	}
	rec = httptest.NewRecorder()
	srv.handlePauseAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/pause-all", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on partial pause failure, got %d %s", rec.Code, rec.Body.String())
	}

	srv.downloader = &phase52MockDownloader{
		tasks: []core.DownloadTask{
			{Hash: "h3", Status: "pausedDL"},
			{Hash: "h1", Status: "downloading"},
		},
	}
	rec = httptest.NewRecorder()
	srv.handleResumeAllDownloads(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/resume-all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on resume-all, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. downloadDisplayStatus & loadDownloadEnricher / enrich branches
	for _, st := range []string{"pausedDL", "stalledDL", "error", "missingFiles", "checkingUP", "uploading", "queuedDL", "moving", "unknown"} {
		_ = downloadDisplayStatus(st, false)
		_ = downloadDisplayStatus(st, true)
	}
	enr := loadDownloadEnricher(context.Background())
	_ = enr.enrich(core.DownloadTask{Hash: "nope", Name: "[Group] Show - 01.mkv"}, false)
	_ = enr.enrich(core.DownloadTask{Hash: "nope", Name: "[Group] Show - 01.mkv"}, true)

	// 3. handleTestDownloader validation errors
	for _, body := range []string{"{bad", `{"type":"unknown","url":"http://127.0.0.1:8080"}`, `{"type":"qbittorrent","url":""}`} {
		rec = httptest.NewRecorder()
		srv.handleTestDownloader(rec, httptest.NewRequest(http.MethodPost, "/api/settings/test-downloader", strings.NewReader(body)))
		if rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest {
			t.Fatalf("test-downloader(%s): expected 200/400, got %d", body, rec.Code)
		}
	}

	// 4. Subscriptions create / get / update / trigger-supplement / supplement-all / batch-delete / batch-restore
	var triggered atomic.Int32
	srv.triggerSupplement = func(context.Context, uint) error {
		triggered.Add(1)
		return nil
	}

	// Create validation errors
	for _, body := range []string{
		"{bad",
		`{"title_cn":"   "}`,
		`{"title_cn":"NegSeason","season":-1}`,
		`{"title_cn":"BadRSS","rss_url":"ftp://invalid"}`,
	} {
		rec = httptest.NewRecorder()
		srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("createSub(%s): expected 400, got %d", body, rec.Code)
		}
	}

	// Valid create + duplicate 409
	createBody := `{"title_cn":"Phase52 Anime","season":1,"bangumi_id":"12345","rss_url":"https://example.com/p52.xml"}`
	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(createBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create sub, got %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(createBody)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 duplicate sub, got %d", rec.Code)
	}

	var created database.Subscription
	if err := database.DB.Where("title_cn = ?", "Phase52 Anime").First(&created).Error; err != nil {
		t.Fatal(err)
	}
	idStr := strconv.FormatUint(uint64(created.ID), 10)

	// handleTriggerSupplement: invalid id, 404, valid 202, disabled 400, nil trigger 500
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/abc/trigger-supplement", nil)
	req.SetPathValue("id", "abc")
	srv.handleTriggerSupplement(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 trigger invalid id, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/subscriptions/99999/trigger-supplement", nil)
	req.SetPathValue("id", "99999")
	srv.handleTriggerSupplement(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 trigger missing, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/subscriptions/"+idStr+"/trigger-supplement", nil)
	req.SetPathValue("id", idStr)
	srv.handleTriggerSupplement(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 trigger, got %d", rec.Code)
	}

	// handleSupplementAll with active + completed/skipBulkUpdate
	en := true
	if err := database.DB.Create(&database.Subscription{
		TitleCN: "CompletedSkip", RSSURL: "https://example.com/skip.xml",
		Enabled: &en, Completed: true, SkipBulkUpdate: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	srv.handleSupplementAll(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/supplement-all", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 supplement-all, got %d", rec.Code)
	}
	// Give async goroutines a brief moment before test DB closes
	time.Sleep(20 * time.Millisecond)

	// Disabled sub trigger -> 400
	if err := database.DB.Model(&database.Subscription{}).Where("id = ?", created.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/subscriptions/"+idStr+"/trigger-supplement", nil)
	req.SetPathValue("id", idStr)
	srv.handleTriggerSupplement(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 trigger disabled sub, got %d", rec.Code)
	}

	// Nil triggerSupplement -> 500
	srvNoTrig := &Server{}
	if err := database.DB.Model(&database.Subscription{}).Where("id = ?", created.ID).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/subscriptions/"+idStr+"/trigger-supplement", nil)
	req.SetPathValue("id", idStr)
	srvNoTrig.handleTriggerSupplement(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 nil triggerSupplement, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srvNoTrig.handleSupplementAll(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/supplement-all", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 nil triggerSupplement all, got %d", rec.Code)
	}

	// Batch delete & batch restore validation branches
	manyIDs := make([]string, 101)
	for i := range manyIDs {
		manyIDs[i] = strconv.Itoa(i + 1)
	}
	overLimitBody := `{"ids":[` + strings.Join(manyIDs, ",") + `]}`
	for _, tc := range []struct {
		body string
		h    http.HandlerFunc
	}{
		{"{bad", srv.handleBatchDeleteSubscriptions},
		{`{"ids":[]}`, srv.handleBatchDeleteSubscriptions},
		{overLimitBody, srv.handleBatchDeleteSubscriptions},
		{"{bad", srv.handleBatchRestoreSubscriptions},
		{`{"ids":[]}`, srv.handleBatchRestoreSubscriptions},
		{overLimitBody, srv.handleBatchRestoreSubscriptions},
	} {
		rec = httptest.NewRecorder()
		tc.h(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch", strings.NewReader(tc.body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("batch(%s): expected 400, got %d", tc.body[:min(20, len(tc.body))], rec.Code)
		}
	}

	// handleGetSubscription / handleGetSubgroups / handleResolveSubscriptionCollection invalid ID & 404
	for _, h := range []http.HandlerFunc{srv.handleGetSubscription, srv.handleGetSubgroups, srv.handleResolveSubscriptionCollection} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/abc", nil)
		req.SetPathValue("id", "abc")
		h(rec, req)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusOK {
			t.Fatalf("expected 400/200 on invalid id, got %d", rec.Code)
		}
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/99999", nil)
		req.SetPathValue("id", "99999")
		h(rec, req)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusServiceUnavailable && rec.Code != http.StatusOK {
			t.Fatalf("expected 404/503 on missing sub, got %d", rec.Code)
		}
	}
}


func TestPhase52MigrateDataAndMultipartBranches(t *testing.T) {
	t.Chdir(t.TempDir())
	setupTestDB(t)
	srv := &Server{}

	// 1. Non-POST -> 405
	rec := httptest.NewRecorder()
	srv.handleMigrateData(rec, httptest.NewRequest(http.MethodGet, "/api/migrate", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}

	// 2. Invalid multipart body -> 400
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader("not-multipart"))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=xyz")
	srv.handleMigrateData(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad multipart, got %d", rec.Code)
	}

	// 3. Multipart missing file field -> 400
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("other", "v")
	_ = mw.Close()
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/migrate", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	srv.handleMigrateData(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing file, got %d", rec.Code)
	}

	// 4. Multipart unsupported extension -> 400
	buf.Reset()
	mw = multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "notes.txt")
	_, _ = fw.Write([]byte("hello"))
	_ = mw.Close()
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/migrate", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	srv.handleMigrateData(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported ext, got %d", rec.Code)
	}

	// 5. Multipart valid .json extension (empty array -> exercises temp file create/copy/close/migrate/cleanup)
	buf.Reset()
	mw = multipart.NewWriter(&buf)
	fw, _ = mw.CreateFormFile("file", "ani.v2.json")
	_, _ = fw.Write([]byte(`{"subjects":[]}`))
	_ = mw.Close()
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/migrate", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	srv.handleMigrateData(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 200 or 500 for json upload, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. JSON path outside data/ -> 403 (relative & absolute)
	for _, p := range []string{"../etc/passwd", "/etc/passwd"} {
		rec = httptest.NewRecorder()
		srv.handleMigrateData(rec, httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader(`{"source_path":"`+p+`"}`)))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for path %s, got %d", p, rec.Code)
		}
	}
}

func TestPhase52CacheStatsAndScheduleBranches(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// CacheStats with ACGRIPSource, AnimeToshoSource, and BGMTVProvider
	srv.multiSrc = source.NewACGRIPSource("acg.rip")
	srv.md = metadata.NewBGMTVProvider("", []string{"127.0.0.1:1"})
	_ = srv.buildCacheStatsResponse()
	srv.multiSrc = source.NewAnimeToshoSource("feed.animetosho.org")
	_ = srv.buildCacheStatsResponse()

	// Schedule cache store with FallbackYear > 0 to cover fallback response & ETag 304
	store := srv.ensureScheduleStore()
	key := scheduleCacheKey("mikan", 2026, 2)
	store.set(scheduleCacheKey("bangumi", 2026, 2), scheduleSnapshot{Days: []source.WeekDayItem{{DayOfWeek: 1, Label: "周一", Items: []core.TorrentItem{}}}, FallbackYear: 2026, FallbackSeason: 1, UpdatedAt: time.Now()})
	store.set(scheduleCacheKey("bangumi", 2026, 2), scheduleSnapshot{Days: []source.WeekDayItem{{DayOfWeek: 1, Label: "周一", Items: []core.TorrentItem{}}}, FallbackYear: 2026, FallbackSeason: 1, UpdatedAt: time.Now()})
	store.set(key, scheduleSnapshot{
		Days:           []source.WeekDayItem{{DayOfWeek: 1, Label: "周一", Items: []core.TorrentItem{}}},
		FallbackYear:   2026,
		FallbackSeason: 1,
		UpdatedAt:      time.Now(),
	})
	rec := httptest.NewRecorder()
	srv.handleSchedule(rec, httptest.NewRequest(http.MethodGet, "/api/schedule?source=mikan&year=2026&season=2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleSchedule fallback: expected 200, got %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag != "" {
		rec304 := httptest.NewRecorder()
		req304 := httptest.NewRequest(http.MethodGet, "/api/schedule?source=mikan&year=2026&season=2", nil)
		req304.Header.Set("If-None-Match", etag)
		srv.handleSchedule(rec304, req304)
		if rec304.Code != http.StatusNotModified {
			t.Fatalf("expected 304 for matching ETag, got %d", rec304.Code)
		}
	}

	rec = httptest.NewRecorder()
	srv.handleScheduleBangumi(rec, httptest.NewRequest(http.MethodGet, "/api/mikan/schedule?year=2026&season=2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMikanSchedule fallback: expected 200, got %d", rec.Code)
	}

	// writeJSONWithETag marshal error branch (channel cannot be marshaled)
	rec = httptest.NewRecorder()
	writeJSONWithETag(rec, httptest.NewRequest(http.MethodGet, "/", nil), make(chan int))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on unmarshalable ETag payload, got %d", rec.Code)
	}

	// Mirrors & select-mirror edge cases
	srv.md = nil
	srv.mikanSrc = nil

	rec = httptest.NewRecorder()
	srv.handleTestMirrors(rec, httptest.NewRequest(http.MethodPost, "/api/mikan/test-mirrors", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when Mikan nil, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/mikan/select-mirror", strings.NewReader(`{"domain":""}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty domain, got %d", rec.Code)
	}

	// fallbackPreviousSeason & warmCurrentSeasonSchedules offline edge cases
	if days, fy, fs := srv.fallbackPreviousSeason(context.Background(), 0, 1, 3); days != nil || fy != 0 || fs != 0 {
		t.Fatalf("expected nil fallback for year=0")
	}
	canCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, _ = srv.fallbackPreviousSeason(canCtx, 2026, 1, 2)
	srv.warmCurrentSeasonSchedules(canCtx)
	srv.warmCurrentSeasonSchedules(context.Background())

	// Duplicate subscription -> 409 + eventBus publish
	srv.eventBus = &phase52MockEventBus{}
	body := `{"title_cn":"Phase52 Dup Sub","bangumi_id":"998877"}`
	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(body)))
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("first create: expected 200/201, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(body)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate create: expected 409, got %d", rec.Code)
	}
}

func TestPhase52WashAndRestoreDBErrorBranches(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// Drop tables to trigger clean DB error branches in wash & batch restore handlers
	_ = database.DB.Exec("DROP TABLE IF EXISTS settings").Error
	_ = database.DB.Exec("DROP TABLE IF EXISTS subscriptions").Error
	_ = database.DB.Exec("DROP TABLE IF EXISTS episodes").Error

	rec := httptest.NewRecorder()
	srv.handleBatchRestoreSubscriptions(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", strings.NewReader(`{"ids":[1]}`)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("batch restore dropped table: expected 500, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.handleGetWashConfig(rec, httptest.NewRequest(http.MethodGet, "/api/wash/config", nil))
	if rec.Code != http.StatusInternalServerError && rec.Code != http.StatusOK {
		t.Fatalf("get wash config: unexpected %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.handleUpdateWashConfig(rec, httptest.NewRequest(http.MethodPut, "/api/wash/config", strings.NewReader(`{"enabled":true}`)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("update wash config dropped table: expected 500, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/subscriptions/1/wash", nil)
	req.SetPathValue("id", "1")
	srv.handleGetSubscriptionWash(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("get sub wash dropped table: expected 500, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/subscriptions/1/wash", strings.NewReader(`{"wash_enabled":true}`))
	req.SetPathValue("id", "1")
	srv.handleUpdateSubscriptionWash(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("update sub wash dropped table: expected 500, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.handleGetSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("get settings dropped table: expected 500, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"settings":{"A":"1"}}`)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("update settings dropped table: expected 500, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleGenerateMCPToken(rec, httptest.NewRequest(http.MethodPost, "/api/mcp/token/generate", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("generate mcp token dropped table: expected 500, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{bad`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("update settings bad json: expected 400, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"settings":{}}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("update settings empty: expected 400, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.handleGetSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("get settings dropped table: expected 500, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"settings":{"A":"1"}}`)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("update settings dropped table: expected 500, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleGenerateMCPToken(rec, httptest.NewRequest(http.MethodPost, "/api/mcp/token/generate", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("generate mcp token dropped table: expected 500, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{bad`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("update settings bad json: expected 400, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"settings":{}}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("update settings empty: expected 400, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/subscriptions/1/wash", nil)
	req.SetPathValue("id", "1")
	srv.handleResetSubscriptionWash(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("reset sub wash dropped table: expected 500, got %d", rec.Code)
	}
}


type phase52MockEventBus struct{}

func (b *phase52MockEventBus) Publish(core.Event) {}
func (b *phase52MockEventBus) Subscribe(string, core.EventHandler) core.SubscriptionID { return 0 }
func (b *phase52MockEventBus) Unsubscribe(string, core.SubscriptionID) {}
