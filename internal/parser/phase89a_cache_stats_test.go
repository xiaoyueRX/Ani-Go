package parser

import "testing"

func TestPhase89A_ParserCacheStatsSplitL1AndDB(t *testing.T) {
	initCacheTestDB(t, "test_phase89a_l1_db_stats.db")
	ResetCacheStats()
	t.Cleanup(ResetCacheStats)

	// L1 miss then store then L1 hit
	if _, ok := LookupTitleParseCache("[Test] L1 Show - 01.mp4"); ok {
		t.Fatal("expected L1 miss")
	}
	StoreTitleParseCache("[Test] L1 Show - 01.mp4", "cached-value")
	if _, ok := LookupTitleParseCache("[Test] L1 Show - 01.mp4"); !ok {
		t.Fatal("expected L1 hit")
	}

	// DB miss then save then DB hit
	if _, ok := GetCachedTitleResult("[Test] DB Show - 02.mp4"); ok {
		t.Fatal("expected DB miss")
	}
	if err := SaveCachedTitleResult("[Test] DB Show - 02.mp4", "DB Show", 1, 2, "Test", "1080p", 0.9, "regex"); err != nil {
		t.Fatalf("SaveCachedTitleResult: %v", err)
	}
	if _, ok := GetCachedTitleResult("[Test] DB Show - 02.mp4"); !ok {
		t.Fatal("expected DB hit")
	}

	stats := GetCacheStats()
	if stats.L1Hits != 1 || stats.L1Misses != 1 {
		t.Fatalf("unexpected L1 stats: %+v", stats)
	}
	if stats.DBHits != 1 || stats.DBMisses != 1 {
		t.Fatalf("unexpected DB stats: %+v", stats)
	}
	if stats.Hits != 2 || stats.Misses != 2 || stats.Errors != 0 {
		t.Fatalf("unexpected aggregate stats: %+v", stats)
	}
}
