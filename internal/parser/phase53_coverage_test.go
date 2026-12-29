package parser

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func setupPhase53ParserDB(t *testing.T) *gorm.DB {
	t.Helper()
	prev := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "phase53_parser.db")); err != nil {
		t.Fatalf("init sqlite: %v", err)
	}
	db := database.DB
	t.Cleanup(func() {
		database.DB = prev
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

type phase53MockMetadataProvider struct {
	core.MetadataProvider
	eps []core.Episode
	err error
}

func (m *phase53MockMetadataProvider) Name() string { return "mock-meta" }
func (m *phase53MockMetadataProvider) SearchAnime(context.Context, string) ([]core.Anime, error) {
	return nil, nil
}
func (m *phase53MockMetadataProvider) GetAnime(context.Context, string) (core.Anime, error) {
	return core.Anime{}, nil
}
func (m *phase53MockMetadataProvider) GetEpisodes(context.Context, string, int) ([]core.Episode, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.eps, nil
}
func (m *phase53MockMetadataProvider) GetTotalEpisodes(context.Context, string, int) (int, error) {
	return len(m.eps), nil
}

func TestPhase53_RegexCustomSlotsAndBoundaries(t *testing.T) {
	t.Cleanup(ClearCustomRegexSlots)
	ClearCustomRegexSlots()

	rp := NewRegexParser()
	if rp.Name() != "regex" {
		t.Fatalf("expected regex name, got %q", rp.Name())
	}
	cp := NewCompositeParser(nil)
	if cp.Name() != "composite" {
		t.Fatalf("expected composite name, got %q", cp.Name())
	}
	cp.AddInterceptor(nil)
	if _, err := (*CompositeParser)(nil).Parse(context.Background(), "test"); err == nil {
		t.Fatal("expected error for nil CompositeParser")
	}
	aiP := NewAIParserWithQuota(nil, nil)
	if aiP.QuotaGuard() == nil {
		t.Fatal("expected default quota guard when nil passed")
	}

	// SetCustomRegexSlots: >10 slots
	if err := SetCustomRegexSlots(make([]string, maxCustomRegexSlots+1)); err == nil {
		t.Fatal("expected error when slots exceed limit")
	}
	// >512 chars
	if err := SetCustomRegexSlots([]string{strings.Repeat("a", maxCustomRegexLen+1)}); err == nil {
		t.Fatal("expected error when regex exceeds max length")
	}
	// compile error
	if err := SetCustomRegexSlots([]string{"(unclosed"}); err == nil {
		t.Fatal("expected error on invalid regex")
	}
	// no capture group
	if err := SetCustomRegexSlots([]string{`EP\d+`}); err == nil {
		t.Fatal("expected error when regex has no capture group")
	}

	// Valid batch set with blank entries skipped
	if err := SetCustomRegexSlots([]string{"", `CUSTOM_S(\d+)_E(\d+)`, `ONLY_EP_(\d+)`}); err != nil {
		t.Fatalf("unexpected error setting valid slots: %v", err)
	}
	slots := GetCustomRegexSlots()
	if len(slots) != maxCustomRegexSlots || slots[0] != "" || slots[1] != `CUSTOM_S(\d+)_E(\d+)` {
		t.Fatalf("unexpected slots: %#v", slots)
	}

	// Match 2-group custom slot (season + episode)
	info := ExtractEpisodeDetailed("[Sub] Anime CUSTOM_S03_E07 [1080p]")
	if info.Season != 3 || info.Episode != 7 || info.MatchedBy != "custom" || !info.ExplicitSeason {
		t.Fatalf("unexpected custom 2-group match: %+v", info)
	}
	// Match 1-group custom slot
	info = ExtractEpisodeDetailed("[Sub] Anime ONLY_EP_12")
	if info.Episode != 12 || info.MatchedBy != "custom" {
		t.Fatalf("unexpected custom 1-group match: %+v", info)
	}

	// SetCustomRegexSlot error paths & clear
	if err := SetCustomRegexSlot(-1, `(\d+)`); err == nil {
		t.Fatal("expected out-of-range error for -1")
	}
	if err := SetCustomRegexSlot(maxCustomRegexSlots, `(\d+)`); err == nil {
		t.Fatal("expected out-of-range error for max")
	}
	if err := SetCustomRegexSlot(0, strings.Repeat("x", maxCustomRegexLen+1)); err == nil {
		t.Fatal("expected length error")
	}
	if err := SetCustomRegexSlot(0, "[bad"); err == nil {
		t.Fatal("expected compile error")
	}
	if err := SetCustomRegexSlot(0, `no_group`); err == nil {
		t.Fatal("expected no-capture-group error")
	}
	if err := SetCustomRegexSlot(1, "   "); err != nil {
		t.Fatalf("expected clearing slot to succeed: %v", err)
	}
	if GetCustomRegexSlots()[1] != "" {
		t.Fatal("expected slot 1 to be cleared")
	}

	// LoadCustomRegexSlots nil protection & map load
	if err := LoadCustomRegexSlots(nil); err != nil {
		t.Fatalf("expected nil loader to return nil: %v", err)
	}
	if err := LoadCustomRegexSlots(func(key string) (string, bool) {
		if key == "custom_regex_0" {
			return `LOAD_(\d+)`, true
		}
		return "", false
	}); err != nil {
		t.Fatalf("unexpected LoadCustomRegexSlots error: %v", err)
	}
	if GetCustomRegexSlots()[0] != `LOAD_(\d+)` {
		t.Fatalf("expected loaded slot 0, got %q", GetCustomRegexSlots()[0])
	}
	ClearCustomRegexSlots()

	// RegexParser.Parse branches: canceled ctx, ordinal season, Sxx, multi-season cleanup, episode/year strip
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := rp.Parse(canceledCtx, "追番 某番"); err == nil {
		t.Fatal("expected canceled context error")
	}
	res, err := rp.Parse(context.Background(), "搜索 葬送的芙莉莲 2nd Season S02 第2季 (2024) 第05集 1080p")
	if err != nil || res.Action != "search" || res.Season != 2 || res.Resolution != "1080p" {
		t.Fatalf("unexpected parse result: %+v, err=%v", res, err)
	}
	if mapAction("未知动作") != "unknown" {
		t.Fatal("expected unknown action")
	}
	if parseCNNumber("") != 1 || parseCNNumber("九十九十九") != maxSeasonNumber {
		t.Fatalf("unexpected parseCNNumber edge results")
	}
	if truncateRunes("abc", 0) != "abc" {
		t.Fatal("expected truncateRunes with <=0 to return original")
	}
	if isBatchRangeTitle("[2023-2024] Anime [05]") {
		t.Fatal("year range should not be treated as batch")
	}
	if _, ok := parseValidEpisode("1080"); ok {
		t.Fatal("1080 resolution should not be a valid episode")
	}
	if _, ok := parseValidEpisode("2025"); ok {
		t.Fatal("year 2025 should not be a valid episode")
	}
}

func TestPhase53_CachePoisoningUpdatesAndClosedDB(t *testing.T) {
	ResetCacheStats()

	// Nil DB guards
	prev := database.DB
	database.DB = nil
	if res, ok := GetCachedTitleResult("anything"); ok || res != nil {
		t.Fatal("expected miss when DB is nil")
	}
	if err := SaveCachedTitleResult("raw", "clean", 1, 1, "sub", "1080p", 0.9, "regex"); err != nil {
		t.Fatalf("expected nil err when DB is nil, got %v", err)
	}
	if err := DeleteCachedTitleResult("raw"); err != nil {
		t.Fatalf("expected nil err when DB is nil, got %v", err)
	}
	if err := ClearParserCache(); err != nil {
		t.Fatalf("expected nil err when DB is nil, got %v", err)
	}
	database.DB = prev

	db := setupPhase53ParserDB(t)

	// Empty title / poisoning guards
	if _, ok := GetCachedTitleResult("   "); ok {
		t.Fatal("expected miss on blank title")
	}
	if err := DeleteCachedTitleResult("   "); err != nil {
		t.Fatalf("unexpected error on blank delete: %v", err)
	}

	poisonCases := []struct {
		name       string
		raw, clean string
		season     int
		ep         float32
		conf       float32
	}{
		{"blank_raw", "   ", "Title", 1, 1, 0.9},
		{"nan_conf", "[Sub] NaN - 01", "NaN", 1, 1, float32(math.NaN())},
		{"pos_inf", "[Sub] Inf - 01", "Inf", 1, 1, float32(math.Inf(1))},
		{"neg_inf", "[Sub] NegInf - 01", "NegInf", 1, 1, float32(math.Inf(-1))},
		{"low_conf", "[Sub] Low - 01", "Low", 1, 1, 0.1},
		{"empty_clean_zero_ep", "[Sub] Empty", "", 1, 0, 0.9},
		{"neg_season", "[Sub] NegS - 01", "NegS", -1, 1, 0.9},
		{"huge_season", "[Sub] HugeS - 01", "HugeS", maxSeasonNumber + 1, 1, 0.9},
		{"neg_ep", "[Sub] NegEp", "NegEp", 1, -1, 0.9},
		{"huge_ep", "[Sub] HugeEp", "HugeEp", 1, maxEpisodeNumber + 1, 0.9},
	}
	for _, tc := range poisonCases {
		if err := SaveCachedTitleResult(tc.raw, tc.clean, tc.season, tc.ep, "Sub", "1080p", tc.conf, "regex"); err != nil {
			t.Fatalf("%s: unexpected err: %v", tc.name, err)
		}
		if strings.TrimSpace(tc.raw) != "" {
			if _, ok := GetCachedTitleResult(tc.raw); ok {
				t.Fatalf("%s: poisoned entry should not be cached", tc.name)
			}
		}
	}

	// Confidence > 1.0 clamped to 1.0 + Create then Updates path
	raw := "[TestSub] ClampAnime - 03 [1080P]"
	if err := SaveCachedTitleResult(raw, "ClampAnime", 1, 3, "TestSub", "1080P", 1.8, "regex"); err != nil {
		t.Fatalf("create cache failed: %v", err)
	}
	got, ok := GetCachedTitleResult(raw)
	if !ok || got.Confidence != 1.0 || got.Resolution != "1080p" {
		t.Fatalf("expected clamped confidence 1.0 & lowercase res, got %+v (ok=%v)", got, ok)
	}

	// Updates path
	if err := SaveCachedTitleResult(raw, "ClampAnime S2", 2, 4, "TestSub2", "2160P", 0.95, "ai"); err != nil {
		t.Fatalf("update cache failed: %v", err)
	}
	got2, ok := GetCachedTitleResult(raw)
	if !ok || got2.CleanTitle != "ClampAnime S2" || got2.Season != 2 || got2.Episode != 4 || got2.ResolvedBy != "ai" {
		t.Fatalf("unexpected updated cache: %+v", got2)
	}

	// Delete & Clear
	if err := DeleteCachedTitleResult(raw); err != nil {
		t.Fatalf("delete cache failed: %v", err)
	}
	if err := ClearParserCache(); err != nil {
		t.Fatalf("clear cache failed: %v", err)
	}

	// Closed DB error branch for GetCachedTitleResult & SaveCachedTitleResult
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()

	beforeErrs := GetCacheStats().Errors
	if _, ok := GetCachedTitleResult(raw); ok {
		t.Fatal("expected miss on closed DB")
	}
	if err := SaveCachedTitleResult(raw, "ClampAnime", 1, 3, "Sub", "1080p", 0.9, "regex"); err == nil {
		t.Fatal("expected error on closed DB save")
	}
	if GetCacheStats().Errors < beforeErrs+2 {
		t.Fatalf("expected cache error counter to increment, before=%d after=%d", beforeErrs, GetCacheStats().Errors)
	}
}

func TestPhase53_AirDateMatcherFormatsAndProvider(t *testing.T) {
	// ParseAirDate / ParseAirDateInLocation formats
	if _, err := ParseAirDate("   "); err == nil {
		t.Fatal("expected error for blank date")
	}
	if _, err := ParseAirDate("not-a-date"); err == nil {
		t.Fatal("expected error for invalid date")
	}
	validDates := []string{
		"2026-04-05T15:00:00Z",
		"Sun, 05 Apr 2026 15:00:00 GMT",
		"2026-04-05 23:00:00 CST",
		"2026/04/05 23:00:00 CST",
		"2026-04-05 CST",
		"2026/04/05",
		"2026-04-05 15:00",
	}
	for _, s := range validDates {
		if tm, err := ParseAirDateInLocation(s, nil); err != nil || tm.IsZero() {
			t.Fatalf("failed to parse %q: %v", s, err)
		}
	}

	// Half-episode candidate & NaN/negative window normalization & year/res noise filtering
	airTime := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	pubTime := airTime.Add(10 * time.Hour)
	eps := []core.Episode{
		{Season: 1, Number: 12.5, AiredAt: airTime},
		{Season: 1, Number: 12, AiredAt: airTime.Add(-7 * 24 * time.Hour)},
	}
	res := MatchEpisodeByAirDateWithWindow(pubTime, "[Sub] Anime 2026 [1080] [720] [480] [360] [1440] 12.5", eps, math.NaN(), -1)
	if !res.Matched || res.Episode != 12.5 || res.Confidence != 0.98 {
		t.Fatalf("expected half-episode match with 0.98 confidence, got %+v", res)
	}

	// MatchEpisodeFromProvider edge cases
	if r, err := MatchEpisodeFromProvider(context.Background(), nil, "123", 1, time.Time{}, "title"); err != nil || r.Matched {
		t.Fatalf("expected empty non-error for zero pubDate: %+v %v", r, err)
	}
	if r, err := MatchEpisodeFromProvider(context.Background(), nil, "  ", 1, pubTime, "title"); err != nil || r.Matched {
		t.Fatalf("expected empty non-error for blank animeID: %+v %v", r, err)
	}
	if _, err := MatchEpisodeFromProvider(context.Background(), nil, "123", 1, pubTime, "title"); err == nil {
		t.Fatal("expected error for nil provider")
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := MatchEpisodeFromProvider(canceledCtx, &phase53MockMetadataProvider{}, "123", 1, pubTime, "title"); err == nil {
		t.Fatal("expected error for canceled context")
	}
	if _, err := MatchEpisodeFromProvider(context.Background(), &phase53MockMetadataProvider{err: errors.New("boom")}, "123", 1, pubTime, "title"); err == nil {
		t.Fatal("expected wrapped provider error")
	}
	if r, err := MatchEpisodeFromProvider(context.Background(), &phase53MockMetadataProvider{eps: nil}, "123", 1, pubTime, "title"); err != nil || r.Matched {
		t.Fatalf("expected unmatched when provider returns empty eps: %+v %v", r, err)
	}
	// Nil ctx + valid hit
	r, err := MatchEpisodeFromProvider(nil, &phase53MockMetadataProvider{eps: eps}, " 123 ", 1, pubTime, "[Sub] Anime 12.5")
	if err != nil || !r.Matched || r.Episode != 12.5 {
		t.Fatalf("expected matched result from provider, got %+v err=%v", r, err)
	}
}
