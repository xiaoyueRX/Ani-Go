package parser

import (
	"fmt"
	"testing"
)

func TestPhase93B_NormalizeCacheTitleNFKCWhitespaceAndCase(t *testing.T) {
	a := NormalizeCacheTitle("[ANi]  Frieren\u00a0-\u300001  [1080P].mp4")
	b := NormalizeCacheTitle("［ani］ frieren - ０１ [1080p].MP4")
	if a != b {
		t.Fatalf("expected equivalent normalized keys, got %q vs %q", a, b)
	}
	if a != "[ani] frieren - 01 [1080p].mp4" {
		t.Fatalf("unexpected normalized key: %q", a)
	}
}

func TestPhase93B_TwoGenEvictionAvoidsCacheCliffAndPromotesHotKeys(t *testing.T) {
	ResetCacheStats()
	t.Cleanup(ResetCacheStats)

	// 写入第一代 (1024 条)
	for i := 0; i < maxMemTitleCacheGenEntries; i++ {
		StoreTitleParseCache(fmt.Sprintf("[Sub] Show %04d - 01", i), i)
	}
	if got := MemCacheLen(); got != maxMemTitleCacheGenEntries {
		t.Fatalf("expected %d entries after gen1, got %d", maxMemTitleCacheGenEntries, got)
	}

	// 再写入 1 条触发旋转：旧 1024 条落入 prev，而非整表清空
	StoreTitleParseCache("[Sub] Trigger Rotate - 01", "rotate")
	if got := MemCacheLen(); got != maxMemTitleCacheGenEntries+1 {
		t.Fatalf("expected %d entries after rotate (no cliff), got %d", maxMemTitleCacheGenEntries+1, got)
	}

	// 访问 prev 中的热 key，应命中并提升到 active
	hotKey := "[Sub] Show 0000 - 01"
	if v, ok := LookupTitleParseCache(hotKey); !ok || v != 0 {
		t.Fatalf("expected hot key hit from prev gen, got v=%v ok=%v", v, ok)
	}

	// 填满第二代触发再次旋转，prev 被丢弃，但刚提升的 hotKey 仍存活在新的 prev 中
	for i := 0; i < maxMemTitleCacheGenEntries; i++ {
		StoreTitleParseCache(fmt.Sprintf("[Sub] Gen2 %04d - 01", i), i)
	}
	if got := MemCacheLen(); got > maxMemTitleCacheEntries {
		t.Fatalf("expected bounded cache <= %d, got %d", maxMemTitleCacheEntries, got)
	}
	if v, ok := LookupTitleParseCache(hotKey); !ok || v != 0 {
		t.Fatalf("expected promoted hot key to survive second rotation, got v=%v ok=%v", v, ok)
	}
	// 未被访问的冷 key 应已淘汰
	if _, ok := LookupTitleParseCache("[Sub] Show 0001 - 01"); ok {
		t.Fatalf("expected cold gen1 key to be evicted after two rotations")
	}
}

func TestPhase93B_DBHitBackfillsL1AndPreventsDoubleMissCount(t *testing.T) {
	initCacheTestDB(t, "test_phase93b_backfill.db")
	ResetCacheStats()
	t.Cleanup(ResetCacheStats)

	raw := "[SubGroup] Backfill Show - 05 [1080P]"
	if err := SaveCachedTitleResult(raw, "Backfill Show", 1, 5, "SubGroup", "1080P", 0.95, "airdate"); err != nil {
		t.Fatalf("SaveCachedTitleResult: %v", err)
	}

	// 首次查询：L1 无 dbResult -> 命中 DB 并回填 L1，且保留 CleanTitle 原始大小写
	res1, ok := GetCachedTitleResult("［subgroup］  backfill\u00a0show - ０５ [1080p]")
	if !ok || res1 == nil || res1.CleanTitle != "Backfill Show" {
		t.Fatalf("expected DB hit with preserved CleanTitle, got ok=%v res=%+v", ok, res1)
	}
	stats1 := GetCacheStats()
	if stats1.DBHits != 1 || stats1.L1Hits != 0 || stats1.Hits != 1 || stats1.Misses != 0 {
		t.Fatalf("unexpected stats after first DB hit: %+v", stats1)
	}

	// 第二次查询：直接命中 L1 回填副本，DBHits 不再增加
	res2, ok := GetCachedTitleResult(raw)
	if !ok || res2 == nil || res2.Episode != 5 {
		t.Fatalf("expected L1 backfilled hit, got ok=%v res=%+v", ok, res2)
	}
	stats2 := GetCacheStats()
	if stats2.L1Hits != 1 || stats2.DBHits != 1 || stats2.Hits != 2 {
		t.Fatalf("expected L1Hits=1 DBHits=1 Hits=2, got %+v", stats2)
	}

	// 模拟 L1+L2 串联未命中：L1 miss 记 1 次，后续 GetCachedTitleResultAfterL1Miss 不重复记入 Misses
	ResetCacheStats()
	missing := "[SubGroup] Totally Missing - 99"
	if _, ok := LookupTitleParseCache(missing); ok {
		t.Fatal("expected L1 miss")
	}
	if _, ok := GetCachedTitleResultAfterL1Miss(missing); ok {
		t.Fatal("expected DB miss")
	}
	stats3 := GetCacheStats()
	if stats3.L1Misses != 1 || stats3.DBMisses != 1 || stats3.Misses != 1 {
		t.Fatalf("expected non-double-counted aggregate Misses=1, got %+v", stats3)
	}
}
