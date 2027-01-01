package source

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

func TestPhase93B_ParseMikanTitleAdvancedReusesCacheWithEpisodesAndNoDoubleMiss(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_phase93b_adv.db")
	previous := database.DB
	if err := database.Init(dbPath); err != nil {
		t.Fatalf("db init failed: %v", err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		database.DB = previous
		parser.ResetCacheStats()
	})
	parser.ResetCacheStats()

	airDate := time.Date(2025, 4, 10, 0, 0, 0, 0, time.UTC)
	episodes := []core.Episode{
		{Season: 2, Number: 1, AiredAt: airDate},
	}

	// 冷标题：单次 ParseMikanTitleAdvanced 调用不应重复计数 parserCacheMisses
	coldTitle := "[Sub] Cold Unmatched Show - 03 [1080p]"
	_ = ParseMikanTitleAdvanced(coldTitle, time.Time{}, nil)
	st := parser.GetCacheStats()
	if st.Misses != 1 {
		t.Fatalf("expected single aggregate miss for cold ParseMikanTitleAdvanced, got %+v", st)
	}

	// 预置 airdate 缓存，带非空 episodes 且日历包含 S02E01 时应直接复用缓存（即使 pubDate 为零）
	rawTitle := "[Sakurato] Phase93B Show - 25 [1080p]"
	if err := parser.SaveCachedTitleResult(rawTitle, "Phase93B Show", 2, 1, "Sakurato", "1080p", 0.95, "airdate"); err != nil {
		t.Fatalf("SaveCachedTitleResult: %v", err)
	}

	info := ParseMikanTitleAdvanced(rawTitle, time.Time{}, episodes)
	if info.Season != 2 || info.Episode != 1 {
		t.Fatalf("expected cached S02E01 reused when episodes contains S02E01, got S%02dE%02d", info.Season, int(info.Episode))
	}

	// 再次调用应命中 L1（含 DB 回填），DBHits 不再增长
	dbHitsBefore := parser.GetCacheStats().DBHits
	info2 := ParseMikanTitleAdvanced(rawTitle, time.Time{}, episodes)
	if info2.Season != 2 || info2.Episode != 1 {
		t.Fatalf("expected S02E01 on second call, got S%02dE%02d", info2.Season, int(info2.Episode))
	}
	if parser.GetCacheStats().DBHits != dbHitsBefore {
		t.Fatalf("expected L1 backfill hit without extra DB query, before=%d after=%d", dbHitsBefore, parser.GetCacheStats().DBHits)
	}

	// 当日历不包含缓存的 S02E01 时，不应盲目复用旧缓存，应回退到日历匹配
	otherEpisodes := []core.Episode{
		{Season: 3, Number: 2, AiredAt: airDate},
	}
	info3 := ParseMikanTitleAdvanced(rawTitle, airDate.Add(4*time.Hour), otherEpisodes)
	if info3.Season != 3 || info3.Episode != 2 {
		t.Fatalf("expected fallback calendar match S03E02 when cached episode not in calendar, got S%02dE%02d", info3.Season, int(info3.Episode))
	}
}
