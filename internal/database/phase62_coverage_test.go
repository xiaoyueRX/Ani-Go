package database

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPhase62CoreHelpers(t *testing.T) {
	t.Run("fileReservationKey", func(t *testing.T) {
		hexUpper := "0123456789ABCDEF0123456789ABCDEF01234567"
		hexLower := "0123456789abcdef0123456789abcdef01234567"
		k1 := fileReservationKey(7, hexUpper, "folder/ep01.mkv")
		k2 := fileReservationKey(7, hexLower, "folder/ep01.mkv")
		k3 := fileReservationKey(7, hexUpper, "folder/ep02.mkv")
		if k1 == "" || !strings.HasPrefix(k1, "7/file/") {
			t.Fatalf("unexpected reservation key: %q", k1)
		}
		if k1 != k2 {
			t.Fatalf("expected case-insensitive torrent hash key match: %q vs %q", k1, k2)
		}
		if k1 == k3 {
			t.Fatalf("expected distinct keys for different source paths")
		}
	})

	t.Run("HasBoundReviewFile", func(t *testing.T) {
		cases := []struct {
			name string
			ep   Episode
			want bool
		}{
			{"empty source", Episode{SourceFile: "", DownloadRoot: "/dl", ReviewKind: ReviewEpisodeIdentity}, false},
			{"dot source", Episode{SourceFile: ".", DownloadRoot: "/dl", ReviewKind: ReviewEpisodeIdentity}, false},
			{"parent traversal", Episode{SourceFile: "../a.mkv", DownloadRoot: "/dl", ReviewKind: ReviewEpisodeIdentity}, false},
			{"absolute source", Episode{SourceFile: "/etc/passwd", DownloadRoot: "/dl", ReviewKind: ReviewEpisodeIdentity}, false},
			{"valid bound file", Episode{SourceFile: "sub/ep01.mkv", DownloadRoot: "/dl", ReviewKind: ReviewEpisodeIdentity}, true},
		}
		for _, tc := range cases {
			if got := tc.ep.HasBoundReviewFile(); got != tc.want {
				t.Errorf("%s: HasBoundReviewFile()=%v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("movieType", func(t *testing.T) {
		for _, in := range []string{"movie", "MOVIE", "  Movie  "} {
			if !movieType(in) {
				t.Errorf("movieType(%q) = false, want true", in)
			}
		}
		for _, in := range []string{"", "tv", "ova", "series"} {
			if movieType(in) {
				t.Errorf("movieType(%q) = true, want false", in)
			}
		}
	})

	t.Run("hasTMDBKindMismatch", func(t *testing.T) {
		s1 := Subscription{MetadataProvider: "Bangumi", MetadataID: "tv/123", AnimeType: "movie"}
		if s1.hasTMDBKindMismatch() {
			t.Fatal("non-TMDB provider should not report mismatch")
		}
		s2 := Subscription{MetadataProvider: "TMDB", MetadataID: "123", AnimeType: "movie"}
		if s2.hasTMDBKindMismatch() {
			t.Fatal("bare numeric TMDB ID should not report mismatch")
		}
		s3 := Subscription{MetadataProvider: "TMDB", MetadataID: "movie/123", AnimeType: "movie"}
		if s3.hasTMDBKindMismatch() {
			t.Fatal("matching movie/123 should not mismatch")
		}
		s4 := Subscription{MetadataProvider: "TMDB", MetadataID: "tv/123", AnimeType: "movie"}
		if !s4.hasTMDBKindMismatch() {
			t.Fatal("tv/123 with AnimeType=movie should report mismatch")
		}
		s5 := Subscription{MetadataProvider: "TMDB", MetadataID: "movie/123", AnimeType: "tv"}
		if !s5.hasTMDBKindMismatch() {
			t.Fatal("movie/123 with AnimeType=tv should report mismatch")
		}
	})
}

func TestPhase62FinishedRegularEpisodesAndProgress(t *testing.T) {
	oldDB := DB
	t.Cleanup(func() { DB = oldDB })

	dbPath := filepath.Join(t.TempDir(), "nested", "phase62.db") + "?cache=shared"
	if err := Init(dbPath); err != nil {
		t.Fatalf("Init with nested dir & query failed: %v", err)
	}

	sub := Subscription{TitleCN: "测试番剧", Season: 1, AnimeType: "tv"}
	if err := CreateSubscription(DB, &sub); err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}

	eps := []Episode{
		{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "organized"},
		{SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "organized"},
		{SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "completed"},
		{SubscriptionID: sub.ID, Season: 1, Number: 1.5, Status: "organized"},
		{SubscriptionID: sub.ID, Season: 0, Number: 1, Status: "organized"},
		{SubscriptionID: sub.ID, Season: 1, Number: 3, Status: "pending"},
		{SubscriptionID: sub.ID, Season: 1, Number: 4, Status: "downloading"},
	}
	for i := range eps {
		if err := DB.Create(&eps[i]).Error; err != nil {
			t.Fatalf("seed ep %d: %v", i, err)
		}
	}

	var regular []Episode
	if err := finishedRegularEpisodes(DB).
		Joins("JOIN subscriptions ON subscriptions.id = episodes.subscription_id").
		Where("episodes.subscription_id = ?", sub.ID).
		Find(&regular).Error; err != nil {
		t.Fatalf("finishedRegularEpisodes query failed: %v", err)
	}
	if len(regular) != 3 {
		t.Fatalf("expected 3 finished regular rows (S1 E1, S1 E2, legacy S0 E1), got %d", len(regular))
	}

	count, err := SyncEpisodeProgress(DB, sub.ID, true)
	if err != nil {
		t.Fatalf("SyncEpisodeProgress: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected distinct regular finished count 2, got %d", count)
	}
}

func TestPhase62InitDefaultUserAndMigrations(t *testing.T) {
	oldDB := DB
	t.Cleanup(func() { DB = oldDB })

	if err := Init(":memory:"); err != nil {
		t.Fatalf("Init(:memory:): %v", err)
	}

	// Short password error
	t.Setenv("ANIGO_ADMIN_PASSWORD", "123")
	if err := InitDefaultUser(func(p string) (string, error) { return "h:" + p, nil }); err == nil {
		t.Fatal("expected error for short ANIGO_ADMIN_PASSWORD")
	}

	// Long password error (>72 bytes)
	t.Setenv("ANIGO_ADMIN_PASSWORD", strings.Repeat("a", 73))
	if err := InitDefaultUser(func(p string) (string, error) { return "h:" + p, nil }); err == nil {
		t.Fatal("expected error for >72 byte ANIGO_ADMIN_PASSWORD")
	}

	// Hash error
	t.Setenv("ANIGO_ADMIN_PASSWORD", "validpass123")
	if err := InitDefaultUser(func(string) (string, error) { return "", errors.New("hash boom") }); err == nil {
		t.Fatal("expected hash error")
	}

	// Generated random password success
	t.Setenv("ANIGO_ADMIN_PASSWORD", "")
	if err := InitDefaultUser(func(p string) (string, error) { return "hash:" + p, nil }); err != nil {
		t.Fatalf("InitDefaultUser generated failed: %v", err)
	}
	// Second call skips because count > 0
	if err := InitDefaultUser(func(string) (string, error) { return "", errors.New("should not run") }); err != nil {
		t.Fatalf("InitDefaultUser second call should skip: %v", err)
	}

	// Test migrateEpisodeLabels with legacyColumn=true
	sub := Subscription{TitleCN: "旧迁移番", Season: 1, AnimeType: "tv"}
	if err := DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	legacyRows := []Episode{
		{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "completed", FinalPath: "/lib/ep01.mkv"},
		{SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "pending", DownloadFinishedAt: &now},
		{SubscriptionID: sub.ID, Season: 1, Number: 3, Status: "failed", TorrentHash: "H3", DownloadStartedAt: &now},
		{SubscriptionID: sub.ID, Season: 1, Number: 4, Status: "completed"},
		{SubscriptionID: sub.ID, Season: 1, Number: 5, Status: "organized"},
	}
	for i := range legacyRows {
		if err := DB.Create(&legacyRows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := migrateEpisodeLabels(DB, true); err != nil {
		t.Fatalf("migrateEpisodeLabels: %v", err)
	}
	var ep1 Episode
	if err := DB.First(&ep1, legacyRows[0].ID).Error; err != nil || ep1.Status != "organized" || ep1.ManualStatus != "completed" {
		t.Fatalf("expected ep1 migrated to organized/completed, got %+v err=%v", ep1, err)
	}

	// Test movie feature recovery & migration
	movieSub := Subscription{TitleCN: "剧场版测试", Season: 1, AnimeType: "movie", TotalEpisodes: 1}
	if err := DB.Create(&movieSub).Error; err != nil {
		t.Fatal(err)
	}
	movieHash := "0123456789abcdef0123456789abcdef01234567"
	movieResKey := EpisodeFileReservationKey(movieSub.ID, movieHash, "剧场版测试.mkv")
	movieEp := Episode{
		SubscriptionID: movieSub.ID,
		Season:         1,
		Number:         0,
		Status:         "organized",
		FinalPath:      "/movies/Test.mkv",
		DownloadRoot:   "/dl",
		SourceFile:     "剧场版测试.mkv",
		OriginalName:   "剧场版测试",
		TorrentHash:    movieHash,
		ReservationKey: &movieResKey,
		FileSize:       2048,
		SourceModTime:  1700000000,
		OrganizedAt:    &now,
	}
	if err := DB.Create(&movieEp).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateMovieFeatures(DB); err != nil {
		t.Fatalf("migrateMovieFeatures: %v", err)
	}
	var gotMovie Episode
	if err := DB.First(&gotMovie, movieEp.ID).Error; err != nil || gotMovie.MovieFeature == nil || !*gotMovie.MovieFeature {
		t.Fatalf("expected MovieFeature=true after migrateMovieFeatures, got %+v err=%v", gotMovie, err)
	}

	// Nil DB / optional setting guards
	if m := LoadSettingsMap(nil); len(m) != 0 {
		t.Fatalf("expected empty map for nil DB")
	}
	if _, ok, err := GetSettingOptional(nil, "k"); ok || err != nil {
		t.Fatalf("expected false, nil for nil DB")
	}
	if _, ok, err := GetSettingOptional(DB, "missing_key_phase62"); ok || err != nil {
		t.Fatalf("expected missing key false, nil; got %v, %v", ok, err)
	}
	if err := DB.Create(&Setting{Key: "phase62_k", Value: "v1"}).Error; err != nil {
		t.Fatal(err)
	}
	if v, ok, err := GetSettingOptional(DB, "phase62_k"); !ok || err != nil || v != "v1" {
		t.Fatalf("expected v1, got %q ok=%v err=%v", v, ok, err)
	}

	// CreateSubscription mismatch guard
	badSub := Subscription{TitleCN: "错配", Season: 1, AnimeType: "movie", MetadataProvider: "TMDB", MetadataID: "tv/999"}
	if err := CreateSubscription(DB, &badSub); !errors.Is(err, ErrTMDBKindMismatch) {
		t.Fatalf("expected ErrTMDBKindMismatch, got %v", err)
	}

	// Subscription identity, metadata exists & UpdateSubscription
	subA := Subscription{TitleCN: "异世界番", Season: 1, AnimeType: "tv", MetadataProvider: "TMDB", MetadataID: "tv/999", TMDBID: "tv/999"}
	if err := CreateSubscription(DB, &subA); err != nil {
		t.Fatalf("CreateSubscription subA: %v", err)
	}
	dup := Subscription{TitleCN: "异世界番2", Season: 1, AnimeType: "tv", MetadataProvider: "TMDB", MetadataID: "tv/999"}
	if err := CreateSubscription(DB, &dup); !errors.Is(err, ErrSubscriptionExists) {
		t.Fatalf("expected ErrSubscriptionExists, got %v", err)
	}
	exists, err := SubscriptionMetadataExists(DB, Subscription{Season: 1, AnimeType: "tv", MetadataProvider: "TMDB", MetadataID: "tv/999"})
	if err != nil || !exists {
		t.Fatalf("expected SubscriptionMetadataExists=true, got %v err=%v", exists, err)
	}
	existsExcludeSelf, err := SubscriptionMetadataExists(DB, subA)
	if err != nil || existsExcludeSelf {
		t.Fatalf("expected false when excluding self, got %v err=%v", existsExcludeSelf, err)
	}
	// UpdateSubscription changing provider to Bangumi should clear obsolete TMDBID
	updated, err := UpdateSubscription(DB, subA.ID, map[string]any{
		"metadata_provider": "Bangumi",
		"metadata_id":       "12345",
	})
	if err != nil {
		t.Fatalf("UpdateSubscription: %v", err)
	}
	if updated.TMDBID != "" {
		t.Fatalf("expected obsolete TMDBID cleared on provider change, got %q", updated.TMDBID)
	}

	// Additional edge & error paths to push coverage >= 94.0%
	// 1. legacyMovieRelease mismatch on OriginalName
	badMovieEp := movieEp
	badMovieEp.OriginalName = "completely-different-name"
	if legacyMovieRelease(badMovieEp, movieSub) {
		t.Fatal("expected legacyMovieRelease=false when OriginalName mismatches")
	}

	// 2. SubscriptionMetadataExists with invalid TMDB canonical
	if ok, err := SubscriptionMetadataExists(DB, Subscription{MetadataProvider: "TMDB", MetadataID: "not-a-number"}); err != nil || ok {
		t.Fatalf("expected false, nil for invalid TMDB canonical, got %v %v", ok, err)
	}

	// 3. clearObsoleteTMDBID when provider changes to TMDB without explicit metadata_id
	changesKeep := map[string]any{"metadata_provider": "TMDB"}
	clearObsoleteTMDBID(Subscription{MetadataProvider: "Bangumi", MetadataID: "999", TMDBID: "tv/999"}, changesKeep)
	if _, cleared := changesKeep["tmdb_id"]; cleared {
		t.Fatalf("expected tmdb_id kept when switching to TMDB with valid numeric id, got %+v", changesKeep)
	}

	// 4. Init error when dbPath is an existing directory or read-only file
	if err := Init(t.TempDir()); err == nil {
		t.Fatal("expected Init to fail when dbPath is a directory")
	}
	roPath := filepath.Join(t.TempDir(), "ro.db")
	if err := Init(roPath); err != nil {
		t.Fatal(err)
	}
	if err := Init("file:" + roPath + "?mode=ro"); err == nil {
		t.Fatal("expected Init to fail on read-only db")
	}

	// 5. Trigger-induced write errors for InitDefaultUser, migrateEpisodeLabels, CreateSubscription, UpdateSubscription, migrateMovieFeatures
	if err := Init(":memory:"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANIGO_ADMIN_PASSWORD", "validpass123")
	if err := DB.Exec(`CREATE TRIGGER fail_user_insert BEFORE INSERT ON users BEGIN SELECT RAISE(ABORT, 'user insert boom'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := InitDefaultUser(func(p string) (string, error) { return "h:" + p, nil }); err == nil {
		t.Fatal("expected InitDefaultUser create error from trigger")
	}

	// Seed a subscription & episode, then attach triggers to hit update/insert error paths
	subTrig := Subscription{TitleCN: "触发器测试番", Season: 1, AnimeType: "movie", TotalEpisodes: 1}
	if err := DB.Create(&subTrig).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Create(&Episode{SubscriptionID: subTrig.ID, Season: 1, Number: 1, Status: "completed", FinalPath: "/lib/x.mkv"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Exec(`CREATE TRIGGER fail_ep_update BEFORE UPDATE ON episodes BEGIN SELECT RAISE(ABORT, 'ep update boom'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateEpisodeLabels(DB, true); err == nil {
		t.Fatal("expected migrateEpisodeLabels(true) error from episode trigger")
	}
	if err := DB.Exec(`CREATE TRIGGER fail_sub_insert BEFORE INSERT ON subscriptions BEGIN SELECT RAISE(ABORT, 'sub insert boom'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := CreateSubscription(DB, &Subscription{TitleCN: "触发器新增失败", Season: 1}); err == nil {
		t.Fatal("expected CreateSubscription error from insert trigger")
	}
	if err := DB.Exec(`CREATE TRIGGER fail_sub_update BEFORE UPDATE ON subscriptions BEGIN SELECT RAISE(ABORT, 'sub update boom'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateSubscription(DB, subTrig.ID, map[string]any{"title_cn": "触发器更新失败"}); err == nil {
		t.Fatal("expected UpdateSubscription error from update trigger")
	}
	if err := DB.Exec(`DROP TABLE episodes`).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateMovieFeatures(DB); err == nil {
		t.Fatal("expected migrateMovieFeatures error when episodes table is missing")
	}

	// 6. Closed DB error branches across InitDefaultUser, migrations, and subscription helpers
	if err := Init(":memory:"); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := InitDefaultUser(func(p string) (string, error) { return p, nil }); err == nil {
		t.Fatal("expected InitDefaultUser error on closed DB")
	}
	if err := migrateEpisodeLabels(DB, true); err == nil {
		t.Fatal("expected migrateEpisodeLabels(true) error on closed DB")
	}
	if err := migrateEpisodeLabels(DB, false); err == nil {
		t.Fatal("expected migrateEpisodeLabels(false) error on closed DB")
	}
	if err := migrateMovieFeatures(DB); err == nil {
		t.Fatal("expected migrateMovieFeatures error on closed DB")
	}
	if _, err := RecoverLegacyMovieFeatures(DB, movieSub, []Episode{movieEp}, false); err == nil {
		t.Fatal("expected RecoverLegacyMovieFeatures error on closed DB")
	}
	if _, err := SubscriptionMetadataExists(DB, Subscription{MetadataProvider: "TMDB", MetadataID: "tv/123", AnimeType: "tv"}); err == nil {
		t.Fatal("expected SubscriptionMetadataExists error on closed DB")
	}
	if err := checkSubscriptionIdentity(DB, Subscription{TitleCN: "x", Season: 1, MetadataProvider: "TMDB", MetadataID: "tv/123"}); err == nil {
		t.Fatal("expected checkSubscriptionIdentity error on closed DB")
	}
	if err := CreateSubscription(DB, &Subscription{TitleCN: "x", Season: 1}); err == nil {
		t.Fatal("expected CreateSubscription error on closed DB")
	}
	if _, err := UpdateSubscription(DB, 1, map[string]any{"title_cn": "y"}); err == nil {
		t.Fatal("expected UpdateSubscription error on closed DB")
	}
}
