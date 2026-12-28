package downloader

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

type errRoundTripper struct {
	err   error
	calls atomic.Int32
}

func (e *errRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	e.calls.Add(1)
	return nil, e.err
}

func TestQBTransientConnectionRefusedTriggersCooldownAndDebounce(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	rt := &errRoundTripper{err: errors.New("dial tcp: connect: connection refused")}
	qb := NewQBittorrent("http://127.0.0.1:18080", "user", "pass", "anime")
	qb.httpClient.Transport = rt
	qb.loginFailThreshold = 2
	qb.loginBaseCooldown = 20 * time.Second
	qb.loginMaxCooldown = 2 * time.Minute
	qb.loginNowFunc = func() time.Time { return now }

	if err := qb.login(context.Background()); err == nil {
		t.Fatal("expected first login connection refused error")
	}
	if err := qb.login(context.Background()); err == nil {
		t.Fatal("expected second login connection refused error")
	}
	if got := rt.calls.Load(); got != 2 {
		t.Fatalf("expected 2 transport calls, got %d", got)
	}

	now = now.Add(5 * time.Second)
	err := qb.login(context.Background())
	if !errors.Is(err, ErrQBLoginCooldown) {
		t.Fatalf("expected ErrQBLoginCooldown after connection refused, got %v", err)
	}
	if got := rt.calls.Load(); got != 2 {
		t.Fatalf("expected no transport call during login cooldown, got %d", got)
	}
}

func TestQBListConnectionResetTripsStageListCooldown(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	qb := NewQBittorrent("http://127.0.0.1:18081", "user", "pass", "anime")
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 15 * time.Second
	qb.listNowFunc = func() time.Time { return now }

	resetErr := errors.New("read tcp: read: connection reset by peer")
	if qb.recordListTimeout(resetErr) {
		t.Fatal("1st connection reset should not trip cooldown yet")
	}
	if !qb.recordListTimeout(resetErr) {
		t.Fatal("2nd connection reset should trip stage=list cooldown")
	}
	if err := qb.checkListCooldown(); !errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("expected ErrQBListCooldown after connection reset, got %v", err)
	}
	if isQBTransientFailureError(errors.New("status code 500")) {
		t.Fatal("HTTP 500 should not be treated as transient connection failure")
	}
}
