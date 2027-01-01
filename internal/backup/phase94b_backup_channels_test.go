package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestBackupRestoreNotificationChannelsAndSecretFilter(t *testing.T) {
	m := newArchiveFixture(t, 4)
	if err := database.DB.AutoMigrate(&database.NotificationChannel{}); err != nil {
		t.Fatalf("automigrate notification_channels: %v", err)
	}

	// 写入普通设置与实例签名密钥（含大小写变体）
	settings := []database.Setting{
		{Key: "QB_HOST", Value: "http://127.0.0.1:8081"},
		{Key: "JWT_SECRET", Value: "super-jwt-secret"},
		{Key: "token_secret", Value: "super-token-secret"},
	}
	for _, s := range settings {
		if err := database.DB.Save(&s).Error; err != nil {
			t.Fatalf("save setting %s: %v", s.Key, err)
		}
	}

	// 写入通知渠道
	ch := database.NotificationChannel{
		Name:       "My Webhook",
		Type:       "webhook",
		Enabled:    true,
		ConfigJSON: `{"url":"https://example.com/hook","secret":"s123"}`,
		EventsJSON: `["download.completed","error"]`,
	}
	if err := database.DB.Create(&ch).Error; err != nil {
		t.Fatalf("create notification channel: %v", err)
	}

	if err := m.CreateBackup(t.Context(), false); err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	files, err := m.ListBackups()
	if err != nil || len(files) != 1 {
		t.Fatalf("ListBackups: %v, err=%v", files, err)
	}

	raw, err := os.ReadFile(filepath.Join(m.backupDir, files[0].Name))
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if err := verifyArchive(raw); err != nil {
		t.Fatalf("verifyArchive failed: %v", err)
	}

	var parsed BackupData
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal backup: %v", err)
	}
	if parsed.Version != config.AppVersion {
		t.Fatalf("backup version = %q, want %q", parsed.Version, config.AppVersion)
	}
	if _, ok := parsed.Settings["JWT_SECRET"]; ok {
		t.Fatalf("JWT_SECRET should be stripped from backup")
	}
	if _, ok := parsed.Settings["token_secret"]; ok {
		t.Fatalf("token_secret should be stripped from backup")
	}
	if len(parsed.NotificationChannels) != 1 || parsed.NotificationChannels[0].ConfigJSON != ch.ConfigJSON || parsed.NotificationChannels[0].EventsJSON != ch.EventsJSON {
		t.Fatalf("unexpected notification_channels in backup: %+v", parsed.NotificationChannels)
	}

	// 清空通知渠道表并验证恢复后完整还原
	if err := database.DB.Where("1 = 1").Delete(&database.NotificationChannel{}).Error; err != nil {
		t.Fatalf("clear notification_channels: %v", err)
	}
	if err := m.RestoreBackup(t.Context(), files[0].Name); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}

	var restored []database.NotificationChannel
	if err := database.DB.Find(&restored).Error; err != nil {
		t.Fatalf("query restored notification_channels: %v", err)
	}
	if len(restored) != 1 || restored[0].Name != ch.Name || restored[0].ConfigJSON != ch.ConfigJSON || restored[0].EventsJSON != ch.EventsJSON || !restored[0].Enabled {
		t.Fatalf("restored notification_channels mismatch: %+v", restored)
	}
}

func TestRestoreLegacyBackupWithoutNotificationChannelsPreservesExisting(t *testing.T) {
	m := newArchiveFixture(t, 4)
	if err := database.DB.AutoMigrate(&database.NotificationChannel{}); err != nil {
		t.Fatalf("automigrate notification_channels: %v", err)
	}

	existing := database.NotificationChannel{
		Name:       "Existing Channel",
		Type:       "bark",
		Enabled:    true,
		ConfigJSON: `{"device_key":"keep-me"}`,
		EventsJSON: `["error"]`,
	}
	if err := database.DB.Create(&existing).Error; err != nil {
		t.Fatalf("create existing channel: %v", err)
	}

	// 构造旧格式备份（不含 notification_channels 字段）
	legacy := map[string]any{
		"timestamp":     time.Now().Format(time.RFC3339),
		"version":       "v0.5.0",
		"settings":      map[string]string{"QB_HOST": "http://legacy:8081"},
		"subscriptions": []any{},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	name := "anigo_backup_20260101_000000_config.json"
	if err := os.WriteFile(filepath.Join(m.backupDir, name), raw, 0600); err != nil {
		t.Fatal(err)
	}

	if err := m.RestoreBackup(t.Context(), name); err != nil {
		t.Fatalf("RestoreBackup legacy failed: %v", err)
	}

	var channels []database.NotificationChannel
	if err := database.DB.Find(&channels).Error; err != nil {
		t.Fatal(err)
	}
	if len(channels) != 1 || channels[0].Name != "Existing Channel" {
		t.Fatalf("legacy backup should skip notification_channels and keep existing: %+v", channels)
	}
}
