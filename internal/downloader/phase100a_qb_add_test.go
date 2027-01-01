package downloader

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPhase100A_QBAddRejects200FailsBody(t *testing.T) {
	for _, body := range []string{"Fails.", "  fails. \n"} {
		t.Run(strings.TrimSpace(body), func(t *testing.T) {
			var addCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v2/torrents/add" {
					addCalls.Add(1)
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(body))
					return
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("Ok."))
			}))
			defer srv.Close()

			var logBuf bytes.Buffer
			prevWriter := log.Writer()
			log.SetOutput(&logBuf)
			defer log.SetOutput(prevWriter)

			qb := NewQBittorrent(srv.URL, "u", "p", "ani-go")
			qb.loggedIn = true
			qb.lastLogin = time.Now()

			err := qb.addWithRetry(context.Background(), core.TorrentItem{
				Title:     "Test Show 01",
				MagnetURL: "magnet:?xt=urn:btih:0123456789abcdef",
			}, "", 0)
			if err == nil {
				t.Fatalf("expected error for HTTP 200 body %q, got nil", body)
			}
			if !strings.Contains(strings.ToLower(err.Error()), "fails.") {
				t.Fatalf("expected error message to mention Fails., got: %v", err)
			}
			if strings.Contains(logBuf.String(), "已添加下载") {
				t.Fatalf("must not log success on Fails. body, logs=%s", logBuf.String())
			}
			if addCalls.Load() != 1 {
				t.Fatalf("expected single attempt without retry, got %d", addCalls.Load())
			}
		})
	}
}

func TestPhase100A_QBAddDoesNotRetryNonTransient4xx(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusUnsupportedMediaType} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var addCalls atomic.Int32
			var loginCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v2/auth/login" {
					loginCalls.Add(1)
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("Ok."))
					return
				}
				if r.URL.Path == "/api/v2/torrents/add" {
					addCalls.Add(1)
					w.WriteHeader(code)
					_, _ = w.Write([]byte("bad torrent payload"))
					return
				}
				w.WriteHeader(http.StatusNotFound)
			}))
			defer srv.Close()

			qb := NewQBittorrent(srv.URL, "u", "p", "ani-go")
			qb.loggedIn = true
			qb.lastLogin = time.Now()

			err := qb.addWithRetry(context.Background(), core.TorrentItem{
				Title:     "Bad Torrent",
				MagnetURL: "magnet:?xt=urn:btih:bad",
			}, "", 0)
			if err == nil {
				t.Fatalf("expected error for HTTP %d, got nil", code)
			}
			if addCalls.Load() != 1 {
				t.Fatalf("expected HTTP %d not to retry, got %d calls", code, addCalls.Load())
			}
			if loginCalls.Load() != 0 {
				t.Fatalf("expected no re-login on HTTP %d, got %d login calls", code, loginCalls.Load())
			}
		})
	}
}

func TestPhase100A_QBAdd200OkSucceeds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/torrents/add" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "u", "p", "ani-go")
	qb.loggedIn = true
	qb.lastLogin = time.Now()

	if err := qb.addWithRetry(context.Background(), core.TorrentItem{
		Title:     "Valid Show 01",
		MagnetURL: "magnet:?xt=urn:btih:valid",
	}, "", 0); err != nil {
		t.Fatalf("expected HTTP 200 Ok. to succeed, got %v", err)
	}
}
