package v2

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupLogFilterTestDB(t *testing.T) {
	t.Helper()
	prev := database.DB
	t.Cleanup(func() { database.DB = prev })

	dsn := filepath.Join(t.TempDir(), "notify_filter.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.NotificationLog{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	database.DB = db
}

func TestGetNotificationLogs_ChannelCaseAndChineseAliasFilter(t *testing.T) {
	setupLogFilterTestDB(t)

	seed := []database.NotificationLog{
		{EventType: "download.completed", Channel: "Telegram", Title: "tg-upper", Status: "success"},
		{EventType: "download.completed", Channel: "telegram", Title: "tg-lower", Status: "success"},
		{EventType: "download.completed", Channel: "钉钉", Title: "dt-cn", Status: "success"},
		{EventType: "download.completed", Channel: "dingtalk", Title: "dt-en", Status: "failed"},
		{EventType: "download.completed", Channel: "企业微信", Title: "wecom-cn", Status: "success"},
		{EventType: "download.completed", Channel: "wecom", Title: "wecom-en", Status: "success"},
		{EventType: "download.completed", Channel: "飞书", Title: "feishu-cn", Status: "success"},
		{EventType: "download.completed", Channel: "QQ(OneBot)", Title: "onebot-legacy", Status: "success"},
		{EventType: "download.completed", Channel: "onebot", Title: "onebot-lower", Status: "success"},
		{EventType: "download.completed", Channel: "bark", Title: "bark-lower", Status: "success"},
		{EventType: "download.completed", Channel: "serverchan", Title: "sc-lower", Status: "success"},
		{EventType: "download.completed", Channel: "gotify", Title: "gotify-lower", Status: "success"},
		{EventType: "download.completed", Channel: "ntfy", Title: "ntfy-lower", Status: "success"},
		{EventType: "download.completed", Channel: "pushover", Title: "pushover-lower", Status: "success"},
		{EventType: "download.completed", Channel: "Webhook", Title: "webhook-upper", Status: "success"},
	}
	if err := database.DB.Create(&seed).Error; err != nil {
		t.Fatalf("seed logs: %v", err)
	}

	cases := []struct {
		filter string
		want   int64
	}{
		{"Telegram", 2},
		{"telegram", 2},
		{"DingTalk", 2},
		{"钉钉", 2},
		{"WeCom", 2},
		{"企业微信", 2},
		{"Feishu", 1},
		{"飞书", 1},
		{"OneBot", 2},
		{"QQ(OneBot)", 2},
		{"Bark", 1},
		{"ServerChan", 1},
		{"Gotify", 1},
		{"Ntfy", 1},
		{"Pushover", 1},
		{"webhook", 1},
		{"all", int64(len(seed))},
	}

	for _, tc := range cases {
		total, logs, err := GetNotificationLogs(NotificationLogFilter{
			Channel:  tc.filter,
			Page:     1,
			PageSize: 50,
		})
		if err != nil {
			t.Fatalf("filter=%q unexpected error: %v", tc.filter, err)
		}
		if total != tc.want || int64(len(logs)) != tc.want {
			t.Errorf("filter=%q: got total=%d len=%d, want %d", tc.filter, total, len(logs), tc.want)
		}
	}
}
