package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase51_MeAndStallTimeoutAndDecodeBranches(t *testing.T) {
	setupTestDB(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("Authorization", "Bearer invalid-token")
	handleMe(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid token, got %d", rec.Code)
	}

	tok, err := auth.GenerateToken("ghost_user", 1)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	handleMe(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing user, got %d", rec.Code)
	}

	hash, err := auth.HashPassword("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.User{Username: "phase51admin", PasswordHash: hash, TokenVersion: 2}).Error; err != nil {
		t.Fatal(err)
	}
	tok2, err := auth.GenerateToken("phase51admin", 2)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+tok2)
	handleMe(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "phase51admin") {
		t.Fatalf("expected 200 with username, got %d %s", rec.Code, rec.Body.String())
	}

	if d := getStallTimeout(); d != 24*time.Hour {
		t.Fatalf("expected default 24h, got %v", d)
	}
	if d := getStallTimeout(database.Subscription{StallTimeoutHours: 6}); d != 6*time.Hour {
		t.Fatalf("expected 6h sub override, got %v", d)
	}
	if err := database.DB.Create(&database.Setting{Key: "stall_timeout_hours", Value: "12"}).Error; err != nil {
		t.Fatal(err)
	}
	if d := getStallTimeout(); d != 12*time.Hour {
		t.Fatalf("expected 12h setting override, got %v", d)
	}

	type samplePayload struct {
		Name string `json:"name"`
	}
	var out samplePayload
	if err := decodeStrictOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader("")), &out); err != nil {
		t.Fatalf("expected empty body ok, got %v", err)
	}
	if err := decodeStrictOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ok"}`)), &out); err != nil || out.Name != "ok" {
		t.Fatalf("expected valid json ok, got %v %+v", err, out)
	}
	if err := decodeStrictOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"unknown":1}`)), &out); err == nil {
		t.Fatal("expected unknown field error")
	}
	if err := decodeStrictOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"a"}{"name":"b"}`)), &out); err == nil {
		t.Fatal("expected trailing JSON error")
	}
}
