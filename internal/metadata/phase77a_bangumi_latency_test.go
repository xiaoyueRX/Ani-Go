package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPhase77A_BGMLatencyProbesConcurrently(t *testing.T) {
	makeSlowServer := func(delay time.Duration, status int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(delay):
				w.WriteHeader(status)
			case <-r.Context().Done():
			}
		}))
	}

	s1 := makeSlowServer(200*time.Millisecond, http.StatusOK)
	defer s1.Close()
	s2 := makeSlowServer(200*time.Millisecond, http.StatusOK)
	defer s2.Close()
	s3 := makeSlowServer(200*time.Millisecond, http.StatusInternalServerError)
	defer s3.Close()

	p := NewBGMTVProvider("", []string{s1.URL, s2.URL, s3.URL})
	start := time.Now()
	results := p.TestLatency(context.Background())
	elapsed := time.Since(start)

	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	// 并发探测 3 个各耗时 200ms 的镜像，总耗时应远小于串行的 600ms
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected concurrent probes to finish well under 500ms, took %v", elapsed)
	}
	if !results[0].OK || !results[1].OK || results[2].OK {
		t.Fatalf("unexpected mirror OK flags: %+v", results)
	}
}

func TestPhase77A_BGMLatencyRespectsContextTimeout(t *testing.T) {
	s1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer s1.Close()

	p := NewBGMTVProvider("", []string{s1.URL})
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	start := time.Now()
	results := p.TestLatency(ctx)
	elapsed := time.Since(start)

	if len(results) != 1 || results[0].OK {
		t.Fatalf("expected timed out probe to report ok=false, got %+v", results)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("expected context timeout to abort promptly, took %v", elapsed)
	}
}
