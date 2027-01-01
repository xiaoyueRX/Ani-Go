package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

func TestPhase90A_UnmatchedAPIRouteReturns404JSON(t *testing.T) {
	s, db := setupTestServerForNewFeatures(t)
	if err := db.AutoMigrate(&database.User{}); err != nil {
		t.Fatalf("migrate user failed: %v", err)
	}
	user := database.User{Username: "phase90a_tester", PasswordHash: "unused", TokenVersion: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	token, err := auth.GenerateToken(user.Username, user.TokenVersion)
	if err != nil {
		t.Fatalf("generate token failed: %v", err)
	}

	mux := http.NewServeMux()
	s.registerRoutes(mux)
	handler := auth.AuthMiddleware(mux)

	// Unauthenticated request to unknown /api/* route must still return 401 JSON.
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	recUnauth := httptest.NewRecorder()
	handler.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/auth/me: got %d, want 401", recUnauth.Code)
	}
	if ct := recUnauth.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("unauthenticated Content-Type: got %q, want application/json", ct)
	}

	// Authenticated requests to unregistered /api/* routes must return 404 JSON.
	for _, path := range []string{"/api/auth/me", "/api/does-not-exist/check"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("authenticated %s: got %d, want 404 (body=%s)", path, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Fatalf("authenticated %s Content-Type: got %q, want application/json; charset=utf-8", path, ct)
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("authenticated %s body not valid JSON: %v (%s)", path, err, rec.Body.String())
		}
		if payload["error"] != "接口不存在" {
			t.Fatalf("authenticated %s error: got %v, want 接口不存在", path, payload["error"])
		}
	}
}

func TestPhase90A_NotificationTemplatesFlatAndAligned(t *testing.T) {
	s, db := setupTestServerForNewFeatures(t)
	if err := db.AutoMigrate(&database.NotificationChannel{}); err != nil {
		t.Fatalf("migrate notification_channels failed: %v", err)
	}

	// Fetch /api/notifications/channels to get authoritative current event types.
	recCh := httptest.NewRecorder()
	s.handleListNotificationChannels(recCh, httptest.NewRequest(http.MethodGet, "/api/notifications/channels", nil))
	if recCh.Code != http.StatusOK {
		t.Fatalf("channels status: got %d, want 200 (body=%s)", recCh.Code, recCh.Body.String())
	}
	var chResp struct {
		EventTypes []notify.EventTypeInfo `json:"event_types"`
	}
	if err := json.Unmarshal(recCh.Body.Bytes(), &chResp); err != nil {
		t.Fatalf("decode channels response failed: %v", err)
	}
	if len(chResp.EventTypes) != 7 {
		t.Fatalf("expected 7 current event types, got %d", len(chResp.EventTypes))
	}

	// Fetch /api/notifications/templates and verify flat JSON + aligned defaults.
	recTmpl := httptest.NewRecorder()
	s.handleListNotificationTemplates(recTmpl, httptest.NewRequest(http.MethodGet, "/api/notifications/templates", nil))
	if recTmpl.Code != http.StatusOK {
		t.Fatalf("templates status: got %d, want 200 (body=%s)", recTmpl.Code, recTmpl.Body.String())
	}

	var raw map[string]any
	if err := json.Unmarshal(recTmpl.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode templates raw JSON failed: %v", err)
	}
	if _, hasCode := raw["code"]; hasCode {
		t.Fatalf("templates response should be flat JSON without 'code' wrapper: %s", recTmpl.Body.String())
	}
	if _, hasData := raw["data"]; hasData {
		t.Fatalf("templates response should be flat JSON without 'data' wrapper: %s", recTmpl.Body.String())
	}

	var tmplResp struct {
		Defaults       map[string]string      `json:"defaults"`
		Custom         map[string]any         `json:"custom"`
		Items          []map[string]any       `json:"items"`
		EventTypes     []notify.EventTypeInfo `json:"event_types"`
		LegacyDefaults map[string]string      `json:"legacy_defaults"`
	}
	if err := json.Unmarshal(recTmpl.Body.Bytes(), &tmplResp); err != nil {
		t.Fatalf("decode templates structured JSON failed: %v", err)
	}
	if len(tmplResp.Defaults) != len(chResp.EventTypes) {
		t.Fatalf("defaults count mismatch: got %d, want %d", len(tmplResp.Defaults), len(chResp.EventTypes))
	}
	for _, ev := range chResp.EventTypes {
		if strings.TrimSpace(tmplResp.Defaults[ev.Type]) == "" {
			t.Fatalf("missing default template for current event %q", ev.Type)
		}
	}
	if len(tmplResp.EventTypes) != len(chResp.EventTypes) {
		t.Fatalf("event_types count mismatch: got %d, want %d", len(tmplResp.EventTypes), len(chResp.EventTypes))
	}
	if len(tmplResp.LegacyDefaults) == 0 {
		t.Fatalf("expected legacy_defaults to remain available for compatibility")
	}
}
