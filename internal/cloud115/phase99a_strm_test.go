package cloud115

import (
	"context"
	"fmt"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

func TestPhase99A_ExportStrmSkipsMultiFileNamelessAndBonus(t *testing.T) {
	cfg := StrmConfig{
		Enabled:    true,
		Preset:     StrmPresetOpenList,
		BasePrefix: "https://media.example.com/115",
		URLEncode:  true,
		Overwrite:  true,
	}
	resolver := func(ctx context.Context, filePath string, anime core.Anime, ep core.Episode) (StrmPathPlan, error) {
		rel := fmt.Sprintf("%s/Season %02d/S%02dE%02d.strm", anime.TitleCN, ep.Season, ep.Season, int(ep.Number))
		return StrmPathPlan{RenderedPath: rel, FinalPath: "/tmp/out/" + rel}, nil
	}

	files := []CloudFile{
		{Name: "[Sub] TestAnime - 01 [1080p].mkv", CloudPath: "/dl/ep01.mkv"},
		{Name: "[Sub] TestAnime - NCOP [1080p].mkv", CloudPath: "/dl/ncop.mkv"},
		{Name: "[Sub] TestAnime 特典映像 [1080p].mkv", CloudPath: "/dl/bonus.mkv"},
		{Name: "unnumbered_clip.mkv", CloudPath: "/dl/clip.mkv"},
	}

	res, err := ExportStrmFiles(context.Background(), cfg, resolver, parser.NewRegexParser(), StrmExportRequest{
		DryRun:     true,
		AnimeTitle: "TestAnime",
	}, files)
	if err != nil {
		t.Fatalf("ExportStrmFiles error: %v", err)
	}
	if res.Generated != 1 || res.Skipped != 3 || res.Failed != 0 {
		t.Fatalf("expected generated=1 skipped=3 failed=0, got generated=%d skipped=%d failed=%d items=%+v",
			res.Generated, res.Skipped, res.Failed, res.Items)
	}
	for _, idx := range []int{1, 2, 3} {
		if res.Items[idx].Status != "skipped" || res.Items[idx].Error == "" {
			t.Fatalf("expected item %d skipped with reason, got %+v", idx, res.Items[idx])
		}
	}

	// Single-file bonus should still be skipped
	singleBonusRes, err := ExportStrmFiles(context.Background(), cfg, resolver, parser.NewRegexParser(), StrmExportRequest{
		DryRun:     true,
		AnimeTitle: "TestAnime",
	}, []CloudFile{{Name: "[Sub] TestAnime - PV1 [1080p].mkv", CloudPath: "/dl/pv1.mkv"}})
	if err != nil {
		t.Fatalf("single bonus error: %v", err)
	}
	if singleBonusRes.Skipped != 1 || singleBonusRes.Generated != 0 {
		t.Fatalf("expected single bonus skipped, got %+v", singleBonusRes)
	}
}
