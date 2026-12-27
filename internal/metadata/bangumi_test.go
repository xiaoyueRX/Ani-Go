package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestBGMAuthCooldown_SuppressesAndAutoResets(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		auth := r.Header.Get("Authorization")
		if auth == "Bearer bad-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if auth == "Bearer good-token" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":1,"username":"tester","nickname":"Tester"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 28, 5, 0, 0, 0, time.UTC)
	p := NewBGMTVProvider("bad-token", []string{srv.URL})
	p.nowFunc = func() time.Time { return now }
	p.authCooldownDuration = 2 * time.Minute

	// First authenticated request fails with 401 and arms cooldown.
	if _, _, err := p.ValidateToken(context.Background()); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized on first call, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit, got %d", hits.Load())
	}

	// Second call during cooldown must short-circuit with 0 extra HTTP hits.
	if _, _, err := p.ValidateToken(context.Background()); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized during cooldown, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected cooldown to suppress duplicate 401 HTTP hit, got %d", hits.Load())
	}

	// Changing token automatically resets cooldown and immediately succeeds.
	p.SetUserToken("good-token")
	profile, status, err := p.ValidateToken(context.Background())
	if err != nil {
		t.Fatalf("expected success after token change, got %v", err)
	}
	if status != http.StatusOK || profile.Username != "tester" {
		t.Fatalf("unexpected profile/status: %+v status=%d", profile, status)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 total HTTP hits after token reset, got %d", hits.Load())
	}

	// Trigger cooldown again and verify recovery after cooldown window expires.
	p.SetUserToken("bad-token")
	if _, err := p.GetCollections(context.Background(), "tester"); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized on GetCollections, got %v", err)
	}
	hitsAfterFail := hits.Load()
	if _, err := p.GetCollections(context.Background(), "tester"); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected cooldown ErrBGMUnauthorized on GetCollections, got %v", err)
	}
	if hits.Load() != hitsAfterFail {
		t.Fatalf("expected 0 extra hits on GetCollections during cooldown, got %d", hits.Load()-hitsAfterFail)
	}

	now = now.Add(2*time.Minute + time.Second)
	if _, err := p.GetCollections(context.Background(), "tester"); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized after cooldown expiry re-probe, got %v", err)
	}
	if hits.Load() != hitsAfterFail+1 {
		t.Fatalf("expected 1 re-probe hit after cooldown expiry, got %d", hits.Load()-hitsAfterFail)
	}
}

func TestBGMAnonymousFallback_PreservedOnPublicGet(t *testing.T) {
	var authHits, anonHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			authHits.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		anonHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":99,"name":"Public Show","name_cn":"公开番剧"}`))
	}))
	defer srv.Close()

	p := NewBGMTVProvider("expired-token", []string{srv.URL})
	anime, err := p.GetAnime(context.Background(), "99")
	if err != nil {
		t.Fatalf("expected public GET anonymous fallback to succeed, got %v", err)
	}
	if anime.ID != "99" || anime.TitleCN != "公开番剧" {
		t.Fatalf("unexpected anime: %+v", anime)
	}
	if authHits.Load() < 1 || anonHits.Load() < 1 {
		t.Fatalf("expected both auth and anon hits, got auth=%d anon=%d", authHits.Load(), anonHits.Load())
	}
}

func TestBGMMirrorFallback500_AndEpisodesPagination(t *testing.T) {
	var hits500, hitsOK atomic.Int32
	srv500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits500.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv500.Close()

	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsOK.Add(1)
		offset := r.URL.Query().Get("offset")
		w.Header().Set("Content-Type", "application/json")
		if offset == "0" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 101,
				"data": []map[string]any{
					{"id": 1, "ep": 1, "name": "Ep 1", "name_cn": "第1集", "airdate": "2026-01-01"},
				},
			})
			return
		}
		if offset == "100" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 101,
				"data": []map[string]any{
					{"id": 2, "ep": 101, "name": "Ep 101", "name_cn": "第101集", "airdate": "2026-02-01"},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total": 101, "data": []any{}})
	}))
	defer srvOK.Close()

	p := NewBGMTVProvider("", []string{srv500.URL, srvOK.URL})
	eps, err := p.GetEpisodes(context.Background(), "123", 1)
	if err != nil {
		t.Fatalf("expected episodes pagination to succeed via fallback mirror, got %v", err)
	}
	if len(eps) != 2 || eps[0].Number != 1 || eps[1].Number != 101 {
		t.Fatalf("unexpected episodes: %+v", eps)
	}
	if hits500.Load() != 1 {
		t.Fatalf("expected primary 500 mirror hit once before switching active mirror, got %d", hits500.Load())
	}
	if hitsOK.Load() != 2 {
		t.Fatalf("expected 2 paginated hits on healthy mirror, got %d", hitsOK.Load())
	}
}
