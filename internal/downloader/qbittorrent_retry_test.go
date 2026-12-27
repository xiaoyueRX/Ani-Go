package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func TestQBittorrentList_LoginRetrySucceeds(t *testing.T) {
	var loginAttempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			if loginAttempts.Add(1) == 1 {
				if hj, ok := w.(http.Hijacker); ok {
					if conn, _, err := hj.Hijack(); err == nil {
						_ = conn.Close()
						return
					}
				}
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "ok-sid"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"hash":"login-ok","name":"Recovered","state":"downloading","progress":0.25}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	qb.listRetryBackoff = 10 * time.Millisecond
	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected login retry to succeed, got %v", err)
	}
	if len(tasks) != 1 || tasks[0].Hash != "login-ok" {
		t.Fatalf("unexpected tasks: %+v", tasks)
	}
	if loginAttempts.Load() != 2 {
		t.Fatalf("expected 2 login attempts, got %d", loginAttempts.Load())
	}
}

func TestQBittorrentList_DoubleFailureCarriesStageTag(t *testing.T) {
	t.Run("login_stage_double_failure", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		qb.listRetryBackoff = 10 * time.Millisecond
		_, err := qb.List(context.Background())
		if err == nil {
			t.Fatal("expected error on double login failure")
		}
		if !strings.Contains(err.Error(), "stage=login") {
			t.Fatalf("expected stage=login in error, got: %v", err)
		}
	})

	t.Run("list_stage_double_failure", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/auth/login":
				http.SetCookie(w, &http.Cookie{Name: "SID", Value: "ok-sid"})
				_, _ = w.Write([]byte("Ok."))
			case "/api/v2/torrents/info":
				if hj, ok := w.(http.Hijacker); ok {
					if conn, _, err := hj.Hijack(); err == nil {
						_ = conn.Close()
						return
					}
				}
			}
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		qb.listRetryBackoff = 10 * time.Millisecond
		_, err := qb.List(context.Background())
		if err == nil {
			t.Fatal("expected error on double list failure")
		}
		if !strings.Contains(err.Error(), "stage=list") {
			t.Fatalf("expected stage=list in error, got: %v", err)
		}
	})
}
