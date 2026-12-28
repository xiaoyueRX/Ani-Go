package migrate

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom read error") }

func openPhase38TestDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func TestPhase38MigrateEdgeCasesAndDedup(t *testing.T) {
	dir := t.TempDir()
	orig := database.DB
	database.DB = openPhase38TestDB(t, filepath.Join(dir, "target.db"))
	defer func() { database.DB = orig }()
	if err := database.DB.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.DownloadRecord{}); err != nil {
		t.Fatal(err)
	}

	// 1. Missing file
	if _, err := MigrateFromPath(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected error for missing file")
	}

	// 2. Malformed JSON & missing required fields
	badJSON := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(badJSON, []byte(`{not valid json`), 0600)
	if _, err := MigrateFromPath(badJSON); err == nil {
		t.Fatal("expected error for malformed JSON")
	}
	missingField := filepath.Join(dir, "missing_field.json")
	_ = os.WriteFile(missingField, []byte(`[{"id":"x","title":"OnlyTitle","url":""}]`), 0600)
	if _, err := MigrateFromPath(missingField); err == nil || !strings.Contains(err.Error(), "缺少") {
		t.Fatalf("expected missing field error, got %v", err)
	}

	// 3. Valid JSON with UTF-8 BOM, Movie/OVA/default type, and idempotent re-import
	bomJSON := filepath.Join(dir, "bom.json")
	payload := append([]byte{0xef, 0xbb, 0xbf}, []byte(`[
		{"id":"m1","url":"https://example.org/m1","title":"MovieOne","season":1,"type":"movie"},
		{"id":"o1","url":"https://example.org/o1","title":"OvaOne","season":1,"ova":true},
		{"id":"d1","url":"https://example.org/d1","title":"DefaultOne","season":0,"type":"unknown"}
	]`)...)
	_ = os.WriteFile(bomJSON, payload, 0600)
	st1, err := MigrateFromPath(bomJSON)
	if err != nil || st1.Subscriptions != 3 || st1.Skipped != 0 {
		t.Fatalf("first BOM import failed: %+v %v", st1, err)
	}
	st2, err := MigrateFromPath(bomJSON)
	if err != nil || st2.Subscriptions != 0 || st2.Skipped != 3 {
		t.Fatalf("second BOM import should skip all 3: %+v %v", st2, err)
	}

	// 4. Zip with missing ani.v2.json and duplicate ani.v2.json
	emptyZip := filepath.Join(dir, "empty.zip")
	f1, _ := os.Create(emptyZip)
	zw1 := zip.NewWriter(f1)
	w, _ := zw1.Create("other.txt")
	_, _ = w.Write([]byte("hi"))
	_ = zw1.Close()
	_ = f1.Close()
	if _, err := MigrateFromPath(emptyZip); err == nil || !strings.Contains(err.Error(), "未找到") {
		t.Fatalf("expected missing manifest error, got %v", err)
	}

	dupZip := filepath.Join(dir, "dup.zip")
	f2, _ := os.Create(dupZip)
	zw2 := zip.NewWriter(f2)
	for i := 0; i < 2; i++ {
		e, _ := zw2.Create("ani.v2.json")
		_, _ = e.Write([]byte(`[]`))
	}
	_ = zw2.Close()
	_ = f2.Close()
	if _, err := MigrateFromPath(dupZip); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("expected duplicate manifest error, got %v", err)
	}

	// 5. Unsupported SQLite schema & importSubscription missing title / non-unique match
	emptyDB := openPhase38TestDB(t, filepath.Join(dir, "empty.db"))
	if _, err := MigrateFrom(emptyDB); err == nil {
		t.Fatal("expected error for unsupported sqlite schema")
	}
	if _, err := importSubscription(database.DB, &Stats{}, database.Subscription{TitleCN: "   "}); err == nil {
		t.Fatal("expected error for blank subscription title")
	}
	_ = database.DB.Create(&database.Subscription{TitleCN: "DupSub", Season: 1, SubgroupName: "SG"}).Error
	_ = database.DB.Create(&database.Subscription{TitleCN: "DupSub", Season: 1, SubgroupName: "SG"}).Error
	if _, err := importSubscription(database.DB, &Stats{}, database.Subscription{TitleCN: "DupSub", Season: 1, SubgroupName: "SG"}); err == nil || !strings.Contains(err.Error(), "不唯一") {
		t.Fatalf("expected non-unique match error, got %v", err)
	}

	// 6. AutoBangumi migrate with TMDB only + orphan episode rollback
	srcPath := filepath.Join(dir, "ab_edge.db")
	src := openPhase38TestDB(t, srcPath)
	if err := src.AutoMigrate(&abAnime{}, &abEpisode{}); err != nil {
		t.Fatal(err)
	}
	_ = src.Create(&abAnime{Title: "TMDBShow", TmdbID: "999", Type: "ova", Enable: 1}).Error
	_ = src.Create(&abEpisode{AnimeID: 1, EpisodeNumber: 1, Title: "EP1", Status: "downloading"}).Error
	st3, err := MigrateFrom(src)
	if err != nil || st3.Subscriptions != 1 || st3.Episodes != 1 {
		t.Fatalf("TMDB AutoBangumi migrate failed: %+v %v", st3, err)
	}
	_ = src.Create(&abEpisode{AnimeID: 9999, EpisodeNumber: 2, Title: "Orphan"}).Error
	if _, err := MigrateFrom(src); err == nil || !strings.Contains(err.Error(), "找不到源订阅") {
		t.Fatalf("expected orphan episode error, got %v", err)
	}

	// 7. mapABType direct coverage
	if mapABType("OVA") != "OVA" || mapABType("Movie") != "Movie" || mapABType("TV") != "TV" {
		t.Fatal("unexpected mapABType result")
	}
	if mapABEpisodeStatus("downloaded") != "downloaded" || mapABEpisodeStatus("downloading") != "downloading" || mapABEpisodeStatus("other") != "pending" {
		t.Fatal("unexpected mapABEpisodeStatus result")
	}

	// 8. Corrupt ZIP (PK\x03\x04 header) + valid ZIP with ani.v2.json
	corruptZip := filepath.Join(dir, "corrupt.zip")
	_ = os.WriteFile(corruptZip, []byte("PK\x03\x04not-a-real-zip"), 0600)
	if _, err := MigrateFromPath(corruptZip); err == nil {
		t.Fatal("expected error for corrupt zip")
	}

	validZip := filepath.Join(dir, "valid.zip")
	f3, _ := os.Create(validZip)
	zw3 := zip.NewWriter(f3)
	e3, _ := zw3.Create("ani.v2.json")
	_, _ = e3.Write([]byte(`[{"id":"z1","url":"https://example.org/z1","title":"ZipAnime","season":2,"enable":false,"match":["1080p"],"exclude":["HEVC"]}]`))
	_ = zw3.Close()
	_ = f3.Close()
	stZip, err := MigrateFromPath(validZip)
	if err != nil || stZip.Subscriptions != 1 {
		t.Fatalf("valid zip import failed: %+v %v", stZip, err)
	}

	// 9. MigrateFromPath with SQLite file + DownloadRecord dedup
	abFile := filepath.Join(dir, "ab_with_dl.db")
	abDB := openPhase38TestDB(t, abFile)
	if err := abDB.AutoMigrate(&abAnime{}, &abEpisode{}); err != nil {
		t.Fatal(err)
	}
	_ = abDB.Create(&abAnime{Title: "DLShow", BgmID: "55555", Type: "TV", Enable: 1, Season: 1}).Error
	_ = abDB.Create(&abEpisode{
		AnimeID: 1, EpisodeNumber: 1, Title: "EP1", Status: "downloaded",
		TorrentHash: "deadbeef01", TorrentURL: "magnet:?xt=urn:btih:deadbeef01", TorrentName: "ep1.mkv",
	}).Error
	stAB1, err := MigrateFromPath(abFile)
	if err != nil || stAB1.Subscriptions != 1 || stAB1.Episodes != 1 || stAB1.Downloads != 1 {
		t.Fatalf("SQLite MigrateFromPath first run failed: %+v %v", stAB1, err)
	}
	stAB2, err := MigrateFromPath(abFile)
	if err != nil || stAB2.Subscriptions != 0 || stAB2.Episodes != 0 || stAB2.Downloads != 0 || stAB2.Skipped < 3 {
		t.Fatalf("SQLite MigrateFromPath second run should skip all: %+v %v", stAB2, err)
	}

	// 10. null JSON array & reader error & duplicate RSS rollback
	nullJSON := filepath.Join(dir, "null.json")
	_ = os.WriteFile(nullJSON, []byte(`null`), 0600)
	if _, err := MigrateFromPath(nullJSON); err == nil {
		t.Fatal("expected error for null json")
	}
	if _, err := migrateAniRSS(failingReader{}); err == nil {
		t.Fatal("expected error from failingReader")
	}
	// Duplicate RSSURL + TitleCN triggers importSubscription error inside migrateAniRSS (transactional rollback)
	_ = database.DB.Create(&database.Subscription{TitleCN: "DupRSS", Season: 1, RSSURL: "https://example.org/dup"}).Error
	_ = database.DB.Create(&database.Subscription{TitleCN: "DupRSS", Season: 1, RSSURL: "https://example.org/dup"}).Error
	if _, err := migrateAniRSS(strings.NewReader(`[{"id":"dup1","url":"https://example.org/dup","title":"DupRSS","season":1}]`)); err == nil {
		t.Fatal("expected non-unique rollback error in migrateAniRSS")
	}

	// 11. Blank title in AutoBangumi triggers importSubscription error & rollback
	blankSrc := openPhase38TestDB(t, filepath.Join(dir, "ab_blank.db"))
	if err := blankSrc.AutoMigrate(&abAnime{}, &abEpisode{}); err != nil {
		t.Fatal(err)
	}
	_ = blankSrc.Create(&abAnime{Title: "   ", Season: 1, Enable: 1}).Error
	if _, err := MigrateFrom(blankSrc); err == nil {
		t.Fatal("expected error for blank anime title in AutoBangumi")
	}

	// 12. DB error paths (missing table on target DB)
	bareDB := openPhase38TestDB(t, filepath.Join(dir, "bare.db"))
	if _, err := importSubscription(bareDB, &Stats{}, database.Subscription{TitleCN: "NoTable", Season: 1}); err == nil {
		t.Fatal("expected error when subscriptions table is missing")
	}
}
