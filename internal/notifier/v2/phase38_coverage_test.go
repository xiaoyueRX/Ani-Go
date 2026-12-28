package v2

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/event"
)

func openIsolatedNotifyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.NotificationLog{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

type errMockNotifier struct {
	name string
	err  error
}

func (e *errMockNotifier) Name() string { return e.name }
func (e *errMockNotifier) Send(ctx context.Context, title, message string) error {
	return e.err
}

func TestPhase38NotifyManagerBusEventsAndHelpers(t *testing.T) {
	db := openIsolatedNotifyDB(t)
	origDB := database.DB
	database.DB = db
	defer func() { database.DB = origDB }()

	bus := event.New()
	rec := newRecordNotifier("telegram")
	errCh := &errMockNotifier{name: "dingtalk", err: errors.New("send boom")}
	mgr := NewNotifyManager([]Notifier{rec, errCh}, bus)

	// GetTemplateManager lazy init & normal
	lazyMgr := &NotifyManager{}
	if lazyMgr.GetTemplateManager() == nil {
		t.Fatal("lazy manager GetTemplateManager should initialize template manager")
	}
	if mgr.GetTemplateManager() == nil {
		t.Fatal("GetTemplateManager should not be nil")
	}

	// SendTestWithFallback when stopped
	if err := mgr.SendTestWithFallback(context.Background(), "telegram", "t", "m", nil); err == nil {
		t.Fatal("expected error when manager is stopped")
	}

	mgr.Start()
	defer mgr.Stop()

	// Publish nil is no-op
	mgr.Publish(nil)

	// Emit all 5 subscribed events via in-memory EventBus
	bus.Publish(core.Event{
		Type: core.EventDownloadStarted,
		Time: time.Now(),
		Payload: map[string]any{
			"title":   "Frieren EP01",
			"size":    int64(512 * 1024 * 1024),
			"season":  1,
			"episode": 1,
		},
	})
	bus.Publish(core.Event{
		Type: core.EventDownloadCompleted,
		Time: time.Now(),
		Payload: map[string]any{
			"anime_title": "Frieren",
			"size":        int64(0),
			"episode":     2,
			"duration":    "30s",
		},
	})
	bus.Publish(core.Event{
		Type: core.EventFileOrganized,
		Time: time.Now(),
		Payload: map[string]any{
			"anime_title": "Frieren",
			"success":     1,
			"failed":      0,
			"episode":     2,
			"final_path":  "/media/Frieren/S01E02.mkv",
		},
	})
	// Supplement with new_count == 0 and nil payload should be ignored; >0 should publish
	bus.Publish(core.Event{Type: core.EventSupplementCompleted, Payload: nil})
	bus.Publish(core.Event{Type: core.EventSupplementCompleted, Payload: map[string]any{"new_count": 0}})
	bus.Publish(core.Event{
		Type: core.EventSupplementCompleted,
		Time: time.Now(),
		Payload: map[string]any{
			"title":            "Frieren",
			"new_count":        3,
			"current_episodes": 9,
			"total_episodes":   12,
		},
	})
	bus.Publish(core.Event{
		Type: core.EventDownloadFailed,
		Time: time.Now(),
		Payload: map[string]any{
			"message":     "network timeout",
			"anime_title": "Frieren",
		},
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if rec.count() >= 5 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if rec.count() < 5 {
		t.Fatalf("expected >= 5 bus notifications, got %d", rec.count())
	}

	// organizedNotification branch matrix
	if organizedNotification(nil) != nil {
		t.Fatal("nil payload should return nil")
	}
	if organizedNotification(map[string]any{"success": 0, "failed": 0}) != nil {
		t.Fatal("0/0 should return nil")
	}
	for _, tc := range []map[string]any{
		{"success": 0, "failed": 2, "anime_title": "ShowA"},
		{"success": 0, "failed": 2},
		{"success": 1, "failed": 1, "anime_title": "ShowB", "final_path": "/p"},
		{"success": 1, "failed": 1, "final_path": "/p"},
		{"success": 1, "failed": 0, "anime_title": "ShowC", "episode": 0, "final_path": "/p"},
		{"success": 3, "failed": 0, "final_path": "/p"},
	} {
		if msg := organizedNotification(tc); msg == nil || msg.Content == "" {
			t.Fatalf("expected non-empty organizedNotification for %+v", tc)
		}
	}

	// notificationChannel aliases
	aliases := map[string]string{
		"qq": "onebot", "smtp": "email", "钉钉": "dingtalk", "企业微信": "wecom",
		"飞书": "feishu", "server酱": "serverchan", "weixin": "wechat", "Custom": "custom",
	}
	for in, want := range aliases {
		if got := notificationChannel(in); got != want {
			t.Fatalf("notificationChannel(%q)=%q, want %q", in, got, want)
		}
	}

	// Payload helpers
	p := map[string]any{
		"i":    int(5),
		"i64":  int64(9),
		"f64":  float64(7),
		"bad":  "abc",
		"zero": nil,
	}
	if payloadInt(nil, "i") != 0 || payloadInt(p, "i") != 5 || payloadInt(p, "i64") != 9 || payloadInt(p, "f64") != 7 || payloadInt(p, "bad") != 0 {
		t.Fatal("payloadInt mismatch")
	}
	if payloadInt64(nil, "i64") != 0 || payloadInt64(p, "i") != 5 || payloadInt64(p, "i64") != 9 || payloadInt64(p, "f64") != 7 || payloadInt64(p, "bad") != 0 {
		t.Fatal("payloadInt64 mismatch")
	}
	if payloadValue(nil, "i") != nil || payloadValue(p, "i") != 5 {
		t.Fatal("payloadValue mismatch")
	}
	if intValue("not-int") != 0 || intValue(4) != 4 {
		t.Fatal("intValue mismatch")
	}
	if eventTimestamp(time.Time{}) == "" || formatInt64(nil) != "0" || formatInt64(int64(42)) != "42 B" || formatInt64(42) != "42 B" || formatInt64(float64(42)) != "42 B" || formatInt64("bad") != "0" {
		t.Fatal("eventTimestamp/formatInt64 mismatch")
	}

	// SendTestWithFallback: fallback invoked, ErrNotifierNotFound, and failing notifier
	calledFallback := false
	if err := mgr.SendTestWithFallback(context.Background(), "feishu", "t", "m", func(context.Context) error {
		calledFallback = true
		return nil
	}); err != nil || !calledFallback {
		t.Fatalf("expected fallback to succeed, err=%v called=%v", err, calledFallback)
	}
	if err := mgr.SendTestWithFallback(context.Background(), "feishu", "t", "m", nil); !errors.Is(err, ErrNotifierNotFound) {
		t.Fatalf("expected ErrNotifierNotFound, got %v", err)
	}
	if err := mgr.SendTest(context.Background(), "钉钉", "t", "m"); err == nil || !strings.Contains(err.Error(), "send boom") {
		t.Fatalf("expected dingtalk send error, got %v", err)
	}
}

func TestPhase38TemplateManagerEdgeCases(t *testing.T) {
	db := openIsolatedNotifyDB(t)
	tm := NewTemplateManagerWithDB(db)

	// SetTemplate validation & persistence
	if err := tm.SetTemplate("   ", "", "hi"); !errors.Is(err, ErrInvalidTemplate) {
		t.Fatalf("expected ErrInvalidTemplate for empty event, got %v", err)
	}
	if err := tm.SetTemplate("download.started", "telegram", "{{ .Unclosed"); !errors.Is(err, ErrInvalidTemplate) {
		t.Fatalf("expected ErrInvalidTemplate for bad syntax, got %v", err)
	}
	if err := tm.SetTemplate("download.started", "telegram", "DL: {{ truncate .AnimeTitle 6 }}"); err != nil {
		t.Fatalf("SetTemplate failed: %v", err)
	}

	// LoadFromDB round-trip + invalid JSON + partial bad template
	tm2 := NewTemplateManagerWithDB(db)
	if err := tm2.LoadFromDB(); err != nil {
		t.Fatalf("LoadFromDB failed: %v", err)
	}
	rendered, err := tm2.RenderForChannel("download.started", "telegram", TemplateContext{
		AnimeTitle: "葬送的芙莉莲动画版",
		Extra:      map[string]any{"CustomKey": "val"},
	})
	if err != nil || !strings.Contains(rendered, "DL:") {
		t.Fatalf("RenderForChannel failed: %q %v", rendered, err)
	}

	// PreviewTemplate edge cases
	if _, err := tm2.PreviewTemplate("", "", "", nil); err == nil {
		t.Fatal("expected error when both eventType and tmplStr are empty")
	}
	if out, err := tm2.PreviewTemplate("download.started", "telegram", "Custom {{ .AnimeTitle }}", map[string]any{"AnimeTitle": "Demo"}); err != nil || out != "Custom Demo" {
		t.Fatalf("PreviewTemplate custom failed: %q %v", out, err)
	}
	if _, err := tm2.PreviewTemplate("download.started", "telegram", "{{ .Bad", nil); err == nil {
		t.Fatal("expected PreviewTemplate syntax error")
	}
	if out, err := tm2.PreviewTemplate("download.started", "telegram", "", nil); err != nil || out == "" {
		t.Fatalf("PreviewTemplate fallback failed: %q %v", out, err)
	}

	// prepareTemplateData variants & TemplateContext.ToMap
	var nilCtx *TemplateContext
	if m, ok := prepareTemplateData("ev", "tg", nil).(map[string]any); !ok || m["EventType"] != "ev" {
		t.Fatalf("prepareTemplateData(nil) unexpected: %#v", m)
	}
	if m, ok := prepareTemplateData("ev", "tg", nilCtx).(map[string]any); !ok || m["Channel"] != "tg" {
		t.Fatalf("prepareTemplateData(nilCtx) unexpected: %#v", m)
	}
	ctxPtr := &TemplateContext{AnimeTitle: "Test", Extra: map[string]any{"K": "V"}}
	if m, ok := prepareTemplateData("ev", "tg", ctxPtr).(map[string]any); !ok || m["K"] != "V" || m["EventType"] != "ev" {
		t.Fatalf("prepareTemplateData(*TemplateContext) unexpected: %#v", m)
	}
	type customStruct struct{ X int }
	if out := prepareTemplateData("ev", "tg", customStruct{X: 7}); out != (customStruct{X: 7}) {
		t.Fatalf("prepareTemplateData(customStruct) unexpected: %#v", out)
	}
	if tmplTruncate("abcdef", 0) != "" || tmplTruncate("abc", 10) != "abc" || tmplTruncate(int64(2), "一二三四") != "一二" || !strings.HasSuffix(tmplTruncate("一二三四五六七", int64(5)), "...") {
		t.Fatal("tmplTruncate edge cases failed")
	}

	// DeleteTemplate edge cases
	if err := tm2.DeleteTemplate("", "telegram"); err == nil {
		t.Fatal("expected error for empty eventType in DeleteTemplate")
	}
	if err := tm2.DeleteTemplate("nonexistent", "telegram"); err != nil {
		t.Fatalf("deleting nonexistent event should be nil, got %v", err)
	}
	if err := tm2.DeleteTemplate("download.started", "nonexistent"); err != nil {
		t.Fatalf("deleting nonexistent channel should be nil, got %v", err)
	}
	if err := tm2.DeleteTemplate("download.started", "telegram"); err != nil {
		t.Fatalf("DeleteTemplate failed: %v", err)
	}

	// LoadFromDB invalid JSON & partial parse error
	_ = db.Save(&database.Setting{Key: NotifyTemplatesSettingKey, Value: "{bad-json"}).Error
	if err := tm2.LoadFromDB(); err == nil {
		t.Fatal("expected error for invalid NOTIFY_TEMPLATES_JSON")
	}
	_ = db.Save(&database.Setting{Key: NotifyTemplatesSettingKey, Value: `{"download.started":{"telegram":"{{ .Bad","email":"OK {{ .Title }}"}}`}).Error
	if err := tm2.LoadFromDB(); err == nil || !strings.Contains(err.Error(), "跳过") {
		t.Fatalf("expected partial parse error, got %v", err)
	}

	// Closed DB triggers rollback in SetTemplate & DeleteTemplate
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	if err := tm2.SetTemplate("download.started", "email", "New {{ .Title }}"); err == nil {
		t.Fatal("expected SetTemplate DB error on closed DB")
	}
	if err := tm2.DeleteTemplate("download.started", "email"); err == nil {
		t.Fatal("expected DeleteTemplate DB error on closed DB")
	}
}

func TestPhase38AsyncCenterEdgeCases(t *testing.T) {
	ac := NewAsyncCenter(1, nil)
	if err := ac.RegisterTemplate("bad", "{{ .Unclosed"); err == nil {
		t.Fatal("expected RegisterTemplate parse error")
	}
	if computeRetryBackoff(0) <= 0 || computeRetryBackoff(1) <= 0 || computeRetryBackoff(20) <= 0 {
		t.Fatal("computeRetryBackoff should stay positive")
	}
	ac.Start(context.Background())
	ac.Submit(nil)
	ac.Stop()
	// Submit after stop should safely ignore
	ac.Submit(&NotificationJob{Title: "ignored", Content: "after stop"})
}
