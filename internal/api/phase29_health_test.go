package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
)

func TestPhase29PublicHealthEndpoints(t *testing.T) {
	if err := auth.InitSecret(); err != nil {
		t.Fatalf("InitSecret: %v", err)
	}
	s := &Server{}
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	handler := auth.AuthMiddleware(mux)

	for _, path := range []string{"/api/health", "/api/v1/health"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected %s to return HTTP 200 without auth, got %d (body=%s)", path, w.Code, w.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatalf("invalid JSON from %s: %v", path, err)
		}
		if payload["status"] != "ok" {
			t.Fatalf("expected status=ok from %s, got %+v", path, payload)
		}
	}
}
