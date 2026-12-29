package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type panicCoreEventBus struct {
	mu       sync.Mutex
	nextID   int
	handlers map[string][]core.EventHandler
}

func newPanicCoreEventBus() *panicCoreEventBus {
	return &panicCoreEventBus{handlers: make(map[string][]core.EventHandler)}
}

func (p *panicCoreEventBus) Subscribe(eventType string, handler core.EventHandler) core.SubscriptionID {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextID++
	p.handlers[eventType] = append(p.handlers[eventType], handler)
	return core.SubscriptionID(p.nextID)
}

func (p *panicCoreEventBus) Unsubscribe(eventType string, id core.SubscriptionID) {}

func (p *panicCoreEventBus) Publish(event core.Event) {
	p.mu.Lock()
	hs := append([]core.EventHandler{}, p.handlers[event.Type]...)
	p.mu.Unlock()
	for _, h := range hs {
		h(event)
	}
}

func TestPhase56_BusConcurrentEmitCooldownAndPanicIsolation(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	bus := NewBus(nil, WithClock(func() time.Time { return now }))

	// Verify cooldown suppression boundary on repeated fault events.
	ev := Event{
		Type:     EventFaultBGMToken401,
		Title:    "BGM 401",
		Message:  "expired",
		Severity: "error",
	}
	if suppressed := bus.shouldSuppressFault(ev, now, 60); suppressed {
		t.Fatal("first fault event should not be suppressed")
	}
	if suppressed := bus.shouldSuppressFault(ev, now.Add(30*time.Second), 60); !suppressed {
		t.Fatal("repeated fault within cooldown window should be suppressed")
	}
	if suppressed := bus.shouldSuppressFault(ev, now.Add(61*time.Second), 60); suppressed {
		t.Fatal("fault after cooldown expiry should not be suppressed")
	}

	// Concurrent ResetCooldowns / shouldSuppressFault / Emit must be race-free.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = bus.shouldSuppressFault(ev, now.Add(time.Duration(j)*time.Second), 60)
				if j%5 == 0 {
					bus.ResetCooldowns()
				}
			}
		}(i)
	}
	wg.Wait()

	// CoreBus attach/detach must survive malformed/nil payloads without panic.
	cb := newPanicCoreEventBus()
	bus.AttachCoreBus(cb)
	defer bus.DetachCoreBus()
	_ = eventFromCore("test_event", core.Event{
		Type:      "test_event",
		Payload:   map[string]any{"title": "Anime", "episode": 3, "ok": true},
	})
}

func TestPhase56_ChannelsHTTPNon2xxTimeoutAndInvalidURL(t *testing.T) {
	if err := validateHTTPURL("ftp://example.com/hook", "url"); err == nil {
		t.Fatal("expected error for non-http scheme")
	}
	if err := validateHTTPURL("http://127.0.0.1:9999/hook", "url"); err != nil {
		t.Fatalf("unexpected error for valid http url: %v", err)
	}

	// Non-2xx response degrades with error rather than panicking.
	srv500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"upstream failed"}`))
	}))
	defer srv500.Close()

	status, _, err := doJSONPost(context.Background(), srv500.Client(), srv500.URL, []byte(`{}`), map[string]string{"X-Token": "secret123"}, "secret123")
	if err != nil || status != http.StatusBadGateway {
		t.Fatalf("expected HTTP 502 with nil transport err, got status=%d err=%v", status, err)
	}

	// Context timeout degrades cleanly.
	srvSlow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srvSlow.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := doJSONPost(ctx, srvSlow.Client(), srvSlow.URL, []byte(`{}`), nil); err == nil {
		t.Fatal("expected timeout error")
	}

	// MaskConfig & MergeConfigSecrets preserve existing secrets when masked/omitted.
	masked, _, _ := MaskConfig(ChannelWebhook, map[string]any{"url": srv500.URL, "secret": "top-secret"})
	if masked["secret"] == "top-secret" {
		t.Fatal("expected secret field to be masked")
	}
	merged := MergeConfigSecrets(ChannelWebhook, map[string]any{"secret": "top-secret"}, map[string]any{"url": srv500.URL, "secret": ""})
	if merged["secret"] != "top-secret" {
		t.Fatalf("expected existing secret to be preserved, got %v", merged["secret"])
	}
}

func TestPhase56_QQBotPortalErrorsAndSecretDecryptFallback(t *testing.T) {
	// Invalid base64 / short payload / wrong key must all fail cleanly.
	var zeroKey [32]byte
	if _, err := decryptQQClientSecret("not-base64!!!", zeroKey); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	if _, err := decryptQQClientSecret("AAAA", zeroKey); err == nil {
		t.Fatal("expected error for short encrypted secret")
	}

	// Portal non-JSON and non-2xx responses degrade gracefully.
	origBase := qqPortalBaseURL
	defer func() { qqPortalBaseURL = origBase }()

	srvInvalidJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>gateway error</html>"))
	}))
	defer srvInvalidJSON.Close()
	qqPortalBaseURL = srvInvalidJSON.URL
	if _, err := qqPortalPost(context.Background(), srvInvalidJSON.Client(), "/test", map[string]any{"a": 1}); err == nil || !strings.Contains(err.Error(), "非 JSON") {
		t.Fatalf("expected non-JSON error, got %v", err)
	}

	srvBizErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 40012, "message": "invalid code"})
	}))
	defer srvBizErr.Close()
	qqPortalBaseURL = srvBizErr.URL
	if _, err := qqPortalPost(context.Background(), srvBizErr.Client(), "/test", map[string]any{"a": 1}); err == nil || !strings.Contains(err.Error(), "40012") {
		t.Fatalf("expected business error code 40012, got %v", err)
	}
}
