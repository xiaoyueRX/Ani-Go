package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	v2 "github.com/xiaoyueRX/Ani-Go/internal/notifier/v2"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

func TestNotificationTools_CountRedactionAndGuards(t *testing.T) {
	setupMCPTestDB(t)
	if err := notify.EnsureSchema(database.DB); err != nil {
		t.Fatalf("notify.EnsureSchema failed: %v", err)
	}

	bus := notify.NewBus(database.DB)
	tm := v2.NewTemplateManagerWithDB(database.DB)
	mgr := v2.NewNotifyManager(nil, nil)
	_ = tm

	var reloads int
	s := NewServer(func() string { return "test-token" })
	s.RegisterNotificationTools(NotificationDeps{
		NotifyBus:       bus,
		NotifyMgr:       mgr,
		ReloadNotifiers: func() { reloads++ },
	})

	// Exact tool count check for Module F = 18
	if got := len(s.ListTools()); got != 18 {
		t.Fatalf("expected 18 notification tools, got %d", got)
	}

	// Seed a channel directly with sensitive credentials (simulating Web UI creation)
	const barkSecret = "BARK_REAL_KEY_SECRET_42"
	ch, err := bus.CreateChannel(context.Background(), notify.ChannelCreateInput{
		Name:   "MyBark",
		Type:   notify.ChannelBark,
		Events: []string{notify.EventMediaImported},
		Config: map[string]any{
			"push_url": "https://api.day.app/" + barkSecret,
		},
	})
	if err != nil {
		t.Fatalf("seed CreateChannel failed: %v", err)
	}

	// 1. list_notification_channels forces redactChannelConfig & hides plaintext secret
	res := callRegisteredTool(t, s, "list_notification_channels", nil)
	if res.IsError {
		t.Fatalf("list_notification_channels failed: %s", res.Content[0].Text)
	}
	if strings.Contains(res.Content[0].Text, barkSecret) {
		t.Fatalf("list_notification_channels leaked secret: %s", res.Content[0].Text)
	}

	// 2. create/update reject plaintext credentials & embedded secrets
	for _, badCfg := range []map[string]any{
		{"api_key": "secret"},
		{"bot_token": "123:ABC"},
		{"webhook_secret": "whsec"},
		{"headers": map[string]any{"Authorization": "Bearer abcdef123"}},
		{"url": "https://api.day.app/REAL_DEVICE_KEY_999"},
	} {
		r1 := callRegisteredTool(t, s, "create_notification_channel", map[string]any{
			"name":   "Bad",
			"type":   notify.ChannelWebhook,
			"config": badCfg,
		})
		if !r1.IsError {
			t.Fatalf("expected create_notification_channel to reject %#v", badCfg)
		}
		r2 := callRegisteredTool(t, s, "update_notification_channel", map[string]any{
			"id":     ch.ID,
			"config": badCfg,
		})
		if !r2.IsError {
			t.Fatalf("expected update_notification_channel to reject %#v", badCfg)
		}
	}

	// Non-sensitive update succeeds and calls ReloadNotifiers
	disabled := false
	res = callRegisteredTool(t, s, "update_notification_channel", map[string]any{
		"id":      ch.ID,
		"name":    "MyBark-Renamed",
		"enabled": disabled,
	})
	if res.IsError || reloads != 1 || strings.Contains(res.Content[0].Text, barkSecret) {
		t.Fatalf("update_notification_channel unexpected: err=%v reloads=%d text=%s", res.IsError, reloads, res.Content[0].Text)
	}

	// 3. delete_notification_channel requires confirm=true
	res = callRegisteredTool(t, s, "delete_notification_channel", map[string]any{"id": ch.ID})
	if !res.IsError {
		t.Fatalf("expected delete_notification_channel blocked without confirm")
	}
	res = callRegisteredTool(t, s, "delete_notification_channel", map[string]any{"id": ch.ID, "confirm": true})
	if res.IsError || reloads != 2 {
		t.Fatalf("delete_notification_channel failed: err=%v reloads=%d text=%s", res.IsError, reloads, res.Content[0].Text)
	}

	// 4. get/update notification config
	res = callRegisteredTool(t, s, "update_notification_config", map[string]any{"cooldown_seconds": -5})
	if !res.IsError {
		t.Fatalf("expected negative cooldown rejected")
	}
	res = callRegisteredTool(t, s, "update_notification_config", map[string]any{"cooldown_seconds": 120})
	if res.IsError {
		t.Fatalf("update_notification_config failed: %s", res.Content[0].Text)
	}
	res = callRegisteredTool(t, s, "get_notification_config", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, `"cooldown_seconds": 120`) {
		t.Fatalf("get_notification_config unexpected: %s", res.Content[0].Text)
	}

	// 5. Templates CRUD + preview + reset confirm guard
	res = callRegisteredTool(t, s, "list_notification_templates", nil)
	if res.IsError {
		t.Fatalf("list_notification_templates failed: %s", res.Content[0].Text)
	}
	res = callRegisteredTool(t, s, "update_notification_template", map[string]any{
		"event_type": notify.EventMediaImported,
		"template":   "Imported: {{.Title}}",
	})
	if res.IsError {
		t.Fatalf("update_notification_template failed: %s", res.Content[0].Text)
	}
	res = callRegisteredTool(t, s, "preview_notification_template", map[string]any{
		"event_type":  notify.EventMediaImported,
		"template":    "Hello {{.Title}}",
		"sample_data": map[string]any{"Title": "Frieren"},
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, "Hello Frieren") {
		t.Fatalf("preview_notification_template unexpected: err=%v text=%s", res.IsError, res.Content[0].Text)
	}
	res = callRegisteredTool(t, s, "reset_notification_template", map[string]any{"event_type": notify.EventMediaImported})
	if !res.IsError {
		t.Fatalf("expected reset_notification_template blocked without confirm")
	}
	res = callRegisteredTool(t, s, "reset_notification_template", map[string]any{"event_type": notify.EventMediaImported, "confirm": true})
	if res.IsError {
		t.Fatalf("reset_notification_template failed: %s", res.Content[0].Text)
	}

	// 6. Logs & Stats & clear_notification_logs dry_run/confirm guards
	oldLog := database.NotificationLog{
		EventType: notify.EventMediaImported,
		Channel:   "bark",
		Title:     "Test",
		Content:   "token=LEAKED_LOG_TOKEN_111",
		Status:    "failed",
		ErrorMsg:  "Bearer secret_bearer_9999",
	}
	database.DB.Create(&oldLog)
	database.DB.Model(&oldLog).Update("created_at", time.Now().AddDate(0, 0, -40))

	res = callRegisteredTool(t, s, "list_notification_logs", nil)
	if res.IsError {
		t.Fatalf("list_notification_logs failed: %s", res.Content[0].Text)
	}
	if strings.Contains(res.Content[0].Text, "LEAKED_LOG_TOKEN_111") || strings.Contains(res.Content[0].Text, "secret_bearer_9999") {
		t.Fatalf("list_notification_logs leaked credentials: %s", res.Content[0].Text)
	}

	res = callRegisteredTool(t, s, "get_notification_stats", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, `"total": 1`) {
		t.Fatalf("get_notification_stats unexpected: %s", res.Content[0].Text)
	}

	res = callRegisteredTool(t, s, "clear_notification_logs", map[string]any{"days": 30})
	if res.IsError {
		t.Fatalf("clear_notification_logs dry_run failed: %s", res.Content[0].Text)
	}
	var dryClear struct {
		DryRun      bool  `json:"dry_run"`
		WouldDelete int64 `json:"would_delete"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].Text), &dryClear); err != nil || !dryClear.DryRun || dryClear.WouldDelete != 1 {
		t.Fatalf("expected dry_run=true would_delete=1, got %s", res.Content[0].Text)
	}

	res = callRegisteredTool(t, s, "clear_notification_logs", map[string]any{"days": 30, "dry_run": false})
	if !res.IsError {
		t.Fatalf("expected clear_notification_logs blocked without confirm")
	}

	res = callRegisteredTool(t, s, "clear_notification_logs", map[string]any{"days": 30, "dry_run": false, "confirm": true})
	if res.IsError {
		t.Fatalf("clear_notification_logs real failed: %s", res.Content[0].Text)
	}
	var left int64
	database.DB.Model(&database.NotificationLog{}).Count(&left)
	if left != 0 {
		t.Fatalf("expected 0 logs after clear, got %d", left)
	}

	// 7. Alerts center + metadata redaction + mark_all confirm guard
	database.DB.Create(&database.NotificationAlert{
		EventType:    notify.EventFaultBGMToken401,
		Severity:     "error",
		Title:        "Auth failed",
		Message:      "token=ALERT_SECRET_777",
		MetadataJSON: `{"api_key":"META_KEY_888"}`,
	})
	database.DB.Create(&database.NotificationAlert{
		EventType: notify.EventSystemTest,
		Severity:  "info",
		Title:     "Test alert",
		Message:   "hello",
	})

	res = callRegisteredTool(t, s, "get_unread_alert_count", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, `"unread_count": 2`) {
		t.Fatalf("get_unread_alert_count unexpected: %s", res.Content[0].Text)
	}

	res = callRegisteredTool(t, s, "list_notification_alerts", map[string]any{"unread_only": true})
	if res.IsError {
		t.Fatalf("list_notification_alerts failed: %s", res.Content[0].Text)
	}
	if strings.Contains(res.Content[0].Text, "ALERT_SECRET_777") || strings.Contains(res.Content[0].Text, "META_KEY_888") {
		t.Fatalf("list_notification_alerts leaked secret: %s", res.Content[0].Text)
	}

	var firstAlert database.NotificationAlert
	database.DB.Order("id ASC").First(&firstAlert)
	res = callRegisteredTool(t, s, "mark_alert_read", map[string]any{"id": firstAlert.ID})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"unread_count": 1`) {
		t.Fatalf("mark_alert_read unexpected: %s", res.Content[0].Text)
	}

	res = callRegisteredTool(t, s, "mark_all_alerts_read", nil)
	if !res.IsError {
		t.Fatalf("expected mark_all_alerts_read blocked without confirm")
	}
	res = callRegisteredTool(t, s, "mark_all_alerts_read", map[string]any{"confirm": true})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"unread_count": 0`) {
		t.Fatalf("mark_all_alerts_read failed: %s", res.Content[0].Text)
	}
}

func TestNotificationTools_NilDepsGraceful(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	s := NewServer(func() string { return "test-token" })
	s.RegisterNotificationTools(NotificationDeps{})

	for _, name := range []string{
		"list_notification_channels", "create_notification_channel", "update_notification_channel",
		"delete_notification_channel", "get_notification_config", "update_notification_config",
		"list_notification_logs", "clear_notification_logs", "list_notification_alerts",
		"get_unread_alert_count", "mark_alert_read", "mark_all_alerts_read",
	} {
		res := callRegisteredTool(t, s, name, map[string]any{"id": 1, "name": "x", "type": "webhook", "cooldown_seconds": 10, "confirm": true})
		if !res.IsError {
			t.Fatalf("expected %s to return graceful error when DB is nil", name)
		}
	}
}
