package downloader

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestQBListConnectionRefusedCooldownAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 29, 2, 0, 0, 0, time.UTC)
	qb := NewQBittorrent("http://127.0.0.1:18082", "user", "super-secret-pass", "anime")
	qb.listTimeoutThreshold = 2
	qb.listNowFunc = func() time.Time { return now }

	refusedErr := errors.New("dial tcp: connect: connection refused")
	if qb.recordListTimeout(refusedErr) {
		t.Fatal("1st connection refused should not enter cooldown yet")
	}
	if !qb.recordListTimeout(refusedErr) {
		t.Fatal("2nd connection refused should enter cooldown")
	}
	if got := qb.listCooldownUntil.Sub(now); got != defaultQBListRefusedCooldown {
		t.Fatalf("expected 2m refused cooldown, got %v", got)
	}

	// During cooldown, checkListCooldown returns ErrQBListCooldown without leaking password
	err := qb.checkListCooldown()
	if !errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("expected ErrQBListCooldown, got %v", err)
	}
	if strings.Contains(err.Error(), "super-secret-pass") {
		t.Fatalf("cooldown error leaked secret: %v", err)
	}

	// Further consecutive disconnects escalate up to 5m cap
	qb.recordListTimeout(refusedErr) // 4m
	if got := qb.listCooldownUntil.Sub(now); got != 4*time.Minute {
		t.Fatalf("expected 4m escalated refused cooldown, got %v", got)
	}
	qb.recordListTimeout(refusedErr) // cap 5m
	if got := qb.listCooldownUntil.Sub(now); got != defaultQBListRefusedMaxCooldown {
		t.Fatalf("expected 5m capped refused cooldown, got %v", got)
	}

	// Recovery resets all counters and cooldown state
	qb.recordListSuccess()
	if qb.listConsecTimeouts != 0 || !qb.listCooldownUntil.IsZero() || qb.listCooldownSkip != 0 {
		t.Fatalf("expected clean reset after recovery, got consec=%d until=%v skip=%d",
			qb.listConsecTimeouts, qb.listCooldownUntil, qb.listCooldownSkip)
	}
}
