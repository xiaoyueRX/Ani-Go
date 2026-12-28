package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPhase30_CacheLowHitRateSanitizedAlert(t *testing.T) {
	origNow := cacheLowHitNow
	origLogf := cacheLowHitLogf
	t.Cleanup(func() {
		cacheLowHitNow = origNow
		cacheLowHitLogf = origLogf
		cacheLowHitMu.Lock()
		cacheLowHitLastLog = map[string]time.Time{}
		cacheLowHitMu.Unlock()
	})

	cacheLowHitMu.Lock()
	cacheLowHitLastLog = map[string]time.Time{}
	cacheLowHitMu.Unlock()

	cur := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	cacheLowHitNow = func() time.Time { return cur }

	var logs []string
	cacheLowHitLogf = func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	}

	// Cold start (< 20 samples) -> must NOT alert even at 0%
	if maybeLogLowCacheHitRate("image_proxy", CacheLayerStats{Hits: 0, Misses: 19, HitRate: 0}) {
		t.Fatalf("cold start should not trigger low hit alert")
	}
	// Healthy (>= 35%) -> must NOT alert
	if maybeLogLowCacheHitRate("image_proxy", CacheLayerStats{Hits: 7, Misses: 13, HitRate: 35.0}) {
		t.Fatalf("hit_rate=35.0 should not trigger low hit alert")
	}

	// Low hit (>= 20 samples && < 35%) -> alerts once
	if !maybeLogLowCacheHitRate("image_proxy", CacheLayerStats{Hits: 5, Misses: 20, Errors: 2, HitRate: 20.0}) {
		t.Fatalf("expected low hit alert to fire")
	}
	if len(logs) != 1 {
		t.Fatalf("expected 1 log entry, got %d", len(logs))
	}
	entry := logs[0]
	for _, want := range []string{"layer=image_proxy", "hit_rate=20.0%", "hits=5", "misses=20", "errors=2"} {
		if !strings.Contains(entry, want) {
			t.Errorf("log entry missing %q: %s", want, entry)
		}
	}
	for _, forbidden := range []string{"http://", "https://", "token=", "password", "/srv/"} {
		if strings.Contains(strings.ToLower(entry), forbidden) {
			t.Errorf("log entry leaked sensitive token %q: %s", forbidden, entry)
		}
	}

	// Second call within 30m -> rate-limited
	cur = cur.Add(15 * time.Minute)
	if maybeLogLowCacheHitRate("image_proxy", CacheLayerStats{Hits: 5, Misses: 25, HitRate: 16.7}) {
		t.Fatalf("expected rate-limited suppression within 30m")
	}

	// Different layer fires independently
	if !maybeLogLowCacheHitRate("schedule", CacheLayerStats{Hits: 2, Misses: 20, HitRate: 9.1}) {
		t.Fatalf("different layer should alert independently")
	}

	// After 30m -> image_proxy can alert again
	cur = cur.Add(16 * time.Minute)
	if !maybeLogLowCacheHitRate("image_proxy", CacheLayerStats{Hits: 5, Misses: 30, HitRate: 14.3}) {
		t.Fatalf("expected alert after 30m cooldown")
	}
	if len(logs) != 3 {
		t.Fatalf("expected 3 total log entries, got %d", len(logs))
	}
}
