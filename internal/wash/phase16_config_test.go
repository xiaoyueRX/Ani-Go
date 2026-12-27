package wash

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openWashMemoryDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "wash_cfg.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.Setting{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

func TestConfig_ValidateBoundaries(t *testing.T) {
	base := DefaultConfig()
	if err := ValidateConfig(base); err != nil {
		t.Fatalf("default config should be valid: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"bad policy", func(c *Config) { c.CleanupPolicy = "never" }},
		{"negative delta", func(c *Config) { c.MinScoreDelta = -1 }},
		{"huge delta", func(c *Config) { c.MinScoreDelta = 100001 }},
		{"negative delay", func(c *Config) { c.CleanupDelayHours = -1 }},
		{"huge delay", func(c *Config) { c.CleanupDelayHours = MaxCleanupDelayHours + 1 }},
		{"negative min size", func(c *Config) { c.MinFileSizeBytes = -5 }},
		{"huge version step", func(c *Config) { c.VersionStepScore = 1001 }},
		{"empty rule name", func(c *Config) { c.SubgroupWeights = []WeightedRule{{Name: "  ", Score: 10}} }},
		{"rule score too high", func(c *Config) { c.CodecWeights = []WeightedRule{{Name: "X", Score: 10001}} }},
		{"rule score too low", func(c *Config) { c.SubtitleWeights = []WeightedRule{{Name: "X", Score: -10001}} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tc.mutate(&cfg)
			if err := ValidateConfig(cfg); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig, got %v", err)
			}
		})
	}
}

func TestConfig_NormalizeAndMergeOverride(t *testing.T) {
	cfg := NormalizeConfig(Config{
		CleanupPolicy:     "  ",
		CleanupDelayHours: 0,
		MinFileSizeBytes:  0,
		SubgroupWeights: []WeightedRule{
			{Name: "  ", Score: 10},
			{Name: " TestGroup ", Aliases: []string{" tg ", ""}, AllKeywords: []string{" A ", " "}, Score: 88},
		},
	})
	if cfg.CleanupPolicy != CleanupPolicyDelayed {
		t.Fatalf("expected delayed default policy, got %q", cfg.CleanupPolicy)
	}
	if cfg.CleanupDelayHours != DefaultCleanupDelayHours {
		t.Fatalf("expected default delay hours, got %d", cfg.CleanupDelayHours)
	}
	if cfg.MinFileSizeBytes != DefaultMinFileSizeBytes {
		t.Fatalf("expected default min file size, got %d", cfg.MinFileSizeBytes)
	}
	if len(cfg.SubgroupWeights) != 1 || cfg.SubgroupWeights[0].Name != "TestGroup" ||
		len(cfg.SubgroupWeights[0].Aliases) != 1 || cfg.SubgroupWeights[0].Aliases[0] != "tg" ||
		len(cfg.SubgroupWeights[0].AllKeywords) != 1 || cfg.SubgroupWeights[0].AllKeywords[0] != "A" {
		t.Fatalf("unexpected normalized rules: %#v", cfg.SubgroupWeights)
	}
	if len(cfg.SourceWeights) == 0 {
		t.Fatal("nil weight slices should fall back to defaults")
	}

	enabled := true
	policy := " IMMEDIATE "
	merged := MergeOverride(cfg, &SubscriptionOverride{
		Enabled:       &enabled,
		CleanupPolicy: &policy,
		SourceWeights: []WeightedRule{{Name: " BDRip ", Score: 500}},
	})
	if !merged.Enabled || merged.CleanupPolicy != CleanupPolicyImmediate {
		t.Fatalf("unexpected merged config: enabled=%v policy=%q", merged.Enabled, merged.CleanupPolicy)
	}
	if len(merged.SourceWeights) != 1 || merged.SourceWeights[0].Name != "BDRip" {
		t.Fatalf("expected overridden source weights, got %#v", merged.SourceWeights)
	}
	// Mutating merged slice must not affect base.
	merged.SubgroupWeights[0].Name = "mutated"
	if cfg.SubgroupWeights[0].Name == "mutated" {
		t.Fatal("MergeOverride should clone rule slices")
	}
}

func TestConfig_ParseAndDBCorruptJSON(t *testing.T) {
	for _, empty := range []string{"", "   ", "{}", "null"} {
		ov, err := ParseSubscriptionOverride(empty)
		if err != nil || ov != nil {
			t.Fatalf("ParseSubscriptionOverride(%q) = (%#v, %v), want (nil, nil)", empty, ov, err)
		}
	}
	if _, err := ParseSubscriptionOverride("{bad json"); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for bad JSON, got %v", err)
	}
	if _, err := ParseSubscriptionOverride(`{"cleanup_policy":"invalid"}`); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for invalid override policy, got %v", err)
	}

	if _, err := SaveGlobalConfig(nil, DefaultConfig()); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable on nil db, got %v", err)
	}

	db := openWashMemoryDB(t)
	// Missing setting returns defaults.
	got, err := LoadGlobalConfig(db)
	if err != nil || got.CleanupDelayHours != DefaultCleanupDelayHours {
		t.Fatalf("expected default config on empty db, got (%#v, %v)", got, err)
	}

	// Save and reload.
	toSave := DefaultConfig()
	toSave.Enabled = true
	toSave.MinScoreDelta = 123
	saved, err := SaveGlobalConfig(db, toSave)
	if err != nil || !saved.Enabled || saved.MinScoreDelta != 123 {
		t.Fatalf("SaveGlobalConfig failed: (%#v, %v)", saved, err)
	}
	reloaded, err := LoadGlobalConfig(db)
	if err != nil || !reloaded.Enabled || reloaded.MinScoreDelta != 123 {
		t.Fatalf("LoadGlobalConfig mismatch: (%#v, %v)", reloaded, err)
	}

	// Corrupt JSON in settings table returns ErrInvalidConfig.
	if err := db.Model(&database.Setting{}).Where("key = ?", SettingKeyWashConfig).
		Update("value", "{corrupted").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := LoadGlobalConfig(db); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for corrupted global JSON, got %v", err)
	}
	if _, _, err := LoadEffectiveConfig(db, database.Subscription{}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected LoadEffectiveConfig to propagate global JSON error, got %v", err)
	}

	// Restore valid global config, then test corrupt per-subscription override JSON.
	if _, err := SaveGlobalConfig(db, toSave); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadEffectiveConfig(db, database.Subscription{WashPolicyJSON: "{broken"}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for corrupt override JSON, got %v", err)
	}
}
