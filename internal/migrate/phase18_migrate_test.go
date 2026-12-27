package migrate

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func setupPhase18TargetDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open memory target db failed: %v", err)
	}
	if err := db.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.DownloadRecord{}); err != nil {
		t.Fatalf("automigrate target db failed: %v", err)
	}
	orig := database.DB
	database.DB = db
	t.Cleanup(func() {
		database.DB = orig
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
	})
	return db
}

func openTempSQLite(t *testing.T, name string) (*gorm.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatalf("open temp sqlite %s failed: %v", name, err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
	})
	return db, path
}

func TestPhase18_EmptySourceDBAndUnsupportedSchema(t *testing.T) {
	setupPhase18TargetDB(t)

	// 1. 空表 AutoBangumi 源库：应成功返回 0 迁移记录
	emptyAB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err := emptyAB.AutoMigrate(&abAnime{}, &abEpisode{}); err != nil {
		t.Fatal(err)
	}
	st, err := MigrateFrom(emptyAB)
	if err != nil {
		t.Fatalf("empty AutoBangumi db migration failed: %v", err)
	}
	if st.Subscriptions != 0 || st.Episodes != 0 || st.Downloads != 0 || st.Skipped != 0 {
		t.Fatalf("expected all-zero stats for empty db, got %+v", st)
	}

	// 2. 缺少 anime/episode 表的未知 SQLite 结构应报错
	unknownDB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err := unknownDB.Exec("CREATE TABLE dummy (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateFrom(unknownDB); err == nil || !strings.Contains(err.Error(), "不支持此 SQLite 结构") {
		t.Fatalf("expected unsupported schema error, got: %v", err)
	}
}

func TestPhase18_LegacySchemaCompatAndIdempotentRetries(t *testing.T) {
	target := setupPhase18TargetDB(t)
	src, srcPath := openTempSQLite(t, "legacy_ab.db")

	// 使用最小旧表列集建表（验证旧版 AutoBangumi 表结构兼容）
	if err := src.AutoMigrate(&abAnime{}, &abEpisode{}); err != nil {
		t.Fatal(err)
	}

	// 包含 Season=0 默认归 1、TMDB-only 元数据、不同大小写 Type、以及无 TorrentHash 的旧剧集记录
	shows := []abAnime{
		{Title: "剧场版示例", TmdbID: "9988", Season: 0, Type: "MOVIE", Enable: 1, TotalEpisodes: 1, Directory: "/media/movies"},
		{Title: "OVA示例", Season: 2, Type: "ova", Enable: 0, TotalEpisodes: 4},
		{Title: "未知类型示例", Season: 1, Type: "special", Enable: 1},
	}
	for i := range shows {
		if err := src.Create(&shows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	eps := []abEpisode{
		{AnimeID: shows[0].ID, Title: "第1话", Season: 0, EpisodeNumber: 1, Status: "organized", TorrentURL: "https://example.invalid/m.torrent", TorrentName: "movie.mkv"},
		{AnimeID: shows[1].ID, Title: "第1话", Season: 2, EpisodeNumber: 1, Status: "downloading", TorrentHash: "H1", TorrentURL: "https://example.invalid/ova1.torrent"},
		{AnimeID: shows[2].ID, Title: "第1话", Season: 1, EpisodeNumber: 1, Status: "unknown_status", TorrentHash: "H2", TorrentURL: ""},
	}
	for i := range eps {
		if err := src.Create(&eps[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	st1, err := MigrateFromPath(srcPath)
	if err != nil {
		t.Fatalf("first migration failed: %v", err)
	}
	if st1.Subscriptions != 3 || st1.Episodes != 3 || st1.Downloads != 1 {
		t.Fatalf("first migration stats mismatch: %+v", st1)
	}

	// 验证字段映射与默认值
	var movieSub database.Subscription
	if err := target.Where("title_cn = ?", "剧场版示例").First(&movieSub).Error; err != nil {
		t.Fatal(err)
	}
	if movieSub.Season != 1 || movieSub.AnimeType != "Movie" || movieSub.MetadataProvider != "TMDB" || movieSub.MetadataID != "9988" {
		t.Fatalf("movie sub mapping mismatch: %+v", movieSub)
	}
	var ovaSub database.Subscription
	if err := target.Where("title_cn = ?", "OVA示例").First(&ovaSub).Error; err != nil {
		t.Fatal(err)
	}
	if ovaSub.AnimeType != "OVA" || ovaSub.Enabled == nil || *ovaSub.Enabled {
		t.Fatalf("ova sub mapping mismatch: %+v", ovaSub)
	}
	var epNoHash database.Episode
	if err := target.Where("subscription_id = ?", movieSub.ID).First(&epNoHash).Error; err != nil {
		t.Fatal(err)
	}
	if epNoHash.Season != 1 || epNoHash.Status != "downloaded" {
		t.Fatalf("episode default season/status mismatch: %+v", epNoHash)
	}

	// 重复迁移幂等性：第二次执行应全部跳过，不重复建表行
	st2, err := MigrateFromPath(srcPath)
	if err != nil {
		t.Fatalf("second migration failed: %v", err)
	}
	if st2.Subscriptions != 0 || st2.Episodes != 0 || st2.Downloads != 0 || st2.Skipped < 7 {
		t.Fatalf("second migration should be idempotent, got: %+v", st2)
	}
}

func TestPhase18_OrphanEpisodeRollbackAndAniRSSBoundaries(t *testing.T) {
	target := setupPhase18TargetDB(t)

	// 1. 孤儿剧集引用不存在的 AnimeID 必须整事务回滚
	badSrc, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err := badSrc.AutoMigrate(&abAnime{}, &abEpisode{}); err != nil {
		t.Fatal(err)
	}
	badSrc.Create(&abAnime{Title: "应回滚的番剧", Enable: 1})
	badSrc.Create(&abEpisode{AnimeID: 99999, Title: "孤儿剧集", EpisodeNumber: 1})

	if _, err := MigrateFrom(badSrc); err == nil || !strings.Contains(err.Error(), "导入已回滚") {
		t.Fatalf("expected rollback error for orphan episode, got: %v", err)
	}
	var count int64
	target.Model(&database.Subscription{}).Count(&count)
	if count != 0 {
		t.Fatalf("expected 0 subscriptions after rollback, got %d", count)
	}

	// 2. 带 UTF-8 BOM 的 ani-rss JSON 与重复导入幂等性
	dir := t.TempDir()
	bomJSON := append([]byte{0xef, 0xbb, 0xbf}, []byte(`[{"id":"s1","url":"https://example.invalid/rss1","title":"BOM番剧","ova":true,"match":["1080P"],"exclude":["720P"]}]`)...)
	bomPath := filepath.Join(dir, "ani.v2.json")
	if err := os.WriteFile(bomPath, bomJSON, 0600); err != nil {
		t.Fatal(err)
	}
	st, err := MigrateFromPath(bomPath)
	if err != nil || st.Subscriptions != 1 {
		t.Fatalf("BOM ani-rss import failed: %+v %v", st, err)
	}
	stRepeat, err := MigrateFromPath(bomPath)
	if err != nil || stRepeat.Subscriptions != 0 || stRepeat.Skipped != 1 {
		t.Fatalf("BOM ani-rss repeat should skip, got: %+v %v", stRepeat, err)
	}

	// 3. 缺少必填字段的 ani-rss JSON 报错
	invalidPath := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalidPath, []byte(`[{"id":"x","title":"无URL"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateFromPath(invalidPath); err == nil {
		t.Fatal("expected error for ani-rss entry missing url")
	}

	// 4. 缺少 ani.v2.json 的 ZIP 报错
	noManifestZip := filepath.Join(dir, "empty.zip")
	f, err := os.Create(noManifestZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("readme.txt")
	_, _ = w.Write([]byte("hello"))
	zw.Close()
	f.Close()
	if _, err := MigrateFromPath(noManifestZip); err == nil || !strings.Contains(err.Error(), "未找到 ani-rss 订阅清单") {
		t.Fatalf("expected missing ani.v2.json error, got: %v", err)
	}
}
