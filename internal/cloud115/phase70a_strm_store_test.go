package cloud115

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

func setupPhase70AStrmDB(t *testing.T) {
	t.Helper()
	prev := database.DB
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = prev
	})
	if err := database.Init(filepath.Join(t.TempDir(), "phase70a-strm.db")); err != nil {
		t.Fatalf("init db: %v", err)
	}
}

func TestPhase70A_UpdateStrmAutoStateConcurrentMerge(t *testing.T) {
	setupPhase70AStrmDB(t)

	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers + 1)

	// 模拟后台轮询写入错误与任务记录
	go func() {
		defer wg.Done()
		now := time.Now().UTC()
		_, err := UpdateStrmAutoState(database.DB, func(st *StrmAutoState) {
			st.LastRunAt = now.Format(time.RFC3339)
			st.LastRefreshError = "jellyfin timeout"
			st.RecordExported(Task{
				InfoHash: "poll-hash-0",
				FileID:   "fid-poll-0",
				Name:     "Poll Task 0",
				Status:   "completed",
			}, StrmExportResult{Total: 1, Generated: 1}, now)
		})
		if err != nil {
			t.Errorf("poll UpdateStrmAutoState failed: %v", err)
		}
	}()

	// 并发模拟多次手动导出写入不同 info_hash
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			now := time.Now().UTC()
			_, err := UpdateStrmAutoState(database.DB, func(st *StrmAutoState) {
				st.RecordExported(Task{
					InfoHash: fmt.Sprintf("manual-hash-%02d", i),
					FileID:   fmt.Sprintf("fid-manual-%02d", i),
					Name:     fmt.Sprintf("Manual Task %02d", i),
					Status:   "completed",
				}, StrmExportResult{Total: 1, Generated: 1}, now)
			})
			if err != nil {
				t.Errorf("manual worker %d UpdateStrmAutoState failed: %v", i, err)
			}
		}()
	}

	wg.Wait()

	got := LoadStrmAutoState(database.DB)
	if len(got.Records) != workers+1 {
		t.Fatalf("expected %d merged records, got %d", workers+1, len(got.Records))
	}
	if got.TotalExported != workers+1 {
		t.Fatalf("expected TotalExported=%d, got %d", workers+1, got.TotalExported)
	}
	if got.LastRefreshError != "jellyfin timeout" {
		t.Fatalf("expected LastRefreshError preserved, got %q", got.LastRefreshError)
	}
	if _, ok := got.Records["poll-hash-0"]; !ok {
		t.Fatalf("missing poll-hash-0 record after concurrent merge")
	}
	for i := 0; i < workers; i++ {
		key := fmt.Sprintf("manual-hash-%02d", i)
		if _, ok := got.Records[key]; !ok {
			t.Fatalf("missing %s record after concurrent merge", key)
		}
	}
}

func TestPhase70A_ExportStrmFilesIdempotentRetry(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "strm")
	cfg := StrmConfig{
		Enabled:     true,
		Preset:      StrmPresetCustom,
		URLTemplate: "https://media.example.com/d/{pick_code}",
		OutputDir:   outDir,
		Overwrite:   false,
	}
	resolve := func(_ context.Context, _ string, anime core.Anime, ep core.Episode) (StrmPathPlan, error) {
		rel := fmt.Sprintf("%s/Season %d/%s S%02dE%02.0f.strm", anime.TitleCN, ep.Season, anime.TitleCN, ep.Season, ep.Number)
		return StrmPathPlan{RenderedPath: rel, FinalPath: filepath.Join(outDir, rel)}, nil
	}

	// 第一轮：EP01 成功，EP02 pick_code 包含非法换行导致模板渲染失败
	round1Files := []CloudFile{
		{FileID: "f1", Name: "[ANi] Frieren - 01.mkv", PickCode: "pc01", CloudPath: "/云下载/Frieren/EP01.mkv"},
		{FileID: "f2", Name: "[ANi] Frieren - 02.mkv", PickCode: "bad\npick", CloudPath: "/云下载/Frieren/EP02.mkv"},
	}
	res1, err := ExportStrmFiles(context.Background(), cfg, resolve, parser.NewRegexParser(), StrmExportRequest{
		InfoHash: "retry-hash-1",
		FileID:   "fid-r1",
		TaskName: "Frieren",
	}, round1Files)
	if err != nil {
		t.Fatalf("round 1 ExportStrmFiles error: %v", err)
	}
	if res1.Generated != 1 || res1.Failed != 1 {
		t.Fatalf("round 1 expected Generated=1 Failed=1, got %+v", res1)
	}

	// 第二轮重试：EP01 已存在应幂等跳过，EP02 补齐 pick_code 后成功生成
	round2Files := []CloudFile{
		{FileID: "f1", Name: "[ANi] Frieren - 01.mkv", PickCode: "pc01", CloudPath: "/云下载/Frieren/EP01.mkv"},
		{FileID: "f2", Name: "[ANi] Frieren - 02.mkv", PickCode: "pc02", CloudPath: "/云下载/Frieren/EP02.mkv"},
	}
	res2, err := ExportStrmFiles(context.Background(), cfg, resolve, parser.NewRegexParser(), StrmExportRequest{
		InfoHash: "retry-hash-1",
		FileID:   "fid-r1",
		TaskName: "Frieren",
	}, round2Files)
	if err != nil {
		t.Fatalf("round 2 ExportStrmFiles error: %v", err)
	}
	if res2.Skipped != 1 || res2.Generated != 1 || res2.Failed != 0 {
		t.Fatalf("round 2 expected Skipped=1 Generated=1 Failed=0, got %+v", res2)
	}
	if _, statErr := os.Stat(res2.Items[1].StrmPath); statErr != nil {
		t.Fatalf("expected EP02 .strm created on retry: %v", statErr)
	}
}
