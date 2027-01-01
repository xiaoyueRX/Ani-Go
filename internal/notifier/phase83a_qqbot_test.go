package notifier

import (
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

func TestPhase83A_BuildAllNotifiers_LoadsEnabledQQBotChannels(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&database.NotificationChannel{}); err != nil {
		t.Fatalf("migrate NotificationChannel: %v", err)
	}
	oldDB := database.DB
	database.DB = db
	defer func() { database.DB = oldDB }()

	rows := []database.NotificationChannel{
		{
			Name:       "QQ 启用渠道",
			Type:       notify.ChannelQQBot,
			Enabled:    true,
			ConfigJSON: `{"app_id":"10001","app_secret":"sec-1","user_openid":"openid-1"}`,
			EventsJSON: `["system.test"]`,
		},
		{
			Name:       "QQ 停用渠道",
			Type:       notify.ChannelQQBot,
			Enabled:    false,
			ConfigJSON: `{"app_id":"10002","app_secret":"sec-2","user_openid":"openid-2"}`,
			EventsJSON: `["system.test"]`,
		},
		{
			Name:       "QQ 缺字段渠道",
			Type:       notify.ChannelQQBot,
			Enabled:    true,
			ConfigJSON: `{"app_id":"10003"}`,
			EventsJSON: `["system.test"]`,
		},
	}
	for _, r := range rows {
		if err := db.Create(&r).Error; err != nil {
			t.Fatalf("seed channel: %v", err)
		}
	}

	got := BuildAllNotifiersFromSettingsAndEnv()
	qqCount := 0
	for _, n := range got {
		if n.Name() == notify.ChannelQQBot {
			qqCount++
		}
	}
	if qqCount != 1 {
		t.Fatalf("expected exactly 1 enabled valid qqbot notifier, got %d (total=%d)", qqCount, len(got))
	}
}
