package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
)

func TestPhase47_WashAuditsAndScoreHandlers(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	doReq := func(h http.HandlerFunc, method, target, body, id string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		if id != "" {
			req.SetPathValue("id", id)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}

	origDB := database.DB
	database.DB = nil
	if rec := doReq(s.handleListWashAudits, http.MethodGet, "/api/wash/audits", "", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleCleanupWashAudit, http.MethodPost, "/api/wash/audits/1/cleanup", "", "1"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleScoreWashCandidate, http.MethodPost, "/api/wash/score", "{}", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	database.DB = origDB

	// handleListWashAudits validations.
	for _, q := range []string{
		"?status=invalid",
		"?subscription_id=abc",
		"?limit=0",
		"?limit=500",
		"?offset=-1",
	} {
		if rec := doReq(s.handleListWashAudits, http.MethodGet, "/api/wash/audits"+q, "", ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d", q, rec.Code)
		}
	}

	sub := database.Subscription{TitleCN: "审计番剧"}
	_ = database.DB.Create(&sub).Error
	_ = database.DB.Create(&database.WashAuditLog{
		SubscriptionID: sub.ID,
		Status:         wash.StatusPendingCleanup,
		OldTitle:       "old",
		NewTitle:       "new",
	}).Error
	if rec := doReq(s.handleListWashAudits, http.MethodGet, "/api/wash/audits?status=pending_cleanup&limit=10&offset=0", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 list audits, got %d: %s", rec.Code, rec.Body.String())
	}

	// handleCleanupWashAudit bad id.
	if rec := doReq(s.handleCleanupWashAudit, http.MethodPost, "/api/wash/audits/abc/cleanup", "", "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad audit id, got %d", rec.Code)
	}

	// handleScoreWashCandidate: bad json, valid global + compare, subscription id 404.
	if rec := doReq(s.handleScoreWashCandidate, http.MethodPost, "/api/wash/score", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad json, got %d", rec.Code)
	}
	if rec := doReq(s.handleScoreWashCandidate, http.MethodPost, "/api/wash/score", `{"title":"[Group] Show - 01 [1080p]","compare_title":"[Group] Show - 01 [720p]"}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 score wash, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(s.handleScoreWashCandidate, http.MethodPost, "/api/wash/score", `{"subscription_id":99999,"title":"[Group] Show - 01 [1080p]"}`, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing sub score, got %d", rec.Code)
	}
}

func TestPhase47_MediaSyncAndSeedCleanupGuards(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	doReq := func(h http.HandlerFunc, method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}

	origDB := database.DB
	database.DB = nil
	if rec := doReq(s.handleRunMediaSync, http.MethodPost, "/api/mediasync/run", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleListMediaSyncHistory, http.MethodGet, "/api/mediasync/history", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleGetSeedCleanupConfig, http.MethodGet, "/api/seedcleanup/config", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateSeedCleanupConfig, http.MethodPut, "/api/seedcleanup/config", "{}"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	database.DB = origDB

	// handleRunMediaSync already running -> 409.
	s.mediaSyncRunning.Store(true)
	if rec := doReq(s.handleRunMediaSync, http.MethodPost, "/api/mediasync/run", ""); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d", rec.Code)
	}
	s.mediaSyncRunning.Store(false)

	// handleListMediaSyncHistory limit validation + valid.
	if rec := doReq(s.handleListMediaSyncHistory, http.MethodGet, "/api/mediasync/history?limit=0", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 limit=0, got %d", rec.Code)
	}
	if rec := doReq(s.handleListMediaSyncHistory, http.MethodGet, "/api/mediasync/history?limit=20", ""); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 history, got %d", rec.Code)
	}

	// handleGetSeedCleanupConfig & handleUpdateSeedCleanupConfig.
	if rec := doReq(s.handleGetSeedCleanupConfig, http.MethodGet, "/api/seedcleanup/config", ""); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 get seedcleanup, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateSeedCleanupConfig, http.MethodPut, "/api/seedcleanup/config", "{bad"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad json, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateSeedCleanupConfig, http.MethodPut, "/api/seedcleanup/config", `{"enabled":true,"dry_run":true,"min_seed_days":7}`); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 update seedcleanup, got %d: %s", rec.Code, rec.Body.String())
	}
}
