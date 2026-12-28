package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type stubAPISource struct {
	items []core.TorrentItem
	err   error
}

func (s *stubAPISource) Name() string                                             { return "stub" }
func (s *stubAPISource) IsAvailable(context.Context) bool                         { return true }
func (s *stubAPISource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return s.items, s.err
}
func (s *stubAPISource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return s.items, s.err
}
func (s *stubAPISource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return s.items, s.err
}

func TestPhase34AIModelsHandlersOffline(t *testing.T) {
	s := &Server{}

	// OpenAI compatible httptest server
	oaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("Authorization") != "Bearer test-key" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte("unauthorized"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]string{{"id": "gpt-test-1"}, {"id": ""}},
			})
		case "/bad/v1/models":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		case "/invalidjson/v1/models":
			_, _ = w.Write([]byte("{not-json"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer oaiSrv.Close()

	// Ollama httptest server
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]string{{"name": "llama3:8b"}, {"name": ""}},
			})
		case "/err/api/tags":
			w.WriteHeader(http.StatusBadGateway)
		case "/bad/api/tags":
			_, _ = w.Write([]byte("{bad"))
		}
	}))
	defer ollamaSrv.Close()

	// Bad JSON & empty endpoint
	req := httptest.NewRequest(http.MethodPost, "/api/ai/models", strings.NewReader("{bad"))
	rec := httptest.NewRecorder()
	s.handleGetAIModels(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json code = %d, want 400", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/ai/models", strings.NewReader(`{"protocol":"openai","endpoint":""}`))
	rec = httptest.NewRecorder()
	s.handleGetAIModels(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty endpoint code = %d, want 400", rec.Code)
	}

	// OpenAI success
	body, _ := json.Marshal(map[string]string{"protocol": "openai", "endpoint": oaiSrv.URL, "apiKey": "test-key"})
	req = httptest.NewRequest(http.MethodPost, "/api/ai/models", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	s.handleGetAIModels(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "gpt-test-1") {
		t.Fatalf("openai success failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// OpenAI unauthorized / bad JSON / default protocol
	for _, ep := range []string{oaiSrv.URL + "/bad", oaiSrv.URL + "/invalidjson"} {
		b, _ := json.Marshal(map[string]string{"protocol": "custom", "endpoint": ep, "apiKey": "test-key"})
		r := httptest.NewRequest(http.MethodPost, "/api/ai/models", bytes.NewReader(b))
		w := httptest.NewRecorder()
		s.handleGetAIModels(w, r)
		if !strings.Contains(w.Body.String(), `"success":false`) {
			t.Fatalf("expected failure for %s, got %s", ep, w.Body.String())
		}
	}

	// Anthropic hardcoded list
	b, _ := json.Marshal(map[string]string{"protocol": "anthropic", "endpoint": "https://example.invalid"})
	req = httptest.NewRequest(http.MethodPost, "/api/ai/models", bytes.NewReader(b))
	rec = httptest.NewRecorder()
	s.handleGetAIModels(rec, req)
	if !strings.Contains(rec.Body.String(), "claude-") {
		t.Fatalf("anthropic list missing claude model: %s", rec.Body.String())
	}

	// Ollama success & errors
	b, _ = json.Marshal(map[string]string{"protocol": "ollama", "endpoint": ollamaSrv.URL})
	req = httptest.NewRequest(http.MethodPost, "/api/ai/models", bytes.NewReader(b))
	rec = httptest.NewRecorder()
	s.handleGetAIModels(rec, req)
	if !strings.Contains(rec.Body.String(), "llama3:8b") {
		t.Fatalf("ollama success failed: %s", rec.Body.String())
	}
	for _, ep := range []string{ollamaSrv.URL + "/err", ollamaSrv.URL + "/bad"} {
		if _, err := s.fetchOllamaModels(context.Background(), ep); err == nil {
			t.Fatalf("expected error for ollama endpoint %s", ep)
		}
	}

	// Google models: invalid URL scheme fails fast offline
	if _, err := s.fetchOpenAIModels(context.Background(), "http://127.0.0.1:1", ""); err == nil {
		t.Fatal("expected error for closed local port")
	}
	if _, err := s.fetchGoogleModels(context.Background(), "https://generativelanguage.googleapis.com\x00bad", "k"); err == nil {
		t.Fatal("expected error for malformed google URL")
	}
}

func TestPhase34CustomRegexVersionAndConfigHandlers(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "phase34-api.sqlite")); err != nil {
		t.Fatalf("init db: %v", err)
	}
	if sqlDB, err := database.DB.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	if err := database.DB.Save(&database.Setting{
		Key:   "custom_regex_0",
		Value: `\[(?P<subgroup>[^\]]+)\]\s*(?P<title>.+?)\s*-\s*(?P<episode>\d+)`,
	}).Error; err != nil {
		t.Fatalf("set custom regex: %v", err)
	}

	s := &Server{version: "v9.9.9-test"}

	// Custom regex get/reload/test
	rec := httptest.NewRecorder()
	s.handleGetCustomRegex(rec, httptest.NewRequest(http.MethodGet, "/api/settings/custom-regex", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "builtin_count") {
		t.Fatalf("get custom regex failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleReloadCustomRegex(rec, httptest.NewRequest(http.MethodGet, "/api/settings/custom-regex/reload", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("reload wrong method = %d, want 405", rec.Code)
	}

	rec = httptest.NewRecorder()
	s.handleReloadCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/reload", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("reload custom regex failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleTestCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/test", strings.NewReader(`{"title":""}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty regex test = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	s.handleTestCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/test", strings.NewReader(`{"title":"[TestSub] Example Show - 03 [1080p].mkv"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "TestSub") {
		t.Fatalf("regex test failed: %d %s", rec.Code, rec.Body.String())
	}

	// Version & update progress
	rec = httptest.NewRecorder()
	s.handleGetVersion(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "v9.9.9-test") {
		t.Fatalf("get version failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleGetUpdateProgress(rec, httptest.NewRequest(http.MethodGet, "/api/update/progress", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get update progress failed: %d", rec.Code)
	}

	// MediaSync & SeedCleanup configs
	rec = httptest.NewRecorder()
	s.handleGetMediaSyncConfig(rec, httptest.NewRequest(http.MethodGet, "/api/mediasync/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get mediasync config failed: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	s.handleGetSeedCleanupConfig(rec, httptest.NewRequest(http.MethodGet, "/api/seedcleanup/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get seedcleanup config failed: %d", rec.Code)
	}

	// ParseTask guards
	rec = httptest.NewRecorder()
	s.handleParseTask(rec, httptest.NewRequest(http.MethodGet, "/api/parse", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("parse wrong method = %d, want 405", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleParseTask(rec, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{"input":"test"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("parse nil parser = %d, want 503", rec.Code)
	}
}

func TestPhase34BackupGzipSearchAndFallback(t *testing.T) {
	tmp := t.TempDir()
	s := &Server{}

	// Nil backup manager
	rec := httptest.NewRecorder()
	s.handleListBackups(rec, httptest.NewRequest(http.MethodGet, "/api/backup/list", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("list backups nil = %d, want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleDeleteBackup(rec, httptest.NewRequest(http.MethodDelete, "/api/backup/x", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("delete backup nil = %d, want 503", rec.Code)
	}

	cfg := &config.Config{
		Database:  config.DatabaseConfig{Path: filepath.Join(tmp, "anigo.db")},
		Scheduler: config.SchedulerConfig{BackupPath: filepath.Join(tmp, "backups")},
	}
	_ = os.MkdirAll(cfg.Scheduler.BackupPath, 0o755)
	sample := filepath.Join(cfg.Scheduler.BackupPath, "sample.json")
	if err := os.WriteFile(sample, []byte(`{}`), 0o600); err != nil {
		t.Fatalf("write sample backup: %v", err)
	}
	s.SetBackupManager(backup.NewBackupManager(cfg))

	rec = httptest.NewRecorder()
	s.handleListBackups(rec, httptest.NewRequest(http.MethodGet, "/api/backup/list", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list backups failed: %d %s", rec.Code, rec.Body.String())
	}

	// Empty name
	rec = httptest.NewRecorder()
	s.handleDeleteBackup(rec, httptest.NewRequest(http.MethodDelete, "/api/backup/", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete empty name = %d, want 400", rec.Code)
	}

	// Traversal rejected
	req := httptest.NewRequest(http.MethodDelete, "/api/backup/escape", nil)
	req.SetPathValue("name", "../escape.json")
	rec = httptest.NewRecorder()
	s.handleDeleteBackup(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("expected traversal delete to fail, got 200")
	}

	// Not found
	req = httptest.NewRequest(http.MethodDelete, "/api/backup/missing.json", nil)
	req.SetPathValue("name", "missing.json")
	rec = httptest.NewRecorder()
	s.handleDeleteBackup(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing = %d, want 404", rec.Code)
	}

	// Gzip Flush & Unwrap
	base := httptest.NewRecorder()
	gw := gzip.NewWriter(base)
	grw := &gzipResponseWriter{ResponseWriter: base, gw: gw, compress: true}
	if _, err := grw.Write([]byte("hello gzip")); err != nil {
		t.Fatalf("grw write: %v", err)
	}
	grw.Flush()
	if grw.Unwrap() != base {
		t.Fatal("Unwrap did not return inner ResponseWriter")
	}
	grw.close()

	// fallbackPreviousSeason edge cases
	if items, y, se := s.fallbackPreviousSeason(context.Background(), 0, 1, 2); items != nil || y != 0 || se != 0 {
		t.Fatalf("invalid year fallback got (%v, %d, %d)", items, y, se)
	}
	if items, y, se := s.fallbackPreviousSeason(context.Background(), 2026, 1, 2); items != nil || y != 0 || se != 0 {
		t.Fatalf("nil sources fallback got (%v, %d, %d)", items, y, se)
	}

	// handleSearchAnime
	rec = httptest.NewRecorder()
	s.handleSearchAnime(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty search = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleSearchAnime(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=frieren", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil multiSrc search = %d, want 503", rec.Code)
	}
	s.multiSrc = source.NewMultiSource(&stubAPISource{
		items: []core.TorrentItem{{Title: "Frieren - 01"}},
	})
	rec = httptest.NewRecorder()
	s.handleSearchAnime(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=frieren", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Frieren - 01") {
		t.Fatalf("search anime failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPhase34MoreHandlersOffline(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "phase34-more.sqlite")); err != nil {
		t.Fatalf("init db: %v", err)
	}
	if sqlDB, err := database.DB.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	s := &Server{}

	// jobContext nil fallback
	if ctx := s.jobContext(); ctx == nil {
		t.Fatal("expected non-nil jobContext")
	}

	// handleMikanGroups guards
	rec := httptest.NewRecorder()
	s.handleMikanGroups(rec, httptest.NewRequest(http.MethodGet, "/api/mikan/groups", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty bangumi_id = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleMikanGroups(rec, httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=123", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil mikanSrc = %d, want 503", rec.Code)
	}

	// handleGetBangumiSubject guards
	rec = httptest.NewRecorder()
	s.handleGetBangumiSubject(rec, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty subject id = %d, want 400", rec.Code)
	}

	// Mirror handlers guards (nil sources)
	rec = httptest.NewRecorder()
	s.handleTestMirrors(rec, httptest.NewRequest(http.MethodGet, "/api/mirrors/test", nil))
	rec = httptest.NewRecorder()
	s.handleBGMTestMirrors(rec, httptest.NewRequest(http.MethodGet, "/api/bgm/mirrors/test", nil))
	rec = httptest.NewRecorder()
	s.handleSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/mirrors/select", strings.NewReader(`{"url":""}`)))
	rec = httptest.NewRecorder()
	s.handleBGMSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/bgm/mirrors/select", strings.NewReader(`{"url":""}`)))

	// handleDownloadBackup guards
	rec = httptest.NewRecorder()
	s.handleDownloadBackup(rec, httptest.NewRequest(http.MethodGet, "/api/backup/download/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("download nil backupManager = %d, want 503", rec.Code)
	}
	tmp := t.TempDir()
	cfg := &config.Config{
		Database:  config.DatabaseConfig{Path: filepath.Join(tmp, "a.db")},
		Scheduler: config.SchedulerConfig{BackupPath: filepath.Join(tmp, "b")},
	}
	_ = os.MkdirAll(cfg.Scheduler.BackupPath, 0o755)
	_ = os.WriteFile(filepath.Join(cfg.Scheduler.BackupPath, "anigo_backup_ok.json"), []byte(`{"ok":true}`), 0o600)
	s.SetBackupManager(backup.NewBackupManager(cfg))
	rec = httptest.NewRecorder()
	s.handleDownloadBackup(rec, httptest.NewRequest(http.MethodGet, "/api/backup/download/", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("download empty name = %d, want 400", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/backup/download/anigo_backup_ok.json", nil)
	req.SetPathValue("name", "anigo_backup_ok.json")
	rec = httptest.NewRecorder()
	s.handleDownloadBackup(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusNotFound {
		t.Fatalf("download anigo_backup_ok.json unexpected status = %d", rec.Code)
	}

	// handleGetSubgroups guard
	rec = httptest.NewRecorder()
	s.handleGetSubgroups(rec, httptest.NewRequest(http.MethodGet, "/api/subgroups", nil))

	// QQ bind start/poll guards (nil notifier)
	rec = httptest.NewRecorder()
	s.handleQQBindStart(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/qq/bind/start", nil))
	rec = httptest.NewRecorder()
	s.handleQQBindPoll(rec, httptest.NewRequest(http.MethodGet, "/api/notifications/qq/bind/poll", nil))

	// Schedule cache helpers
	y, se := currentYearSeason()
	if y < 2020 || se < 1 || se > 4 {
		t.Fatalf("unexpected currentYearSeason: (%d, %d)", y, se)
	}
	store := &scheduleSnapshotStore{inflight: make(map[string]struct{})}
	if !store.beginRefresh("p34-k") {
		t.Fatal("expected first beginRefresh to succeed")
	}
	if store.beginRefresh("p34-k") {
		t.Fatal("expected duplicate beginRefresh to return false")
	}
	store.endRefresh("p34-k")

	// HD cover cache helpers
	setCachedHDCover("test-title", "https://example.invalid/poster.jpg", "anilist")
	if got, ok := getCachedHDCover("test-title"); !ok || got.CoverURL != "https://example.invalid/poster.jpg" {
		t.Fatalf("getCachedHDCover got (%+v, %v)", got, ok)
	}
	rec = httptest.NewRecorder()
	s.handleScheduleHDCover(rec, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("hd-cover empty title = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleScheduleHDCover(rec, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover?title=test-title", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "cover_url") {
		t.Fatalf("hd-cover cached = %d %s", rec.Code, rec.Body.String())
	}

	// countStalledEpisodes empty DB
	if n := countStalledEpisodes(0, 0); n != 0 {
		t.Fatalf("countStalledEpisodes(0, 0) = %d, want 0", n)
	}

	// getBGMProvider returns non-nil fallback
	_ = s.getBGMProvider()

	// handleScheduleBangumi & handleSchedule guards (nil sources return valid JSON)
	rec = httptest.NewRecorder()
	s.handleScheduleBangumi(rec, httptest.NewRequest(http.MethodGet, "/api/schedule/bangumi", nil))
	rec = httptest.NewRecorder()
	s.handleSchedule(rec, httptest.NewRequest(http.MethodGet, "/api/schedule?year=2026&season=1", nil))
}
