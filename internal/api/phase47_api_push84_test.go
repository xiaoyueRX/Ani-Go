package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
)

func TestPhase47_BackupSeedCleanupAndBGM401(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	doReq := func(h http.HandlerFunc, method, target, body, name string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		if name != "" {
			req.SetPathValue("name", name)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}

	// Backup handlers with nil backupManager -> 503.
	if rec := doReq(s.handleCreateBackup, http.MethodPost, "/api/backup/create", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 create backup, got %d", rec.Code)
	}
	if rec := doReq(s.handleRestoreBackup, http.MethodPost, "/api/backup/restore", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 restore backup, got %d", rec.Code)
	}
	if rec := doReq(s.handleDeleteBackup, http.MethodDelete, "/api/backup/a.json", "", "a.json"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 delete backup, got %d", rec.Code)
	}

	// Backup handlers with real temp backupManager: bad JSON / empty name / not found.
	s.backupManager = backup.NewBackupManager(&config.Config{})
	if rec := doReq(s.handleCreateBackup, http.MethodPost, "/api/backup/create", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 create backup bad json, got %d", rec.Code)
	}
	if rec := doReq(s.handleRestoreBackup, http.MethodPost, "/api/backup/restore", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 restore backup bad json, got %d", rec.Code)
	}
	if rec := doReq(s.handleRestoreBackup, http.MethodPost, "/api/backup/restore", `{"name":""}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 restore backup empty name, got %d", rec.Code)
	}
	if rec := doReq(s.handleRestoreBackup, http.MethodPost, "/api/backup/restore", `{"name":"missing_p47.json"}`, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 restore backup missing, got %d", rec.Code)
	}
	if rec := doReq(s.handleDeleteBackup, http.MethodDelete, "/api/backup/", "", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 delete backup empty name, got %d", rec.Code)
	}

	// handlePreviewSeedCleanup / handleRunSeedCleanup: nil DB (503) & nil downloader (503).
	origDB := database.DB
	database.DB = nil
	if rec := doReq(s.handlePreviewSeedCleanup, http.MethodPost, "/api/seedcleanup/preview", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 preview nil db, got %d", rec.Code)
	}
	if rec := doReq(s.handleRunSeedCleanup, http.MethodPost, "/api/seedcleanup/run", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 run nil db, got %d", rec.Code)
	}
	database.DB = origDB
	if rec := doReq(s.handlePreviewSeedCleanup, http.MethodPost, "/api/seedcleanup/preview", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 preview nil dl, got %d", rec.Code)
	}
	if rec := doReq(s.handleRunSeedCleanup, http.MethodPost, "/api/seedcleanup/run", "{}", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 run nil dl, got %d", rec.Code)
	}

	// isBGMToken401Status all branches.
	if isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusValid}) {
		t.Fatalf("expected false for valid")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: 401}) {
		t.Fatalf("expected true for 401")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: 403}) {
		t.Fatalf("expected true for 403")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Message: "HTTP 401"}) {
		t.Fatalf("expected true for message 401")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Error: "unauthorized"}) {
		t.Fatalf("expected true for unauthorized error")
	}
	if isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Message: "timeout"}) {
		t.Fatalf("expected false for timeout")
	}
	// notifyBGMToken401 fallback message + extra detail.
	s.notifyBGMToken401(t.Context(), "manual", mediasync.BGMTokenStatus{}, "extra")
}

func TestPhase47_NotificationAndMirrorGuards(t *testing.T) {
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

	// Mirror handlers bad JSON / nil source checks.
	if rec := doReq(s.handleTestMirrors, http.MethodPost, "/api/source/mirrors/test", "{bad", ""); rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest && rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected handleTestMirrors status %d", rec.Code)
	}
	if rec := doReq(s.handleBGMTestMirrors, http.MethodPost, "/api/metadata/mirrors/test", "{bad", ""); rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest && rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected handleBGMTestMirrors status %d", rec.Code)
	}
	if rec := doReq(s.handleSelectMirror, http.MethodPost, "/api/source/mirrors/select", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 select mirror, got %d", rec.Code)
	}
	if rec := doReq(s.handleBGMSelectMirror, http.MethodPost, "/api/metadata/mirrors/select", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bgm select mirror, got %d", rec.Code)
	}

	// Notification handlers with nil bus / DB validation.
	_ = doReq(s.handleListNotificationChannels, http.MethodGet, "/api/notifications/channels", "", "")
	_ = doReq(s.handleCreateNotificationChannel, http.MethodPost, "/api/notifications/channels", "{bad", "")
	_ = doReq(s.handleUpdateNotificationChannel, http.MethodPut, "/api/notifications/channels/abc", "{}", "abc")
	_ = doReq(s.handleGetNotificationConfig, http.MethodGet, "/api/notifications/config", "", "")
	_ = doReq(s.handleGetNotificationStats, http.MethodGet, "/api/notifications/stats", "", "")
	_ = doReq(s.handleListNotificationLogs, http.MethodGet, "/api/notifications/logs", "", "")
	_ = doReq(s.handleUpdateNotificationTemplate, http.MethodPut, "/api/notifications/templates/test", "{bad", "test")
	_ = doReq(s.handleMarkAlertRead, http.MethodPost, "/api/notifications/alerts/abc/read", "", "abc")
	_ = doReq(s.handleQQBindStart, http.MethodPost, "/api/notifications/qq/bind", "{}", "")
	_ = doReq(s.handleQQBindPoll, http.MethodGet, "/api/notifications/qq/bind/status", "", "")

	// Subscription validation branches.
	_ = doReq(s.handleDeleteSubscription, http.MethodDelete, "/api/subscriptions/abc", "", "abc")
	_ = doReq(s.handleTriggerSupplement, http.MethodPost, "/api/subscriptions/abc/supplement", "", "abc")
	_ = doReq(s.handleBatchRestoreSubscriptions, http.MethodPost, "/api/subscriptions/batch-restore", "{bad", "")
}
