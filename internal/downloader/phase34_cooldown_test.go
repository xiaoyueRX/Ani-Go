package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestQBittorrentListCooldownExponentialBackoff(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	blockCh := make(chan struct{})
	defer close(blockCh)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
			return
		}
		<-blockCh
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "user", "pass", "")
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 10 * time.Millisecond
	qb.listNowFunc = func() time.Time { return now }

	// 1st timeout: below threshold, no cooldown
	if qb.recordListTimeout(context.DeadlineExceeded) {
		t.Fatal("expected 1st timeout not to trigger cooldown")
	}
	if !qb.listCooldownUntil.IsZero() {
		t.Fatal("expected cooldownUntil to stay zero after 1st timeout")
	}

	// 2nd..6th timeouts: 10ms -> 20ms -> 40ms -> 80ms -> cap(80ms)
	wantDurations := []time.Duration{
		10 * time.Millisecond,
		20 * time.Millisecond,
		40 * time.Millisecond,
		80 * time.Millisecond,
		80 * time.Millisecond,
	}
	for i, want := range wantDurations {
		if !qb.recordListTimeout(context.DeadlineExceeded) {
			t.Fatalf("timeout #%d expected cooldown to trigger", i+2)
		}
		got := qb.listCooldownUntil.Sub(now)
		if got != want {
			t.Fatalf("timeout #%d cooldown = %v, want %v", i+2, got, want)
		}
	}

	// Recovery resets consecutive timeouts back to base
	qb.recordListSuccess()
	if qb.recordListTimeout(context.DeadlineExceeded) {
		t.Fatal("expected 1st timeout after reset not to trigger cooldown")
	}
	if !qb.recordListTimeout(context.DeadlineExceeded) {
		t.Fatal("expected 2nd timeout after reset to trigger cooldown")
	}
	if got := qb.listCooldownUntil.Sub(now); got != 10*time.Millisecond {
		t.Fatalf("cooldown after reset = %v, want 10ms", got)
	}
}
