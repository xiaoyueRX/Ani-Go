package seedcleanup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type stubQBDownloader struct {
	name        string
	tasks       []core.DownloadTask
	deleted     []string
	deleteFiles []bool
}

func (s *stubQBDownloader) Name() string {
	if s.name == "" {
		return "qBittorrent"
	}
	return s.name
}
func (s *stubQBDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }
func (s *stubQBDownloader) List(context.Context) ([]core.DownloadTask, error)   { return s.tasks, nil }
func (s *stubQBDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (s *stubQBDownloader) Delete(_ context.Context, hash string, deleteFiles bool) error {
	s.deleted = append(s.deleted, hash)
	s.deleteFiles = append(s.deleteFiles, deleteFiles)
	return nil
}
func (s *stubQBDownloader) Pause(context.Context, string) error  { return nil }
func (s *stubQBDownloader) Resume(context.Context, string) error { return nil }
func (s *stubQBDownloader) IsAvailable(context.Context) bool     { return true }

func newCleanupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "cleanup.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.Setting{}, &database.MediaSyncHistory{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

func TestSeedCleanup_DryRunAndPolicyModes(t *testing.T) {
	db := newCleanupTestDB(t)
	now := time.Now().UTC()
	oldOrg := now.Add(-20 * 24 * time.Hour)
	recentOrg := now.Add(-3 * 24 * time.Hour)

	db.Save(&database.Setting{Key: "TV_BASE_PATH", Value: "/TV/Anime"})

	hWatchedReady := strings.Repeat("1", 40)
	hWatchedShortSeed := strings.Repeat("2", 40)
	hExpiredRatioOK := strings.Repeat("3", 40)
	hExpiredLowRatio := strings.Repeat("4", 40)
	hUnorganized := strings.Repeat("5", 40)
	hUnmanaged := strings.Repeat("6", 40)

	eps := []database.Episode{
		{SubscriptionID: 1, Season: 1, Number: 1, Status: "organized", TorrentHash: hWatchedReady, FinalPath: "/TV/Anime/Show/S01E01.mkv", OrganizedAt: &recentOrg, Watched: true},
		{SubscriptionID: 1, Season: 1, Number: 2, Status: "organized", TorrentHash: hWatchedShortSeed, FinalPath: "/TV/Anime/Show/S01E02.mkv", OrganizedAt: &recentOrg, Watched: true},
		{SubscriptionID: 1, Season: 1, Number: 3, Status: "organized", TorrentHash: hExpiredRatioOK, FinalPath: "/TV/Anime/Show/S01E03.mkv", OrganizedAt: &oldOrg, Watched: false},
		{SubscriptionID: 1, Season: 1, Number: 4, Status: "organized", TorrentHash: hExpiredLowRatio, FinalPath: "/TV/Anime/Show/S01E04.mkv", OrganizedAt: &oldOrg, Watched: false},
		{SubscriptionID: 1, Season: 1, Number: 5, Status: "downloaded", TorrentHash: hUnorganized, FinalPath: "", OrganizedAt: nil, Watched: true},
	}
	for i := range eps {
		if err := db.Create(&eps[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	dl := &stubQBDownloader{
		tasks: []core.DownloadTask{
			{Hash: hWatchedReady, Name: "Watched-Seeded-8d", Progress: 1, Status: "uploading", SavePath: "/downloads/anime", ContentPath: "/downloads/anime/ep1.mkv", Size: 1000, Ratio: 0.4, SeedingTime: 8 * 86400},
			{Hash: hWatchedShortSeed, Name: "Watched-Seeded-2d", Progress: 1, Status: "uploading", SavePath: "/downloads/anime", ContentPath: "/downloads/anime/ep2.mkv", Size: 1000, Ratio: 2.0, SeedingTime: 2 * 86400},
			{Hash: hExpiredRatioOK, Name: "Expired-20d-Ratio1.5", Progress: 1, Status: "stalledUP", SavePath: "/downloads/anime", ContentPath: "/downloads/anime/ep3.mkv", Size: 2000, Ratio: 1.5, SeedingTime: 10 * 86400},
			{Hash: hExpiredLowRatio, Name: "Expired-20d-Ratio0.3", Progress: 1, Status: "stalledUP", SavePath: "/downloads/anime", ContentPath: "/downloads/anime/ep4.mkv", Size: 2000, Ratio: 0.3, SeedingTime: 10 * 86400},
			{Hash: hUnorganized, Name: "Not-Organized", Progress: 1, Status: "uploading", SavePath: "/downloads/anime", ContentPath: "/downloads/anime/ep5.mkv", Size: 1000, Ratio: 5.0, SeedingTime: 30 * 86400},
			{Hash: hUnmanaged, Name: "Private-Unmanaged", Progress: 1, Status: "uploading", SavePath: "/downloads/private", ContentPath: "/downloads/private/x.mkv", Size: 1000, Ratio: 5.0, SeedingTime: 30 * 86400},
		},
	}

	// 1. watched_and_seeded + dry_run=true：只命中 hWatchedReady，且绝对不调用 dl.Delete
	modeWatched := string(ModeWatchedAndSeeded)
	dryTrue := true
	minSeed := 7.0
	rep1, err := Run(context.Background(), db, dl, RunOptions{
		DryRun:         &dryTrue,
		ConfigOverride: &ConfigUpdate{Mode: &modeWatched, MinSeedDays: &minSeed},
	})
	if err != nil {
		t.Fatalf("dry-run 失败: %v", err)
	}
	if !rep1.DryRun || rep1.EligibleCount != 1 || rep1.DeletedCount != 0 || len(dl.deleted) != 0 || rep1.ReclaimedBytes != 1000 {
		t.Fatalf("watched_and_seeded dry-run 结果异常: %+v deleted=%v", rep1, dl.deleted)
	}
	if rep1.SkipReasons["seed_days_insufficient"] != 1 || rep1.SkipReasons["unwatched"] != 2 || rep1.SkipReasons["not_organized"] != 1 || rep1.SkipReasons["unmanaged"] != 1 {
		t.Fatalf("跳过原因统计不符预期: %+v", rep1.SkipReasons)
	}

	// 2. imported_age + dry_run=true：只命中 hExpiredRatioOK
	modeImported := string(ModeImportedAge)
	impDays := 14.0
	minRatio := 1.0
	rep2, err := Run(context.Background(), db, dl, RunOptions{
		DryRun:         &dryTrue,
		ConfigOverride: &ConfigUpdate{Mode: &modeImported, ImportedAgeDays: &impDays, MinRatio: &minRatio},
	})
	if err != nil {
		t.Fatalf("imported_age dry-run 失败: %v", err)
	}
	if rep2.EligibleCount != 1 || rep2.ReclaimedBytes != 2000 || rep2.SkipReasons["ratio_insufficient"] != 1 {
		t.Fatalf("imported_age 结果异常: %+v", rep2)
	}

	// 3. either + dry_run=false：命中 hWatchedReady + hExpiredRatioOK 并以 deleteFiles=true 清理下载目录源件
	modeEither := string(ModeEither)
	dryFalse := false
	delTrue := true
	rep3, err := Run(context.Background(), db, dl, RunOptions{
		DryRun: &dryFalse,
		ConfigOverride: &ConfigUpdate{
			Mode:            &modeEither,
			MinSeedDays:     &minSeed,
			ImportedAgeDays: &impDays,
			MinRatio:        &minRatio,
			DeleteFiles:     &delTrue,
		},
	})
	if err != nil {
		t.Fatalf("either 实删失败: %v", err)
	}
	if rep3.DeletedCount != 2 || len(dl.deleted) != 2 || dl.deleted[0] != hWatchedReady || dl.deleted[1] != hExpiredRatioOK {
		t.Fatalf("either 实删结果异常: %+v deleted=%v", rep3, dl.deleted)
	}
	if !dl.deleteFiles[0] || !dl.deleteFiles[1] {
		t.Fatalf("预期下载目录内安全种子传入 deleteFiles=true: %v", dl.deleteFiles)
	}
}

func TestPathGuard_HardRejectsMediaLibraryAndSymlinks(t *testing.T) {
	db := newCleanupTestDB(t)
	now := time.Now().UTC()
	oldOrg := now.Add(-30 * 24 * time.Hour)

	tmp := t.TempDir()
	mediaDir := filepath.Join(tmp, "media", "anime")
	dlDir := filepath.Join(tmp, "downloads")
	if err := os.MkdirAll(mediaDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dlDir, 0755); err != nil {
		t.Fatal(err)
	}
	// 创建指向媒体库的符号链接，验证路径校验层能穿透识别并硬拒绝
	symlinkToMedia := filepath.Join(dlDir, "sneaky-link")
	if err := os.Symlink(mediaDir, symlinkToMedia); err != nil {
		t.Fatal(err)
	}

	db.Save(&database.Setting{Key: "TV_BASE_PATH", Value: mediaDir})

	cases := []struct {
		name        string
		hash        string
		savePath    string
		contentPath string
		finalPath   string
		wantCode    string
		wantErr     error
	}{
		{
			name:        "内置 /TV 根目录硬拒绝",
			hash:        strings.Repeat("a", 40),
			savePath:    "/TV/Anime/Show",
			contentPath: "/TV/Anime/Show/S01E01.mkv",
			finalPath:   "/TV/Anime/Show/S01E01.mkv",
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "TV_BASE_PATH 子目录硬拒绝",
			hash:        strings.Repeat("b", 40),
			savePath:    filepath.Join(mediaDir, "Frieren"),
			contentPath: filepath.Join(mediaDir, "Frieren", "S01E01.mkv"),
			finalPath:   filepath.Join(mediaDir, "Frieren", "S01E01.mkv"),
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "媒体库祖先目录硬拒绝（防止误删父目录波及媒体库）",
			hash:        strings.Repeat("c", 40),
			savePath:    filepath.Join(tmp, "media"),
			contentPath: filepath.Join(tmp, "media", "anime"),
			finalPath:   filepath.Join(mediaDir, "Show", "S01E01.mkv"),
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "符号链接穿透指向媒体库硬拒绝",
			hash:        strings.Repeat("d", 40),
			savePath:    symlinkToMedia,
			contentPath: filepath.Join(symlinkToMedia, "S01E01.mkv"),
			finalPath:   filepath.Join(mediaDir, "Show", "S01E01.mkv"),
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "空路径且 deleteFiles=true 硬拒绝",
			hash:        strings.Repeat("e", 40),
			savePath:    "",
			contentPath: "",
			finalPath:   filepath.Join(mediaDir, "Show", "S01E01.mkv"),
			wantCode:    ReasonPathGuardEmptyPath,
			wantErr:     ErrUnsafeDeletePath,
		},
		{
			name:        "不在允许的下载根目录白名单内硬拒绝",
			hash:        strings.Repeat("f", 40),
			savePath:    filepath.Join(tmp, "other_dir"),
			contentPath: filepath.Join(tmp, "other_dir", "ep.mkv"),
			finalPath:   filepath.Join(mediaDir, "Show", "S01E01.mkv"),
			wantCode:    ReasonPathGuardOutsideRoot,
			wantErr:     ErrOutsideDownloadRoot,
		},
	}

	var tasks []core.DownloadTask
	for i, tc := range cases {
		if err := db.Create(&database.Episode{
			SubscriptionID: uint(i + 1),
			Season:         1,
			Number:         1,
			Status:         "organized",
			TorrentHash:    tc.hash,
			FinalPath:      tc.finalPath,
			OrganizedAt:    &oldOrg,
			Watched:        true,
		}).Error; err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, core.DownloadTask{
			Hash:        tc.hash,
			Name:        tc.name,
			Progress:    1,
			Status:      "uploading",
			SavePath:    tc.savePath,
			ContentPath: tc.contentPath,
			Ratio:       3.0,
			SeedingTime: 30 * 86400,
			Size:        500,
		})
	}

	// 验证 PathGuard 单元校验与 Engine 实删路径的双重拦截
	cfg := DefaultConfig()
	cfg.DownloadRoots = []string{dlDir}
	guard := BuildPathGuard(db, cfg)
	for i, tc := range cases {
		code, err := guard.ValidateTorrentForDelete(tasks[i], []database.Episode{{FinalPath: tc.finalPath}}, true)
		if code != tc.wantCode || !errors.Is(err, tc.wantErr) {
			t.Fatalf("[%s] 路径防线预期 (%s, %v)，实际 (%s, %v)", tc.name, tc.wantCode, tc.wantErr, code, err)
		}
	}

	dl := &stubQBDownloader{tasks: tasks}
	dryFalse := false
	delTrue := true
	modeEither := string(ModeEither)
	rep, err := Run(context.Background(), db, dl, RunOptions{
		DryRun: &dryFalse,
		ConfigOverride: &ConfigUpdate{
			Mode:          &modeEither,
			DeleteFiles:   &delTrue,
			DownloadRoots: []string{dlDir},
		},
	})
	if err != nil {
		t.Fatalf("执行清旧种意外报错: %v", err)
	}
	if rep.DeletedCount != 0 || len(dl.deleted) != 0 || rep.RejectedPathCount != len(cases) {
		t.Fatalf("高危路径必须 100%% 硬拒绝且零删除调用: rep=%+v deleted=%v", rep, dl.deleted)
	}
}

func TestSeedCleanup_RejectsNonQBittorrentDownloader(t *testing.T) {
	db := newCleanupTestDB(t)
	tr := &stubQBDownloader{name: "Transmission"}
	_, err := Run(context.Background(), db, tr, RunOptions{})
	if err == nil || !strings.Contains(err.Error(), "qBittorrent") {
		t.Fatalf("非 qBittorrent 下载器应拒绝执行清旧种，实际 err=%v", err)
	}
}
