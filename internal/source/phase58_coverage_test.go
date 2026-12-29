package source

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc58 func(*http.Request) (*http.Response, error)

func (f roundTripFunc58) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const sampleRSS58 = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <item>
    <title>[Group] Sample Show - 01 [1080p]</title>
    <link>https://example.invalid/item/1</link>
    <pubDate>Mon, 02 Jan 2006 15:04:05 +0000</pubDate>
    <enclosure url="https://example.invalid/dl/1.torrent" length="123456" type="application/x-bittorrent" />
  </item>
</channel></rss>`

func TestPhase58_ACGRIPCooldownBackoffAndRSS(t *testing.T) {
	if isACGRIPTransientError(nil) || isACGRIPTransientError(context.Canceled) {
		t.Fatal("nil/canceled must not be transient")
	}
	for _, err := range []error{io.EOF, io.ErrUnexpectedEOF, context.DeadlineExceeded, errors.New("TLS handshake timeout"), errors.New("connection reset by peer")} {
		if !isACGRIPTransientError(err) {
			t.Fatalf("expected transient error for %v", err)
		}
	}

	now := time.Unix(1000, 0)
	src := NewACGRIPSource("example.invalid")
	src.now = func() time.Time { return now }
	src.failureThreshold = 2
	src.cooldownDuration = 10 * time.Second
	src.maxCooldownDuration = 25 * time.Second

	if entered, _, _ := src.recordTransientFailure(io.EOF); entered {
		t.Fatal("first failure should not enter cooldown")
	}
	entered, dur, strikes := src.recordTransientFailure(io.EOF)
	if !entered || dur != 10*time.Second || strikes != 1 {
		t.Fatalf("unexpected first cooldown: entered=%v dur=%v strikes=%d", entered, dur, strikes)
	}
	if _, err := src.FetchRSS(context.Background(), "https://example.invalid/rss"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown during cooldown, got %v", err)
	}
	if src.CooldownSkippedCount() != 1 {
		t.Fatalf("expected skipped count 1, got %d", src.CooldownSkippedCount())
	}

	// Expire and verify backoff cap on subsequent rounds
	now = now.Add(11 * time.Second)
	_, _, _ = src.recordTransientFailure(io.EOF)
	entered, dur, strikes = src.recordTransientFailure(io.EOF)
	if !entered || dur != 20*time.Second || strikes != 2 {
		t.Fatalf("unexpected second cooldown: entered=%v dur=%v strikes=%d", entered, dur, strikes)
	}
	now = now.Add(21 * time.Second)
	src.recordTransientFailure(io.EOF)
	_, dur, _ = src.recordTransientFailure(io.EOF)
	if dur != 25*time.Second {
		t.Fatalf("expected cooldown capped at 25s, got %v", dur)
	}

	src.ResetCooldown()
	src.httpClient = &http.Client{Transport: roundTripFunc58(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(sampleRSS58)), Header: make(http.Header)}, nil
	})}
	items, err := src.FetchRSS(context.Background(), "https://example.invalid/rss")
	if err != nil || len(items) != 1 || items[0].SourceName != "ACG.RIP" {
		t.Fatalf("expected 1 parsed ACG.RIP item, got len=%d err=%v", len(items), err)
	}

	src.httpClient = &http.Client{Transport: roundTripFunc58(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	if _, err := src.FetchRSS(context.Background(), "https://example.invalid/rss"); err == nil {
		t.Fatal("expected error for HTTP 500")
	}
}

func TestPhase58_AnimeToshoEOFFoldBackoffAndRSS(t *testing.T) {
	now := time.Unix(2000, 0)
	at := NewAnimeToshoSource("example.invalid")
	at.now = func() time.Time { return now }
	at.eofThreshold = 2
	at.cooldownDuration = 10 * time.Second
	at.maxCooldownDuration = 25 * time.Second
	at.retryDelays = []time.Duration{5 * time.Millisecond}
	at.retryJitter = 0.9 // clamped internally to 0.5
	at.logFoldWindow = 30 * time.Second
	at.sleepFn = func(ctx context.Context, d time.Duration) error { return ctx.Err() }

	if d := at.backoffDelay(0); d <= 0 || d > 8*time.Millisecond {
		t.Fatalf("unexpected jitter-clamped delay: %v", d)
	}
	if d := at.backoffDelay(5); d != 0 {
		t.Fatalf("expected 0 delay for out-of-range attempt, got %v", d)
	}

	// Folding repeated log calls inside window and flushing after window expires
	at.logFolded("k", "msg %d", 1)
	at.logFolded("k", "msg %d", 2)
	at.mu.Lock()
	if at.suppressedLogs != 1 {
		at.mu.Unlock()
		t.Fatalf("expected 1 suppressed log, got %d", at.suppressedLogs)
	}
	at.mu.Unlock()
	now = now.Add(31 * time.Second)
	at.logFolded("k", "msg %d", 3)

	// EOF retries then enters cooldown; skip counter increments
	at.httpClient = &http.Client{Transport: roundTripFunc58(func(r *http.Request) (*http.Response, error) {
		return nil, io.EOF
	})}
	if _, err := at.FetchRSS(context.Background(), "https://example.invalid/rss2"); err == nil {
		t.Fatal("expected EOF error #1")
	}
	if _, err := at.FetchRSS(context.Background(), "https://example.invalid/rss2"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected cooldown on EOF #2, got %v", err)
	}
	if _, err := at.FetchRSS(context.Background(), "https://example.invalid/rss2"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected cooldown skip on #3, got %v", err)
	}
	if at.CooldownSkippedCount() != 1 {
		t.Fatalf("expected skipped count 1, got %d", at.CooldownSkippedCount())
	}

	// Advance past cooldown and verify window reset + RSS parse success
	now = now.Add(11 * time.Second)
	if rem := at.CooldownRemaining(); rem != 0 {
		t.Fatalf("expected cooldown expired, got %v", rem)
	}
	at.httpClient = &http.Client{Transport: roundTripFunc58(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(sampleRSS58)), Header: make(http.Header)}, nil
	})}
	items, err := at.FetchRSS(context.Background(), "https://example.invalid/rss2")
	if err != nil || len(items) != 1 || items[0].SourceName != "AnimeTosho" {
		t.Fatalf("expected 1 AnimeTosho item after recovery, got len=%d err=%v", len(items), err)
	}
	if at.IsAvailable(context.Background()) != true {
		t.Fatal("expected IsAvailable true when server responds 200")
	}

	// Cancelled context during retry sleep
	at.httpClient = &http.Client{Transport: roundTripFunc58(func(r *http.Request) (*http.Response, error) {
		return nil, io.EOF
	})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := at.FetchRSS(ctx, "https://example.invalid/rss2"); err == nil {
		t.Fatal("expected error when context canceled during backoff sleep")
	}
}
