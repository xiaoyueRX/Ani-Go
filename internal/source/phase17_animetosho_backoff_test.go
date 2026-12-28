package source

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnimeTosho_Phase17_TransientDisconnectExponentialBackoffAndReset(t *testing.T) {
	now := time.Date(2026, 12, 28, 5, 30, 0, 0, time.UTC)
	var hits atomic.Int32
	var errMu sync.Mutex
	var respErr error = errors.New("read tcp: connection reset by peer")
	setErr := func(e error) {
		errMu.Lock()
		respErr = e
		errMu.Unlock()
	}

	src := NewAnimeToshoSource("feed.animetosho.test")
	src.eofThreshold = 2
	src.retryDelays = nil
	src.cooldownDuration = 30 * time.Second
	src.maxCooldownDuration = 90 * time.Second
	src.now = func() time.Time { return now }
	src.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			hits.Add(1)
			errMu.Lock()
			err := respErr
			errMu.Unlock()
			if err != nil {
				return nil, err
			}
			body := `<?xml version="1.0"?><rss><channel><item><title>[Test] Demo - 02</title><link>https://animetosho.test/2</link></item></channel></rss>`
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	// Wave 1: 2 consecutive disconnect errors trigger 30s cooldown
	if _, err := src.SearchAnime(context.Background(), "Demo"); err == nil {
		t.Fatal("expected error on 1st disconnect")
	}
	if src.IsInCooldown() {
		t.Fatal("should not enter cooldown after 1st disconnect when threshold=2")
	}
	setErr(errors.New("write tcp: broken pipe"))
	if _, err := src.SearchAnime(context.Background(), "Demo"); err == nil {
		t.Fatal("expected error on 2nd disconnect")
	}
	if rem := src.CooldownRemaining(); rem != 30*time.Second {
		t.Fatalf("expected 1st cooldown wave=30s, got %v", rem)
	}

	// Skipped during cooldown without touching transport
	if _, err := src.SearchAnime(context.Background(), "Demo"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown, got %v", err)
	}
	if hits.Load() != 2 || src.CooldownSkippedCount() != 1 {
		t.Fatalf("expected hits=2 skipped=1, got hits=%d skipped=%d", hits.Load(), src.CooldownSkippedCount())
	}

	// Wave 2: advance past 30s, fail with EOF -> doubles to 60s
	now = now.Add(31 * time.Second)
	setErr(io.EOF)
	if _, err := src.SearchAnime(context.Background(), "Demo"); err == nil {
		t.Fatal("expected EOF on wave 2")
	}
	if rem := src.CooldownRemaining(); rem != 60*time.Second {
		t.Fatalf("expected 2nd cooldown wave=60s, got %v", rem)
	}

	// Wave 3: advance past 60s, fail with ErrUnexpectedEOF -> capped at 90s
	now = now.Add(61 * time.Second)
	setErr(io.ErrUnexpectedEOF)
	if _, err := src.SearchAnime(context.Background(), "Demo"); err == nil {
		t.Fatal("expected ErrUnexpectedEOF on wave 3")
	}
	if rem := src.CooldownRemaining(); rem != 90*time.Second {
		t.Fatalf("expected 3rd cooldown wave capped at 90s, got %v", rem)
	}

	// Recovery after expiry resets consecutiveEOFs, cooldownStrikes and cooldownUntil
	now = now.Add(91 * time.Second)
	setErr(nil)
	items, err := src.SearchAnime(context.Background(), "Demo")
	if err != nil {
		t.Fatalf("expected recovery after cooldown, got %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if src.IsInCooldown() {
		t.Fatal("expected cooldown cleared after success")
	}
	src.mu.Lock()
	eofs, strikes := src.consecutiveEOFs, src.cooldownStrikes
	src.mu.Unlock()
	if eofs != 0 || strikes != 0 {
		t.Fatalf("expected counters reset to 0 after success, got eofs=%d strikes=%d", eofs, strikes)
	}
}

func TestAnimeTosho_Phase17_ConcurrentCooldownSafety(t *testing.T) {
	src := NewAnimeToshoSource("feed.animetosho.test")
	src.eofThreshold = 3
	src.cooldownDuration = 10 * time.Second
	src.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, io.EOF
		}),
	}

	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = src.SearchAnime(context.Background(), "concurrent")
			_ = src.IsInCooldown()
			_ = src.CooldownSkippedCount()
		}()
	}
	wg.Wait()

	if !src.IsInCooldown() {
		t.Fatal("expected cooldown active after concurrent EOF burst")
	}
}
