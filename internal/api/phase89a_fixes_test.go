package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

func TestPhase89A_CustomRegexTestCleansTitle(t *testing.T) {
	parser.ResetCacheStats()
	t.Cleanup(parser.ResetCacheStats)

	srv := &Server{}
	body := `{"title":"[ANi] 葬送的芙莉莲 第二季 - 01 [1080P][Baha][WEB-DL][AAC AVC][CHT].mp4"}`
	rec := httptest.NewRecorder()
	srv.handleTestCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/test", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Title      string  `json:"title"`
		Subgroup   string  `json:"subgroup"`
		Episode    float32 `json:"episode"`
		Resolution string  `json:"resolution"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Title != "葬送的芙莉莲 第二季" {
		t.Fatalf("title = %q, want %q", resp.Title, "葬送的芙莉莲 第二季")
	}
	if resp.Subgroup != "ANi" || resp.Episode != 1 || resp.Resolution != "1080p" {
		t.Fatalf("unexpected parsed fields: %+v", resp)
	}
}

func TestPhase89A_CacheStatsExposesL1AndDBBreakdown(t *testing.T) {
	setupPhase86ADB(t)
	parser.ResetCacheStats()
	t.Cleanup(parser.ResetCacheStats)

	// Trigger 1 L1 miss + 1 L1 hit + 1 DB miss + 1 DB hit
	_, _ = parser.LookupTitleParseCache("[ANi] Cache Probe - 01.mp4")
	parser.StoreTitleParseCache("[ANi] Cache Probe - 01.mp4", "ok")
	_, _ = parser.LookupTitleParseCache("[ANi] Cache Probe - 01.mp4")
	_, _ = parser.GetCachedTitleResult("[ANi] DB Probe - 02.mp4")
	if err := parser.SaveCachedTitleResult("[ANi] DB Probe - 02.mp4", "DB Probe", 1, 2, "ANi", "1080p", 0.9, "regex"); err != nil {
		t.Fatalf("SaveCachedTitleResult: %v", err)
	}
	_, _ = parser.GetCachedTitleResult("[ANi] DB Probe - 02.mp4")

	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handleGetCacheStats(rec, httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var resp SystemCacheStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Parser.L1Hits != 1 || resp.Parser.L1Misses != 1 || resp.Parser.L1HitRate != 50 {
		t.Fatalf("unexpected L1 metrics: %+v", resp.Parser)
	}
	if resp.Parser.DBHits != 1 || resp.Parser.DBMisses != 1 || resp.Parser.DBHitRate != 50 {
		t.Fatalf("unexpected DB metrics: %+v", resp.Parser)
	}
	if resp.Parser.MemEntries != 2 || resp.Parser.DBEntries != 1 {
		t.Fatalf("unexpected entry counts (DB hit backfills L1): %+v", resp.Parser)
	}
}
