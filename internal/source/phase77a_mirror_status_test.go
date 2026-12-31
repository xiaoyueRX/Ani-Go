package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type hostRewriteRoundTripper struct {
	target map[string]string
	base   http.RoundTripper
}

func (rt *hostRewriteRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if dest, ok := rt.target[req.URL.Host]; ok {
		u, err := url.Parse(dest)
		if err != nil {
			return nil, err
		}
		clone.URL.Scheme = u.Scheme
		clone.URL.Host = u.Host
	}
	return rt.base.RoundTrip(clone)
}

func TestPhase77A_MikanTestLatencyChecksStatusAnd405Fallback(t *testing.T) {
	srv200 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv200.Close()

	srv500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv500.Close()

	srv405OK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv405OK.Close()

	srv405Fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv405Fail.Close()

	m := NewMikanSource("ok.test", "", []string{"err500.test", "head405ok.test", "head405fail.test"})
	m.mirrorClient = &http.Client{
		Transport: &hostRewriteRoundTripper{
			base: http.DefaultTransport,
			target: map[string]string{
				"ok.test":          srv200.URL,
				"err500.test":      srv500.URL,
				"head405ok.test":   srv405OK.URL,
				"head405fail.test": srv405Fail.URL,
			},
		},
	}

	results := m.TestLatency(context.Background())
	got := make(map[string]bool, len(results))
	for _, r := range results {
		got[strings.ToLower(r.Domain)] = r.OK
	}

	if !got["ok.test"] {
		t.Fatalf("expected ok.test to be ok=true, got %+v", results)
	}
	if got["err500.test"] {
		t.Fatalf("expected err500.test (HTTP 500) to be ok=false, got %+v", results)
	}
	if !got["head405ok.test"] {
		t.Fatalf("expected head405ok.test (HEAD 405 -> GET 200) to be ok=true, got %+v", results)
	}
	if got["head405fail.test"] {
		t.Fatalf("expected head405fail.test (HEAD 405 -> GET 502) to be ok=false, got %+v", results)
	}
}
