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

func TestPhase47_WashHandlersCoverage(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	// Helper to invoke a handler with optional PathValue("id").
	doReq := func(handler http.HandlerFunc, method, target, body, id string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		if id != "" {
			req.SetPathValue("id", id)
		}
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}

	// nil DB branches -> 503.
	origDB := database.DB
	database.DB = nil
	if rec := doReq(s.handleGetWashConfig, http.MethodGet, "/api/wash/config", "", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateWashConfig, http.MethodPut, "/api/wash/config", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleGetSubscriptionWash, http.MethodGet, "/api/subscriptions/1/wash", "", "1"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateSubscriptionWash, http.MethodPut, "/api/subscriptions/1/wash", "{}", "1"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec := doReq(s.handleResetSubscriptionWash, http.MethodDelete, "/api/subscriptions/1/wash", "", "1"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	database.DB = origDB

	// Global wash config: GET, bad JSON PUT, invalid config PUT, valid PUT.
	if rec := doReq(s.handleGetWashConfig, http.MethodGet, "/api/wash/config", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET wash config expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(s.handleUpdateWashConfig, http.MethodPut, "/api/wash/config", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT bad json expected 400, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateWashConfig, http.MethodPut, "/api/wash/config", `{"enabled":true,"min_score_delta":-5}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid config expected 400, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateWashConfig, http.MethodPut, "/api/wash/config", `{"enabled":true,"dry_run":true,"min_score_delta":10}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("PUT valid config expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Subscription wash: invalid id (400), not found (404), bad JSON (400).
	if rec := doReq(s.handleGetSubscriptionWash, http.MethodGet, "/api/subscriptions/abc/wash", "", "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("GET bad id expected 400, got %d", rec.Code)
	}
	if rec := doReq(s.handleGetSubscriptionWash, http.MethodGet, "/api/subscriptions/9999/wash", "", "9999"); rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing sub expected 404, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateSubscriptionWash, http.MethodPut, "/api/subscriptions/0/wash", "{}", "0"); rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT bad id expected 400, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateSubscriptionWash, http.MethodPut, "/api/subscriptions/1/wash", "{bad", "1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT bad json expected 400, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateSubscriptionWash, http.MethodPut, "/api/subscriptions/9999/wash", `{"enabled":true}`, "9999"); rec.Code != http.StatusNotFound {
		t.Fatalf("PUT missing sub expected 404, got %d", rec.Code)
	}
	if rec := doReq(s.handleResetSubscriptionWash, http.MethodDelete, "/api/subscriptions/bad/wash", "", "bad"); rec.Code != http.StatusBadRequest {
		t.Fatalf("DELETE bad id expected 400, got %d", rec.Code)
	}
	if rec := doReq(s.handleResetSubscriptionWash, http.MethodDelete, "/api/subscriptions/9999/wash", "", "9999"); rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing sub expected 404, got %d", rec.Code)
	}

	// Real subscription: GET -> PUT override -> PUT empty override -> DELETE reset.
	sub := database.Subscription{TitleCN: "API洗版测试"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	idStr := strconv.FormatUint(uint64(sub.ID), 10)
	if rec := doReq(s.handleGetSubscriptionWash, http.MethodGet, "/api/subscriptions/"+idStr+"/wash", "", idStr); rec.Code != http.StatusOK {
		t.Fatalf("GET sub wash expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(s.handleUpdateSubscriptionWash, http.MethodPut, "/api/subscriptions/"+idStr+"/wash", `{"enabled":true}`, idStr); rec.Code != http.StatusOK {
		t.Fatalf("PUT sub wash expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(s.handleUpdateSubscriptionWash, http.MethodPut, "/api/subscriptions/"+idStr+"/wash", `{}`, idStr); rec.Code != http.StatusOK {
		t.Fatalf("PUT empty sub wash expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(s.handleResetSubscriptionWash, http.MethodDelete, "/api/subscriptions/"+idStr+"/wash", "", idStr); rec.Code != http.StatusOK {
		t.Fatalf("DELETE sub wash expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// toWashAuditResponse with optional timestamps and JSON breakdowns.
	now := time.Now()
	resp := toWashAuditResponse(database.WashAuditLog{
		CleanupAfter:     &now,
		CleanedAt:        &now,
		OldBreakdownJSON: `{"resolution":10}`,
		NewBreakdownJSON: `{"resolution":20}`,
	}, "Test")
	if resp.CleanupAfter == nil || resp.CleanedAt == nil {
		t.Fatalf("expected non-nil audit fields, got %+v", resp)
	}
}
