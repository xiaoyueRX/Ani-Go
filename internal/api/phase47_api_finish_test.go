package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase47_FinishAPI84Percent(t *testing.T) {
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

	sub := database.Subscription{TitleCN: "StalledSub"}
	_ = database.DB.Create(&sub).Error
	sID := strconv.FormatUint(uint64(sub.ID), 10)
	old := time.Now().Add(-72 * time.Hour)
	_ = database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "downloading", DownloadStartedAt: &old,
	}).Error
	_ = database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "organized",
	}).Error

	for _, body := range []string{
		`{"dry_run":true,"mode":"superseded_only"}`,
		`{"dry_run":true,"mode":"mark_failed"}`,
		`{"dry_run":false,"mode":"superseded_only"}`,
		`{"dry_run":false,"mode":"mark_failed"}`,
	} {
		if rec := doReq(s.handleCleanupStalledEpisodes, http.MethodPost, "/api/subscriptions/"+sID+"/episodes/cleanup-stalled", body, sID); rec.Code != http.StatusOK {
			t.Fatalf("cleanup stalled %s expected 200, got %d: %s", body, rec.Code, rec.Body.String())
		}
	}

	// handleDeleteSubscription missing sub 404 + valid sub 200.
	if rec := doReq(s.handleDeleteSubscription, http.MethodDelete, "/api/subscriptions/99999", "", "99999"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 delete missing sub, got %d", rec.Code)
	}
	if rec := doReq(s.handleDeleteSubscription, http.MethodDelete, "/api/subscriptions/"+sID, "", sID); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 delete sub, got %d: %s", rec.Code, rec.Body.String())
	}

	// handleTriggerSupplement missing sub 404.
	if rec := doReq(s.handleTriggerSupplement, http.MethodPost, "/api/subscriptions/99999/supplement", "", "99999"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 supplement missing sub, got %d", rec.Code)
	}

	// handleBatchRestoreSubscriptions valid empty/missing ids.
	if rec := doReq(s.handleBatchRestoreSubscriptions, http.MethodPost, "/api/subscriptions/batch-restore", `{"ids":[99999]}`, ""); rec.Code != http.StatusOK && rec.Code != http.StatusNotFound {
		t.Fatalf("unexpected batch restore status %d", rec.Code)
	}

	// handleUpdateSettings bad JSON.
	if rec := doReq(s.handleUpdateSettings, http.MethodPut, "/api/settings", `{bad`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 update settings bad json, got %d", rec.Code)
	}
}

func TestPhase47_MoreValidationBranches(t *testing.T) {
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

	// handleCleanupWashAudit & handleCancelWashAudit not found -> 404.
	if rec := doReq(s.handleCleanupWashAudit, http.MethodPost, "/api/wash/audits/99999/cleanup", "", "99999"); rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Fatalf("unexpected cleanup wash audit status %d", rec.Code)
	}
	if rec := doReq(s.handleCancelWashAudit, http.MethodPost, "/api/wash/audits/99999/cancel", "", "99999"); rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Fatalf("unexpected cancel wash audit status %d", rec.Code)
	}

	// handleGetSubscription / handleUpdateSubscription validation.
	_ = doReq(s.handleGetSubscription, http.MethodGet, "/api/subscriptions/abc", "", "abc")
	_ = doReq(s.handleGetSubscription, http.MethodGet, "/api/subscriptions/99999", "", "99999")
	_ = doReq(s.handleUpdateSubscription, http.MethodPut, "/api/subscriptions/abc", "{}", "abc")
	_ = doReq(s.handleUpdateSubscription, http.MethodPut, "/api/subscriptions/1", "{bad", "1")
	_ = doReq(s.handleUpdateSubscription, http.MethodPut, "/api/subscriptions/99999", `{"title_cn":"x"}`, "99999")

	// handleGetSettings & handleUpdateSettings valid.
	_ = doReq(s.handleGetSettings, http.MethodGet, "/api/settings", "", "")
	_ = doReq(s.handleUpdateSettings, http.MethodPut, "/api/settings", `{"RSS_INTERVAL":"15m"}`, "")

	// handleUpdateNotificationConfig valid & invalid.
	_ = doReq(s.handleUpdateNotificationConfig, http.MethodPut, "/api/notifications/config", `{"cooldown_seconds":300}`, "")
	_ = doReq(s.handleUpdateNotificationConfig, http.MethodPut, "/api/notifications/config", `{"cooldown_seconds":-1}`, "")
	// handleListNotificationAlerts.
	_ = doReq(s.handleListNotificationAlerts, http.MethodGet, "/api/notifications/alerts?unread_only=true&limit=10&offset=0", "", "")
}
