package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

func newPhase88ABackupManager(t *testing.T) *backup.BackupManager {
	t.Helper()
	cfg := &config.Config{}
	cfg.Scheduler.BackupPath = t.TempDir()
	return backup.NewBackupManager(cfg)
}

func TestPhase88A_HandleDownloadBackupJSONErrors(t *testing.T) {
	t.Run("backup manager nil returns 503 JSON", func(t *testing.T) {
		s := &Server{}
		req := httptest.NewRequest(http.MethodGet, "/api/backup/download/missing.json", nil)
		req.SetPathValue("name", "missing.json")
		rec := httptest.NewRecorder()

		s.handleDownloadBackup(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503, got %d body=%s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("expected JSON Content-Type, got %q", ct)
		}
		var resp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("expected valid JSON body, got %q err=%v", rec.Body.String(), err)
		}
		if resp.Error == "" {
			t.Fatalf("expected non-empty error field")
		}
	})

	t.Run("empty name returns 400 JSON", func(t *testing.T) {
		s := &Server{backupManager: newPhase88ABackupManager(t)}
		req := httptest.NewRequest(http.MethodGet, "/api/backup/download/", nil)
		rec := httptest.NewRecorder()

		s.handleDownloadBackup(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d body=%s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("expected JSON Content-Type, got %q", ct)
		}
		var resp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("expected valid JSON body, got %q err=%v", rec.Body.String(), err)
		}
		if resp.Error == "" {
			t.Fatalf("expected non-empty error field")
		}
	})

	t.Run("missing file returns 404 JSON", func(t *testing.T) {
		s := &Server{backupManager: newPhase88ABackupManager(t)}
		req := httptest.NewRequest(http.MethodGet, "/api/backup/download/does_not_exist.json", nil)
		req.SetPathValue("name", "does_not_exist.json")
		rec := httptest.NewRecorder()

		s.handleDownloadBackup(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d body=%s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("expected JSON Content-Type, got %q", ct)
		}
		var resp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("expected valid JSON body, got %q err=%v", rec.Body.String(), err)
		}
		if resp.Error == "" {
			t.Fatalf("expected non-empty error field")
		}
	})
}

func TestPhase88A_HandleCreateBackupEmptyBodyEOF(t *testing.T) {
	setupTestDB(t)
	s := &Server{backupManager: newPhase88ABackupManager(t)}

	t.Run("empty body EOF succeeds", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/backup/create", strings.NewReader(""))
		rec := httptest.NewRecorder()

		s.handleCreateBackup(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on empty body EOF, got %d body=%s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("expected JSON Content-Type, got %q", ct)
		}
	})

	t.Run("nil body succeeds", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/backup/create", nil)
		req.Body = nil
		rec := httptest.NewRecorder()

		s.handleCreateBackup(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on nil body, got %d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("invalid JSON returns 400 JSON", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/backup/create", strings.NewReader("{invalid"))
		rec := httptest.NewRecorder()

		s.handleCreateBackup(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 on invalid JSON, got %d body=%s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("expected JSON Content-Type, got %q", ct)
		}
		var resp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("expected valid JSON body, got %q err=%v", rec.Body.String(), err)
		}
		if resp.Error == "" {
			t.Fatalf("expected non-empty error field")
		}
	})
}

func TestPhase88A_ResolveLiveBGMProviderClearsToken(t *testing.T) {
	setupTestDB(t)
	provider := metadata.NewBGMTVProvider("stale-token-123", []string{"api.bgm.tv"})
	s := &Server{md: provider}

	// 1. Seed non-empty token in DB and verify sync
	if err := database.DB.Save(&database.Setting{Key: "BGMTV_USER_TOKEN", Value: "fresh-token-456"}).Error; err != nil {
		t.Fatalf("seed token: %v", err)
	}
	if p := s.resolveLiveBGMProvider(""); !p.HasUserToken() {
		t.Fatalf("expected provider to have token after syncing non-empty DB value")
	}

	// 2. Clear token in DB and verify in-memory token is cleared immediately
	if err := database.DB.Save(&database.Setting{Key: "BGMTV_USER_TOKEN", Value: ""}).Error; err != nil {
		t.Fatalf("clear token: %v", err)
	}
	if p := s.resolveLiveBGMProvider(""); p.HasUserToken() {
		t.Fatalf("expected provider token to be cleared when DB value is empty")
	}

	// 3. Concurrent calls under -race should stay safe
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := s.resolveLiveBGMProvider("")
			_ = p.HasUserToken()
		}(i)
	}
	wg.Wait()
}
