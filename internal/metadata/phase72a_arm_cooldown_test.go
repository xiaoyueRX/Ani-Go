package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestMapperARMCooldownOnBadRequestAndRecovery(t *testing.T) {
	var primaryCalls atomic.Int32
	var primaryStatus atomic.Int32
	primaryStatus.Store(http.StatusBadRequest)

	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		status := int(primaryStatus.Load())
		w.WriteHeader(status)
		if status == http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"themoviedb": 209867, "imdb": "tt22248376"}`))
		}
	}))
	defer primary.Close()

	var fallbackCalls atomic.Int32
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"themoviedb": 11111, "imdb": "tt0011111"}`))
	}))
	defer fallback.Close()

	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	m := NewMapper(nil)
	m.nowFunc = func() time.Time { return now }
	m.armEndpoints = []string{
		primary.URL + "/api/v2/ids?source=bangumi&id=%s",
		fallback.URL + "/api/v1/relations/bgm/%s",
	}

	// First call: primary returns 400 -> immediately trips cooldown, falls back to secondary
	tmdbID, imdbID := m.queryARM(context.Background(), "400602")
	if tmdbID != "tv/11111" || imdbID != "tt0011111" {
		t.Fatalf("expected fallback result, got (%q, %q)", tmdbID, imdbID)
	}
	if primaryCalls.Load() != 1 || fallbackCalls.Load() != 1 {
		t.Fatalf("unexpected call counts: primary=%d fallback=%d", primaryCalls.Load(), fallbackCalls.Load())
	}

	// Second call within cooldown: primary must be skipped
	tmdbID, imdbID = m.queryARM(context.Background(), "400603")
	if tmdbID != "tv/11111" || imdbID != "tt0011111" {
		t.Fatalf("expected fallback result during cooldown, got (%q, %q)", tmdbID, imdbID)
	}
	if primaryCalls.Load() != 1 {
		t.Fatalf("expected primary to be skipped during 400 cooldown, got %d calls", primaryCalls.Load())
	}

	// Advance past cooldown and recover primary to 200
	now = now.Add(defaultARMBadReqCooldown + time.Second)
	primaryStatus.Store(http.StatusOK)
	tmdbID, imdbID = m.queryARM(context.Background(), "400604")
	if tmdbID != "tv/209867" || imdbID != "tt22248376" {
		t.Fatalf("expected recovered primary result, got (%q, %q)", tmdbID, imdbID)
	}
	if primaryCalls.Load() != 2 {
		t.Fatalf("expected primary to be retried after cooldown, got %d calls", primaryCalls.Load())
	}
}

func TestMapperARMCooldownOnConsecutiveNetworkErrors(t *testing.T) {
	var primaryCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		hj, ok := w.(http.Hijacker)
		if !ok {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		conn, _, err := hj.Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	defer primary.Close()

	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	m := NewMapper(nil)
	m.nowFunc = func() time.Time { return now }
	m.armEndpoints = []string{primary.URL + "/api/v1/relations/bgm/%s"}

	// First EOF -> fail count = 1 (not cooling down yet)
	m.queryARM(context.Background(), "1")
	// Second EOF -> fail count = 2 (trips cooldown)
	m.queryARM(context.Background(), "2")
	// Third call within cooldown -> skipped
	m.queryARM(context.Background(), "3")

	if primaryCalls.Load() != 2 {
		t.Fatalf("expected 2 calls before cooldown skip, got %d", primaryCalls.Load())
	}
}

func TestMapperARMNoMappingBadRequestDoesNotCooldown(t *testing.T) {
	var primaryCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"Validation error","code":"FST_ERR_VALIDATION","details":{"root":["Invalid type: Expected Object but received null"]},"statusCode":400,"error":"Bad Request"}`))
	}))
	defer primary.Close()

	var fallbackCalls atomic.Int32
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"themoviedb": 22222, "imdb": "tt0022222"}`))
	}))
	defer fallback.Close()

	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	m := NewMapper(nil)
	m.nowFunc = func() time.Time { return now }
	m.armEndpoints = []string{
		primary.URL + "/api/v2/ids?source=bangumi&id=%s",
		fallback.URL + "/api/v1/relations/bgm/%s",
	}

	for _, id := range []string{"400602", "400603"} {
		tmdbID, imdbID := m.queryARM(context.Background(), id)
		if tmdbID != "tv/22222" || imdbID != "tt0022222" {
			t.Fatalf("bgm=%s expected fallback result, got (%q, %q)", id, tmdbID, imdbID)
		}
	}
	if primaryCalls.Load() != 2 {
		t.Fatalf("expected primary NOT to enter 30m cooldown on validation-null 400; got %d calls", primaryCalls.Load())
	}
	if fallbackCalls.Load() != 2 {
		t.Fatalf("expected fallback to be called twice, got %d", fallbackCalls.Load())
	}
}
