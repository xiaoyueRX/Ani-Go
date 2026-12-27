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

func TestBGMMirrorCooldown_FastFailsAndRecovers(t *testing.T) {
	var hitsA, hitsB atomic.Int32
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsA.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srvA.Close()

	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsB.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer srvB.Close()

	// Use custom transport to simulate deadline exceeded on first mirror pair
	now := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
	p := NewBGMTVProvider("", []string{srvA.URL, srvB.URL})
	p.nowFunc = func() time.Time { return now }
	p.cooldownDuration = 60 * time.Second
	p.mirrorFailThreshold = 1

	var failAll atomic.Bool
	failAll.Store(true)
	var transportHits atomic.Int32
	p.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			transportHits.Add(1)
			if failAll.Load() {
				return nil, context.DeadlineExceeded
			}
			return http.DefaultTransport.RoundTrip(req)
		}),
	}

	// First call fails all mirrors and enters global cooldown
	_, err := p.tryMirrors(context.Background(), "/v0/subjects/1")
	if err == nil {
		t.Fatal("expected error when all mirrors time out")
	}
	firstHits := transportHits.Load()
	if firstHits != 2 {
		t.Fatalf("expected 2 mirror attempts on first call, got %d", firstHits)
	}

	// Second call within cooldown must fast-fail with ErrBGMMirrorCooldown without touching transport
	_, err = p.tryMirrors(context.Background(), "/v0/subjects/1")
	if !errors.Is(err, ErrBGMMirrorCooldown) {
		t.Fatalf("expected ErrBGMMirrorCooldown, got %v", err)
	}
	if transportHits.Load() != firstHits {
		t.Fatalf("expected 0 transport hits during cooldown, got %d extra", transportHits.Load()-firstHits)
	}

	// Advance clock past cooldown and allow mirror B to recover
	now = now.Add(61 * time.Second)
	failAll.Store(false)
	resp, err := p.tryMirrors(context.Background(), "/v0/subjects/1")
	if err != nil {
		t.Fatalf("expected recovery after cooldown, got %v", err)
	}
	resp.Body.Close()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
