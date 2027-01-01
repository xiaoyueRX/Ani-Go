package downloader

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type phase97aEOFRoundTripper struct {
	calls atomic.Int32
	base  http.RoundTripper
}

func (rt *phase97aEOFRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	n := rt.calls.Add(1)
	if n == 1 && req.URL.Path == "/api/v2/app/version" {
		return nil, io.EOF
	}
	return rt.base.RoundTrip(req)
}

func TestPhase97A_NewQBittorrentUsesHTTP1ShortIdlePool(t *testing.T) {
	qb := NewQBittorrent("http://127.0.0.1:8080", "u", "p", "ani-go")
	if qb.httpClient == nil {
		t.Fatal("expected httpClient to be initialized")
	}
	if qb.httpClient.Jar == nil {
		t.Fatal("expected independent cookiejar")
	}
	tr, ok := qb.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", qb.httpClient.Transport)
	}
	if tr.ForceAttemptHTTP2 {
		t.Fatal("expected ForceAttemptHTTP2=false for qBittorrent")
	}
	if tr.IdleConnTimeout != 15*time.Second {
		t.Fatalf("expected IdleConnTimeout=15s, got %s", tr.IdleConnTimeout)
	}
}

func TestPhase97A_DoWithSessionRetriesTransientEOF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("v4.6.5"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "u", "p", "ani-go")
	// 预先标记已登录，让首个业务请求触发 EOF
	qb.loggedIn = true
	qb.lastLogin = time.Now()
	rt := &phase97aEOFRoundTripper{base: http.DefaultTransport}
	qb.httpClient.Transport = rt

	ver, err := qb.GetAppVersion(context.Background())
	if err != nil {
		t.Fatalf("expected transient EOF retry to succeed, got err: %v", err)
	}
	if ver != "v4.6.5" {
		t.Fatalf("expected version v4.6.5, got %q", ver)
	}
	if rt.calls.Load() < 2 {
		t.Fatalf("expected at least 2 transport calls (EOF + retry), got %d", rt.calls.Load())
	}
}

func TestPhase97A_RedactQBTransportError(t *testing.T) {
	raw := errors.New("Get \"http://admin:s3cr3t@10.0.0.9:8080/api/v2/torrents/info?sid=abc123\": read tcp 172.18.0.5:49152->10.0.0.9:8080: read: connection reset by peer")
	got := redactQBTransportError(raw)
	if strings.Contains(got, "172.18.0.5:49152->10.0.0.9:8080") {
		t.Fatalf("expected TCP IP tuple redacted, got %q", got)
	}
	if !strings.Contains(got, "<redacted-conn>") {
		t.Fatalf("expected <redacted-conn> placeholder, got %q", got)
	}
	if strings.Contains(got, "s3cr3t") || strings.Contains(got, "abc123") {
		t.Fatalf("expected credentials/sid redacted, got %q", got)
	}
}

func TestPhase97A_InspectQBHealthTimeoutDegraded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.5"))
		case "/api/v2/transfer/info":
			_, _ = w.Write([]byte(`{"connection_status":"connected","dht_nodes":42,"dl_info_speed":0,"up_info_speed":0}`))
		case "/api/v2/torrents/info":
			time.Sleep(250 * time.Millisecond)
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "u", "p", "ani-go")
	qb.listAttemptTimeout = 50 * time.Millisecond
	qb.listRetryBackoff = 10 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	report := InspectQBHealth(ctx, qb, "")
	if !report.ListDegraded {
		t.Fatalf("expected ListDegraded=true on timeout, got %+v", report)
	}
	if len(report.Warnings) == 0 {
		t.Fatal("expected timeout degraded warning")
	}
	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "超时") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected timeout warning message, got %v", report.Warnings)
	}
}
