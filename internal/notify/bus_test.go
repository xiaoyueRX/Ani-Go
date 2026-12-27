package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/event"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestNotifyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	return db
}

func boolPtr(v bool) *bool { return &v }

func TestBusFaultCooldownDeduplicationAndHotConfig(t *testing.T) {
	db := openTestNotifyDB(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	bus := NewBus(db, WithHTTPClient(srv.Client()), WithClock(func() time.Time { return now }))

	ctx := context.Background()
	_, err := bus.CreateChannel(ctx, ChannelCreateInput{
		Name:    "Ops Webhook",
		Type:    ChannelWebhook,
		Enabled: boolPtr(true),
		Config:  map[string]any{"url": srv.URL + "/alerts"},
		Events:  []string{EventFaultBGMToken401, EventFaultNotInQB, EventMediaImported},
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	// 默认冷却窗口应为 1800s
	if got := bus.GetCooldownSeconds(ctx); got != DefaultFaultCooldownSeconds {
		t.Fatalf("expected default cooldown 1800, got %d", got)
	}

	// 第 1 次故障触发应成功入库并推送
	res1 := bus.Emit(ctx, Event{
		Type:    EventFaultBGMToken401,
		Title:   "BGM Token 401",
		Message: "token expired",
	})
	if res1.Suppressed || res1.AlertID == 0 || len(res1.Deliveries) != 1 || !res1.Deliveries[0].Success {
		t.Fatalf("unexpected first emit result: %+v", res1)
	}

	// 10 分钟后重复触发同类故障 -> 应被冷却窗口拦截
	now = now.Add(10 * time.Minute)
	res2 := bus.Emit(ctx, Event{
		Type:    EventFaultBGMToken401,
		Title:   "BGM Token 401",
		Message: "token expired again",
	})
	if !res2.Suppressed || res2.AlertID != 0 || len(res2.Deliveries) != 0 {
		t.Fatalf("expected second emit suppressed, got %+v", res2)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 webhook delivery during cooldown, got %d", hits.Load())
	}

	// 不同类型的故障不受影响
	resOther := bus.Emit(ctx, Event{
		Type:    EventFaultNotInQB,
		Title:   "种子不在 qB",
		Message: "hash=abc",
	})
	if resOther.Suppressed || hits.Load() != 2 {
		t.Fatalf("different fault should not be suppressed: %+v hits=%d", resOther, hits.Load())
	}

	// 超过 1800s 后同类故障允许重新推送
	now = now.Add(25 * time.Minute) // 累计 35 分钟 > 30 分钟
	res3 := bus.Emit(ctx, Event{
		Type:    EventFaultBGMToken401,
		Title:   "BGM Token 401",
		Message: "still expired",
	})
	if res3.Suppressed || hits.Load() != 3 {
		t.Fatalf("expected emit after cooldown expiry, got %+v hits=%d", res3, hits.Load())
	}

	// 热修改冷却窗口为 60s 并立即生效
	if err := bus.SetCooldownSeconds(ctx, 60); err != nil {
		t.Fatalf("set cooldown: %v", err)
	}
	now = now.Add(30 * time.Second)
	if !bus.Emit(ctx, Event{Type: EventFaultBGMToken401, Title: "within 60s"}).Suppressed {
		t.Fatal("expected suppression within 60s hot window")
	}
	now = now.Add(35 * time.Second)
	if bus.Emit(ctx, Event{Type: EventFaultBGMToken401, Title: "after 60s"}).Suppressed {
		t.Fatal("expected release after 60s hot window")
	}

	// 热设为 0 关闭去重
	if err := bus.SetCooldownSeconds(ctx, 0); err != nil {
		t.Fatalf("disable cooldown: %v", err)
	}
	if bus.Emit(ctx, Event{Type: EventFaultBGMToken401, Title: "no dedupe"}).Suppressed {
		t.Fatal("cooldown=0 should disable suppression")
	}

	// 非故障事件始终不进入故障冷却
	if err := bus.SetCooldownSeconds(ctx, 1800); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if r := bus.Emit(ctx, Event{Type: EventMediaImported, Title: "新番入库"}); r.Suppressed {
			t.Fatalf("non-fault event should never be suppressed on iteration %d", i)
		}
	}
}

func TestBusAlertRetention200AndReadLifecycle(t *testing.T) {
	db := openTestNotifyDB(t)
	bus := NewBus(db)
	ctx := context.Background()

	// 写入 215 条非故障事件，验证 SQLite 仅保留最新 200 条
	for i := 1; i <= 215; i++ {
		res := bus.Emit(ctx, Event{
			Type:    EventMediaImported,
			Title:   fmt.Sprintf("Import #%d", i),
			Message: fmt.Sprintf("Episode %d organized", i),
		})
		if res.StoreError != "" || res.AlertID == 0 {
			t.Fatalf("emit #%d failed: %+v", i, res)
		}
	}

	unread, err := bus.UnreadCount(ctx)
	if err != nil {
		t.Fatalf("unread count: %v", err)
	}
	if unread != MaxAlertRetention {
		t.Fatalf("expected %d retained alerts, got %d", MaxAlertRetention, unread)
	}

	list, err := bus.ListAlerts(ctx, AlertListQuery{Limit: 200})
	if err != nil {
		t.Fatalf("list alerts: %v", err)
	}
	if list.Total != MaxAlertRetention || len(list.Alerts) != MaxAlertRetention {
		t.Fatalf("expected 200 alerts, got total=%d len=%d", list.Total, len(list.Alerts))
	}
	if list.Alerts[0].Title != "Import #215" || list.Alerts[len(list.Alerts)-1].Title != "Import #16" {
		t.Fatalf("unexpected retention window: newest=%q oldest=%q", list.Alerts[0].Title, list.Alerts[len(list.Alerts)-1].Title)
	}

	// 单条标记已读（幂等）
	newestID := list.Alerts[0].ID
	nextUnread, err := bus.MarkAlertRead(ctx, newestID)
	if err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if nextUnread != 199 {
		t.Fatalf("expected unread 199, got %d", nextUnread)
	}
	nextUnread2, err := bus.MarkAlertRead(ctx, newestID)
	if err != nil || nextUnread2 != 199 {
		t.Fatalf("idempotent mark read failed: unread=%d err=%v", nextUnread2, err)
	}

	// 仅查未读列表
	unreadList, err := bus.ListAlerts(ctx, AlertListQuery{Limit: 10, UnreadOnly: true})
	if err != nil {
		t.Fatalf("list unread: %v", err)
	}
	if unreadList.Total != 199 || unreadList.Alerts[0].Title != "Import #214" {
		t.Fatalf("unexpected unread filter result: total=%d first=%q", unreadList.Total, unreadList.Alerts[0].Title)
	}

	// 全部已读
	updated, err := bus.MarkAllAlertsRead(ctx)
	if err != nil {
		t.Fatalf("mark all read: %v", err)
	}
	if updated != 199 {
		t.Fatalf("expected 199 marked read, got %d", updated)
	}
	unreadAfter, err := bus.UnreadCount(ctx)
	if err != nil || unreadAfter != 0 {
		t.Fatalf("expected 0 unread after mark all, got %d err=%v", unreadAfter, err)
	}
}

func TestBusHotChannelToggleWhitelistAndTestPush(t *testing.T) {
	db := openTestNotifyDB(t)
	var (
		mu       sync.Mutex
		received []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		received = append(received, fmt.Sprint(body["event"]))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	bus := NewBus(db, WithHTTPClient(srv.Client()))
	ctx := context.Background()

	// 创建初始禁用渠道，验证 Enabled: false 准确落库
	ch, err := bus.CreateChannel(ctx, ChannelCreateInput{
		Name:    "Disabled Initially",
		Type:    ChannelWebhook,
		Enabled: boolPtr(false),
		Config:  map[string]any{"url": srv.URL + "/wh"},
		Events:  []string{EventMediaImported},
	})
	if err != nil {
		t.Fatalf("create disabled channel: %v", err)
	}
	if ch.Enabled {
		t.Fatal("expected channel enabled=false on create")
	}

	// 禁用状态下发布事件不应推送
	res := bus.Emit(ctx, Event{Type: EventMediaImported, Title: "ignored"})
	if len(res.Deliveries) != 0 {
		t.Fatalf("disabled channel should not receive events: %+v", res.Deliveries)
	}

	// 禁用状态下仍允许主动 TestChannel 验通
	testRes, err := bus.TestChannel(ctx, ch.ID, "", "")
	if err != nil || !testRes.Success || testRes.EventType != EventSystemTest {
		t.Fatalf("expected TestChannel success on disabled channel: res=%+v err=%v", testRes, err)
	}

	// 热开启渠道，无需重启立即接收匹配事件
	updated, err := bus.UpdateChannel(ctx, ch.ID, ChannelUpdateInput{Enabled: boolPtr(true)})
	if err != nil || !updated.Enabled {
		t.Fatalf("hot enable failed: ch=%+v err=%v", updated, err)
	}

	// 仅订阅 media.imported，不接收 relay.transferred
	bus.Emit(ctx, Event{Type: EventRelayTransferred, Title: "not subscribed"})
	bus.Emit(ctx, Event{Type: EventMediaImported, Title: "subscribed"})

	mu.Lock()
	got := append([]string(nil), received...)
	mu.Unlock()
	if len(got) != 2 || got[0] != EventSystemTest || got[1] != EventMediaImported {
		t.Fatalf("unexpected received events: %v", got)
	}
}

func TestBusCoreEventBridge(t *testing.T) {
	db := openTestNotifyDB(t)
	coreBus := event.New()
	defer coreBus.Close(context.Background())

	var alertEvents atomic.Int32
	coreBus.Subscribe(CoreEventAlertCreated, func(ev core.Event) {
		alertEvents.Add(1)
	})

	bus := NewBus(db, WithCoreBus(coreBus))
	defer bus.DetachCoreBus()

	// 1. 普通整理事件 -> media.imported
	coreBus.Publish(core.Event{
		Type: core.EventFileOrganized,
		Time: time.Now(),
		Payload: map[string]any{
			"success":     1,
			"anime_title": "迷宫饭",
			"episode":     3,
			"final_path":  "/media/迷宫饭/S01E03.mkv",
		},
	})
	// 2. 洗版整理事件 -> media.washed
	coreBus.Publish(core.Event{
		Type: core.EventFileOrganized,
		Time: time.Now(),
		Payload: map[string]any{
			"success":     1,
			"washed":      true,
			"anime_title": "迷宫饭",
			"episode":     3,
			"final_path":  "/media/迷宫饭/S01E03.1080p.mkv",
		},
	})
	// 3. 直接发布静默故障事件 -> fault.bgm_token_401
	coreBus.Publish(core.Event{
		Type: EventFaultBGMToken401,
		Time: time.Now(),
		Payload: map[string]any{
			"title":   "Bangumi Token 失效",
			"message": "BGM API 返回 401",
		},
	})
	coreBus.Wait()

	list, err := bus.ListAlerts(context.Background(), AlertListQuery{Limit: 10})
	if err != nil {
		t.Fatalf("list alerts: %v", err)
	}
	if list.Total != 3 {
		t.Fatalf("expected 3 bridged alerts, got %d", list.Total)
	}
	types := map[string]bool{}
	for _, a := range list.Alerts {
		types[a.EventType] = true
	}
	for _, want := range []string{EventMediaImported, EventMediaWashed, EventFaultBGMToken401} {
		if !types[want] {
			t.Fatalf("missing bridged event type %q in %+v", want, types)
		}
	}
	if alertEvents.Load() != 3 {
		t.Fatalf("expected 3 alert.created broadcasts, got %d", alertEvents.Load())
	}
}

func TestBusFaultDedupeMissAndHitWithoutRecordNotFoundLog(t *testing.T) {
	var gormLogs bytes.Buffer
	customLogger := logger.New(
		log.New(&gormLogs, "", 0),
		logger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: false,
			Colorful:                  false,
		},
	)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: customLogger})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	now := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
	bus := NewBus(db, WithClock(func() time.Time { return now }))
	ctx := context.Background()
	if err := bus.SetCooldownSeconds(ctx, 0); err != nil {
		t.Fatalf("disable cooldown: %v", err)
	}

	// 1. 去重未命中：首次写入 fault.* 告警，必须成功入库且不产生 record not found 日志
	res1 := bus.Emit(ctx, Event{
		Type:      EventFaultNotInQB,
		Title:     "任务缺失 #1",
		Message:   "first seen",
		DedupeKey: "hash-abc",
	})
	if res1.StoreError != "" || res1.AlertID == 0 {
		t.Fatalf("first fault emit failed: %+v", res1)
	}
	if strings.Contains(strings.ToLower(gormLogs.String()), "record not found") {
		t.Fatalf("unexpected GORM record not found log on dedupe miss: %q", gormLogs.String())
	}

	// 2. 去重命中：存在同类型+同 dedupe_key 未读告警时，原地更新并复用 ID
	now = now.Add(2 * time.Minute)
	res2 := bus.Emit(ctx, Event{
		Type:      EventFaultNotInQB,
		Title:     "任务缺失 #2",
		Message:   "updated in place",
		DedupeKey: "hash-abc",
	})
	if res2.StoreError != "" || res2.AlertID != res1.AlertID {
		t.Fatalf("expected in-place update reusing alert ID %d, got %+v", res1.AlertID, res2)
	}
	list, err := bus.ListAlerts(ctx, AlertListQuery{Limit: 10})
	if err != nil {
		t.Fatalf("list alerts: %v", err)
	}
	if list.Total != 1 || list.Alerts[0].Title != "任务缺失 #2" || list.Alerts[0].Message != "updated in place" {
		t.Fatalf("unexpected alert after dedupe hit: total=%d alerts=%+v", list.Total, list.Alerts)
	}

	// 3. 标记已读后再次触发 -> 再次未命中，新建记录且仍无 record not found 日志
	if _, err := bus.MarkAlertRead(ctx, res1.AlertID); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	now = now.Add(3 * time.Minute)
	res3 := bus.Emit(ctx, Event{
		Type:      EventFaultNotInQB,
		Title:     "任务缺失 #3",
		Message:   "after read",
		DedupeKey: "hash-abc",
	})
	if res3.StoreError != "" || res3.AlertID == 0 || res3.AlertID == res1.AlertID {
		t.Fatalf("expected new alert after previous was read, got %+v", res3)
	}
	if strings.Contains(strings.ToLower(gormLogs.String()), "record not found") {
		t.Fatalf("unexpected GORM record not found log after mark read: %q", gormLogs.String())
	}
}
