package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newMockQBForHashLookup(t *testing.T, items []qbTorrentInfo, category string) *QBittorrent {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(items)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return NewQBittorrent(srv.URL, "admin", "pass", category)
}

func TestGetTorrentHashByURL_IgnoresUnrelatedAndReturnsError(t *testing.T) {
	qb := newMockQBForHashLookup(t, []qbTorrentInfo{
		{Hash: "unrelated-1", Name: "movie.mkv", Tags: "movies,pt", Category: "movies", AddedOn: 1700000100},
		{Hash: "unrelated-2", Name: "iso.img", Tags: "linux", Category: "iso", AddedOn: 1700000200},
	}, "ani-go")

	hash, err := qb.GetTorrentHashByURL(context.Background(), "https://example.com/a.torrent")
	if err == nil {
		t.Fatalf("expected error when no ani-go torrent matches, got hash=%q", hash)
	}
	if !strings.Contains(err.Error(), "未找到匹配的 ani-go 种子") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestGetTorrentHashByURL_PicksNewestByAddedAtAndCategory(t *testing.T) {
	qb := newMockQBForHashLookup(t, []qbTorrentInfo{
		{Hash: "unrelated-newest", Name: "other.mkv", Tags: "other", Category: "ani-go", AddedOn: 1700009999},
		{Hash: "wrong-category", Name: "wrong.mkv", Tags: "ani-go", Category: "manual", AddedOn: 1700009998},
		{Hash: "anigo-newest", Name: "ep02.mkv", Tags: "ani-go,anigo-id-2", Category: "ani-go", AddedOn: 1700000500},
		{Hash: "anigo-older-later-in-list", Name: "ep01.mkv", Tags: "ani-go,anigo-id-1", Category: "ani-go", AddedOn: 1700000100},
	}, "ani-go")

	hash, err := qb.GetTorrentHashByURL(context.Background(), "https://example.com/ep02.torrent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hash != "anigo-newest" {
		t.Fatalf("expected anigo-newest, got %q", hash)
	}
}

func TestGetTorrentHashByURL_TieBreaksByTrackingTag(t *testing.T) {
	qb := newMockQBForHashLookup(t, []qbTorrentInfo{
		{Hash: "with-tracking", Name: "ep03.mkv", Tags: "ani-go,anigo-id-3", Category: "ani-go", AddedOn: 1700000500},
		{Hash: "without-tracking", Name: "ep03-dup.mkv", Tags: "ani-go", Category: "ani-go", AddedOn: 1700000500},
	}, "")

	hash, err := qb.GetTorrentHashByURL(context.Background(), "https://example.com/ep03.torrent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hash != "with-tracking" {
		t.Fatalf("expected with-tracking on tie, got %q", hash)
	}
}
