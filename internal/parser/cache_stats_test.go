package parser

import "testing"

func TestParserCacheStatsAndSilentMiss(t *testing.T) {
	initCacheTestDB(t, "test_cache_stats.db")
	ResetCacheStats()

	// Miss should not error and should increment miss counter silently
	if _, ok := GetCachedTitleResult("[TestGroup] Missing Show - 01"); ok {
		t.Fatal("expected cache miss")
	}

	if err := SaveCachedTitleResult("[TestGroup] Found Show - 02", "Found Show", 1, 2, "TestGroup", "1080p", 0.9, "regex"); err != nil {
		t.Fatalf("save cache failed: %v", err)
	}

	// Hit should increment hit counter
	res, ok := GetCachedTitleResult("[TestGroup] Found Show - 02")
	if !ok || res == nil || res.CleanTitle != "Found Show" {
		t.Fatalf("expected cache hit with Found Show, got ok=%v res=%+v", ok, res)
	}

	stats := GetCacheStats()
	if stats.Misses != 1 || stats.Hits != 1 || stats.Errors != 0 {
		t.Fatalf("unexpected parser cache stats: %+v", stats)
	}
}
