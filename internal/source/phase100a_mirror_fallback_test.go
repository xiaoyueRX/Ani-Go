package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase100A_MikanTestLatencyFallbackOn405_501_403(t *testing.T) {
	makeSrv := func(headStatus, getStatus int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				w.WriteHeader(headStatus)
				return
			}
			w.WriteHeader(getStatus)
		}))
	}

	srv405 := makeSrv(http.StatusMethodNotAllowed, http.StatusOK)
	defer srv405.Close()
	srv501 := makeSrv(http.StatusNotImplemented, http.StatusOK)
	defer srv501.Close()
	srv403OK := makeSrv(http.StatusForbidden, http.StatusOK)
	defer srv403OK.Close()
	srv403Fail := makeSrv(http.StatusForbidden, http.StatusForbidden)
	defer srv403Fail.Close()

	m := NewMikanSource("head405.test", "", []string{"head501.test", "head403ok.test", "head403fail.test"})
	m.mirrorClient = &http.Client{
		Transport: &hostRewriteRoundTripper{
			base: http.DefaultTransport,
			target: map[string]string{
				"head405.test":     srv405.URL,
				"head501.test":     srv501.URL,
				"head403ok.test":   srv403OK.URL,
				"head403fail.test": srv403Fail.URL,
			},
		},
	}

	results := m.TestLatency(context.Background())
	got := make(map[string]bool, len(results))
	for _, r := range results {
		got[strings.ToLower(r.Domain)] = r.OK
	}

	for _, wantOK := range []string{"head405.test", "head501.test", "head403ok.test"} {
		if !got[wantOK] {
			t.Fatalf("expected %s to fall back to GET and succeed, got %+v", wantOK, results)
		}
	}
	if got["head403fail.test"] {
		t.Fatalf("expected head403fail.test (HEAD 403 -> GET 403) to be ok=false, got %+v", results)
	}
}
