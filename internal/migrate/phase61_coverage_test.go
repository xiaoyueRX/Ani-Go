package migrate

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func openPhase61SQLite(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), name+".db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite %s: %v", name, err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("underlying sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func setupPhase61TargetDB(t *testing.T) *gorm.DB {
	t.Helper()
	prev := database.DB
	target := openPhase61SQLite(t, "target")
	if err := target.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.DownloadRecord{}); err != nil {
		t.Fatalf("AutoMigrate target: %v", err)
	}
	database.DB = target
	t.Cleanup(func() { database.DB = prev })
	return target
}

func TestPhase61TableNames(t *testing.T) {
	if got := (abAnime{}).TableName(); got != "anime" {
		t.Fatalf("abAnime.TableName() = %q, want %q", got, "anime")
	}
	if got := (abEpisode{}).TableName(); got != "episode" {
		t.Fatalf("abEpisode.TableName() = %q, want %q", got, "episode")
	}
}

func TestPhase61DetectSource_ValidAndIncompleteSchemas(t *testing.T) {
	t.Run("empty_db_returns_empty_source", func(t *testing.T) {
		db := openPhase61SQLite(t, "empty")
		if got := detectSource(db); got != "" {
			t.Fatalf("detectSource(empty) = %q, want empty", got)
		}
	})

	t.Run("missing_episode_table_returns_empty", func(t *testing.T) {
		db := openPhase61SQLite(t, "only_anime")
		if err := db.AutoMigrate(&abAnime{}); err != nil {
			t.Fatalf("migrate abAnime: %v", err)
		}
		if got := detectSource(db); got != "" {
			t.Fatalf("detectSource(only_anime) = %q, want empty", got)
		}
	})

	t.Run("missing_required_columns_returns_empty", func(t *testing.T) {
		db := openPhase61SQLite(t, "bad_cols")
		if err := db.Exec(`CREATE TABLE anime (id INTEGER PRIMARY KEY, name TEXT)`).Error; err != nil {
			t.Fatalf("create anime: %v", err)
		}
		if err := db.Exec(`CREATE TABLE episode (id INTEGER PRIMARY KEY, anime_id INTEGER)`).Error; err != nil {
			t.Fatalf("create episode: %v", err)
		}
		if got := detectSource(db); got != "" {
			t.Fatalf("detectSource(bad_cols) = %q, want empty", got)
		}
	})

	t.Run("complete_autobangumi_schema_detected", func(t *testing.T) {
		db := openPhase61SQLite(t, "valid_ab")
		if err := db.AutoMigrate(&abAnime{}, &abEpisode{}); err != nil {
			t.Fatalf("migrate ab schema: %v", err)
		}
		if got := detectSource(db); got != SourceAutoBangumi {
			t.Fatalf("detectSource(valid_ab) = %q, want %q", got, SourceAutoBangumi)
		}
	})
}

func TestPhase61WriteMigration_CommitAndRollback(t *testing.T) {
	target := setupPhase61TargetDB(t)

	t.Run("success_commits_changes", func(t *testing.T) {
		st, err := writeMigration(func(tx *gorm.DB, s *Stats) error {
			en := true
			if err := tx.Create(&database.Subscription{TitleCN: "Commit Show", Season: 1, Enabled: &en}).Error; err != nil {
				return err
			}
			s.Subscriptions++
			return nil
		})
		if err != nil {
			t.Fatalf("writeMigration commit failed: %v", err)
		}
		if st.Subscriptions != 1 {
			t.Fatalf("expected 1 subscription, got %+v", st)
		}
		var count int64
		target.Model(&database.Subscription{}).Where("title_cn = ?", "Commit Show").Count(&count)
		if count != 1 {
			t.Fatalf("expected committed row in DB, got count=%d", count)
		}
	})

	t.Run("error_rolls_back_transaction", func(t *testing.T) {
		sentinel := errors.New("boom-rollback")
		st, err := writeMigration(func(tx *gorm.DB, s *Stats) error {
			en := true
			if err := tx.Create(&database.Subscription{TitleCN: "Rollback Show", Season: 1, Enabled: &en}).Error; err != nil {
				return err
			}
			s.Subscriptions++
			return sentinel
		})
		if err == nil || !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "导入已回滚") {
			t.Fatalf("expected rollback error wrapping sentinel, got st=%+v err=%v", st, err)
		}
		var count int64
		target.Model(&database.Subscription{}).Where("title_cn = ?", "Rollback Show").Count(&count)
		if count != 0 {
			t.Fatalf("expected rolled-back row count=0, got %d", count)
		}
	})
}

func TestPhase61MigrateAutoBangumi_DedupeMetadataAndErrors(t *testing.T) {
	target := setupPhase61TargetDB(t)

	shows := []abAnime{
		{ID: 1, Title: "Frieren", BgmID: "400602", Season: 1, Type: "TV", Enable: 1, TotalEpisodes: 28, Filter: `["1080p"]`, Directory: "/TV/Frieren"},
		{ID: 2, Title: "Suzume", TmdbID: "916224", Season: 0, Type: "movie", Enable: 0, TotalEpisodes: 1},
	}
	episodes := []abEpisode{
		{ID: 10, AnimeID: 1, Title: "EP 01", Season: 0, EpisodeNumber: 1, TorrentHash: "hash-01", TorrentName: "frieren-01.mkv", TorrentURL: "https://example.com/1.torrent", Status: "organized", FileSize: 1024},
		{ID: 11, AnimeID: 2, Title: "Movie Full", Season: 1, EpisodeNumber: 1, TorrentHash: "", TorrentName: "suzume.mkv", TorrentURL: "https://example.com/suzume.torrent", Status: "downloading", FileSize: 2048},
	}

	st1, err := writeMigration(func(tx *gorm.DB, st *Stats) error {
		return migrateAutoBangumi(tx, st, shows, episodes)
	})
	if err != nil {
		t.Fatalf("first migrateAutoBangumi failed: %v", err)
	}
	if st1.Subscriptions != 2 || st1.Episodes != 2 || st1.Downloads != 1 || st1.Skipped != 0 {
		t.Fatalf("unexpected first migration stats: %+v", st1)
	}

	// 验证重复导入触发全量跳过（订阅 + 剧集 + 下载记录）
	st2, err := writeMigration(func(tx *gorm.DB, st *Stats) error {
		return migrateAutoBangumi(tx, st, shows, episodes)
	})
	if err != nil {
		t.Fatalf("second migrateAutoBangumi failed: %v", err)
	}
	if st2.Subscriptions != 0 || st2.Episodes != 0 || st2.Downloads != 0 || st2.Skipped != 5 {
		t.Fatalf("expected all 5 records skipped on re-import, got %+v", st2)
	}

	// 验证孤儿剧集引用不存在的 AnimeID 返回错误并回滚
	_, err = writeMigration(func(tx *gorm.DB, st *Stats) error {
		return migrateAutoBangumi(tx, st, nil, []abEpisode{
			{ID: 99, AnimeID: 999, Title: "Orphan EP", EpisodeNumber: 1},
		})
	})
	if err == nil || !strings.Contains(err.Error(), "找不到源订阅") {
		t.Fatalf("expected missing source subscription error, got %v", err)
	}

	// 验证元数据提供方正确写入
	var subs []database.Subscription
	if err := target.Order("title_cn asc").Find(&subs).Error; err != nil {
		t.Fatalf("query migrated subs: %v", err)
	}
	if len(subs) != 2 || subs[0].MetadataProvider != "BGM.tv" || subs[1].MetadataProvider != "TMDB" {
		t.Fatalf("unexpected migrated metadata providers: %+v", subs)
	}
}
