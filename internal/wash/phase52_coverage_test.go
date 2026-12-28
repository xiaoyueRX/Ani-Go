package wash

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPhase52_VerifyScorerAndConfigBoundaries(t *testing.T) {
	// 1. VerifyMediaFile: head < 12 bytes & unreadable/missing file
	dir := t.TempDir()
	shortFile := filepath.Join(dir, "tiny.mkv")
	if err := os.WriteFile(shortFile, []byte{0x1A, 0x45, 0xDF, 0xA3, 0x01}, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(shortFile, VerifyOptions{MinFileSizeBytes: 1}); err == nil {
		t.Fatal("expected error for <12 byte header")
	}

	// Valid small mkv (>4096 bytes) so tail read branch executes cleanly
	validFile := filepath.Join(dir, "valid.mkv")
	payload := make([]byte, 8192)
	copy(payload[:4], []byte{0x1A, 0x45, 0xDF, 0xA3})
	if err := os.WriteFile(validFile, payload, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(validFile, VerifyOptions{MinFileSizeBytes: 1024, ExpectedSize: 8192}); err != nil {
		t.Fatalf("expected valid mkv to pass: %v", err)
	}
	// ExpectedSize mismatch
	if _, err := VerifyMediaFile(validFile, VerifyOptions{MinFileSizeBytes: 1024, ExpectedSize: 4096}); err == nil {
		t.Fatal("expected size mismatch error")
	}

	// 2. scorer.go: extractRevision with v0 / non-positive and containsToken non-ASCII
	if rev := extractRevision("Anime - 01v0 [1080p]"); rev != 1 {
		t.Fatalf("expected v0 fallback to 1, got %d", rev)
	}
	if !containsToken("简体中文 1080p", "简体") {
		t.Fatal("expected non-ASCII token match")
	}

	// 3. config.go: LoadGlobalConfig / SaveGlobalConfig error & empty value branches
	if _, err := SaveGlobalConfig(nil, DefaultConfig()); err != ErrDatabaseUnavailable {
		t.Fatalf("expected ErrDatabaseUnavailable for nil db, got %v", err)
	}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	// Missing settings table -> LoadGlobalConfig returns DB error
	if _, err := LoadGlobalConfig(db); err == nil {
		t.Fatal("expected DB error when settings table missing")
	}
	if _, err := SaveGlobalConfig(db, DefaultConfig()); err == nil {
		t.Fatal("expected SaveGlobalConfig DB error when settings table missing")
	}
	if err := db.AutoMigrate(&database.Setting{}); err != nil {
		t.Fatal(err)
	}
	// Whitespace-only setting value falls back to default config
	if err := db.Create(&database.Setting{Key: SettingKeyWashConfig, Value: "   "}).Error; err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadGlobalConfig(db)
	if err != nil || cfg.MinScoreDelta != DefaultConfig().MinScoreDelta {
		t.Fatalf("expected default config for blank setting, got %+v err=%v", cfg, err)
	}
	// ParseSubscriptionOverride returning nil for empty JSON object "{}"
	if ov, err := ParseSubscriptionOverride(`{}`); err != nil || ov != nil {
		t.Fatalf("expected nil override for empty json object, got %+v err=%v", ov, err)
	}
	// cloneRules / cleanRules empty branches
	if got := cloneRules(nil); got != nil {
		t.Fatalf("expected nil cloneRules(nil), got %v", got)
	}
	if got := cleanRules(nil); got != nil {
		t.Fatalf("expected nil cleanRules(nil), got %v", got)
	}
	// RecordDryRun / CleanupAuditEntry / CancelAuditCleanup nil-DB error guards
	if _, err := RecordDryRun(context.Background(), nil, database.Subscription{}, database.Episode{}, "", "", "", Decision{}, DefaultConfig()); err == nil {
		t.Fatal("expected RecordDryRun nil db error")
	}
	if _, err := CleanupAuditEntry(context.Background(), nil, nil, 1, time.Now()); err == nil {
		t.Fatal("expected CleanupAuditEntry nil db error")
	}
	if _, err := CancelAuditCleanup(context.Background(), nil, 1, "test"); err == nil {
		t.Fatal("expected CancelAuditCleanup nil db error")
	}
}
