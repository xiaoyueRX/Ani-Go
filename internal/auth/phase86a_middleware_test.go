package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase86A_AuthMiddleware401JSONContentType(t *testing.T) {
	if err := InitSecret(); err != nil {
		t.Fatalf("InitSecret: %v", err)
	}
	db := setupAuthTestDB(t)
	if err := db.Create(&database.User{
		Username:     "admin",
		PasswordHash: "hash",
		TokenVersion: 2,
	}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	staleToken, err := GenerateToken("admin", 1)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	handler := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name       string
		authHeader string
	}{
		{name: "missing_header", authHeader: ""},
		{name: "malformed_scheme", authHeader: "Basic dXNlcjpwYXNz"},
		{name: "invalid_jwt", authHeader: "Bearer not-a-valid-jwt"},
		{name: "stale_token_version", authHeader: "Bearer " + staleToken},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			ct := rec.Header().Get("Content-Type")
			if !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("Content-Type = %q, want application/json", ct)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("response body is not valid JSON (%q): %v", rec.Body.String(), err)
			}
			if strings.TrimSpace(body["error"]) == "" {
				t.Fatalf("expected non-empty error field in JSON body, got %+v", body)
			}
		})
	}
}
