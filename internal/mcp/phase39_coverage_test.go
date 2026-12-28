package mcp

import (
	"math"
	"testing"
	"time"
)

func TestPhase39_MCPServerAndToolsCoverage(t *testing.T) {
	if constantTimeTokenEqual("", "abc") || constantTimeTokenEqual("abc", "") || constantTimeTokenEqual("abc", "abd") {
		t.Fatal("expected false for empty or mismatched tokens")
	}
	if !constantTimeTokenEqual("secret-token", "secret-token") {
		t.Fatal("expected true for identical tokens")
	}

	badCases := []struct {
		name string
		args map[string]interface{}
	}{
		{"nil_args", nil},
		{"missing_key", map[string]interface{}{}},
		{"nil_val", map[string]interface{}{"id": nil}},
		{"float_nan", map[string]interface{}{"id": math.NaN()}},
		{"float_inf", map[string]interface{}{"id": math.Inf(1)}},
		{"float_zero", map[string]interface{}{"id": float64(0)}},
		{"float_frac", map[string]interface{}{"id": 1.5}},
		{"float_overflow", map[string]interface{}{"id": float64(math.MaxUint32) + 10}},
		{"int_zero", map[string]interface{}{"id": 0}},
		{"int64_neg", map[string]interface{}{"id": int64(-1)}},
		{"int64_overflow", map[string]interface{}{"id": int64(math.MaxUint32) + 1}},
		{"uint_zero", map[string]interface{}{"id": uint(0)}},
		{"string_type", map[string]interface{}{"id": "123"}},
	}
	for _, tc := range badCases {
		if _, err := parseRequiredPositiveUint(tc.args, "id"); err == nil {
			t.Fatalf("case %s: expected error", tc.name)
		}
	}
	if v, err := parseRequiredPositiveUint(map[string]interface{}{"id": float64(7)}, "id"); err != nil || v != 7 {
		t.Fatalf("expected 7, got %d err=%v", v, err)
	}
	if v, err := parseRequiredPositiveUint(map[string]interface{}{"id": 8}, "id"); err != nil || v != 8 {
		t.Fatalf("expected 8, got %d err=%v", v, err)
	}
	if v, err := parseRequiredPositiveUint(map[string]interface{}{"id": int64(9)}, "id"); err != nil || v != 9 {
		t.Fatalf("expected 9, got %d err=%v", v, err)
	}
	if v, err := parseRequiredPositiveUint(map[string]interface{}{"id": uint(10)}, "id"); err != nil || v != 10 {
		t.Fatalf("expected 10, got %d err=%v", v, err)
	}

	srv := NewServer(func() string { return "test-tok" })
	srv.sessionTimeout = 0
	if got := srv.EvictStaleSessions(); got != 0 {
		t.Fatalf("expected 0 evicted when timeout<=0, got %d", got)
	}

	srv.sessionTimeout = 10 * time.Second
	now := time.Now()
	staleSess := &sseSession{id: "stale", msgChan: make(chan string, 1), done: make(chan struct{})}
	staleSess.lastActive.Store(now.Add(-time.Minute).UnixNano())
	activeSess := &sseSession{id: "active", msgChan: make(chan string, 1), done: make(chan struct{})}
	activeSess.lastActive.Store(now.UnixNano())
	srv.mu.Lock()
	srv.sessions["stale"] = staleSess
	srv.sessions["active"] = activeSess
	srv.mu.Unlock()

	if _, ok := srv.lookupActiveSession("missing"); ok {
		t.Fatal("missing session should not be active")
	}
	if _, ok := srv.lookupActiveSession("stale"); ok {
		t.Fatal("stale session should be evicted on lookup")
	}
	if got, ok := srv.lookupActiveSession("active"); !ok || got.id != "active" {
		t.Fatal("active session should be found")
	}
	staleSess2 := &sseSession{id: "stale2", msgChan: make(chan string, 1), done: make(chan struct{})}
	staleSess2.lastActive.Store(now.Add(-time.Minute).UnixNano())
	srv.mu.Lock()
	srv.sessions["stale2"] = staleSess2
	srv.mu.Unlock()
	if evicted := srv.EvictStaleSessions(); evicted != 1 {
		t.Fatalf("expected 1 evicted, got %d", evicted)
	}

	st := newStreamableSession("st-1", "2025-03-26")
	ch, unsub := st.subscribe()
	st.publish("msg-1")
	if got := <-ch; got != "msg-1" {
		t.Fatalf("expected msg-1, got %q", got)
	}
	for i := 0; i < cap(ch)+2; i++ {
		st.publish("burst")
	}
	unsub()
	st.close()
	if !st.isClosed() {
		t.Fatal("expected streamableSession closed")
	}
	st.publish("after-close")

	if _, ok := normalizeOrigin("not-a-url"); ok {
		t.Fatal("invalid origin should fail")
	}
	if got := canonicalHostPort("https", "example.invalid"); got != "example.invalid" {
		t.Fatalf("expected example.invalid:443, got %q", got)
	}
	if got := canonicalHostPort("http", "example.invalid"); got != "example.invalid" {
		t.Fatalf("expected example.invalid:80, got %q", got)
	}
	srv.Close()
}
