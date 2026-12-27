package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestBGMTV_UnauthorizedAndAnonymousFallback(t *testing.T) {
	t.Run("no_anonymous_fallback_returns_ErrBGMUnauthorized", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		p := NewBGMTVProvider("bad-token", []string{srv.URL})
		_, err := p.tryMirrorsRequest(context.Background(), http.MethodGet, "/v0/me", nil)
		if !errors.Is(err, ErrBGMUnauthorized) {
			t.Fatalf("expected ErrBGMUnauthorized, got %v", err)
		}
	})

	t.Run("anonymous_fallback_succeeds_after_401", func(t *testing.T) {
		var sawAuth, sawAnon atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				sawAuth.Add(1)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			sawAnon.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":42,"name":"Demo"}`))
		}))
		defer srv.Close()

		p := NewBGMTVProvider("expired-token", []string{srv.URL})
		resp, err := p.tryMirrors(context.Background(), "/v0/subjects/42")
		if err != nil {
			t.Fatalf("expected anonymous fallback to succeed, got %v", err)
		}
		resp.Body.Close()
		if sawAuth.Load() != 1 || sawAnon.Load() != 1 {
			t.Fatalf("expected 1 auth + 1 anon request, got auth=%d anon=%d", sawAuth.Load(), sawAnon.Load())
		}
	})
}

func TestBGMTV_MirrorFallbackAndRateLimitDegradation(t *testing.T) {
	t.Run("mirror_fallback_from_500_to_ok", func(t *testing.T) {
		var hitsA, hitsB atomic.Int32
		srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hitsA.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srvA.Close()

		srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hitsB.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":7}`))
		}))
		defer srvB.Close()

		p := NewBGMTVProvider("", []string{srvA.URL, srvB.URL})
		resp, err := p.tryMirrors(context.Background(), "/v0/subjects/7")
		if err != nil {
			t.Fatalf("expected fallback to srvB, got %v", err)
		}
		resp.Body.Close()
		if hitsA.Load() != 1 || hitsB.Load() != 1 {
			t.Fatalf("expected hitsA=1 hitsB=1, got A=%d B=%d", hitsA.Load(), hitsB.Load())
		}
	})

	t.Run("rate_limit_429_degrades_gracefully", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()

		p := NewBGMTVProvider("", []string{srv.URL})
		_, err := p.tryMirrors(context.Background(), "/v0/subjects/9")
		if err == nil {
			t.Fatal("expected error on 429 rate limit")
		}
		if errors.Is(err, ErrBGMUnauthorized) {
			t.Fatalf("429 should not be classified as ErrBGMUnauthorized: %v", err)
		}
	})

	t.Run("empty_response_on_search_returns_error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			// empty body
		}))
		defer srv.Close()

		p := NewBGMTVProvider("", []string{srv.URL})
		items, err := p.SearchAnime(context.Background(), "空响应测试")
		if err == nil {
			t.Fatalf("expected decode error on empty body, got items=%+v", items)
		}
	})

	t.Run("cooldown_recovery_via_reset", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":1}`))
		}))
		defer srv.Close()

		now := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
		p := NewBGMTVProvider("", []string{srv.URL})
		p.nowFunc = func() time.Time { return now }
		p.cooldownDuration = 60 * time.Second
		p.allMirrorsCooldownUntil = now.Add(60 * time.Second)

		if _, err := p.tryMirrors(context.Background(), "/v0/subjects/1"); !errors.Is(err, ErrBGMMirrorCooldown) {
			t.Fatalf("expected ErrBGMMirrorCooldown, got %v", err)
		}
		p.ResetMirrorCooldown()
		resp, err := p.tryMirrors(context.Background(), "/v0/subjects/1")
		if err != nil {
			t.Fatalf("expected immediate recovery after ResetMirrorCooldown, got %v", err)
		}
		resp.Body.Close()
	})
}

func TestTMDB_IDAndFranchiseBoundaryCases(t *testing.T) {
	t.Run("ParseTMDBID_and_NormalizeTMDBID", func(t *testing.T) {
		cases := []struct {
			raw      string
			wantType string
			wantID   string
			wantNorm string
		}{
			{"", "", "", ""},
			{"   ", "", "", ""},
			{"12345", "tv", "12345", "tv/12345"},
			{"tv/9527", "tv", "9527", "tv/9527"},
			{"movie/550", "movie", "550", "movie/550"},
			{"MOVIE/129", "movie", "129", "movie/129"},
			{"tv/60625", "tv", "60625", "tv/60625"},
			{"movie/123456", "movie", "123456", "movie/123456"},
		}
		for _, tc := range cases {
			gotType, gotID := ParseTMDBID(tc.raw)
			gotNorm := NormalizeTMDBID(tc.raw)
			if gotType != tc.wantType || gotID != tc.wantID || gotNorm != tc.wantNorm {
				t.Errorf("raw=%q: got (%q, %q, %q), want (%q, %q, %q)",
					tc.raw, gotType, gotID, gotNorm, tc.wantType, tc.wantID, tc.wantNorm)
			}
		}
	})

	t.Run("CleanCollectionName", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{"", ""},
			{"   ", ""},
			{"进击的巨人 系列", "进击的巨人"},
			{"Fate/stay night Collection", "Fate/stay night"},
			{"福音战士（合集）", "福音战士"},
			{"某科学（系列）", "某科学"},
			{"Collection", "Collection"},
			{"葬送的芙莉莲", "葬送的芙莉莲"},
		}
		for _, tc := range cases {
			if got := CleanCollectionName(tc.in); got != tc.want {
				t.Errorf("CleanCollectionName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})

	t.Run("ExtractFranchiseTitle", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{"", ""},
			{"   ", ""},
			{"进击的巨人 最终季 完结篇 后篇", "进击的巨人"},
			{"鬼灭之刃 第二季", "鬼灭之刃"},
			{"剧场版 咒术回战 0", "咒术回战 0"},
			{"剧场版", "剧场版"},
			{"Re:Zero Season 3 Part 2", "Re:Zero"},
			{"葬送的芙莉莲", "葬送的芙莉莲"},
			{"某番剧 合集", "某番剧"},
		}
		for _, tc := range cases {
			if got := ExtractFranchiseTitle(tc.in); got != tc.want {
				t.Errorf("ExtractFranchiseTitle(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})
}
