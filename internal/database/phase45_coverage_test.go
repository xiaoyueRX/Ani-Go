package database

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openPhase45DB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	if err := db.AutoMigrate(&Subscription{}, &Episode{}, &Setting{}, &User{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestPhase45_DBInitAndHelpers(t *testing.T) {
	origDB := DB
	t.Cleanup(func() { DB = origDB })

	// 1. os.MkdirAll failure: parent path is an existing regular file
	tmpDir := t.TempDir()
	blocker := filepath.Join(tmpDir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if err := Init(filepath.Join(blocker, "sub.db")); err == nil || !strings.Contains(err.Error(), "创建数据库目录") {
		t.Fatalf("expected mkdir error, got %v", err)
	}

	// 2. Init with query params (? separator -> &) and legacy idx_episodes_torrent_hash drop
	dbFile := filepath.Join(tmpDir, "phase45.db")
	if err := Init(dbFile + "?cache=shared"); err != nil {
		t.Fatalf("Init with query params failed: %v", err)
	}
	if err := DB.Exec("CREATE INDEX idx_episodes_torrent_hash ON episodes(torrent_hash)").Error; err != nil {
		t.Fatalf("create legacy index: %v", err)
	}
	// Re-init should drop idx_episodes_torrent_hash cleanly
	if err := Init(dbFile); err != nil {
		t.Fatalf("re-Init failed: %v", err)
	}
	if DB.Migrator().HasIndex(&Episode{}, "idx_episodes_torrent_hash") {
		t.Fatalf("expected idx_episodes_torrent_hash to be dropped")
	}

	// 3. LoadSettingsMap & GetSettingOptional edge cases
	if m := LoadSettingsMap(nil); len(m) != 0 {
		t.Fatalf("expected empty map for nil db, got %v", m)
	}
	if v, ok, err := GetSettingOptional(nil, "k"); err != nil || ok || v != "" {
		t.Fatalf("expected empty for nil db, got %q %v %v", v, ok, err)
	}

	emptyDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open empty db: %v", err)
	}
	// settings table does not exist -> error branches
	if m := LoadSettingsMap(emptyDB); len(m) != 0 {
		t.Fatalf("expected empty map on query error, got %v", m)
	}
	if _, _, err := GetSettingOptional(emptyDB, "k"); err == nil {
		t.Fatalf("expected error when settings table missing")
	}

	// 4. InitDefaultUser branches
	DB = emptyDB
	if err := InitDefaultUser(func(s string) (string, error) { return "h:" + s, nil }); err == nil {
		t.Fatalf("expected error when users table missing")
	}

	DB = openPhase45DB(t)
	t.Setenv("ANIGO_ADMIN_PASSWORD", "123") // < 6 bytes
	if err := InitDefaultUser(func(s string) (string, error) { return "h:" + s, nil }); err == nil {
		t.Fatalf("expected password length error")
	}
	t.Setenv("ANIGO_ADMIN_PASSWORD", strings.Repeat("a", 73)) // > 72 bytes
	if err := InitDefaultUser(func(s string) (string, error) { return "h:" + s, nil }); err == nil {
		t.Fatalf("expected password >72 length error")
	}
	t.Setenv("ANIGO_ADMIN_PASSWORD", "validpass123")
	if err := InitDefaultUser(func(string) (string, error) { return "", errors.New("hash boom") }); err == nil {
		t.Fatalf("expected hashFunc error")
	}
	if err := InitDefaultUser(func(s string) (string, error) { return "hash:" + s, nil }); err != nil {
		t.Fatalf("expected InitDefaultUser success, got %v", err)
	}
	// Second call skips because count > 0
	if err := InitDefaultUser(func(string) (string, error) { return "", errors.New("should not run") }); err != nil {
		t.Fatalf("expected skip when user exists, got %v", err)
	}
}

func TestPhase45_SubscriptionAndMovieProgressBranches(t *testing.T) {
	db := openPhase45DB(t)

	// TMDBIdentity: movie type with tv/123 -> returns "", ""
	s := Subscription{
		MetadataProvider: "TMDB",
		MetadataID:       "tv/12345",
		AnimeType:        "movie",
	}
	if canon, lookup := s.TMDBIdentity(); canon != "" || lookup != "" {
		t.Fatalf("expected empty TMDBIdentity for mismatched movie prefix, got %q %q", canon, lookup)
	}

	// Create valid subscription then exercise UpdateSubscription branches
	sub := Subscription{
		TitleCN:          "测试番剧",
		Season:           1,
		TotalEpisodes:    1,
		AnimeType:        "tv",
		BangumiID:        "bgm-1",
		MikanID:          "mikan-1",
		RSSURL:           "https://example.invalid/rss",
		MetadataProvider: "Bangumi",
		MetadataID:       "100",
		TMDBID:           "tv/999",
	}
	if err := CreateSubscription(db, &sub); err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}

	// Update nonexistent ID -> error
	if _, err := UpdateSubscription(db, 999999, map[string]interface{}{"title_cn": "x"}); err == nil {
		t.Fatalf("expected error for missing subscription")
	}

	// Change bangumi_id -> auto-clears mikan_id & rss_url
	updated, err := UpdateSubscription(db, sub.ID, map[string]interface{}{
		"bangumi_id": "bgm-2",
	})
	if err != nil {
		t.Fatalf("UpdateSubscription bangumi_id: %v", err)
	}
	if updated.MikanID != "" || updated.RSSURL != "" {
		t.Fatalf("expected mikan_id & rss_url cleared, got mikan=%q rss=%q", updated.MikanID, updated.RSSURL)
	}

	// Set mikan_id & rss_url back, then change mikan_id -> auto-clears rss_url
	if _, err := UpdateSubscription(db, sub.ID, map[string]interface{}{
		"mikan_id": "mikan-2",
		"rss_url":  "https://example.invalid/rss2",
	}); err != nil {
		t.Fatalf("restore mikan_id/rss_url: %v", err)
	}
	updated, err = UpdateSubscription(db, sub.ID, map[string]interface{}{
		"mikan_id": "mikan-3",
	})
	if err != nil {
		t.Fatalf("UpdateSubscription mikan_id: %v", err)
	}
	if updated.RSSURL != "" {
		t.Fatalf("expected rss_url cleared on mikan_id change, got %q", updated.RSSURL)
	}

	// Change anime_type to movie with TotalEpisodes == 1 -> triggers changedMovie SyncEpisodeProgress
	updated, err = UpdateSubscription(db, sub.ID, map[string]interface{}{
		"anime_type": "movie",
	})
	if err != nil {
		t.Fatalf("UpdateSubscription anime_type=movie: %v", err)
	}
	if updated.AnimeType != "movie" {
		t.Fatalf("expected movie, got %q", updated.AnimeType)
	}

	// Change metadata_provider/metadata_id to TMDB mismatch with movie -> ErrTMDBKindMismatch
	if _, err := UpdateSubscription(db, sub.ID, map[string]interface{}{
		"metadata_provider": "TMDB",
		"metadata_id":       "tv/555",
	}); !errors.Is(err, ErrTMDBKindMismatch) {
		t.Fatalf("expected ErrTMDBKindMismatch, got %v", err)
	}

	// Movie progress branches:
	// 1) RecoverLegacyMovieFeatures on non-movie -> false, nil
	if changed, err := RecoverLegacyMovieFeatures(db, Subscription{Model: gorm.Model{ID: 1}, AnimeType: "tv"}, nil, false); err != nil || changed {
		t.Fatalf("expected false, nil for non-movie, got %v %v", changed, err)
	}

	// 2) legacyMovieRelease mismatch on OriginalName vs stem
	hash := strings.Repeat("a", 40)
	resKey := EpisodeFileReservationKey(updated.ID, hash, "MovieName.mkv")
	now := time.Now()
	badEp := Episode{
		SubscriptionID: updated.ID,
		Number:         0,
		Status:         "organized",
		TorrentHash:    hash,
		SourceFile:     "MovieName.mkv",
		OriginalName:   "CompletelyDifferent",
		FinalPath:      "/TV/MovieName.mkv",
		FileSize:       1024,
		SourceModTime:  now.Unix(),
		OrganizedAt:    &now,
		ReservationKey: &resKey,
	}
	if legacyMovieRelease(badEp, updated) {
		t.Fatalf("expected legacyMovieRelease=false when OriginalName mismatches")
	}

	// 3) Valid legacy movie episode -> migrateMovieFeatures marks movie_feature=true and syncs progress
	goodFile := "[SubGrp] 测试番剧 [1080p].mkv"
	goodKey := EpisodeFileReservationKey(updated.ID, hash, goodFile)
	goodEp := Episode{
		SubscriptionID: updated.ID,
		Number:         0,
		Status:         "organized",
		GroupName:      "SubGrp",
		TorrentHash:    hash,
		DownloadRoot:   "/downloads",
		SourceFile:     goodFile,
		OriginalName:   strings.TrimSuffix(goodFile, ".mkv"),
		FinalPath:      "/TV/" + goodFile,
		FileSize:       2048,
		SourceModTime:  now.Unix(),
		OrganizedAt:    &now,
		ReservationKey: &goodKey,
	}
	if err := db.Create(&goodEp).Error; err != nil {
		t.Fatalf("create goodEp: %v", err)
	}
	if err := migrateMovieFeatures(db); err != nil {
		t.Fatalf("migrateMovieFeatures: %v", err)
	}
	var refreshed Episode
	if err := db.First(&refreshed, goodEp.ID).Error; err != nil {
		t.Fatalf("reload ep: %v", err)
	}
	if refreshed.MovieFeature == nil || !*refreshed.MovieFeature {
		t.Fatalf("expected MovieFeature=true after migrateMovieFeatures")
	}
}
