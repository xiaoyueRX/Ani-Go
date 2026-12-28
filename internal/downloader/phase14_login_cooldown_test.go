package downloader

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQBittorrentLogin_ShortTimeoutDecoupledFromList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("Ok."))
			}
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	qb.listAttemptTimeout = 5 * time.Second
	qb.loginAttemptTimeout = 80 * time.Millisecond
	qb.listRetryBackoff = 10 * time.Millisecond

	start := time.Now()
	_, err := qb.List(context.Background())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error from login")
	}
	if !strings.Contains(err.Error(), "stage=login") {
		t.Fatalf("expected stage=login in error, got: %v", err)
	}
	// Two attempts with 80ms login timeout + 10ms backoff should finish well under 1s (not 5s)
	if elapsed > 1*time.Second {
		t.Fatalf("expected login timeout decoupled from list timeout (<1s), took %v", elapsed)
	}
}

func TestQBittorrentLogin_TimeoutCooldownExponentialBackoffAndReset(t *testing.T) {
	now := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
	var loginHits atomic.Int32
	var shouldTimeout atomic.Bool
	shouldTimeout.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			loginHits.Add(1)
			if shouldTimeout.Load() {
				select {
				case <-r.Context().Done():
				case <-time.After(200 * time.Millisecond):
				}
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "recovered"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"hash":"ok1","name":"Recovered","state":"downloading","progress":1}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	qb.loginAttemptTimeout = 40 * time.Millisecond
	qb.loginFailThreshold = 3
	qb.loginBaseCooldown = 30 * time.Second
	qb.loginMaxCooldown = 2 * time.Minute
	qb.listRetryBackoff = 5 * time.Millisecond
	qb.loginNowFunc = func() time.Time { return now }

	// 1st & 2nd login timeouts: below threshold
	for i := 0; i < 2; i++ {
		if err := qb.login(context.Background()); err == nil {
			t.Fatalf("expected timeout error on login attempt %d", i+1)
		}
		if qb.loginConsecFails != i+1 {
			t.Fatalf("expected loginConsecFails=%d, got %d", i+1, qb.loginConsecFails)
		}
	}
	// 3rd timeout triggers cooldown (30s)
	if err := qb.login(context.Background()); err == nil {
		t.Fatal("expected timeout error on 3rd login attempt")
	}
	if loginHits.Load() != 3 {
		t.Fatalf("expected 3 login hits, got %d", loginHits.Load())
	}
	if qb.loginCooldownLevel != 1 {
		t.Fatalf("expected loginCooldownLevel=1, got %d", qb.loginCooldownLevel)
	}

	// During cooldown, List() must fast-fail with ErrQBLoginCooldown and NOT hit server
	_, err := qb.List(context.Background())
	if !errors.Is(err, ErrQBLoginCooldown) {
		t.Fatalf("expected ErrQBLoginCooldown during cooldown, got: %v", err)
	}
	if loginHits.Load() != 3 {
		t.Fatalf("expected 0 extra login hits during cooldown, got %d", loginHits.Load())
	}

	// Advance past first cooldown (30s) and fail once more -> exponential backoff (60s)
	now = now.Add(31 * time.Second)
	if err := qb.login(context.Background()); err == nil {
		t.Fatal("expected timeout error after first cooldown expiry")
	}
	if loginHits.Load() != 4 {
		t.Fatalf("expected 4 login hits, got %d", loginHits.Load())
	}
	if qb.loginCooldownLevel != 2 {
		t.Fatalf("expected loginCooldownLevel=2 after second cooldown, got %d", qb.loginCooldownLevel)
	}
	if !strings.Contains(logBuf.String(), "stage=login 冷却熔断窗口结束，期间共跳过 1 次登录请求") {
		t.Fatalf("expected aggregated cooldown end log, got: %q", logBuf.String())
	}

	// Still in second 60s cooldown at +40s
	now = now.Add(40 * time.Second)
	if err := qb.login(context.Background()); !errors.Is(err, ErrQBLoginCooldown) {
		t.Fatalf("expected ErrQBLoginCooldown at +40s of 60s cooldown, got: %v", err)
	}
	if loginHits.Load() != 4 {
		t.Fatalf("expected loginHits to stay 4 during second cooldown, got %d", loginHits.Load())
	}

	// Advance past 60s cooldown and allow recovery -> state resets
	now = now.Add(25 * time.Second)
	shouldTimeout.Store(false)
	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected recovery after cooldown, got: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Hash != "ok1" {
		t.Fatalf("unexpected tasks after recovery: %+v", tasks)
	}
	if qb.loginConsecFails != 0 || qb.loginCooldownLevel != 0 || !qb.loginCooldownUntil.IsZero() {
		t.Fatalf("expected cooldown state reset after success, got fails=%d level=%d until=%v",
			qb.loginConsecFails, qb.loginCooldownLevel, qb.loginCooldownUntil)
	}
}

func TestListSkipsRetryWhenLoginJustEnteredCooldown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	qb.loginAttemptTimeout = 40 * time.Millisecond
	qb.loginFailThreshold = 1
	qb.loginBaseCooldown = 30 * time.Second
	qb.listRetryBackoff = 1 * time.Second

	start := time.Now()
	_, err := qb.List(context.Background())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error from login")
	}
	if elapsed >= 200*time.Millisecond {
		t.Fatalf("expected List() to skip 1s retry backoff after entering login cooldown, took %v", elapsed)
	}
	if strings.Contains(logBuf.String(), "后重试") {
		t.Fatalf("expected no retry log when login just entered cooldown, got:\n%s", logBuf.String())
	}
	if qb.loginCooldownSkip != 0 {
		t.Fatalf("expected loginCooldownSkip == 0 (no wasted retry), got %d", qb.loginCooldownSkip)
	}
}
