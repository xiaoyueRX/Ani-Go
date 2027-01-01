package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

func TestPhase90B_CacheStatsKeepsZeroDBFieldsAndAvoidsDoubleCount(t *testing.T) {
	setupPhase86ADB(t)
	parser.ResetCacheStats()
	t.Cleanup(parser.ResetCacheStats)

	// Case 1: DB hits == 0 and DB hit rate == 0 must still be serialized in JSON.
	_, _ = parser.LookupTitleParseCache("[ANi] Zero DB - 01.mp4")
	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handleGetCacheStats(rec, httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("unmarshal raw: %v", err)
	}
	parserRaw, ok := raw["parser"].(map[string]any)
	if !ok {
		t.Fatalf("missing parser object in response: %v", raw)
	}
	if _, exists := parserRaw["db_hits"]; !exists {
		t.Fatalf("expected db_hits key even when 0, got: %v", parserRaw)
	}
	if _, exists := parserRaw["db_hit_rate"]; !exists {
		t.Fatalf("expected db_hit_rate key even when 0, got: %v", parserRaw)
	}

	// Case 2: L1 + L2 overlap should not double-count entry_count or misses.
	parser.StoreTitleParseCache("[ANi] Zero DB - 01.mp4", "ok")
	_, _ = parser.LookupTitleParseCache("[ANi] Zero DB - 01.mp4")          // L1 hit
	_, _ = parser.GetCachedTitleResultAfterL1Miss("[ANi] Zero DB - 01.mp4") // L2 miss after L1 miss (no double-count)
	if err := parser.SaveCachedTitleResult("[ANi] Zero DB - 01.mp4", "Zero DB", 1, 1, "ANi", "1080p", 0.9, "regex"); err != nil {
		t.Fatalf("SaveCachedTitleResult: %v", err)
	}
	_, _ = parser.GetCachedTitleResult("[ANi] Zero DB - 01.mp4") // L2 hit

	rec2 := httptest.NewRecorder()
	srv.handleGetCacheStats(rec2, httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec2.Code)
	}
	var resp SystemCacheStatsResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal resp: %v", err)
	}
	if resp.Parser.MemEntries != 1 || resp.Parser.DBEntries != 1 {
		t.Fatalf("unexpected layer entries: %+v", resp.Parser)
	}
	if resp.Parser.EntryCount != 1 {
		t.Fatalf("expected deduplicated entry_count=1, got %d (%+v)", resp.Parser.EntryCount, resp.Parser)
	}
	if resp.Parser.Misses != 1 {
		t.Fatalf("expected non-double-counted misses=1, got %d (%+v)", resp.Parser.Misses, resp.Parser)
	}
	if resp.Parser.Hits != 2 || resp.Parser.HitRate != 66.7 {
		t.Fatalf("unexpected aggregate hit metrics: %+v", resp.Parser)
	}
}
