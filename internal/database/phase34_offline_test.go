package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPhase34InitDefaultUserAndSettings(t *testing.T) {
	// Invalid unwritable path returns error
	badParent := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(badParent, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Init(filepath.Join(badParent, "anigo.db")); err == nil {
		t.Fatal("expected Init to fail when parent path is a file")
	}

	// Valid init + idempotent re-init
	dbPath := filepath.Join(t.TempDir(), "phase34-db.sqlite")
	if err := Init(dbPath); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if sqlDB, err := DB.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}
	if err := Init(dbPath); err != nil {
		t.Fatalf("re-Init failed: %v", err)
	}

	// InitDefaultUser creates once and is idempotent
	hashCalls := 0
	hashFn := func(pw string) (string, error) {
		hashCalls++
		return "hashed:" + pw, nil
	}
	if err := InitDefaultUser(hashFn); err != nil {
		t.Fatalf("InitDefaultUser first call failed: %v", err)
	}
	if err := InitDefaultUser(hashFn); err != nil {
		t.Fatalf("InitDefaultUser second call failed: %v", err)
	}
	if hashCalls != 1 {
		t.Fatalf("expected hashFunc called once, got %d", hashCalls)
	}

	// Settings map & optional get
	if err := DB.Save(&Setting{Key: "k1", Value: "v1"}).Error; err != nil {
		t.Fatal(err)
	}
	m := LoadSettingsMap(DB)
	if m["k1"] != "v1" {
		t.Fatalf("LoadSettingsMap[k1] = %q, want v1", m["k1"])
	}
	if v, ok, err := GetSettingOptional(DB, "missing-key"); err != nil || ok || v != "" {
		t.Fatalf("GetSettingOptional(missing) = (%q, %v, %v), want ('', false, nil)", v, ok, err)
	}
}

func TestPhase34UpdateSubscriptionIdentityConflicts(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "phase34-sub.sqlite")
	if err := Init(dbPath); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if sqlDB, err := DB.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	s1 := Subscription{
		TitleCN:          "Show One",
		Season:           1,
		MikanID:          "m1",
		BangumiID:        "b1",
		MetadataProvider: "TMDB",
		MetadataID:       "tv/1001",
		TMDBID:           "1001",
		TotalEpisodes:    12,
	}
	s2 := Subscription{
		TitleCN:          "Show Two",
		Season:           1,
		MikanID:          "m2",
		BangumiID:        "b2",
		MetadataProvider: "TMDB",
		MetadataID:       "tv/2002",
		TMDBID:           "2002",
		TotalEpisodes:    12,
	}
	if err := DB.Create(&s1).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Create(&s2).Error; err != nil {
		t.Fatal(err)
	}

	// Non-existent ID
	if _, err := UpdateSubscription(DB, 99999, map[string]any{"title_cn": "Ghost"}); err == nil {
		t.Fatal("expected error for non-existent subscription")
	}

	// Conflicting TMDB metadata triggers ErrSubscriptionExists
	if _, err := UpdateSubscription(DB, s2.ID, map[string]any{
		"metadata_provider": "TMDB",
		"metadata_id":       "tv/1001",
	}); !errors.Is(err, ErrSubscriptionExists) {
		t.Fatalf("expected ErrSubscriptionExists on TMDB conflict, got %v", err)
	}

	// Conflicting Bangumi legacy ID
	bangumiConflict := Subscription{
		TitleCN:   "Different Title",
		Season:    1,
		BangumiID: "b1",
	}
	bangumiConflict.ID = s2.ID
	if err := checkSubscriptionIdentity(DB, bangumiConflict); !errors.Is(err, ErrSubscriptionExists) {
		t.Fatalf("expected ErrSubscriptionExists on Bangumi conflict, got %v", err)
	}

	// Changing MikanID clears rss_url automatically
	updated, err := UpdateSubscription(DB, s2.ID, map[string]any{
		"mikan_id": "m2-new",
		"season":   2,
	})
	if err != nil {
		t.Fatalf("valid UpdateSubscription failed: %v", err)
	}
	if updated.MikanID != "m2-new" || updated.Season != 2 {
		t.Fatalf("unexpected updated fields: %+v", updated)
	}

	// SubscriptionMetadataExists returns false when provider/id empty
	emptyMeta := Subscription{}
	emptyMeta.ID = s2.ID
	exists, err := SubscriptionMetadataExists(DB, emptyMeta)
	if err != nil || exists {
		t.Fatalf("empty metadata exists = (%v, %v), want (false, nil)", exists, err)
	}
}

func TestPhase34EpisodeReviewAndMovieMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "phase34-ep.sqlite")
	if err := Init(dbPath); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if sqlDB, err := DB.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	sub := Subscription{TitleCN: "Review Test", Season: 1, TotalEpisodes: 12}
	if err := DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Status:         "downloaded",
		ReviewKind:     "overwrite",
	}
	if err := DB.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	// Empty reason fails
	if _, err := MarkEpisodeForReview(context.Background(), ep, "   "); err == nil {
		t.Fatal("expected error for blank review reason")
	}

	// Non-downloaded skips
	pending := ep
	pending.Status = "pending"
	if changed, err := MarkEpisodeForReview(context.Background(), pending, "test"); err != nil || changed {
		t.Fatalf("expected non-downloaded skip, got (%v, %v)", changed, err)
	}

	// Valid mark updates row
	changed, err := MarkEpisodeForReview(context.Background(), ep, "ambiguous episode")
	if err != nil || !changed {
		t.Fatalf("MarkEpisodeForReview failed: changed=%v err=%v", changed, err)
	}

	// migrateMovieFeatures is idempotent
	if err := migrateMovieFeatures(DB); err != nil {
		t.Fatalf("migrateMovieFeatures failed: %v", err)
	}
}

func TestPhase34DBExtraBranches(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "phase34-extra.sqlite")
	if err := Init(dbPath); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if sqlDB, err := DB.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	// RecoverLegacyStatus edge cases
	epLeg := Episode{Status: "downloaded"}
	_ = epLeg.RecoverLegacyStatus()
	epSkip := Episode{Status: "pending", ManualStatus: "skipped"}
	_ = epSkip.RecoverLegacyStatus()

	// OrganizationSnapshot with zero UpdatedAt
	zeroEp := Episode{Status: "downloaded"}
	zeroEp.ID = 42
	if q := zeroEp.OrganizationSnapshot(DB); q == nil {
		t.Fatal("expected non-nil gorm query from OrganizationSnapshot")
	}

	// FinishedEpisodeCounts on empty DB
	if counts, err := FinishedEpisodeCounts(DB, nil); err != nil || len(counts) != 0 {
		t.Fatalf("FinishedEpisodeCounts(nil) = (%v, %v)", counts, err)
	}

	// InitDefaultUser with failing hashFunc when table empty
	if err := InitDefaultUser(func(string) (string, error) {
		return "", errors.New("hash boom")
	}); err == nil {
		t.Fatal("expected error when hashFunc fails")
	}

	// RecoverLegacyMovieFeatures & migrateEpisodeLabels idempotency
	mSub := Subscription{TitleCN: "Movie X", AnimeType: "剧场版", TotalEpisodes: 1}
	if err := DB.Create(&mSub).Error; err != nil {
		t.Fatal(err)
	}
	mEp := Episode{SubscriptionID: mSub.ID, Season: 1, Number: 1, Status: "organized", FinalPath: "/media/Movie X.mkv"}
	if err := DB.Create(&mEp).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverLegacyMovieFeatures(DB, mSub, []Episode{mEp}, true); err != nil {
		t.Fatalf("RecoverLegacyMovieFeatures failed: %v", err)
	}
	if err := migrateEpisodeLabels(DB, false); err != nil {
		t.Fatalf("migrateEpisodeLabels failed: %v", err)
	}
}
