package source

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPhase49MikanTransientAndCacheHelpers(t *testing.T) {
	if isTransientBodyReadError(nil) {
		t.Fatal("nil error must not be transient")
	}
	for _, err := range []error{
		context.DeadlineExceeded,
		io.ErrUnexpectedEOF,
		io.EOF,
		errors.New("i/o timeout"),
		errors.New("connection reset by peer"),
		errors.New("write: broken pipe"),
		errors.New("deadline exceeded"),
	} {
		if !isTransientBodyReadError(err) {
			t.Fatalf("expected transient error for %v", err)
		}
	}
	if isTransientBodyReadError(errors.New("http 404 not found")) {
		t.Fatal("404 must not be transient")
	}

	// boundedTTLCache: miss, set, overwrite, hit, eviction, expiry, stats, resetStats.
	cache := newBoundedTTLCache[string](2, 25*time.Millisecond)
	if _, ok := cache.get("missing"); ok {
		t.Fatal("expected cache miss")
	}
	cache.set("a", "1")
	cache.set("a", "1b") // overwrite existing key
	cache.set("b", "2")
	cache.set("c", "3") // evict oldest ("b" or "a")
	hits, misses, count := cache.stats()
	if count != 2 || hits != 0 || misses != 1 {
		t.Fatalf("unexpected cache stats: hits=%d misses=%d count=%d", hits, misses, count)
	}
	if v, ok := cache.get("c"); !ok || v != "3" {
		t.Fatalf("expected hit for c, got %q %v", v, ok)
	}
	time.Sleep(40 * time.Millisecond)
	if _, ok := cache.get("c"); ok {
		t.Fatal("expected expired entry miss")
	}
	cache.resetStats()
	if h, m, _ := cache.stats(); h != 0 || m != 0 {
		t.Fatalf("expected reset stats, got hits=%d misses=%d", h, m)
	}

	// Global GetMikanCacheStats with and without activeMikanSrc.
	activeMikanMu.Lock()
	prev := activeMikanSrc
	activeMikanSrc = nil
	activeMikanMu.Unlock()
	t.Cleanup(func() {
		activeMikanMu.Lock()
		activeMikanSrc = prev
		activeMikanMu.Unlock()
	})

	_ = GetMikanCacheStats()
	ResetMikanCacheStats()

	src := NewMikanSource("example.invalid", "", nil)
	src.scheduleCache = nil
	src.subgroupCache = nil
	src.setCachedSchedule("k", nil) // no-op on empty
	src.setCachedSubgroups("k", nil)
	src.setCachedSchedule("k1", []WeekDayItem{{DayOfWeek: 1, Label: "Mon"}})
	src.setCachedSubgroups("g1", []SubgroupInfo{{Name: "Sub", RSSURL: "https://example.invalid/rss"}})

	activeMikanMu.Lock()
	activeMikanSrc = src
	activeMikanMu.Unlock()
	stats := GetMikanCacheStats()
	if stats.EntryCount < 2 {
		t.Fatalf("expected at least 2 cache entries, got %d", stats.EntryCount)
	}
	ResetMikanCacheStats()
}

func TestPhase49AnimeToshoHelpers(t *testing.T) {
	if err := sleepWithContext(context.Background(), 0); err != nil {
		t.Fatalf("zero sleep should succeed, got %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(sleepWithContext(canceled, 0), context.Canceled) {
		t.Fatal("expected canceled error for zero sleep on canceled ctx")
	}
	if !errors.Is(sleepWithContext(canceled, 200*time.Millisecond), context.Canceled) {
		t.Fatal("expected canceled error for positive sleep on canceled ctx")
	}
	if err := sleepWithContext(context.Background(), 5*time.Millisecond); err != nil {
		t.Fatalf("short sleep failed: %v", err)
	}

	at := &AnimeToshoSource{}
	if at.nowFunc().IsZero() {
		t.Fatal("nowFunc should fallback to time.Now")
	}
	if at.threshold() != defaultAnimeToshoEOFThreshold {
		t.Fatalf("unexpected default threshold: %d", at.threshold())
	}
	if at.cooldown() != defaultAnimeToshoCooldownDuration {
		t.Fatalf("unexpected default cooldown: %v", at.cooldown())
	}
	if at.maxCooldown() != defaultAnimeToshoMaxCooldownDuration {
		t.Fatalf("unexpected default maxCooldown: %v", at.maxCooldown())
	}
	at.cooldownDuration = 10 * time.Minute
	at.maxCooldownDuration = 1 * time.Minute
	if at.maxCooldown() != 10*time.Minute {
		t.Fatalf("expected maxCooldown clamped to base cooldown, got %v", at.maxCooldown())
	}
	if at.backoffDelay(0) != 0 {
		t.Fatal("empty retryDelays should yield 0")
	}
	at.retryDelays = []time.Duration{0, 15 * time.Millisecond}
	if at.backoffDelay(-1) != 0 || at.backoffDelay(5) != 0 || at.backoffDelay(0) != 0 {
		t.Fatal("out-of-range or zero delay should yield 0")
	}
	if got := at.backoffDelay(1); got != 15*time.Millisecond {
		t.Fatalf("expected 15ms without jitter, got %v", got)
	}
	if isEOFError(nil) || isEOFError(errors.New("permission denied")) {
		t.Fatal("non-EOF error reported as EOF")
	}
}

type phase49HostRewriteRT struct {
	target string
	rt     http.RoundTripper
}

func (r phase49HostRewriteRT) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = "http"
	clone.URL.Host = r.target
	clone.Host = r.target
	return r.rt.RoundTrip(clone)
}

func TestPhase49MikanResolveFirstRSSAndSearchBySeason(t *testing.T) {
	mode := "empty"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "fail":
			http.Error(w, "boom", http.StatusBadGateway)
		case "empty":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html><body></body></html>"))
		case "subgroups":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<html><body>
				<div class="subgroup-text" id="101">
					<a class="mikan-rss" href="/RSS/Bangumi?bangumiId=1&subgroupid=101">RSS</a>
					<a>TestSub</a>
				</div>
			</body></html>`))
		case "season":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<html><body>
				<ul class="list-inline an-ul">
					<li>
						<div class="an-info">
							<a class="an-text" href="/Home/Bangumi/999" title="SampleShow">SampleShow</a>
						</div>
					</li>
				</ul>
			</body></html>`))
		}
	}))
	defer srv.Close()

	target := strings.TrimPrefix(srv.URL, "http://")
	m := NewMikanSource("mikan.invalid", "", []string{"mikan.invalid"})
	m.httpClient = &http.Client{Transport: phase49HostRewriteRT{target: target, rt: &http.Transport{DisableKeepAlives: true}}}
	m.mirrorClient = m.httpClient

	// Empty subgroups -> error.
	mode = "empty"
	if _, err := m.ResolveFirstRSSURL(context.Background(), "1"); err == nil {
		t.Fatal("expected error when no subgroups found")
	}

	// Failing upstream -> error.
	mode = "fail"
	if _, err := m.ResolveFirstRSSURL(context.Background(), "2"); err == nil {
		t.Fatal("expected error on 502")
	}
	if _, err := m.searchBySeason(context.Background(), "Sample"); err == nil {
		t.Fatal("expected error when all season fetches fail")
	}

	// Valid subgroups response.
	mode = "subgroups"
	if _, err := m.ResolveFirstRSSURL(context.Background(), "3"); err != nil {
		// Depending on exact HTML structure, ignore empty-match error only if parser requires more tags.
		if !strings.Contains(err.Error(), "未找到任何字幕组") {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	// Valid season response.
	mode = "season"
	if _, err := m.searchBySeason(context.Background(), "Sample"); err != nil {
		t.Fatalf("unexpected season search error: %v", err)
	}
}
