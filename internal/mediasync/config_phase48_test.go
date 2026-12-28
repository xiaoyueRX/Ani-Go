package mediasync

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openPhase48TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.MediaSyncHistory{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func p48p48f64Ptr(v float64) *float64 { return &v }

func TestPhase48_ConfigLoadAndEnvOverride(t *testing.T) {
	db := openPhase48TestDB(t)

	// Clear env vars we touch
	for _, k := range []string{
		SettingAdapter, SettingURL, SettingToken, SettingUsername, SettingPassword,
		SettingUserID, SettingSQLitePath, SettingWatchedThreshold, SettingSyncEnabled,
		SettingSyncDirection, SettingSyncInterval, SettingBGMTokenCheckInterval,
	} {
		t.Setenv(k, "")
	}

	// nil DB returns defaults
	def := LoadConfig(nil)
	if def.Adapter != AdapterDisabled || def.WatchedThreshold != DefaultWatchedThreshold || def.SyncDirection != DirectionBidirectional {
		t.Fatalf("unexpected defaults: %+v", def)
	}
	if readDBSetting(nil, SettingURL) != "" {
		t.Fatal("expected empty readDBSetting for nil DB")
	}

	// Seed DB values including invalid edge cases
	entries := []database.Setting{
		{Key: SettingAdapter, Value: "jellyfin"},
		{Key: SettingURL, Value: "http://example.local:8096/"},
		{Key: SettingToken, Value: "tok-db"},
		{Key: SettingUsername, Value: "user-db"},
		{Key: SettingPassword, Value: "pass-db"},
		{Key: SettingUserID, Value: "uid-1"},
		{Key: SettingSQLitePath, Value: "/tmp/db.sqlite"},
		{Key: SettingWatchedThreshold, Value: "90.5"},
		{Key: SettingSyncEnabled, Value: "1"},
		{Key: SettingSyncDirection, Value: "PUSH"},
		{Key: SettingSyncInterval, Value: "45m"},
		{Key: SettingBGMTokenCheckInterval, Value: "2h"},
	}
	for _, e := range entries {
		if err := db.Save(&e).Error; err != nil {
			t.Fatalf("save setting %s: %v", e.Key, err)
		}
	}

	cfg := LoadConfig(db)
	if cfg.Adapter != AdapterJellyfin || cfg.URL != "http://example.local:8096" || cfg.WatchedThreshold != 90.5 || !cfg.SyncEnabled || cfg.SyncDirection != DirectionPush || cfg.SyncInterval != "45m" || cfg.BGMTokenCheckInterval != "2h" {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}

	// Env overrides DB and invalid values fall back to defaults
	t.Setenv(SettingAdapter, "unknown-adapter")
	t.Setenv(SettingWatchedThreshold, "150")
	t.Setenv(SettingSyncEnabled, "true")
	t.Setenv(SettingSyncDirection, "invalid")
	t.Setenv(SettingSyncInterval, "-5m")
	t.Setenv(SettingBGMTokenCheckInterval, "not-a-duration")

	cfg2 := LoadConfig(db)
	if cfg2.Adapter != AdapterDisabled || cfg2.WatchedThreshold != DefaultWatchedThreshold || !cfg2.SyncEnabled || cfg2.SyncDirection != DirectionBidirectional || cfg2.SyncInterval != DefaultSyncInterval.String() || cfg2.BGMTokenCheckInterval != DefaultBGMTokenCheckInterval.String() {
		t.Fatalf("unexpected fallback config: %+v", cfg2)
	}
}

func TestPhase48_MergeConfigUpdateAndValidation(t *testing.T) {
	base := Config{
		Adapter:               AdapterEmby,
		URL:                   "http://emby.local:8096",
		Token:                 "old-tok",
		Username:              "alice",
		Password:              "old-pw",
		UserID:                "u1",
		SQLitePath:            "/old.db",
		WatchedThreshold:      85,
		SyncEnabled:           false,
		SyncDirection:         DirectionBidirectional,
		SyncInterval:          "30m",
		BGMTokenCheckInterval: "6h",
	}

	// Error paths
	errCases := []struct {
		name string
		upd  ConfigUpdate
	}{
		{"invalid_adapter", ConfigUpdate{Adapter: strPtr("plex")}},
		{"invalid_url_scheme", ConfigUpdate{URL: strPtr("ftp://example.com")}},
		{"invalid_url_empty_host", ConfigUpdate{URL: strPtr("http:///path")}},
		{"threshold_nan", ConfigUpdate{WatchedThreshold: p48f64Ptr(math.NaN())}},
		{"threshold_inf", ConfigUpdate{WatchedThreshold: p48f64Ptr(math.Inf(1))}},
		{"threshold_low", ConfigUpdate{WatchedThreshold: p48f64Ptr(0)}},
		{"threshold_high", ConfigUpdate{WatchedThreshold: p48f64Ptr(101)}},
		{"direction_invalid", ConfigUpdate{SyncDirection: strPtr("pull")}},
		{"sync_interval_invalid", ConfigUpdate{SyncInterval: strPtr("abc")}},
		{"sync_interval_zero", ConfigUpdate{SyncInterval: strPtr("0s")}},
		{"bgm_interval_invalid", ConfigUpdate{BGMTokenCheckInterval: strPtr("xyz")}},
		{"bgm_interval_zero", ConfigUpdate{BGMTokenCheckInterval: strPtr("-1h")}},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := MergeConfigUpdate(base, tc.upd); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	// Valid merge clearing secrets & resetting empty intervals to defaults
	next, changed, err := MergeConfigUpdate(base, ConfigUpdate{
		Adapter:               strPtr("jellyfin"),
		URL:                   strPtr("https://jf.example.com/"),
		ClearToken:            true,
		Username:              strPtr(" bob "),
		ClearPassword:         true,
		UserID:                strPtr(" u2 "),
		SQLitePath:            strPtr(" /new.db "),
		WatchedThreshold:      p48f64Ptr(92),
		SyncEnabled:           boolPtr(true),
		SyncDirection:         strPtr("push"),
		SyncInterval:          strPtr("   "),
		BGMTokenCheckInterval: strPtr("   "),
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !changed {
		t.Fatal("expected intervalChanged=true when 30m normalizes to 30m0s")
	}
	if next.Adapter != AdapterJellyfin || next.URL != "https://jf.example.com" || next.Token != "" || next.Password != "" || next.Username != "bob" || next.UserID != "u2" || next.SQLitePath != "/new.db" || next.WatchedThreshold != 92 || !next.SyncEnabled || next.SyncDirection != DirectionPush {
		t.Fatalf("unexpected merged config: %+v", next)
	}

	// Updating token/password with non-empty values & changing intervals
	next2, changed2, err := MergeConfigUpdate(next, ConfigUpdate{
		Token:                 strPtr("new-tok"),
		Password:              strPtr("new-pw"),
		SyncInterval:          strPtr("15m"),
		BGMTokenCheckInterval: strPtr("12h"),
	})
	if err != nil || !changed2 || next2.Token != "new-tok" || next2.Password != "new-pw" || next2.SyncInterval != "15m" || next2.BGMTokenCheckInterval != "12h" {
		t.Fatalf("unexpected next2=%+v changed=%v err=%v", next2, changed2, err)
	}
}

func TestPhase48_SaveConfigToViewAndReports(t *testing.T) {
	if _, _, err := SaveConfig(nil, ConfigUpdate{}); err == nil {
		t.Fatal("expected error saving config with nil DB")
	}

	db := openPhase48TestDB(t)
	if _, _, err := SaveConfig(db, ConfigUpdate{Adapter: strPtr("bad")}); err == nil {
		t.Fatal("expected error saving invalid adapter")
	}

	saved, changed, err := SaveConfig(db, ConfigUpdate{
		Adapter:      strPtr("fnmedia"),
		URL:          strPtr("http://127.0.0.1:5666"),
		Token:        strPtr("secret-token"),
		Password:     strPtr("secret-pass"),
		SyncInterval: strPtr("20m"),
	})
	if err != nil || !changed {
		t.Fatalf("SaveConfig failed: err=%v changed=%v", err, changed)
	}

	// saveLastSyncReport truncation (>50 details) and LoadLastSyncReport
	saveLastSyncReport(nil, SyncReport{}) // should not panic
	if LoadLastSyncReport(db) != nil {
		t.Fatal("expected nil report when unset")
	}

	// malformed JSON
	_ = db.Save(&database.Setting{Key: SettingSyncLastReport, Value: "{invalid"}).Error
	if LoadLastSyncReport(db) != nil {
		t.Fatal("expected nil report for malformed JSON")
	}

	details := make([]SyncActionItem, 60)
	for i := range details {
		details[i] = SyncActionItem{Direction: "media_to_bgm", SeriesTitle: "test", Episode: i + 1, Status: "synced"}
	}
	saveLastSyncReport(db, SyncReport{Adapter: AdapterFnMedia, Details: details})
	gotReport := LoadLastSyncReport(db)
	if gotReport == nil || len(gotReport.Details) != 50 {
		t.Fatalf("expected truncated report len 50, got %+v", gotReport)
	}

	// History count
	_ = db.Create(&database.MediaSyncHistory{
		SyncKey:        "p48-test-key",
		SubscriptionID: 1,
		Season:         1,
		Episode:        1,
		Direction:      "media_to_bgm",
		Adapter:        "fnmedia",
		Status:         "synced",
	}).Error

	view := saved.ToView(db)
	if !view.TokenConfigured || !view.PasswordConfigured || view.HistoryCount != 1 || view.LastReport == nil {
		t.Fatalf("unexpected view: %+v", view)
	}

	// ToView with nil DB
	viewNil := saved.ToView(nil)
	if viewNil.HistoryCount != 0 || viewNil.LastReport != nil {
		t.Fatalf("unexpected nil-DB view: %+v", viewNil)
	}
}

func TestPhase48_SanitizeError(t *testing.T) {
	if sanitizeError(nil) != "" {
		t.Fatal("expected empty string for nil error")
	}
	raw := errors.New("GET https://alice:supersecret@example.com/api?token=abc123&password=xyz&cookie=sid999 " + strings.Repeat("x", 300))
	got := sanitizeError(raw)
	if strings.Contains(got, "supersecret") || strings.Contains(got, "abc123") || strings.Contains(got, "xyz") || strings.Contains(got, "sid999") {
		t.Fatalf("sanitizeError leaked secret: %s", got)
	}
	if !strings.HasSuffix(got, "...") || len(got) != 263 {
		t.Fatalf("expected truncated 263-byte string ending in ..., got len=%d: %s", len(got), got)
	}
}

func p48f64Ptr(v float64) *float64 { return &v }
