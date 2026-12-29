package seedcleanup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPhase59ParsePolicyMode(t *testing.T) {
	cases := []struct {
		raw  string
		want PolicyMode
		ok   bool
	}{
		{"", ModeWatchedAndSeeded, true},
		{"   ", ModeWatchedAndSeeded, true},
		{"watched_and_seeded", ModeWatchedAndSeeded, true},
		{" WATCHED_AND_SEEDED ", ModeWatchedAndSeeded, true},
		{"imported_age", ModeImportedAge, true},
		{"IMPORTED_AGE", ModeImportedAge, true},
		{"either", ModeEither, true},
		{"Either", ModeEither, true},
		{"unknown_mode", "", false},
	}

	for _, tc := range cases {
		got, ok := ParsePolicyMode(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParsePolicyMode(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPhase59ReadSettingPrecedenceAndFallback(t *testing.T) {
	const key = "PHASE59_SEEDCLEANUP_TEST_KEY"

	// Nil DB and unset env returns empty
	if got := readSetting(nil, key); got != "" {
		t.Fatalf("expected empty string with nil DB, got %q", got)
	}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open in-memory sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}); err != nil {
		t.Fatalf("automigrate Setting failed: %v", err)
	}
	if err := db.Create(&database.Setting{Key: key, Value: "  from_db  "}).Error; err != nil {
		t.Fatalf("create setting failed: %v", err)
	}

	// Reads trimmed DB value when env is empty
	if got := readSetting(db, key); got != "from_db" {
		t.Fatalf("expected from_db, got %q", got)
	}

	// Env takes precedence over DB
	t.Setenv(key, "  from_env  ")
	if got := readSetting(db, key); got != "from_env" {
		t.Fatalf("expected from_env, got %q", got)
	}
}

func TestPhase59PathGuardHelpersAndSymlinks(t *testing.T) {
	// normalizePath
	if got := normalizePath("   "); got != "" {
		t.Fatalf("expected empty for blank path, got %q", got)
	}
	if got := normalizePath(` \downloads\anime\..\show\ `); got != "/downloads/show" {
		t.Fatalf("unexpected normalizePath result: %q", got)
	}

	// isSubPathOrSame & pathsOverlap
	if !isSubPathOrSame("/downloads/anime", "/downloads/anime/") {
		t.Fatal("expected identical paths with trailing slash to match")
	}
	if !isSubPathOrSame("/downloads/anime/ep01.mkv", "/downloads/anime") {
		t.Fatal("expected child path to be subpath of parent")
	}
	if isSubPathOrSame("/downloads/anime2", "/downloads/anime") {
		t.Fatal("prefix collision /downloads/anime2 must not match /downloads/anime")
	}
	if isSubPathOrSame("", "/downloads") || isSubPathOrSame("/downloads", "") {
		t.Fatal("empty paths must return false")
	}
	if !pathsOverlap("/media/tv/show", "/media/tv") {
		t.Fatal("expected child inside media root to overlap")
	}
	if !pathsOverlap("/media", "/media/tv") {
		t.Fatal("expected parent of media root to overlap")
	}
	if pathsOverlap("/downloads/inbox", "/media/tv") {
		t.Fatal("expected disjoint paths not to overlap")
	}

	// isCanonicalTVPath
	for _, tv := range []string{"/TV", "/tv/", "/TV/Anime/Show", "/tv/Season 1"} {
		if !isCanonicalTVPath(tv) {
			t.Errorf("expected %q to be canonical TV path", tv)
		}
	}
	for _, nonTV := range []string{"", "/", "/tv2", "/downloads/tv", "/media/tv"} {
		if isCanonicalTVPath(nonTV) {
			t.Errorf("expected %q NOT to be canonical TV path", nonTV)
		}
	}

	// expandPathVariants with real temp dir + symlink + nonexistent leaf
	if got := expandPathVariants("   "); got != nil {
		t.Fatalf("expected nil variants for blank path, got %v", got)
	}
	tmp := t.TempDir()
	realDir := filepath.Join(tmp, "real_media")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	linkDir := filepath.Join(tmp, "link_media")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("symlink failed: %v", err)
	}
	nonExistentLeaf := filepath.Join(linkDir, "future_show", "ep01.mkv")
	variants := expandPathVariants(nonExistentLeaf)
	expectedResolved := normalizePath(filepath.Join(realDir, "future_show", "ep01.mkv"))
	found := false
	for _, v := range variants {
		if v == expectedResolved {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected expandPathVariants to resolve symlink ancestor to %q, got %v", expectedResolved, variants)
	}
}
