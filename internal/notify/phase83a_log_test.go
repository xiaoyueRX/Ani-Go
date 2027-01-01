package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func TestPhase83A_BusRecordsNotificationLogForTestAndEmit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()

	bus := NewBus(db, WithHTTPClient(srv.Client()))
	ch, err := bus.CreateChannel(context.Background(), ChannelCreateInput{
		Name:    "test-webhook",
		Type:    ChannelWebhook,
		Enabled: func(b bool) *bool { return &b }(true),
		Config:  map[string]any{"url": srv.URL},
		Events:  []string{EventSystemTest},
	})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}

	res, err := bus.TestChannel(context.Background(), ch.ID, "标题", "内容")
	if err != nil || !res.Success {
		t.Fatalf("TestChannel failed: res=%+v err=%v", res, err)
	}

	emitRes := bus.Emit(context.Background(), Event{
		Type:    EventSystemTest,
		Title:   "分发测试",
		Message: "分发内容",
	})
	if len(emitRes.Deliveries) != 1 || !emitRes.Deliveries[0].Success {
		t.Fatalf("Emit failed: %+v", emitRes)
	}

	var logs []database.NotificationLog
	if err := db.Order("id ASC").Find(&logs).Error; err != nil {
		t.Fatalf("query NotificationLog: %v", err)
	}
	if len(logs) != 2 {
		t.Fatalf("expected 2 NotificationLog rows, got %d: %+v", len(logs), logs)
	}
	for _, l := range logs {
		if l.Channel != ChannelWebhook || l.Status != "success" || l.EventType != EventSystemTest {
			t.Fatalf("unexpected log row: %+v", l)
		}
	}
}
