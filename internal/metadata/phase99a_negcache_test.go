package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestPhase99A_ARMNegativeCacheSharedAndExpires(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	bgmID := "990001"
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

	m1 := NewMapper(nil)
	m1.nowFunc = func() time.Time { return now }
	m1.armEndpoints = []string{srv.URL + "/api/v1/relations/bgm/%s"}
	m1.clearARMNegCache(bgmID)
	defer m1.clearARMNegCache(bgmID)

	tmdbID, imdbID := m1.MapBangumiToExternal(context.Background(), bgmID, "Test Show", 2027)
	if tmdbID != "" || imdbID != "" {
		t.Fatalf("expected empty result, got (%q, %q)", tmdbID, imdbID)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", calls.Load())
	}

	// Second call with a brand new Mapper instance within TTL must hit negative cache
	m2 := NewMapper(nil)
	m2.nowFunc = func() time.Time { return now.Add(time.Hour) }
	m2.armEndpoints = []string{srv.URL + "/api/v1/relations/bgm/%s"}
	tmdbID, imdbID = m2.MapBangumiToExternal(context.Background(), bgmID, "Test Show", 2027)
	if tmdbID != "" || imdbID != "" {
		t.Fatalf("expected empty cached result, got (%q, %q)", tmdbID, imdbID)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected negative cache hit (1 call total), got %d", calls.Load())
	}

	// After TTL expires, upstream is queried again
	m3 := NewMapper(nil)
	m3.nowFunc = func() time.Time { return now.Add(defaultARMNegativeCacheTTL + time.Second) }
	m3.armEndpoints = []string{srv.URL + "/api/v1/relations/bgm/%s"}
	m3.MapBangumiToExternal(context.Background(), bgmID, "Test Show", 2027)
	if calls.Load() != 2 {
		t.Fatalf("expected retry after negative cache TTL (2 calls), got %d", calls.Load())
	}
}
