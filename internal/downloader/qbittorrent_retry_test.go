package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestQBittorrentList_TransientRetrySucceeds(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			n := attempts.Add(1)
			if n == 1 {
				// Close connection abruptly to trigger transient EOF/reset
				hj, ok := w.(http.Hijacker)
				if ok {
					conn, _, err := hj.Hijack()
					if err == nil {
						_ = conn.Close()
						return
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"hash":"abc123","name":"Test Anime","state":"downloading","progress":0.5}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected List retry to succeed, got %v", err)
	}
	if len(tasks) != 1 || tasks[0].Hash != "abc123" {
		t.Fatalf("unexpected tasks: %+v", tasks)
	}
	if attempts.Load() < 2 {
		t.Fatalf("expected at least 2 attempts, got %d", attempts.Load())
	}
}

func TestIsTransientQBListError(t *testing.T) {
	for _, msg := range []string{"read tcp: connection reset by peer", "EOF", "context deadline exceeded", "i/o timeout"} {
		if !isTransientQBListError(errString(msg)) {
			t.Errorf("expected %q to be transient", msg)
		}
	}
	if isTransientQBListError(errString("HTTP 403 forbidden")) {
		t.Error("expected 403 NOT to be transient")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
