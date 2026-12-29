package plugin

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPhase59PluginContextWatchCancelAndCleanup(t *testing.T) {
	bus := newTestBus()
	pctx := NewPluginContext("phase59-ctx", bus, nil)
	impl, ok := pctx.(*pluginContextImpl)
	if !ok {
		t.Fatalf("expected *pluginContextImpl, got %T", pctx)
	}

	var notifyCount atomic.Int32
	impl.watchServices(func() {
		notifyCount.Add(1)
	})

	// RegisterService triggers watchServices callback
	impl.RegisterService(core.ServiceType("phase59.svc"), "v1")
	if notifyCount.Load() != 1 {
		t.Fatalf("expected watchServices notify count 1, got %d", notifyCount.Load())
	}

	// First Subscribe also triggers watchServices callback
	impl.Subscribe("phase59.ev", func(ev core.Event) {})
	if notifyCount.Load() != 2 {
		t.Fatalf("expected watchServices notify count 2 after subscribe, got %d", notifyCount.Load())
	}

	// runCleanup recovers panics without crashing
	panickedRan := false
	impl.runCleanup(func() {
		panickedRan = true
		panic("phase59 simulated cleanup panic")
	})
	if !panickedRan {
		t.Fatal("expected runCleanup to invoke callback")
	}

	// cancelForStop clears onServiceChange and cancels context
	impl.cancelForStop()
	if impl.Context().Err() == nil {
		t.Fatal("expected context to be canceled after cancelForStop")
	}
	impl.RegisterService(core.ServiceType("phase59.svc2"), "v2")
	if notifyCount.Load() != 2 {
		t.Fatalf("expected no further watch notifications after cancelForStop, got %d", notifyCount.Load())
	}

	impl.Dispose()
}

func TestPhase59DataMigrateHandleEventBoundaries(t *testing.T) {
	p := &DataMigratePlugin{}

	// Nil payload should be ignored safely
	p.handleMigrateEvent(core.Event{Type: "data.migrate", Payload: nil})
	stats := p.GetStats()
	if stats["migrated_subs"].(int) != 0 {
		t.Fatalf("expected 0 migrated_subs for nil payload, got %v", stats["migrated_subs"])
	}

	// Disabled plugin should ignore valid payload
	p.handleMigrateEvent(core.Event{
		Type:    "data.migrate",
		Payload: map[string]interface{}{"subscriptions": 3, "episodes": 10, "downloads": 2},
	})
	if p.GetStats()["migrated_subs"].(int) != 0 {
		t.Fatal("expected disabled plugin to ignore migrate event")
	}

	// Init enables plugin and handles mixed numeric types
	bus := newTestBus()
	if err := p.Init(bus, nil); err != nil {
		t.Fatalf("DataMigratePlugin.Init failed: %v", err)
	}
	defer func() { _ = p.Stop(bus) }()

	p.handleMigrateEvent(core.Event{
		Type: "data.migrate",
		Payload: map[string]interface{}{
			"subscriptions": int(2),
			"episodes":      int64(12),
			"downloads":     float64(5),
		},
	})
	p.handleMigrateEvent(core.Event{
		Type: "data.migrate",
		Payload: map[string]interface{}{
			"subscriptions": "invalid",
			"episodes":      nil,
			"downloads":     1,
		},
	})

	stats = p.GetStats()
	if stats["migrated_subs"].(int) != 2 || stats["migrated_episodes"].(int) != 12 || stats["migrated_downloads"].(int) != 6 {
		t.Fatalf("unexpected migrate stats: %+v", stats)
	}
	if stats["last_migrated_at"].(*time.Time) == nil {
		t.Fatal("expected last_migrated_at to be populated")
	}
	info := p.GetInfo()
	if info.ID != "data-migrate" {
		t.Fatalf("unexpected plugin ID: %s", info.ID)
	}
}

func TestPhase59ScheduleDependencyRefreshCoalescing(t *testing.T) {
	mgr := NewManager(newTestBus())
	mgr.activePlugins = make(map[string]bool)

	// Pre-set refreshQueued=true to exercise coalescing early-return branch
	mgr.refreshQueued.Store(true)
	mgr.scheduleDependencyRefresh()
	if !mgr.refreshQueued.Load() {
		t.Fatal("expected refreshQueued to remain true on coalesced call")
	}

	// Clear flag and allow async refresh to execute and reset refreshQueued to false
	mgr.refreshQueued.Store(false)
	mgr.scheduleDependencyRefresh()

	deadline := time.Now().Add(2 * time.Second)
	for mgr.refreshQueued.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if mgr.refreshQueued.Load() {
		t.Fatal("expected scheduleDependencyRefresh goroutine to complete and clear refreshQueued")
	}
}
