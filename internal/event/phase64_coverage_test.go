package event

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPhase64DrainAndRunHandler(t *testing.T) {
	bus := New()
	bus.SetHandlerTimeout(15 * time.Millisecond)

	var handled atomic.Int32
	slowDone := make(chan struct{}, 1)
	bus.Subscribe("p64.test", func(e core.Event) {
		kind, _ := e.Payload["kind"].(string)
		if kind == "panic" {
			panic("boom")
		}
		if kind == "slow" {
			time.Sleep(35 * time.Millisecond)
			slowDone <- struct{}{}
		}
		handled.Add(1)
	})

	bus.Publish(core.Event{Type: "p64.test", Payload: map[string]any{"kind": "panic"}})
	bus.Publish(core.Event{Type: "p64.test", Payload: map[string]any{"kind": "ok-1"}})
	bus.Publish(core.Event{Type: "p64.test", Payload: map[string]any{"kind": "slow"}})
	bus.Publish(core.Event{Type: "p64.test", Payload: map[string]any{"kind": "ok-2"}})

	bus.Wait()
	if got := handled.Load(); got != 3 {
		t.Fatalf("expected 3 non-panicking events drained, got %d", got)
	}
	select {
	case <-slowDone:
	default:
		t.Fatalf("expected slow handler to complete before Wait returned")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := bus.Close(ctx); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
}
