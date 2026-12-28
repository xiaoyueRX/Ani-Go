package mediasync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

func TestPhase43EmbyLikeAndSyncErrorBranches(t *testing.T) {
	a := NewEmbyAdapter(Config{Adapter: AdapterEmby}, nil)
	if res := a.TestConnection(nil); res.OK {
		t.Fatal("expected empty url failure")
	}
	a2 := NewEmbyAdapter(Config{Adapter: AdapterEmby, URL: "http://127.0.0.1:1"}, nil)
	if res := a2.TestConnection(context.Background()); res.OK {
		t.Fatal("expected empty token failure")
	}
	a3 := NewEmbyAdapter(Config{Adapter: AdapterEmby, URL: "://bad", Token: "tok"}, nil)
	if res := a3.TestConnection(context.Background()); res.OK {
		t.Fatal("expected bad url failure")
	}

	status := http.StatusUnauthorized
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	defer srv.Close()

	a4 := NewEmbyAdapter(Config{Adapter: AdapterEmby, URL: srv.URL, Token: "tok"}, srv.Client())
	if res := a4.TestConnection(context.Background()); res.OK {
		t.Fatal("expected 401 failure")
	}
	status = http.StatusInternalServerError
	if res := a4.TestConnection(context.Background()); res.OK {
		t.Fatal("expected 500 failure")
	}
	if _, err := a4.FetchWatchedEpisodes(context.Background()); err == nil {
		t.Fatal("expected FetchWatchedEpisodes 500 error")
	}

	fn := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia}, nil)
	if res := fn.TestConnection(nil); res.OK {
		t.Fatal("expected empty fnmedia config failure")
	}
	if _, err := fn.FetchWatchedEpisodes(context.Background()); err == nil {
		t.Fatal("expected empty fnmedia FetchWatchedEpisodes error")
	}

	if _, err := RunSync(nil, nil, Config{}, nil, nil); err == nil {
		t.Fatal("expected error for nil db in RunSync")
	}
	_, _ = ListHistory(nil, 10)
	if hasSyncedHistory(nil, "nonexistent") {
		t.Fatal("expected false for nil db in hasSyncedHistory")
	}
	if err := SaveBGMTokenStatus(nil, BGMTokenStatus{Status: "ok"}); err != nil {
		t.Fatalf("unexpected error for nil db in SaveBGMTokenStatus: %v", err)
	}
	_ = LoadBGMTokenStatus(nil, false)

	m := buildLocalMatcher(
		[]database.Subscription{{TitleCN: "Frieren", Season: 1, BangumiID: "400602", TMDBID: "209867"}},
		[]database.Episode{{SubscriptionID: 1, Number: 1, SourceFile: "/tv/Frieren/S01E01.mkv"}},
	)
	if _, ok := m.matchWatched(WatchedEpisode{SeriesTitle: "Nonexistent", Season: 1, Episode: 1}); ok {
		t.Fatal("expected no match for nonexistent title")
	}
	if got := normalizeMatchPath(`\\TV\Frieren\S01E01.mkv`); got == "" {
		t.Fatal("expected non-empty normalized path")
	}

	now := time.Now()
	if markLocalEpisodeWatched(nil, 1, 1, 1, &now) {
		t.Fatal("expected false for nil db in markLocalEpisodeWatched")
	}

	eps := []metadata.BGMUserEpisode{{EpisodeID: 101, Ep: 3, Sort: 3}}
	if _, ok := findBGMEpisodeByNumber(eps, 99); ok {
		t.Fatal("expected missing BGM episode")
	}
	if ep, ok := findBGMEpisodeByNumber(eps, 3); !ok || ep.EpisodeID != 101 {
		t.Fatalf("expected BGM ep 101, got %+v %v", ep, ok)
	}
	updateCachedBGMEpisodeStatus(eps, 101, 2)
}
