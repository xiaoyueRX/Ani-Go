package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

func TestPhase46C_MediaSyncHandlers_GuardsAndValidation(t *testing.T) {
	origDB := database.DB
	defer func() { database.DB = origDB }()

	s := &Server{}

	// 1. Nil DB returns 503 for all three endpoints
	database.DB = nil
	for name, h := range map[string]http.HandlerFunc{
		"test":    s.handleTestMediaSyncConnection,
		"run":     s.handleRunMediaSync,
		"history": s.handleListMediaSyncHistory,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/mediasync/"+name, nil)
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: expected 503 with nil DB, got %d", name, rec.Code)
		}
	}

	// Initialize isolated SQLite DB
	if err := database.Init(filepath.Join(t.TempDir(), "api46c.db")); err != nil {
		t.Fatal(err)
	}

	// 2. handleTestMediaSyncConnection: malformed JSON returns 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/mediasync/test", bytes.NewBufferString("{bad"))
	recBad := httptest.NewRecorder()
	s.handleTestMediaSyncConnection(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad json, got %d", recBad.Code)
	}

	// 3. handleRunMediaSync: concurrent flag returns 409
	s.mediaSyncRunning.Store(true)
	reqConflict := httptest.NewRequest(http.MethodPost, "/api/mediasync/run", nil)
	recConflict := httptest.NewRecorder()
	s.handleRunMediaSync(recConflict, reqConflict)
	s.mediaSyncRunning.Store(false)
	if recConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 when mediaSyncRunning=true, got %d", recConflict.Code)
	}

	// 4. handleListMediaSyncHistory: invalid limit returns 400, valid limit returns 200
	for _, raw := range []string{"0", "201", "abc"} {
		req := httptest.NewRequest(http.MethodGet, "/api/mediasync/history?limit="+raw, nil)
		rec := httptest.NewRecorder()
		s.handleListMediaSyncHistory(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("limit=%s: expected 400, got %d", raw, rec.Code)
		}
	}
	reqHist := httptest.NewRequest(http.MethodGet, "/api/mediasync/history?limit=10", nil)
	recHist := httptest.NewRecorder()
	s.handleListMediaSyncHistory(recHist, reqHist)
	if recHist.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid history limit, got %d", recHist.Code)
	}
}

func TestPhase46C_WithCloud115_UnavailableManager(t *testing.T) {
	s := &Server{}
	called := false
	h := s.withCloud115(func(w http.ResponseWriter, r *http.Request, _ cloud115Tasks, _ plugin.PluginContext) {
		called = true
	})
	req := httptest.NewRequest(http.MethodGet, "/api/cloud115/tasks", nil)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusServiceUnavailable || called {
		t.Fatalf("expected 503 and not called, code=%d called=%v", rec.Code, called)
	}
}
