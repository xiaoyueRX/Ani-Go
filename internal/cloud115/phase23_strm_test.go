package cloud115

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestStrmAutoPruneRecordsKeepsNewest(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := StrmAutoState{
		Records: make(map[string]StrmAutoTaskRecord),
	}

	total := maxStoredAutoRecords + 25
	for i := 0; i < total; i++ {
		ts := base.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		rec := StrmAutoTaskRecord{
			Key:    fmt.Sprintf("k-%04d", i),
			Status: AutoRecordStatusExported,
		}
		if i%2 == 0 {
			rec.LastAttemptAt = ts
		} else {
			// Exercise ExportedAt fallback path inside pruneRecords
			rec.ExportedAt = ts
		}
		st.Records[rec.Key] = rec
	}

	st.pruneRecords()
	if len(st.Records) != maxStoredAutoRecords {
		t.Fatalf("expected %d records after prune, got %d", maxStoredAutoRecords, len(st.Records))
	}

	// Oldest 25 must be dropped
	for i := 0; i < 25; i++ {
		oldKey := fmt.Sprintf("k-%04d", i)
		if _, exists := st.Records[oldKey]; exists {
			t.Fatalf("expected oldest record %s to be pruned", oldKey)
		}
	}
	// Newest must be preserved
	newestKey := fmt.Sprintf("k-%04d", total-1)
	if _, exists := st.Records[newestKey]; !exists {
		t.Fatalf("expected newest record %s to be preserved", newestKey)
	}
}

func TestWriteStrmAtomicFailureCleansTempFiles(t *testing.T) {
	dir := t.TempDir()
	// Create a directory at destination path so os.Rename(tmpFile, dstDir) fails
	dstDir := filepath.Join(dir, "collision.strm")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatalf("mkdir collision: %v", err)
	}

	if err := writeStrmAtomic(dstDir, "http://example.com/a.mkv\n"); err == nil {
		t.Fatal("expected writeStrmAtomic to fail when target is a directory")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".anigo-strm-") {
			t.Fatalf("found leftover temp file after rollback: %s", entry.Name())
		}
	}
}

func TestExportStrmFilesPartialFailuresAndSkip(t *testing.T) {
	outDir := t.TempDir()
	cfg := StrmConfig{
		Enabled:    true,
		Preset:     StrmPresetLocalMount,
		BasePrefix: "/mnt/115",
		OutputDir:  outDir,
		Overwrite:  false,
	}

	// Pre-create an existing file for skip branch
	existingRel := "Existing/Season 01/Existing - S01E01.strm"
	existingAbs := filepath.Join(outDir, existingRel)
	if err := os.MkdirAll(filepath.Dir(existingAbs), 0o755); err != nil {
		t.Fatalf("mkdir existing: %v", err)
	}
	if err := os.WriteFile(existingAbs, []byte("old\n"), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}

	resolver := func(_ context.Context, filePath string, _ core.Anime, _ core.Episode) (StrmPathPlan, error) {
		switch {
		case strings.Contains(filePath, "fail-resolve"):
			return StrmPathPlan{}, errors.New("resolver boom")
		case strings.Contains(filePath, "escape"):
			return StrmPathPlan{RenderedPath: "../outside/bad.strm", FinalPath: "/outside/bad.strm"}, nil
		case strings.Contains(filePath, "existing"):
			return StrmPathPlan{RenderedPath: existingRel, FinalPath: existingAbs}, nil
		default:
			return StrmPathPlan{RenderedPath: "Good/Season 01/Good - S01E02.strm", FinalPath: filepath.Join(outDir, "Good/Season 01/Good - S01E02.strm")}, nil
		}
	}

	files := []CloudFile{
		{Name: "", CloudPath: ""},
		{Name: "fail-resolve-ep01.mkv", CloudPath: "/云下载/fail-resolve-ep01.mkv"},
		{Name: "escape-ep03.mkv", CloudPath: "/云下载/escape-ep03.mkv"},
		{Name: "existing-ep01.mkv", CloudPath: "/云下载/existing-ep01.mkv"},
		{Name: "good-ep02.mkv", CloudPath: "/云下载/good-ep02.mkv"},
	}

	res, err := ExportStrmFiles(context.Background(), cfg, resolver, nil, StrmExportRequest{TaskName: "MixTest"}, files)
	if err != nil {
		t.Fatalf("ExportStrmFiles returned unexpected error: %v", err)
	}
	if res.Total != 5 || res.Generated != 1 || res.Skipped != 1 || res.Failed != 3 {
		t.Fatalf("unexpected export stats: total=%d generated=%d skipped=%d failed=%d items=%+v",
			res.Total, res.Generated, res.Skipped, res.Failed, res.Items)
	}
}
