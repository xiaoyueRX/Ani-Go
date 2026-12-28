package source

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"
)

type p39RoundTripFunc func(*http.Request) (*http.Response, error)

func (f p39RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestACGRIPSource_TransientCooldownAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	src := NewACGRIPSource("example.invalid")
	src.failureThreshold = 2
	src.cooldownDuration = 2 * time.Minute
	src.maxCooldownDuration = 10 * time.Minute
	src.now = func() time.Time { return now }

	var hits int
	failMode := true
	src.httpClient = &http.Client{
		Transport: p39RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			hits++
			if failMode {
				return nil, errors.New("net/http: TLS handshake timeout")
			}
			xmlBody := `<?xml version="1.0" encoding="UTF-8"?><rss><channel><item><title>[Test] Anime - 01</title><link>https://example.invalid/t/1</link><enclosure url="https://example.invalid/t/1.torrent" length="1024"/></item></channel></rss>`
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString(xmlBody)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	if _, err := src.SearchAnime(context.Background(), "anime"); err == nil {
		t.Fatal("expected error on 1st TLS timeout")
	}
	if src.CooldownRemaining() > 0 {
		t.Fatal("should not enter cooldown after 1 failure when threshold=2")
	}

	if _, err := src.SearchAnime(context.Background(), "anime"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown on 2nd failure, got %v", err)
	}
	if src.CooldownRemaining() <= 0 {
		t.Fatal("expected cooldown active after 2nd failure")
	}
	if src.IsAvailable(context.Background()) {
		t.Fatal("IsAvailable must return false during cooldown")
	}

	if _, err := src.SearchAnime(context.Background(), "anime"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected fast-fail ErrSourceInCooldown, got %v", err)
	}
	if hits != 2 {
		t.Fatalf("expected upstream hits=2 during cooldown, got %d", hits)
	}
	if src.CooldownSkippedCount() != 1 {
		t.Fatalf("expected skipped=1, got %d", src.CooldownSkippedCount())
	}

	ms := NewMultiSource(src)
	snap := ms.AnimeToshoHealth()
	if !snap.ACGRIPCooldownActive || snap.ACGRIPCooldownRemainingSec <= 0 || snap.ACGRIPCooldownSkipped != 1 {
		t.Fatalf("unexpected ACGRIP health snapshot: %+v", snap)
	}

	now = now.Add(3 * time.Minute)
	failMode = false
	items, err := src.SearchAnime(context.Background(), "anime")
	if err != nil || len(items) != 1 {
		t.Fatalf("expected recovery with 1 item, got len=%d err=%v", len(items), err)
	}
	if src.CooldownRemaining() > 0 {
		t.Fatal("expected cooldown cleared after recovery")
	}
	src.ResetCooldown()
}
