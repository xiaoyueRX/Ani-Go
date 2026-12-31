package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type p74APISource struct {
	name  string
	items []core.TorrentItem
	err   error
}

func (s *p74APISource) Name() string { return s.name }
func (s *p74APISource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p74APISource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return s.items, s.err
}
func (s *p74APISource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p74APISource) IsAvailable(context.Context) bool { return true }

func TestPhase74A_CustomRegexValidationAndReload(t *testing.T) {
	setupTestDB(t)
	defer func() { _ = source.SetCustomRegexPatterns(nil) }()

	srv := &Server{}

	// 1. Invalid regex via PUT /api/settings -> 400 and NOT written to DB.
	body := `{"settings":{"custom_regex_2":"[unclosed"}}`
	rec := httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid regex, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "槽位 2") {
		t.Fatalf("expected error to mention slot 2, got %s", rec.Body.String())
	}
	var row database.Setting
	if err := database.DB.Where("key = ?", "custom_regex_2").First(&row).Error; err == nil {
		t.Fatalf("invalid regex must not be saved to DB, got %q", row.Value)
	}

	// 2. Missing capture group via PUT /api/settings -> 400.
	body = `{"settings":{"custom_regex_4":"EP\\d+"}}`
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for regex without capture group, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "槽位 4") {
		t.Fatalf("expected error to mention slot 4, got %s", rec.Body.String())
	}

	// 3. Reload when DB already has an invalid regex -> 400.
	if err := database.DB.Create(&database.Setting{Key: "custom_regex_1", Value: "(unclosed"}).Error; err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	srv.handleReloadCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/reload", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on reload error, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "槽位 1") {
		t.Fatalf("expected reload error to mention slot 1, got %s", rec.Body.String())
	}
}

func TestPhase74A_UpdateSettingsHotReloadsMikanDomain(t *testing.T) {
	setupTestDB(t)

	mikan := source.NewMikanSource("mikanani.me", "", []string{"mikanani.me", "mikanime.tv"})
	srv := &Server{mikanSrc: mikan}

	body := `{"settings":{"MIKAN_DOMAIN":" mikanime.tv "}}`
	rec := httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := mikan.GetDomain(); got != "mikanime.tv" {
		t.Fatalf("expected runtime MikanSource domain mikanime.tv, got %q", got)
	}
}

func TestPhase74A_SearchAnimeSourceWarningsHeader(t *testing.T) {
	ms := source.NewMultiSource(
		&p74APISource{name: "OK", items: []core.TorrentItem{{Title: "Ep 01", URL: "magnet:?xt=urn:btih:ok"}}},
		&p74APISource{name: "Cool", err: source.ErrSourceInCooldown},
		&p74APISource{name: "Bad", err: errors.New("上游超时")},
	)
	srv := &Server{multiSrc: ms}

	rec := httptest.NewRecorder()
	srv.handleSearchAnime(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=Ep", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var items []core.TorrentItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("expected JSON array body, got error %v: %s", err, rec.Body.String())
	}
	if len(items) != 1 || items[0].Title != "Ep 01" {
		t.Fatalf("unexpected items: %+v", items)
	}

	hdr := rec.Header().Get("X-Source-Warnings")
	if hdr == "" {
		t.Fatal("expected X-Source-Warnings header")
	}
	for i := 0; i < len(hdr); i++ {
		if hdr[i] >= 0x80 || hdr[i] < 0x20 || hdr[i] == 0x7f {
			t.Fatalf("X-Source-Warnings header must be pure printable ASCII, got byte %#x in %q", hdr[i], hdr)
		}
	}
	var warnings []source.SourceWarning
	if err := json.Unmarshal([]byte(hdr), &warnings); err != nil {
		t.Fatalf("X-Source-Warnings must be valid JSON: %v (%q)", err, hdr)
	}
	if len(warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %+v", warnings)
	}
	byName := map[string]source.SourceWarning{}
	for _, w := range warnings {
		byName[w.Source] = w
	}
	if byName["Cool"].Status != "cooldown" {
		t.Fatalf("expected cooldown for Cool, got %+v", byName["Cool"])
	}
	if byName["Bad"].Status != "error" || !strings.Contains(byName["Bad"].Error, "上游超时") {
		t.Fatalf("expected decoded non-ASCII error for Bad, got %+v", byName["Bad"])
	}
}

func TestPhase74A_GetLogsTruncatedFlag(t *testing.T) {
	dir := t.TempDir()

	// Missing file -> total=0, truncated=false
	rec := httptest.NewRecorder()
	(&Server{logPath: filepath.Join(dir, "missing.log")}).handleGetLogs(rec, httptest.NewRequest(http.MethodGet, "/api/logs?lines=10", nil))
	var res struct {
		Lines     []string `json:"lines"`
		Total     int      `json:"total"`
		Truncated bool     `json:"truncated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Total != 0 || res.Truncated {
		t.Fatalf("missing file expected total=0 truncated=false, got %+v", res)
	}

	// Small file -> truncated=false, total equals exact line count
	smallPath := filepath.Join(dir, "small.log")
	if err := os.WriteFile(smallPath, []byte("a\nb\nc\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	(&Server{logPath: smallPath}).handleGetLogs(rec, httptest.NewRequest(http.MethodGet, "/api/logs?lines=10", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || res.Truncated || len(res.Lines) != 3 {
		t.Fatalf("small file expected total=3 truncated=false, got %+v", res)
	}

	// Multi-chunk file (>4KB) with small limit -> truncated=true
	var lines []string
	for i := 0; i < 300; i++ {
		lines = append(lines, fmt.Sprintf("line-%03d-%s", i, strings.Repeat("x", 30)))
	}
	largePath := filepath.Join(dir, "large.log")
	if err := os.WriteFile(largePath, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	(&Server{logPath: largePath}).handleGetLogs(rec, httptest.NewRequest(http.MethodGet, "/api/logs?lines=5", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || len(res.Lines) != 5 || res.Total < len(res.Lines) {
		t.Fatalf("large file expected truncated=true len=5, got truncated=%v len=%d total=%d", res.Truncated, len(res.Lines), res.Total)
	}
}

func TestPhase74A_LoadCloud115StrmConfigSafeFallback(t *testing.T) {
	setupTestDB(t)

	// Invalid JSON -> safe default (Enabled=false)
	if err := database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: "{bad-json"}).Error; err != nil {
		t.Fatal(err)
	}
	got := loadCloud115StrmConfig()
	if got.Enabled || got.AutoExport || got.Preset != cloud115.StrmPresetOpenList {
		t.Fatalf("expected safe default config on invalid JSON, got %+v", got)
	}

	// Fails NormalizeAndValidateStrmConfig (Enabled=true without BasePrefix) -> safe default (Enabled=false)
	invalidCfg := `{"enabled":true,"preset":"openlist","base_prefix":""}`
	if err := database.DB.Model(&database.Setting{}).Where("key = ?", cloud115.SettingKeyStrmConfig).Update("value", invalidCfg).Error; err != nil {
		t.Fatal(err)
	}
	got = loadCloud115StrmConfig()
	if got.Enabled {
		t.Fatalf("invalid config must not pass through enabled=true, got %+v", got)
	}
}
