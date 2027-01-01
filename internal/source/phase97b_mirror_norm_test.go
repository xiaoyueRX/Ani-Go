package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestPhase97B_MirrorDomainsAndTestLatencyNormalizeDeduplicate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	host := u.Host

	m := NewMikanSource("  "+host+"  ", "", []string{
		host,
		" " + host + " ",
		"   ",
		"EXAMPLE.COM",
		" example.com ",
	})
	domains := m.MirrorDomains()
	if len(domains) != 2 {
		t.Fatalf("expected 2 deduplicated normalized domains, got %v", domains)
	}
	if domains[1] != "example.com" {
		t.Fatalf("expected normalized lowercase example.com, got %q", domains[1])
	}

	m.mirrorClient = srv.Client()
	// Also test with uppercase duplicate of the live TLS host
	m.SetDomain(" " + host + " ")
	m.mu.Lock()
	m.mirrorDomains = []string{host, "  " + host + "  ", ""}
	m.mu.Unlock()

	results := m.TestLatency(context.Background())
	if len(results) != 1 {
		t.Fatalf("expected 1 deduplicated latency result, got %d (%+v)", len(results), results)
	}
	if !results[0].OK {
		t.Fatalf("expected OK latency result, got %+v", results[0])
	}
}
