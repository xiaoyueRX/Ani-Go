package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func setupPhase86ADB(t *testing.T) {
	t.Helper()
	prev := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "phase86a.db")); err != nil {
		t.Fatalf("database.Init: %v", err)
	}
	t.Cleanup(func() {
		if database.DB != nil {
			if pool, err := database.DB.DB(); err == nil {
				_ = pool.Close()
			}
		}
		database.DB = prev
	})
}

func TestPhase86A_CustomRegexNeverReturnsNullCompiled(t *testing.T) {
	setupPhase86ADB(t)
	parser.ClearCustomRegexSlots()
	t.Cleanup(parser.ClearCustomRegexSlots)

	srv := &Server{}

	// GET /api/settings/custom-regex
	recGet := httptest.NewRecorder()
	srv.handleGetCustomRegex(recGet, httptest.NewRequest(http.MethodGet, "/api/settings/custom-regex", nil))
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET custom-regex status = %d, want 200", recGet.Code)
	}
	bodyGet := recGet.Body.String()
	if strings.Contains(bodyGet, `"compiled":null`) || strings.Contains(bodyGet, `"patterns":null`) {
		t.Fatalf("GET custom-regex serialized null array: %s", bodyGet)
	}
	var payloadGet struct {
		Patterns []string `json:"patterns"`
		Compiled []string `json:"compiled"`
	}
	if err := json.Unmarshal(recGet.Body.Bytes(), &payloadGet); err != nil {
		t.Fatalf("unmarshal GET custom-regex: %v", err)
	}
	if payloadGet.Compiled == nil || len(payloadGet.Compiled) != 0 {
		t.Fatalf("expected non-nil empty compiled slice, got %#v", payloadGet.Compiled)
	}
	if payloadGet.Patterns == nil || len(payloadGet.Patterns) != 10 {
		t.Fatalf("expected 10-element patterns slice, got %#v", payloadGet.Patterns)
	}

	// POST /api/settings/custom-regex/reload
	recReload := httptest.NewRecorder()
	srv.handleReloadCustomRegex(recReload, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/reload", nil))
	if recReload.Code != http.StatusOK {
		t.Fatalf("POST custom-regex/reload status = %d, want 200", recReload.Code)
	}
	if strings.Contains(recReload.Body.String(), `"compiled":null`) {
		t.Fatalf("POST custom-regex/reload serialized null compiled: %s", recReload.Body.String())
	}
}

func TestPhase86A_CacheStatsReflectsParserHits(t *testing.T) {
	setupPhase86ADB(t)
	parser.ClearCustomRegexSlots()
	parser.ResetCacheStats()
	t.Cleanup(func() {
		parser.ClearCustomRegexSlots()
		parser.ResetCacheStats()
	})

	title := "[LoliHouse] Sousou no Frieren - 28 [WebRip 1080p HEVC-10bit AAC].mkv"
	_ = source.ParseMikanTitle(title)
	_ = source.ParseMikanTitle(title)
	_ = source.ParseMikanTitle(title)

	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handleGetCacheStats(rec, httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("cache-stats status = %d, want 200", rec.Code)
	}
	var resp SystemCacheStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal cache-stats: %v", err)
	}
	if resp.Parser.Hits < 2 {
		t.Fatalf("expected parser.hits >= 2, got %+v", resp.Parser)
	}
	if resp.Parser.HitRate <= 0 {
		t.Fatalf("expected parser.hit_rate > 0, got %+v", resp.Parser)
	}
	if resp.Parser.EntryCount < 1 {
		t.Fatalf("expected parser.entry_count >= 1, got %+v", resp.Parser)
	}
}
