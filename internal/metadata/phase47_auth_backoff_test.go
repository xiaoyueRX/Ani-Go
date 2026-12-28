package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPhase47_BGMAuthCooldownExponentialBackoffAndReset(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	p := NewBGMTVProvider("bad-token-1", []string{srv.URL})
	p.nowFunc = func() time.Time { return now }

	// Step 1: first 401 -> 5m cooldown
	if _, err := p.tryMirrorsRequest(context.Background(), http.MethodGet, "/v0/me", nil); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized, got %v", err)
	}
	active, remain, _ := p.AuthCooldownStatus()
	if !active || remain != 5*time.Minute {
		t.Fatalf("expected 5m cooldown on 1st 401, got active=%v remain=%v", active, remain)
	}

	// Step 2: advance past 5m, same token 401 -> 15m cooldown
	now = now.Add(5*time.Minute + time.Second)
	if _, err := p.tryMirrorsRequest(context.Background(), http.MethodGet, "/v0/me", nil); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized, got %v", err)
	}
	active, remain, _ = p.AuthCooldownStatus()
	if !active || remain != 15*time.Minute {
		t.Fatalf("expected 15m cooldown on 2nd 401, got active=%v remain=%v", active, remain)
	}

	// Step 3: advance past 15m, same token 401 -> 30m cooldown (cap)
	now = now.Add(15*time.Minute + time.Second)
	if _, err := p.tryMirrorsRequest(context.Background(), http.MethodGet, "/v0/me", nil); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized, got %v", err)
	}
	active, remain, _ = p.AuthCooldownStatus()
	if !active || remain != 30*time.Minute {
		t.Fatalf("expected 30m cooldown on 3rd 401, got active=%v remain=%v", active, remain)
	}

	// Step 4: advance past 30m, same token 401 -> still capped at 30m
	now = now.Add(30*time.Minute + time.Second)
	if _, err := p.tryMirrorsRequest(context.Background(), http.MethodGet, "/v0/me", nil); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized, got %v", err)
	}
	active, remain, _ = p.AuthCooldownStatus()
	if !active || remain != 30*time.Minute {
		t.Fatalf("expected cooldown capped at 30m on 4th 401, got active=%v remain=%v", active, remain)
	}

	// Step 5: rotating token resets backoff step back to 5m
	p.SetUserToken("bad-token-2")
	active, _, _ = p.AuthCooldownStatus()
	if active {
		t.Fatal("expected cooldown cleared after SetUserToken change")
	}
	if _, err := p.tryMirrorsRequest(context.Background(), http.MethodGet, "/v0/me", nil); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized for rotated bad token, got %v", err)
	}
	active, remain, _ = p.AuthCooldownStatus()
	if !active || remain != 5*time.Minute {
		t.Fatalf("expected backoff reset to 5m after token rotation, got active=%v remain=%v", active, remain)
	}
}
