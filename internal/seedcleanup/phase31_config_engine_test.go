package seedcleanup

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openPhase31SeedDB(t *testing.T, migrateTables ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if len(migrateTables) > 0 {
		if err := db.AutoMigrate(migrateTables...); err != nil {
			t.Fatalf("automigrate: %v", err)
		}
	}
	return db
}

type phase31StubDownloader struct {
	name string
}

func (d *phase31StubDownloader) Name() string { return d.name }
func (d *phase31StubDownloader) Add(_ context.Context, _ core.TorrentItem, _ string) error {
	return nil
}
func (d *phase31StubDownloader) List(_ context.Context) ([]core.DownloadTask, error) { return nil, nil }
func (d *phase31StubDownloader) GetStatus(_ context.Context, _ string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (d *phase31StubDownloader) Delete(_ context.Context, _ string, _ bool) error { return nil }
func (d *phase31StubDownloader) Pause(_ context.Context, _ string) error          { return nil }
func (d *phase31StubDownloader) Resume(_ context.Context, _ string) error         { return nil }
func (d *phase31StubDownloader) IsAvailable(_ context.Context) bool               { return true }

func TestPhase31_ParseBoolAndSplitPaths(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		fallback bool
		want     bool
	}{
		{"true", false, true},
		{"1", false, true},
		{"YES", false, true},
		{" on ", false, true},
		{"false", true, false},
		{"0", true, false},
		{"NO", true, false},
		{"off", true, false},
		{"unknown", true, true},
		{"", false, false},
	} {
		if got := parseBool(tc.raw, tc.fallback); got != tc.want {
			t.Errorf("parseBool(%q, %v) = %v, want %v", tc.raw, tc.fallback, got, tc.want)
		}
	}

	if got := splitPaths("   "); len(got) != 0 {
		t.Fatalf("splitPaths blank = %v, want empty", got)
	}
	got := splitPaths("/dl/a, /dl/b;\n/dl/a/\r\n/dl/c, ")
	if len(got) != 3 || got[0] != "/dl/a" || got[1] != "/dl/b" || got[2] != "/dl/c" {
		t.Fatalf("splitPaths dedup = %v, want [/dl/a /dl/b /dl/c]", got)
	}
}

func TestPhase31_MergeConfigUpdateAllBranches(t *testing.T) {
	base := DefaultConfig()

	boolPtr := func(v bool) *bool { return &v }
	strPtr := func(v string) *string { return &v }
	f64Ptr := func(v float64) *float64 { return &v }
	intPtr := func(v int) *int { return &v }

	// Valid full update
	next, changed, err := MergeConfigUpdate(base, ConfigUpdate{
		Enabled:         boolPtr(true),
		DryRun:          boolPtr(false),
		Mode:            strPtr("either"),
		MinSeedDays:     f64Ptr(3.5),
		ImportedAgeDays: f64Ptr(10.0),
		MinRatio:        f64Ptr(1.25),
		DeleteFiles:     boolPtr(true),
		DownloadRoots:   []string{"/data/dl", "/data/dl/"},
		HasDownloadRoot: true,
		MediaRoots:      []string{"/data/media"},
		HasMediaRoot:    true,
		Interval:        strPtr("2h"),
		MaxBatch:        intPtr(50),
	})
	if err != nil {
		t.Fatalf("MergeConfigUpdate valid failed: %v", err)
	}
	if !changed || !next.Enabled || next.DryRun || next.Mode != ModeEither ||
		next.MinSeedDays != 3.5 || next.ImportedAgeDays != 10.0 || next.MinRatio != 1.25 ||
		!next.DeleteFiles || len(next.DownloadRoots) != 1 || len(next.MediaRoots) != 1 ||
		next.Interval != "2h" || next.MaxBatch != 50 {
		t.Fatalf("unexpected merged config: %+v changed=%v", next, changed)
	}

	// Empty interval resets to DefaultInterval
	next2, changed2, err := MergeConfigUpdate(next, ConfigUpdate{Interval: strPtr("  ")})
	if err != nil || !changed2 || next2.Interval != DefaultInterval.String() {
		t.Fatalf("empty interval reset failed: cfg=%+v changed=%v err=%v", next2, changed2, err)
	}

	// Error branches
	errorCases := []struct {
		name string
		upd  ConfigUpdate
	}{
		{"invalid_mode", ConfigUpdate{Mode: strPtr("bogus")}},
		{"neg_seed_days", ConfigUpdate{MinSeedDays: f64Ptr(-1)}},
		{"nan_seed_days", ConfigUpdate{MinSeedDays: f64Ptr(math.NaN())}},
		{"inf_seed_days", ConfigUpdate{MinSeedDays: f64Ptr(math.Inf(1))}},
		{"neg_imported_age", ConfigUpdate{ImportedAgeDays: f64Ptr(-0.5)}},
		{"nan_imported_age", ConfigUpdate{ImportedAgeDays: f64Ptr(math.NaN())}},
		{"neg_ratio", ConfigUpdate{MinRatio: f64Ptr(-0.1)}},
		{"inf_ratio", ConfigUpdate{MinRatio: f64Ptr(math.Inf(-1))}},
		{"bad_interval", ConfigUpdate{Interval: strPtr("notaduration")}},
		{"zero_interval", ConfigUpdate{Interval: strPtr("0s")}},
		{"zero_max_batch", ConfigUpdate{MaxBatch: intPtr(0)}},
		{"over_max_batch", ConfigUpdate{MaxBatch: intPtr(501)}},
	}
	for _, tc := range errorCases {
		if _, _, err := MergeConfigUpdate(base, tc.upd); err == nil {
			t.Errorf("MergeConfigUpdate(%s) expected error, got nil", tc.name)
		}
	}
}

func TestPhase31_SaveAndLoadConfigAndLastReport(t *testing.T) {
	if _, _, err := SaveConfig(nil, ConfigUpdate{}); err == nil {
		t.Fatal("SaveConfig(nil) should fail")
	}

	db := openPhase31SeedDB(t, &database.Setting{})
	enabled := true
	dryRun := false
	mode := "imported_age"
	seedDays := 5.0
	impDays := 21.0
	minRatio := 2.0
	delFiles := true
	interval := "12h"
	maxBatch := 30

	saved, changed, err := SaveConfig(db, ConfigUpdate{
		Enabled:         &enabled,
		DryRun:          &dryRun,
		Mode:            &mode,
		MinSeedDays:     &seedDays,
		ImportedAgeDays: &impDays,
		MinRatio:        &minRatio,
		DeleteFiles:     &delFiles,
		DownloadRoots:   []string{"/dl/one", "/dl/two"},
		HasDownloadRoot: true,
		MediaRoots:      []string{"/media/tv"},
		HasMediaRoot:    true,
		Interval:        &interval,
		MaxBatch:        &maxBatch,
	})
	if err != nil || !changed {
		t.Fatalf("SaveConfig failed: err=%v changed=%v", err, changed)
	}
	if !saved.Enabled || saved.DryRun || saved.Mode != ModeImportedAge || saved.MaxBatch != 30 {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	// SaveConfig error propagation
	badMode := "invalid"
	if _, _, err := SaveConfig(db, ConfigUpdate{Mode: &badMode}); err == nil {
		t.Fatal("SaveConfig with invalid mode should fail")
	}

	// LoadConfig reads back from DB
	loaded := LoadConfig(db)
	if !loaded.Enabled || loaded.DryRun || loaded.Mode != ModeImportedAge ||
		loaded.MinSeedDays != 5.0 || loaded.ImportedAgeDays != 21.0 || loaded.MinRatio != 2.0 ||
		!loaded.DeleteFiles || len(loaded.DownloadRoots) != 2 || len(loaded.MediaRoots) != 1 ||
		loaded.Interval != "12h" || loaded.MaxBatch != 30 {
		t.Fatalf("LoadConfig mismatch: %+v", loaded)
	}

	// Env override takes precedence
	t.Setenv(SettingMaxBatch, "99")
	loadedEnv := LoadConfig(db)
	if loadedEnv.MaxBatch != 99 {
		t.Fatalf("LoadConfig env override = %d, want 99", loadedEnv.MaxBatch)
	}

	// LoadLastReport & saveLastReport (including nil db, corrupt JSON, >50 items truncation)
	if r := LoadLastReport(nil); r != nil {
		t.Fatalf("LoadLastReport(nil) = %+v, want nil", r)
	}
	if r := LoadLastReport(db); r != nil {
		t.Fatalf("LoadLastReport empty = %+v, want nil", r)
	}
	saveLastReport(nil, CleanupReport{Message: "ignored"})

	db.Save(&database.Setting{Key: SettingLastReport, Value: "{corrupt"})
	if r := LoadLastReport(db); r != nil {
		t.Fatalf("LoadLastReport corrupt = %+v, want nil", r)
	}

	items := make([]CleanupCandidate, 60)
	for i := range items {
		items[i] = CleanupCandidate{Hash: "h", Name: "item"}
	}
	saveLastReport(db, CleanupReport{
		StartedAt:     time.Now().UTC(),
		TotalTorrents: 60,
		Items:         items,
		Message:       "done",
	})
	gotReport := LoadLastReport(db)
	if gotReport == nil || gotReport.Message != "done" || len(gotReport.Items) != 50 {
		t.Fatalf("LoadLastReport truncated = %+v, want 50 items", gotReport)
	}
}

func TestPhase31_LoadSyncedWatchedIndexAndHelpers(t *testing.T) {
	if idx := loadSyncedWatchedIndex(nil); len(idx) != 0 {
		t.Fatalf("nil db index should be empty: %v", idx)
	}

	// DB without MediaSyncHistory table
	dbNoTable := openPhase31SeedDB(t, &database.Setting{})
	if idx := loadSyncedWatchedIndex(dbNoTable); len(idx) != 0 {
		t.Fatalf("missing table index should be empty: %v", idx)
	}

	// DB with MediaSyncHistory rows
	db := openPhase31SeedDB(t, &database.MediaSyncHistory{})
	rows := []database.MediaSyncHistory{
		{SyncKey: "k1", SubscriptionID: 1, Season: 0, Episode: 3, Status: "synced"},
		{SyncKey: "k2", SubscriptionID: 2, Season: 2, Episode: 5, Status: "synced"},
		{SyncKey: "k3", SubscriptionID: 3, Season: 1, Episode: 1, Status: "failed"},
		{SyncKey: "k4", SubscriptionID: 0, Season: 1, Episode: 2, Status: "synced"},
	}
	for _, r := range rows {
		if err := db.Create(&r).Error; err != nil {
			t.Fatalf("insert history: %v", err)
		}
	}
	idx := loadSyncedWatchedIndex(db)
	if len(idx) != 2 || !idx[WatchedEpisodeKey{SubscriptionID: 1, Season: 1, Episode: 3}] ||
		!idx[WatchedEpisodeKey{SubscriptionID: 2, Season: 2, Episode: 5}] {
		t.Fatalf("unexpected watched index: %+v", idx)
	}

	// isQBittorrentDownloader
	if isQBittorrentDownloader(nil) {
		t.Error("nil downloader should be false")
	}
	if !isQBittorrentDownloader(&phase31StubDownloader{name: "qBittorrent"}) {
		t.Error("qBittorrent downloader should be true")
	}
	if isQBittorrentDownloader(&phase31StubDownloader{name: "Transmission"}) {
		t.Error("Transmission downloader should be false")
	}

	// isFilesystemRoot
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"", true},
		{".", true},
		{"/", true},
		{"C:", true},
		{"C:/", true},
		{"/downloads", false},
		{"C:/downloads", false},
	} {
		if got := isFilesystemRoot(tc.path); got != tc.want {
			t.Errorf("isFilesystemRoot(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
