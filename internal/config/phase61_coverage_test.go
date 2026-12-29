package config

import (
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPhase61SourcesApplySettings_ValidFallbackAndEnvPriority(t *testing.T) {
	// 确保所有相关环境变量为空，避免宿主机环境干扰
	for _, k := range []string{
		"NYAA_DOMAIN", "NYAA_ENABLED",
		"ACGRIP_DOMAIN", "ACGRIP_ENABLED",
		"ANIMETOSHO_DOMAIN", "ANIMETOSHO_ENABLED",
	} {
		t.Setenv(k, "")
	}

	t.Run("db_settings_enable_and_custom_domains", func(t *testing.T) {
		s := SourcesConfig{
			Nyaa:       SourceConfig{Domain: "nyaa.si", Enabled: false},
			ACGRIP:     SourceConfig{Domain: "acg.rip", Enabled: false},
			AnimeTosho: SourceConfig{Domain: "feed.animetosho.org", Enabled: false},
		}
		db := map[string]string{
			"NYAA_DOMAIN":        "  nyaa.mirror.local  ",
			"NYAA_ENABLED":       "true",
			"ACGRIP_DOMAIN":      "acgrip.mirror.local",
			"ACGRIP_ENABLED":     "1",
			"ANIMETOSHO_DOMAIN":  "tosho.mirror.local",
			"ANIMETOSHO_ENABLED": "false",
		}
		s.ApplySettings(func(k string) (string, bool) { v, ok := db[k]; return v, ok })

		if s.Nyaa.Domain != "nyaa.mirror.local" || !s.Nyaa.Enabled {
			t.Fatalf("unexpected Nyaa config: %+v", s.Nyaa)
		}
		if s.ACGRIP.Domain != "acgrip.mirror.local" || !s.ACGRIP.Enabled {
			t.Fatalf("unexpected ACGRIP config: %+v", s.ACGRIP)
		}
		if s.AnimeTosho.Domain != "tosho.mirror.local" || s.AnimeTosho.Enabled {
			t.Fatalf("unexpected AnimeTosho config: %+v", s.AnimeTosho)
		}
	})

	t.Run("nil_getter_preserves_defaults", func(t *testing.T) {
		s := SourcesConfig{
			Nyaa:       SourceConfig{Domain: "nyaa.si", Enabled: false},
			ACGRIP:     SourceConfig{Domain: "acg.rip", Enabled: true},
			AnimeTosho: SourceConfig{Domain: "feed.animetosho.org", Enabled: false},
		}
		s.ApplySettings(nil)
		if s.Nyaa.Domain != "nyaa.si" || s.Nyaa.Enabled {
			t.Fatalf("nil getter mutated Nyaa: %+v", s.Nyaa)
		}
		if s.ACGRIP.Domain != "acg.rip" || !s.ACGRIP.Enabled {
			t.Fatalf("nil getter mutated ACGRIP: %+v", s.ACGRIP)
		}
	})

	t.Run("env_domain_auto_enables_when_enabled_flag_unset", func(t *testing.T) {
		t.Setenv("NYAA_DOMAIN", "env.nyaa.example")
		t.Setenv("ACGRIP_DOMAIN", "env.acgrip.example")
		t.Setenv("ACGRIP_ENABLED", "false")
		t.Setenv("ANIMETOSHO_ENABLED", "0")

		s := SourcesConfig{
			Nyaa:       SourceConfig{Domain: "nyaa.si", Enabled: false},
			ACGRIP:     SourceConfig{Domain: "acg.rip", Enabled: true},
			AnimeTosho: SourceConfig{Domain: "feed.animetosho.org", Enabled: true},
		}
		db := map[string]string{
			"NYAA_DOMAIN":        "db.nyaa.ignored",
			"ACGRIP_ENABLED":     "true",
			"ANIMETOSHO_ENABLED": "true",
		}
		s.ApplySettings(func(k string) (string, bool) { v, ok := db[k]; return v, ok })

		if s.Nyaa.Domain != "env.nyaa.example" || !s.Nyaa.Enabled {
			t.Fatalf("env NYAA_DOMAIN should override DB and auto-enable: %+v", s.Nyaa)
		}
		if s.ACGRIP.Domain != "env.acgrip.example" || s.ACGRIP.Enabled {
			t.Fatalf("env ACGRIP_ENABLED=false should override DB true: %+v", s.ACGRIP)
		}
		if s.AnimeTosho.Enabled {
			t.Fatalf("env ANIMETOSHO_ENABLED=0 should disable AnimeTosho: %+v", s.AnimeTosho)
		}
	})

	t.Run("invalid_enabled_tokens_and_whitespace_fallback", func(t *testing.T) {
		s := SourcesConfig{
			Nyaa:       SourceConfig{Domain: "nyaa.si", Enabled: true},
			ACGRIP:     SourceConfig{Domain: "acg.rip", Enabled: false},
			AnimeTosho: SourceConfig{Domain: "feed.animetosho.org", Enabled: true},
		}
		db := map[string]string{
			"NYAA_DOMAIN":        "   ",
			"NYAA_ENABLED":       "not-a-bool",
			"ACGRIP_ENABLED":     "yes",
			"ANIMETOSHO_DOMAIN":  "",
			"ANIMETOSHO_ENABLED": "   ",
		}
		s.ApplySettings(func(k string) (string, bool) { v, ok := db[k]; return v, ok })

		if s.Nyaa.Domain != "nyaa.si" || s.Nyaa.Enabled {
			t.Fatalf("invalid bool token should evaluate false and keep domain: %+v", s.Nyaa)
		}
		if s.ACGRIP.Enabled {
			t.Fatalf("non-true/1 token 'yes' should evaluate false: %+v", s.ACGRIP)
		}
		if !s.AnimeTosho.Enabled || s.AnimeTosho.Domain != "feed.animetosho.org" {
			t.Fatalf("blank settings should keep prior AnimeTosho values: %+v", s.AnimeTosho)
		}
	})
}

func TestPhase61MergeFromSettings_ValidInvalidAndSensitiveHotReload(t *testing.T) {
	clearKeys := []string{
		"MIKAN_RSS_URL", "MIKAN_DOMAIN", "MIKAN_PROXY_DOMAIN", "MIKAN_MIRROR_DOMAINS", "MIKAN_RSS_MODE",
		"DEFAULT_DOWNLOADER", "DOWNLOADER_DEFAULT", "DOWNLOADER_TYPE",
		"QB_HOST", "QB_USER", "QB_USERNAME", "QB_PASS", "QB_PASSWORD", "QB_CATEGORY",
		"TR_HOST", "TR_USER", "TR_USERNAME", "TR_PASS", "TR_PASSWORD",
		"ARIA2_HOST", "ARIA2_SECRET",
		"SEED_CLEANUP_ENABLED", "SEED_CLEANUP_INTERVAL", "SEED_CLEANUP_MIN_SEED_TIME", "SEED_CLEANUP_MIN_RATIO",
		"METADATA_PRIMARY", "TMDB_API_KEY", "TMDB_LANGUAGE", "TMDB_MIRROR_DOMAINS",
		"BGMTV_USER_TOKEN", "BGMTV_USERNAME", "BGMTV_MIRROR_DOMAINS", "BGMTV_SYNC_INTERVAL",
		"TV_BASE_PATH", "MOVIE_BASE_PATH", "OVA_BASE_PATH", "TV_TEMPLATE", "MOVIE_TEMPLATE", "OTHER_TEMPLATE", "USE_HARDLINK",
		"AI_ENABLED", "AI_SMART_SEARCH", "AI_PROTOCOL", "AI_ENDPOINT", "AI_API_KEY", "AI_MODEL", "AI_BACKUP_MODEL",
		"RSS_INTERVAL", "ORGANIZER_INTERVAL", "SUPPLEMENT_INTERVAL",
		"BACKUP_PATH", "BACKUP_CRON", "BACKUP_KEEP_COUNT",
		"NYAA_DOMAIN", "NYAA_ENABLED", "ACGRIP_DOMAIN", "ACGRIP_ENABLED", "ANIMETOSHO_DOMAIN", "ANIMETOSHO_ENABLED",
	}
	for _, k := range clearKeys {
		t.Setenv(k, "")
	}

	t.Run("invalid_values_preserve_defaults_and_valid_values_apply", func(t *testing.T) {
		cfg := defaults()
		db := map[string]string{
			"MIKAN_RSS_MODE":             "invalid-mode",
			"SEED_CLEANUP_INTERVAL":      "-5m",
			"SEED_CLEANUP_MIN_SEED_TIME": "-1h",
			"SEED_CLEANUP_MIN_RATIO":     "not-a-float",
			"RSS_INTERVAL":               "bad-duration",
			"ORGANIZER_INTERVAL":         "0s",
			"SUPPLEMENT_INTERVAL":        "12h",
			"BACKUP_KEEP_COUNT":          "NaN",
			"USE_HARDLINK":               "1",
			"AI_ENABLED":                 "true",
			"AI_SMART_SEARCH":            "0",
			"AI_API_KEY":                 "sk-test-hot-reload",
			"TMDB_API_KEY":               "tmdb-secret-key",
			"BGMTV_USER_TOKEN":           "bgm-secret-token",
			"ARIA2_HOST":                 "http://127.0.0.1:6800/jsonrpc",
			"ARIA2_SECRET":               "aria2-rpc-secret",
			"NYAA_DOMAIN":                "nyaa.hot.local",
			"NYAA_ENABLED":               "1",
		}
		cfg.MergeFromSettings(func(k string) (string, bool) { v, ok := db[k]; return v, ok })

		if cfg.Mikan.RSSMode != core.RSSModePersonal {
			t.Fatalf("invalid MIKAN_RSS_MODE should keep default personal, got %q", cfg.Mikan.RSSMode)
		}
		if cfg.Scheduler.SeedCleanupInterval != 1*time.Hour {
			t.Fatalf("negative SeedCleanupInterval should keep 1h default, got %v", cfg.Scheduler.SeedCleanupInterval)
		}
		if cfg.Scheduler.SeedCleanupMinSeedTime != 48*time.Hour {
			t.Fatalf("negative SeedCleanupMinSeedTime should keep 48h default, got %v", cfg.Scheduler.SeedCleanupMinSeedTime)
		}
		if cfg.Scheduler.SeedCleanupMinRatio != 1.0 {
			t.Fatalf("invalid float should keep 1.0 default, got %v", cfg.Scheduler.SeedCleanupMinRatio)
		}
		if cfg.Scheduler.RSSInterval != 30*time.Minute || cfg.Scheduler.OrganizerInterval != 2*time.Minute {
			t.Fatalf("invalid/zero intervals should keep defaults, got rss=%v org=%v", cfg.Scheduler.RSSInterval, cfg.Scheduler.OrganizerInterval)
		}
		if cfg.Scheduler.SupplementInterval != 12*time.Hour {
			t.Fatalf("valid SupplementInterval should update to 12h, got %v", cfg.Scheduler.SupplementInterval)
		}
		if cfg.Scheduler.BackupKeepCount != 7 {
			t.Fatalf("invalid BackupKeepCount should keep 7, got %d", cfg.Scheduler.BackupKeepCount)
		}
		if !cfg.Organizer.UseHardLink || !cfg.AI.Enabled || cfg.AI.SmartSearchEnabled {
			t.Fatalf("bool hot updates mismatch: hardlink=%v ai=%v smart=%v", cfg.Organizer.UseHardLink, cfg.AI.Enabled, cfg.AI.SmartSearchEnabled)
		}
		if cfg.AI.APIKey != "sk-test-hot-reload" || !cfg.Metadata.TMDB.Enabled || !cfg.Metadata.BGMTV.Enabled || !cfg.Downloaders.Aria2.Enabled {
			t.Fatalf("sensitive settings should hydrate when env unset")
		}
		if cfg.Sources.Nyaa.Domain != "nyaa.hot.local" || !cfg.Sources.Nyaa.Enabled {
			t.Fatalf("MergeFromSettings should delegate to Sources.ApplySettings: %+v", cfg.Sources.Nyaa)
		}
	})

	t.Run("env_blocks_db_override_for_sensitive_credentials", func(t *testing.T) {
		t.Setenv("QB_PASS", "env-qb-secret")
		t.Setenv("AI_API_KEY", "env-ai-secret")
		t.Setenv("SEED_CLEANUP_ENABLED", "false")

		cfg := defaults()
		cfg.Downloaders.QBittorrent.Password = "env-qb-secret"
		cfg.AI.APIKey = "env-ai-secret"
		cfg.Scheduler.SeedCleanupEnabled = false

		db := map[string]string{
			"QB_PASS":              "db-qb-override-attempt",
			"QB_PASSWORD":          "db-qb-override-attempt-2",
			"AI_API_KEY":           "db-ai-override-attempt",
			"SEED_CLEANUP_ENABLED": "true",
		}
		cfg.MergeFromSettings(func(k string) (string, bool) { v, ok := db[k]; return v, ok })

		if cfg.Downloaders.QBittorrent.Password != "env-qb-secret" {
			t.Fatalf("env QB_PASS must not be overwritten by DB, got %q", cfg.Downloaders.QBittorrent.Password)
		}
		if cfg.AI.APIKey != "env-ai-secret" {
			t.Fatalf("env AI_API_KEY must not be overwritten by DB, got %q", cfg.AI.APIKey)
		}
		if cfg.Scheduler.SeedCleanupEnabled {
			t.Fatalf("env SEED_CLEANUP_ENABLED must block DB bool override")
		}
	})
}
