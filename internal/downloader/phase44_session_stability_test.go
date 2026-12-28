package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPhase44_AddWithRetry_Transient500DoesNotInvalidateSession(t *testing.T) {
	var logins atomic.Int32
	var adds atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			logins.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/add":
			if adds.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("transient error"))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "ani-go")
	err := qb.Add(context.Background(), core.TorrentItem{
		Title:     "Test Show - 01",
		MagnetURL: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
	}, "")
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if got := logins.Load(); got != 1 {
		t.Fatalf("expected 500 not to force session rebuild (1 login), got %d", got)
	}
	if got := adds.Load(); got != 2 {
		t.Fatalf("expected 2 add attempts, got %d", got)
	}
}
