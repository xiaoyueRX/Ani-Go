package config

import (
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPhase30_LoadFullEnvMatrix(t *testing.T) {
	t.Run("primary_env_vars_and_notifiers", func(t *testing.T) {
		envs := map[string]string{
			"HOST":                  "127.0.0.1",
			"LOG_PATH":              "/tmp/anigo-test.log",
			"CORS_ALLOWED_ORIGINS":  "https://a.example, https://b.example",
			"ANI_PORT":              "21001",
			"ANI_DB_PATH":           "/tmp/anigo-test.db",
			"MIKAN_RSS_URL":         "https://mikan.example/RSS/MyBangumi?token=abc",
			"MIKAN_DOMAIN":          "mikan.example",
			"MIKAN_PROXY_DOMAIN":    "proxy.mikan.example",
			"MIKAN_MIRROR_DOMAINS":  "m1.example,m2.example m3.example",
			"MIKAN_RSS_MODE":        "invalid_mode_should_fallback",
			"QB_HOST":               "http://qb.example:8080",
			"QB_USER":               "qbu",
			"QB_PASS":               "qbp",
			"QB_CATEGORY":           "anime-cat",
			"TR_HOST":               "http://tr.example:9091",
			"TR_USER":               "tru",
			"TR_PASS":               "trp",
			"ARIA2_HOST":            "http://aria2.example:6800/jsonrpc",
			"ARIA2_SECRET":          "aria-sec",
			"DEFAULT_DOWNLOADER":    "transmission",
			"METADATA_PRIMARY":      "bgmtv",
			"TMDB_API_KEY":          "tmdb-key-1",
			"TMDB_LANGUAGE":         "ja-JP",
			"TMDB_MIRROR_DOMAINS":   "tmdb1.example,tmdb2.example",
			"BGMTV_USER_TOKEN":      "bgm-tok-1",
			"BGMTV_USERNAME":        "bgm-user",
			"BGMTV_MIRROR_DOMAINS":  "bgm1.example bgm2.example",
			"BGMTV_SYNC_INTERVAL":   "3h",
			"TV_BASE_PATH":          "/media/tv",
			"MOVIE_BASE_PATH":       "/media/movies",
			"OVA_BASE_PATH":         "/media/ova",
			"TV_TEMPLATE":           "{title_cn}/S{season:02}E{ep:02}{ext}",
			"MOVIE_TEMPLATE":        "{title_cn}{ext}",
			"USE_HARDLINK":          "true",
			"AI_ENABLED":            "true",
			"AI_SMART_SEARCH":       "false",
			"AI_PROTOCOL":           "openai",
			"AI_ENDPOINT":           "https://ai.example/v1",
			"AI_API_KEY":            "sk-test",
			"AI_MODEL":              "gpt-test",
			"AI_BACKUP_MODEL":       "gpt-backup",
			"TG_BOT_TOKEN":          "tg-tok",
			"TG_CHAT_ID":            "tg-chat",
			"DISCORD_WEBHOOK":       "https://discord.example/wh",
			"WECOM_WEBHOOK":         "https://wecom.example/wh",
			"FEISHU_WEBHOOK":        "https://feishu.example/wh",
			"DINGTALK_WEBHOOK":      "https://ding.example/wh",
			"ONEBOT_HOST":           "http://onebot.example:5700",
			"ONEBOT_TOKEN":          "ob-tok",
			"ONEBOT_USER_ID":        "123456",
			"ONEBOT_GROUP_ID":       "654321",
			"SLACK_WEBHOOK":         "https://slack.example/wh",
			"MATRIX_HOMESERVER":     "https://matrix.example",
			"MATRIX_TOKEN":          "mx-tok",
			"MATRIX_ROOM_ID":        "!room:example",
			"SERVERCHAN_KEY":        "sc-key",
			"BARK_DEVICE_KEY":       "bark-key",
			"PUSHOVER_TOKEN":        "po-tok",
			"PUSHOVER_USER":         "po-usr",
			"GOTIFY_URL":            "https://gotify.example",
			"GOTIFY_TOKEN":          "gt-tok",
			"NTFY_URL":              "https://ntfy.example",
			"NTFY_TOPIC":            "anigo",
			"SMTP_HOST":             "smtp.example",
			"SMTP_PORT":             "587",
			"SMTP_USER":             "smtp-u",
			"SMTP_PASS":             "smtp-p",
			"EMAIL_FROM":            "from@example.com",
			"EMAIL_TO":              "to@example.com",
			"LINE_TOKEN":            "line-tok",
			"LINE_USER_ID":          "line-u",
			"WHATSAPP_PHONE_ID":     "wa-phone",
			"WHATSAPP_TOKEN":        "wa-tok",
			"WHATSAPP_TO":           "wa-to",
			"RSS_INTERVAL":          "15m",
			"SUPPLEMENT_INTERVAL":   "12h",
			"ORGANIZER_INTERVAL":    "5m",
			"SEED_CLEANUP_ENABLED":  "false",
			"SEED_CLEANUP_INTERVAL": "2h",
			"SEED_CLEANUP_MIN_TIME": "24h",
			"SEED_CLEANUP_MIN_RATIO": "2.5",
			"BACKUP_PATH":           "/tmp/backups",
			"BACKUP_CRON":           "0 30 2 * * *",
			"BACKUP_KEEP_COUNT":     "14",
		}
		for k, v := range envs {
			t.Setenv(k, v)
		}

		cfg := Load()
		if cfg.Server.Host != "127.0.0.1" || cfg.Server.Port != 21001 || cfg.Server.LogPath != "/tmp/anigo-test.log" {
			t.Fatalf("unexpected server config: %+v", cfg.Server)
		}
		if len(cfg.Server.AllowedOrigins) != 2 {
			t.Fatalf("expected 2 origins, got %v", cfg.Server.AllowedOrigins)
		}
		if cfg.Database.Path != "/tmp/anigo-test.db" {
			t.Fatalf("unexpected db path: %q", cfg.Database.Path)
		}
		if cfg.Mikan.RSSMode != core.RSSModeClassic {
			t.Fatalf("invalid MIKAN_RSS_MODE should fallback to classic, got %q", cfg.Mikan.RSSMode)
		}
		if len(cfg.Mikan.MirrorDomains) != 3 {
			t.Fatalf("expected 3 mikan mirrors, got %v", cfg.Mikan.MirrorDomains)
		}
		if !cfg.Downloaders.QBittorrent.Enabled || cfg.Downloaders.QBittorrent.Username != "qbu" || cfg.Downloaders.QBittorrent.Password != "qbp" || cfg.Downloaders.QBittorrent.Category != "anime-cat" {
			t.Fatalf("unexpected qb config: %+v", cfg.Downloaders.QBittorrent)
		}
		if !cfg.Downloaders.Transmission.Enabled || cfg.Downloaders.Transmission.Username != "tru" || cfg.Downloaders.Transmission.Password != "trp" {
			t.Fatalf("unexpected tr config: %+v", cfg.Downloaders.Transmission)
		}
		if !cfg.Downloaders.Aria2.Enabled || cfg.Downloaders.Aria2.Secret != "aria-sec" {
			t.Fatalf("unexpected aria2 config: %+v", cfg.Downloaders.Aria2)
		}
		if cfg.Downloaders.Default != "transmission" {
			t.Fatalf("unexpected default downloader: %q", cfg.Downloaders.Default)
		}
		if !cfg.Metadata.TMDB.Enabled || cfg.Metadata.TMDB.Language != "ja-JP" || len(cfg.Metadata.TMDB.MirrorDomains) != 2 {
			t.Fatalf("unexpected tmdb config: %+v", cfg.Metadata.TMDB)
		}
		if !cfg.Metadata.BGMTV.Enabled || cfg.Metadata.BGMTV.Username != "bgm-user" || cfg.Scheduler.SyncBangumiInterval != 3*time.Hour {
			t.Fatalf("unexpected bgmtv config: %+v", cfg.Metadata.BGMTV)
		}
		if !cfg.Organizer.UseHardLink || cfg.Organizer.OVABasePath != "/media/ova" {
			t.Fatalf("unexpected organizer config: %+v", cfg.Organizer)
		}
		if !cfg.AI.Enabled || cfg.AI.SmartSearchEnabled || cfg.AI.BackupModel != "gpt-backup" {
			t.Fatalf("unexpected ai config: %+v", cfg.AI)
		}
		if cfg.Notifier.OneBotUserID != 123456 || cfg.Notifier.OneBotGroupID != 654321 || cfg.Notifier.WhatsAppTo != "wa-to" {
			t.Fatalf("unexpected notifier config: %+v", cfg.Notifier)
		}
		if cfg.Scheduler.RSSInterval != 15*time.Minute || cfg.Scheduler.SupplementInterval != 12*time.Hour || cfg.Scheduler.OrganizerInterval != 5*time.Minute {
			t.Fatalf("unexpected scheduler intervals: %+v", cfg.Scheduler)
		}
		if cfg.Scheduler.SeedCleanupEnabled || cfg.Scheduler.SeedCleanupInterval != 2*time.Hour || cfg.Scheduler.SeedCleanupMinSeedTime != 24*time.Hour || cfg.Scheduler.SeedCleanupMinRatio != 2.5 {
			t.Fatalf("unexpected seed cleanup config: %+v", cfg.Scheduler)
		}
		if cfg.Scheduler.BackupPath != "/tmp/backups" || cfg.Scheduler.BackupCron != "0 30 2 * * *" || cfg.Scheduler.BackupKeepCount != 14 {
			t.Fatalf("unexpected backup config: %+v", cfg.Scheduler)
		}
	})

	t.Run("alias_env_vars", func(t *testing.T) {
		t.Setenv("ANI_PORT", "")
		t.Setenv("PORT", "22002")
		t.Setenv("ANI_DB_PATH", "")
		t.Setenv("DB_PATH", "/tmp/alias.db")
		t.Setenv("QB_USER", "")
		t.Setenv("QB_USERNAME", "qb-alias-u")
		t.Setenv("QB_PASS", "")
		t.Setenv("QB_PASSWORD", "qb-alias-p")
		t.Setenv("TR_USER", "")
		t.Setenv("TR_USERNAME", "tr-alias-u")
		t.Setenv("TR_PASS", "")
		t.Setenv("TR_PASSWORD", "tr-alias-p")
		t.Setenv("DEFAULT_DOWNLOADER", "")
		t.Setenv("DOWNLOADER_DEFAULT", "aria2")
		t.Setenv("DOWNLOADER_TYPE", "qbittorrent")

		cfg := Load()
		if cfg.Server.Port != 22002 || cfg.Database.Path != "/tmp/alias.db" {
			t.Fatalf("alias port/db failed: port=%d db=%q", cfg.Server.Port, cfg.Database.Path)
		}
		if cfg.Downloaders.QBittorrent.Username != "qb-alias-u" || cfg.Downloaders.QBittorrent.Password != "qb-alias-p" {
			t.Fatalf("qb alias failed: %+v", cfg.Downloaders.QBittorrent)
		}
		if cfg.Downloaders.Transmission.Username != "tr-alias-u" || cfg.Downloaders.Transmission.Password != "tr-alias-p" {
			t.Fatalf("tr alias failed: %+v", cfg.Downloaders.Transmission)
		}
		if cfg.Downloaders.Default != "aria2" {
			t.Fatalf("DOWNLOADER_DEFAULT alias failed: %q", cfg.Downloaders.Default)
		}

		t.Setenv("DOWNLOADER_DEFAULT", "")
		cfg2 := Load()
		if cfg2.Downloaders.Default != "qbittorrent" {
			t.Fatalf("DOWNLOADER_TYPE alias failed: %q", cfg2.Downloaders.Default)
		}
	})
}

func TestPhase30_MergeFromSettingsPriorityAndValidation(t *testing.T) {
	// Env overrides DB
	t.Setenv("MIKAN_DOMAIN", "env.mikan.example")
	t.Setenv("AI_ENABLED", "false")
	t.Setenv("QB_HOST", "")
	t.Setenv("TR_HOST", "")
	t.Setenv("ARIA2_HOST", "")
	t.Setenv("TMDB_API_KEY", "")
	t.Setenv("BGMTV_USER_TOKEN", "")

	cfg := Load()
	db := map[string]string{
		"MIKAN_RSS_URL":              "https://db.mikan.example/rss",
		"MIKAN_DOMAIN":               "db.mikan.example", // should be ignored because env set
		"MIKAN_PROXY_DOMAIN":         "db.proxy.example",
		"MIKAN_MIRROR_DOMAINS":       "d1.example,d2.example",
		"MIKAN_RSS_MODE":             "classic",
		"DOWNLOADER_TYPE":            "aria2",
		"QB_HOST":                    "http://db-qb:8080",
		"QB_USERNAME":                "db-qbu",
		"QB_PASSWORD":                "db-qbp",
		"QB_CATEGORY":                "db-cat",
		"TR_HOST":                    "http://db-tr:9091",
		"TR_USERNAME":                "db-tru",
		"TR_PASSWORD":                "db-trp",
		"ARIA2_HOST":                 "http://db-aria2:6800/jsonrpc",
		"ARIA2_SECRET":               "db-sec",
		"SEED_CLEANUP_ENABLED":       "0",
		"SEED_CLEANUP_INTERVAL":      "4h",
		"SEED_CLEANUP_MIN_SEED_TIME": "0s",
		"SEED_CLEANUP_MIN_RATIO":     "1.75",
		"METADATA_PRIMARY":           "bgmtv",
		"TMDB_API_KEY":               "db-tmdb-key",
		"TMDB_LANGUAGE":              "en-US",
		"TMDB_MIRROR_DOMAINS":        "t1.example t2.example",
		"BGMTV_USER_TOKEN":           "db-bgm-tok",
		"BGMTV_USERNAME":             "db-bgm-user",
		"BGMTV_MIRROR_DOMAINS":       "b1.example",
		"BGMTV_SYNC_INTERVAL":        "2h",
		"TV_BASE_PATH":               "/db/tv",
		"MOVIE_BASE_PATH":            "/db/movie",
		"OVA_BASE_PATH":              "/db/ova",
		"TV_TEMPLATE":                "{title_cn}/E{ep:02}{ext}",
		"MOVIE_TEMPLATE":             "{title_cn}{ext}",
		"OTHER_TEMPLATE":             "{title_cn}/Other{ext}",
		"USE_HARDLINK":               "1",
		"AI_ENABLED":                 "true", // env set to false -> must stay false
		"AI_SMART_SEARCH":            "0",
		"AI_PROTOCOL":                "google",
		"AI_ENDPOINT":                "https://db-ai.example",
		"AI_API_KEY":                 "db-ai-key",
		"AI_MODEL":                   "gemini-test",
		"AI_BACKUP_MODEL":            "gemini-bak",
		"RSS_INTERVAL":               "20m",
		"ORGANIZER_INTERVAL":         "3m",
		"SUPPLEMENT_INTERVAL":        "8h",
		"BACKUP_PATH":                "/db/backups",
		"BACKUP_CRON":                "0 0 4 * * *",
		"BACKUP_KEEP_COUNT":          "10",
		"NYAA_DOMAIN":                "nyaa.db.example",
		"NYAA_ENABLED":               "1",
	}
	getter := func(k string) (string, bool) { v, ok := db[k]; return v, ok }
	cfg.MergeFromSettings(getter)

	if cfg.Mikan.Domain != "env.mikan.example" {
		t.Fatalf("expected env precedence for MIKAN_DOMAIN, got %q", cfg.Mikan.Domain)
	}
	if cfg.AI.Enabled {
		t.Fatalf("expected env precedence for AI_ENABLED=false")
	}
	if cfg.Mikan.PersonalRSSURL != "https://db.mikan.example/rss" || cfg.Mikan.RSSMode != core.RSSModeClassic {
		t.Fatalf("unexpected mikan db merge: %+v", cfg.Mikan)
	}
	if !cfg.Downloaders.QBittorrent.Enabled || !cfg.Downloaders.Transmission.Enabled || !cfg.Downloaders.Aria2.Enabled {
		t.Fatalf("expected auto-enabled downloaders from DB hosts")
	}
	if cfg.Downloaders.Default != "aria2" || cfg.Downloaders.QBittorrent.Username != "db-qbu" || cfg.Downloaders.Transmission.Password != "db-trp" {
		t.Fatalf("unexpected downloaders merge: %+v", cfg.Downloaders)
	}
	if !cfg.Metadata.TMDB.Enabled || cfg.Metadata.TMDB.APIKey != "db-tmdb-key" || cfg.Metadata.BGMTV.Username != "db-bgm-user" {
		t.Fatalf("unexpected metadata merge: %+v", cfg.Metadata)
	}
	if !cfg.Organizer.UseHardLink || cfg.Organizer.OtherTemplate != "{title_cn}/Other{ext}" {
		t.Fatalf("unexpected organizer merge: %+v", cfg.Organizer)
	}
	if cfg.AI.SmartSearchEnabled || cfg.AI.Protocol != "google" || cfg.AI.BackupModel != "gemini-bak" {
		t.Fatalf("unexpected ai merge: %+v", cfg.AI)
	}
	if cfg.Scheduler.SeedCleanupEnabled || cfg.Scheduler.SeedCleanupMinSeedTime != 0 || cfg.Scheduler.SeedCleanupMinRatio != 1.75 {
		t.Fatalf("unexpected seed cleanup merge: %+v", cfg.Scheduler)
	}
	if cfg.Scheduler.RSSInterval != 20*time.Minute || cfg.Scheduler.OrganizerInterval != 3*time.Minute || cfg.Scheduler.SupplementInterval != 8*time.Hour || cfg.Scheduler.BackupKeepCount != 10 {
		t.Fatalf("unexpected scheduler merge: %+v", cfg.Scheduler)
	}
	if !cfg.Sources.Nyaa.Enabled || cfg.Sources.Nyaa.Domain != "nyaa.db.example" {
		t.Fatalf("unexpected nyaa source merge: %+v", cfg.Sources.Nyaa)
	}

	// Invalid DB values should be silently ignored without overwriting defaults
	cfgInvalid := Load()
	badDB := map[string]string{
		"MIKAN_RSS_MODE":             "totally-invalid",
		"RSS_INTERVAL":               "not-a-duration",
		"ORGANIZER_INTERVAL":         "-5m",
		"SEED_CLEANUP_MIN_SEED_TIME": "-1h",
		"SEED_CLEANUP_MIN_RATIO":     "not-a-float",
		"BACKUP_KEEP_COUNT":          "nan",
	}
	cfgInvalid.MergeFromSettings(func(k string) (string, bool) { v, ok := badDB[k]; return v, ok })
	if cfgInvalid.Mikan.RSSMode != core.RSSModePersonal {
		t.Fatalf("invalid MIKAN_RSS_MODE in DB should be ignored, got %q", cfgInvalid.Mikan.RSSMode)
	}
	if cfgInvalid.Scheduler.RSSInterval != 30*time.Minute || cfgInvalid.Scheduler.OrganizerInterval != 2*time.Minute {
		t.Fatalf("invalid intervals should keep defaults, got %+v", cfgInvalid.Scheduler)
	}
	if cfgInvalid.Scheduler.SeedCleanupMinRatio != 1.0 || cfgInvalid.Scheduler.BackupKeepCount != 7 {
		t.Fatalf("invalid float/int should keep defaults, got %+v", cfgInvalid.Scheduler)
	}
}
