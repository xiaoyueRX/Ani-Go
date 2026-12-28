package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase47_EpisodesAndNotifyBranches(t *testing.T) {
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

	// handleBatchDeleteEpisodes validations & cross-sub protection & normal delete.
	if rec := doReq(s.handleBatchDeleteEpisodes, http.MethodDelete, "/api/subscriptions/abc/episodes", `{"ids":[1]}`, "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad sub id, got %d", rec.Code)
	}
	if rec := doReq(s.handleBatchDeleteEpisodes, http.MethodDelete, "/api/subscriptions/1/episodes", `{"ids":[0]}`, "1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 zero ep id, got %d", rec.Code)
	}
	if rec := doReq(s.handleBatchDeleteEpisodes, http.MethodDelete, "/api/subscriptions/9999/episodes", `{"ids":[1]}`, "9999"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing sub, got %d", rec.Code)
	}

	sub1 := database.Subscription{TitleCN: "Sub1"}
	sub2 := database.Subscription{TitleCN: "Sub2"}
	_ = database.DB.Create(&sub1).Error
	_ = database.DB.Create(&sub2).Error
	ep1 := database.Episode{SubscriptionID: sub1.ID, Season: 1, Number: 1, Status: "pending"}
	ep2 := database.Episode{SubscriptionID: sub2.ID, Season: 1, Number: 1, Status: "pending"}
	_ = database.DB.Create(&ep1).Error
	_ = database.DB.Create(&ep2).Error
	s1ID := strconv.FormatUint(uint64(sub1.ID), 10)
	if rec := doReq(s.handleBatchDeleteEpisodes, http.MethodDelete, "/api/subscriptions/"+s1ID+"/episodes", `{"ids":[`+strconv.FormatUint(uint64(ep2.ID), 10)+`]}`, s1ID); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 cross-sub ep, got %d", rec.Code)
	}
	if rec := doReq(s.handleBatchDeleteEpisodes, http.MethodDelete, "/api/subscriptions/"+s1ID+"/episodes", `{"ids":[`+strconv.FormatUint(uint64(ep1.ID), 10)+`],"delete_files":false}`, s1ID); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 batch delete, got %d: %s", rec.Code, rec.Body.String())
	}

	// handleCleanupStalledEpisodes validations.
	if rec := doReq(s.handleCleanupStalledEpisodes, http.MethodPost, "/api/subscriptions/abc/episodes/cleanup-stalled", `{}`, "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad id, got %d", rec.Code)
	}
	if rec := doReq(s.handleCleanupStalledEpisodes, http.MethodPost, "/api/subscriptions/9999/episodes/cleanup-stalled", `{}`, "9999"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing sub, got %d", rec.Code)
	}
	if rec := doReq(s.handleCleanupStalledEpisodes, http.MethodPost, "/api/subscriptions/"+s1ID+"/episodes/cleanup-stalled", `{bad`, s1ID); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad json, got %d", rec.Code)
	}
	if rec := doReq(s.handleCleanupStalledEpisodes, http.MethodPost, "/api/subscriptions/"+s1ID+"/episodes/cleanup-stalled", `{"mode":"bogus"}`, s1ID); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bogus mode, got %d", rec.Code)
	}

	// Notification handlers bad ids / bad json / nil DB (503).
	if rec := doReq(s.handleDeleteNotificationChannel, http.MethodDelete, "/api/notifications/channels/abc", "", "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 delete notify bad id, got %d", rec.Code)
	}
	if rec := doReq(s.handleTestNotificationChannel, http.MethodPost, "/api/notifications/channels/abc/test", "{}", "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 test notify bad id, got %d", rec.Code)
	}
	if rec := doReq(s.handleTestNotificationChannel, http.MethodPost, "/api/notifications/channels/1/test", "{bad", "1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 test notify bad json, got %d", rec.Code)
	}
	if rec := doReq(s.handleUpdateNotificationConfig, http.MethodPut, "/api/notifications/config", `{}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 missing cooldown, got %d", rec.Code)
	}

	// nil DB -> 503 for notifyBus-backed endpoints.
	origDB := database.DB
	database.DB = nil
	sNil := newTestServer()
	for _, tc := range []struct {
		name string
		h    http.HandlerFunc
		m    string
		id   string
	}{
		{"list", sNil.handleListNotificationChannels, http.MethodGet, ""},
		{"create", sNil.handleCreateNotificationChannel, http.MethodPost, ""},
		{"update", sNil.handleUpdateNotificationChannel, http.MethodPut, "1"},
		{"delete", sNil.handleDeleteNotificationChannel, http.MethodDelete, "1"},
		{"test", sNil.handleTestNotificationChannel, http.MethodPost, "1"},
		{"getcfg", sNil.handleGetNotificationConfig, http.MethodGet, ""},
		{"updcfg", sNil.handleUpdateNotificationConfig, http.MethodPut, ""},
		{"stats", sNil.handleGetNotificationStats, http.MethodGet, ""},
		{"logs", sNil.handleListNotificationLogs, http.MethodGet, ""},
		{"qqstart", sNil.handleQQBindStart, http.MethodPost, ""},
		{"qqpoll", sNil.handleQQBindPoll, http.MethodGet, ""},
		{"markread", sNil.handleMarkAlertRead, http.MethodPost, "1"},
		{"updtpl", sNil.handleUpdateNotificationTemplate, http.MethodPut, "t"},
	} {
		rec := doReq(tc.h, tc.m, "/x", "{}", tc.id)
		if tc.name == "stats" || tc.name == "logs" || tc.name == "qqstart" || tc.name == "qqpoll" || tc.name == "markread" || tc.name == "updtpl" {
			continue
		}
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s expected 503 on nil DB, got %d", tc.name, rec.Code)
		}
	}
	database.DB = origDB
}

func TestPhase47_MCPMergeAndWashFinal(t *testing.T) {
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

	// handleGenerateMCPToken
	if rec := doReq(s.handleGenerateMCPToken, http.MethodPost, "/api/mcp/token/generate", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 generate mcp token, got %d: %s", rec.Code, rec.Body.String())
	}

	// handleMergeCollections: bad JSON, nil DB, with TMDB settings & sub filter
	if rec := doReq(s.handleMergeCollections, http.MethodPost, "/api/subscriptions/merge-collections", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 merge bad json, got %d", rec.Code)
	}
	origDB := database.DB
	database.DB = nil
	if rec := doReq(s.handleMergeCollections, http.MethodPost, "/api/subscriptions/merge-collections", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 merge nil db, got %d", rec.Code)
	}
	if rec := doReq(s.handleResolveSubscriptionCollection, http.MethodPost, "/api/subscriptions/1/resolve-collection", "{}", "1"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 resolve nil db, got %d", rec.Code)
	}
	if rec := doReq(s.handleCancelWashAudit, http.MethodPost, "/api/wash/audits/1/cancel", "{}", "1"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 cancel nil db, got %d", rec.Code)
	}
	database.DB = origDB

	_ = database.DB.Create(&database.Setting{Key: "TMDB_API_KEY", Value: "fake-key"}).Error
	_ = database.DB.Create(&database.Setting{Key: "TMDB_LANGUAGE", Value: "ja-JP"}).Error
	_ = database.DB.Create(&database.Setting{Key: "TMDB_MIRROR_DOMAINS", Value: "127.0.0.1:1, "}).Error
	sub := database.Subscription{TitleCN: "MergeTest"}
	_ = database.DB.Create(&sub).Error
	if rec := doReq(s.handleMergeCollections, http.MethodPost, "/api/subscriptions/merge-collections", `{"subscription_ids":[`+strconv.FormatUint(uint64(sub.ID), 10)+`],"apply":true}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 merge collections, got %d: %s", rec.Code, rec.Body.String())
	}

	// handleResolveSubscriptionCollection: bad id, missing sub
	if rec := doReq(s.handleResolveSubscriptionCollection, http.MethodPost, "/api/subscriptions/abc/resolve-collection", "{}", "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 resolve bad id, got %d", rec.Code)
	}
	if rec := doReq(s.handleResolveSubscriptionCollection, http.MethodPost, "/api/subscriptions/9999/resolve-collection", "{}", "9999"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 resolve missing sub, got %d", rec.Code)
	}

	// handleCancelWashAudit bad id
	if rec := doReq(s.handleCancelWashAudit, http.MethodPost, "/api/wash/audits/abc/cancel", "{}", "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 cancel bad id, got %d", rec.Code)
	}
	// handleCleanupStalledEpisodes valid dry_run
	sID := strconv.FormatUint(uint64(sub.ID), 10)
	if rec := doReq(s.handleCleanupStalledEpisodes, http.MethodPost, "/api/subscriptions/"+sID+"/episodes/cleanup-stalled", `{"dry_run":true}`, sID); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 cleanup stalled dry_run, got %d: %s", rec.Code, rec.Body.String())
	}
	// handleBatchRestoreSubscriptions empty ids
	if rec := doReq(s.handleBatchRestoreSubscriptions, http.MethodPost, "/api/subscriptions/batch-restore", `{"ids":[]}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 batch restore empty ids, got %d", rec.Code)
	}
}
