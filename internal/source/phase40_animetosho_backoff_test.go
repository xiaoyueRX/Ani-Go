package source

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAnimeTosho_RSS_EOF_BackoffCooldownAndLogFold_Offline(t *testing.T) {
	// Hijack HTTP server that immediately closes connection to trigger real EOF
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			return
		}
		_ = conn.Close()
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	var slept []time.Duration

	src := NewAnimeToshoSource("local.test")
	src.httpClient = srv.Client()
	src.eofThreshold = 3
	src.cooldownDuration = 2 * time.Minute
	src.retryDelays = []time.Duration{2 * time.Second, 5 * time.Second}
	src.retryJitter = 0.2
	src.logFoldWindow = 30 * time.Second
	src.now = func() time.Time { return now }
	src.sleepFn = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	}

	// Calls 1 & 2 retry twice with jittered 2s/5s backoff and report progress without cooldown
	for i := 1; i <= 2; i++ {
		_, err := src.FetchRSS(context.Background(), srv.URL+"/rss2?q=test")
		if err == nil || errors.Is(err, ErrSourceInCooldown) {
			t.Fatalf("call %d: expected non-cooldown EOF error, got %v", i, err)
		}
	}
	if len(slept) != 4 {
		t.Fatalf("expected 4 backoff sleeps across 2 calls, got %d (%v)", len(slept), slept)
	}
	if slept[0] < 1500*time.Millisecond || slept[0] > 2500*time.Millisecond {
		t.Fatalf("expected first jittered backoff ~2s, got %v", slept[0])
	}
	if slept[1] < 4000*time.Millisecond || slept[1] > 6000*time.Millisecond {
		t.Fatalf("expected second jittered backoff ~5s, got %v", slept[1])
	}

	// Call 3 enters cooldown after hitting eofThreshold=3
	_, err := src.FetchRSS(context.Background(), srv.URL+"/rss2?q=test")
	if !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown on 3rd call, got %v", err)
	}
	if !src.IsInCooldown() {
		t.Fatal("expected AnimeToshoSource to enter cooldown")
	}

	// Duplicate cooldown skip calls should fold logs inside 30s window
	for i := 0; i < 3; i++ {
		if _, err := src.FetchRSS(context.Background(), srv.URL+"/rss2?q=test"); !errors.Is(err, ErrSourceInCooldown) {
			t.Fatalf("expected ErrSourceInCooldown on skip %d, got %v", i, err)
		}
	}
	if src.CooldownSkippedCount() != 3 {
		t.Fatalf("expected 3 skipped calls, got %d", src.CooldownSkippedCount())
	}
	if count := strings.Count(logBuf.String(), "跳过重复查询"); count != 1 {
		t.Fatalf("expected folded cooldown skip log count=1, got %d\nlogs:\n%s", count, logBuf.String())
	}
}
