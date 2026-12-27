package source

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type animeToshoRoundTripFunc func(*http.Request) (*http.Response, error)

func (f animeToshoRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAnimeToshoEOFCircuitBreakerCooldown(t *testing.T) {
	now := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
	var calls atomic.Int32

	src := NewAnimeToshoSource("feed.animetosho.test")
	src.eofThreshold = 2
	src.cooldownDuration = 3 * time.Minute
	src.now = func() time.Time { return now }
	src.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, io.EOF
		}),
	}

	// First EOF: not yet in cooldown
	if _, err := src.FetchRSS(context.Background(), "https://feed.animetosho.test/rss2?q=a"); err == nil {
		t.Fatal("expected EOF error on first call")
	}
	if src.IsInCooldown() {
		t.Fatal("should not enter cooldown after 1 EOF")
	}

	// Second EOF: enters cooldown
	if _, err := src.FetchRSS(context.Background(), "https://feed.animetosho.test/rss2?q=b"); err == nil {
		t.Fatal("expected EOF error on second call")
	}
	if !src.IsInCooldown() {
		t.Fatal("expected cooldown after reaching EOF threshold")
	}

	// Third call during cooldown: fast-fail without hitting transport
	beforeCalls := calls.Load()
	_, err := src.FetchRSS(context.Background(), "https://feed.animetosho.test/rss2?q=c")
	if err == nil || !strings.Contains(err.Error(), "冷却熔断") {
		t.Fatalf("expected cooldown fast-fail error, got %v", err)
	}
	if calls.Load() != beforeCalls {
		t.Fatal("expected HTTP client not to be called during cooldown")
	}
	if src.IsAvailable(context.Background()) {
		t.Fatal("expected IsAvailable to return false during cooldown")
	}
	if src.CooldownSkippedCount() != 2 {
		t.Fatalf("expected 2 cooldown skips recorded (FetchRSS + IsAvailable), got %d", src.CooldownSkippedCount())
	}

	// Advance past cooldown and return valid RSS -> resets state
	now = now.Add(4 * time.Minute)
	src.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			body := `<?xml version="1.0" encoding="UTF-8"?><rss><channel><item><title>[Test] Demo - 01</title><link>https://example.test/1</link><enclosure url="https://example.test/1.torrent" length="12345"/></item></channel></rss>`
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		}),
	}
	items, err := src.FetchRSS(context.Background(), "https://feed.animetosho.test/rss2?q=d")
	if err != nil {
		t.Fatalf("expected recovery after cooldown, got %v", err)
	}
	if len(items) != 1 || src.IsInCooldown() {
		t.Fatalf("expected 1 item and cooldown cleared, got len=%d cooldown=%v", len(items), src.IsInCooldown())
	}
}
