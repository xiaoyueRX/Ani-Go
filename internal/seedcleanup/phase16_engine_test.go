package seedcleanup

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestEvaluatePolicy_AllModesAndBoundaries(t *testing.T) {
	cases := []struct {
		name         string
		cfg          Config
		allWatched   bool
		seedDays     float64
		importedDays float64
		ratio        float64
		wantRule     string
		wantSkip     string
	}{
		{"watched+seeded pass", Config{Mode: ModeWatchedAndSeeded, MinSeedDays: 7}, true, 7, 1, 0.1, string(ModeWatchedAndSeeded), ""},
		{"watched+seeded unwatched", Config{Mode: ModeWatchedAndSeeded, MinSeedDays: 7}, false, 30, 30, 5, "", "unwatched"},
		{"watched+seeded short seed", Config{Mode: ModeWatchedAndSeeded, MinSeedDays: 7}, true, 6.9, 30, 5, "", "seed_days_insufficient"},
		{"imported_age disabled", Config{Mode: ModeImportedAge, ImportedAgeDays: 0}, false, 1, 100, 10, "", "imported_age_threshold_disabled"},
		{"imported_age pass", Config{Mode: ModeImportedAge, ImportedAgeDays: 14, MinRatio: 1.0}, false, 1, 14, 1.0, string(ModeImportedAge), ""},
		{"imported_age short age", Config{Mode: ModeImportedAge, ImportedAgeDays: 14, MinRatio: 1.0}, false, 1, 13.9, 2.0, "", "imported_age_insufficient"},
		{"imported_age low ratio", Config{Mode: ModeImportedAge, ImportedAgeDays: 14, MinRatio: 1.5}, false, 1, 20, 1.4, "", "ratio_insufficient"},
		{"either hits watched", Config{Mode: ModeEither, MinSeedDays: 3, ImportedAgeDays: 30, MinRatio: 2}, true, 3, 1, 0, string(ModeWatchedAndSeeded), ""},
		{"either hits imported", Config{Mode: ModeEither, MinSeedDays: 30, ImportedAgeDays: 10, MinRatio: 1}, false, 1, 10, 1, string(ModeImportedAge), ""},
		{"either unwatched not expired", Config{Mode: ModeEither, MinSeedDays: 3, ImportedAgeDays: 10, MinRatio: 1}, false, 1, 5, 2, "", "unwatched_and_not_expired"},
		{"either unwatched low ratio", Config{Mode: ModeEither, MinSeedDays: 3, ImportedAgeDays: 10, MinRatio: 2}, false, 1, 15, 1, "", "unwatched_and_ratio_insufficient"},
		{"either watched short seed", Config{Mode: ModeEither, MinSeedDays: 7, ImportedAgeDays: 30, MinRatio: 2}, true, 2, 10, 1, "", "seed_days_insufficient"},
		{"invalid mode", Config{Mode: PolicyMode("bogus")}, true, 99, 99, 99, "", "invalid_policy_mode"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule, skip := evaluatePolicy(tc.cfg, tc.allWatched, tc.seedDays, tc.importedDays, tc.ratio)
			if rule != tc.wantRule || skip != tc.wantSkip {
				t.Fatalf("evaluatePolicy() = (%q, %q), want (%q, %q)", rule, skip, tc.wantRule, tc.wantSkip)
			}
		})
	}
}

func TestRun_FakeDownloaderDryRunAndDeletePath(t *testing.T) {
	db := newCleanupTestDB(t)
	tmp := t.TempDir()
	dlDir := filepath.Join(tmp, "downloads")
	mediaDir := filepath.Join(tmp, "media")
	oldTime := time.Now().UTC().Add(-20 * 24 * time.Hour)

	db.Save(&database.Setting{Key: "TV_BASE_PATH", Value: mediaDir})

	ep := database.Episode{
		SubscriptionID: 1,
		Season:         1,
		Number:         1,
		Status:         "organized",
		TorrentHash:    "HASH123",
		FinalPath:      filepath.Join(mediaDir, "Demo Show", "S01E01.mkv"),
		OrganizedAt:    &oldTime,
		Watched:        true,
	}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	dl := &stubQBDownloader{
		tasks: []core.DownloadTask{
			{
				Hash:        "HASH123",
				Name:        "Demo Show - 01",
				Progress:    1,
				Status:      "uploading",
				SavePath:    dlDir,
				ContentPath: filepath.Join(dlDir, "Demo.mkv"),
				Size:        1024,
				Ratio:       2.0,
				SeedingTime: 10 * 86400,
			},
			{
				Hash:     "",
				Name:     "Empty Hash",
				Progress: 1,
				Status:   "uploading",
			},
		},
	}

	mode := string(ModeWatchedAndSeeded)
	minSeed := 7.0
	delFiles := false
	dryTrue := true
	dryReport, err := Run(context.Background(), db, dl, RunOptions{
		DryRun: &dryTrue,
		ConfigOverride: &ConfigUpdate{
			Mode:        &mode,
			MinSeedDays: &minSeed,
			DeleteFiles: &delFiles,
		},
	})
	if err != nil {
		t.Fatalf("dry-run Run failed: %v", err)
	}
	if dryReport.EligibleCount != 1 || dryReport.DeletedCount != 0 || len(dl.deleted) != 0 {
		t.Fatalf("unexpected dry-run report: %+v deleted=%v", dryReport, dl.deleted)
	}
	if dryReport.SkipReasons["empty_hash"] != 1 {
		t.Fatalf("expected empty_hash skip reason, got %+v", dryReport.SkipReasons)
	}

	dryFalse := false
	execReport, err := Run(context.Background(), db, dl, RunOptions{
		DryRun: &dryFalse,
		ConfigOverride: &ConfigUpdate{
			Mode:        &mode,
			MinSeedDays: &minSeed,
			DeleteFiles: &delFiles,
		},
	})
	if err != nil {
		t.Fatalf("delete Run failed: %v", err)
	}
	if execReport.DeletedCount != 1 || len(dl.deleted) != 1 || dl.deleted[0] != "HASH123" {
		t.Fatalf("unexpected delete report: %+v deleted=%v", execReport, dl.deleted)
	}
}
