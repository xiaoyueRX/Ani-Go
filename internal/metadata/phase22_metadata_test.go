package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestElectClusterSeriesID(t *testing.T) {
	items := []subMeta{
		{
			sub:       database.Subscription{TitleCN: "鬼灭之刃 第一季"},
			oldSeries: "custom-legacy",
			info:      SeriesCollectionInfo{CollectionName: "鬼灭之刃 合集", SeriesID: "demon-slayer", Source: "tmdb_tv"},
		},
		{
			sub:       database.Subscription{TitleCN: "葬送的芙莉莲 第二季"},
			oldSeries: "",
			info:      SeriesCollectionInfo{SeriesID: "Frieren", Source: "tmdb_tv"},
		},
		{
			sub:       database.Subscription{TitleCN: "无职转生 第二季"},
			oldSeries: "",
			info:      SeriesCollectionInfo{SeriesID: "", Source: "fallback_title"},
		},
		{
			sub:       database.Subscription{TitleCN: ""},
			oldSeries: "legacy-only",
			info:      SeriesCollectionInfo{SeriesID: "", Source: "fallback_title"},
		},
	}

	if id, src := electClusterSeriesID([]int{0, 1}, items); src != "tmdb_collection" || id != "鬼灭之刃" {
		t.Fatalf("priority 1 failed: id=%q src=%q", id, src)
	}
	if id, src := electClusterSeriesID([]int{1, 2}, items); src != "tmdb_tv" || id != "Frieren" {
		t.Fatalf("priority 2 failed: id=%q src=%q", id, src)
	}
	if id, src := electClusterSeriesID([]int{2}, items); src != "normalized_franchise" || id != "无职转生" {
		t.Fatalf("priority 3 failed: id=%q src=%q", id, src)
	}
	if id, src := electClusterSeriesID([]int{3}, items); src != "inherited_custom" || id != "legacy-only" {
		t.Fatalf("priority 4 failed: id=%q src=%q", id, src)
	}
	if id, src := electClusterSeriesID(nil, items); src != "unknown" || id != "" {
		t.Fatalf("empty cluster failed: id=%q src=%q", id, src)
	}
}

func TestTMDBEpisodeCount(t *testing.T) {
	detail := &tmdbTVDetail{
		NumberOfEpisodes: 24,
		NumberOfSeasons:  2,
		Seasons: []struct {
			Number       int `json:"season_number"`
			EpisodeCount int `json:"episode_count"`
		}{
			{Number: 1, EpisodeCount: 12},
			{Number: 2, EpisodeCount: 12},
		},
	}
	if got := detail.episodeCount(0); got != 24 {
		t.Errorf("season 0 = %d, want 24", got)
	}
	if got := detail.episodeCount(2); got != 12 {
		t.Errorf("season 2 = %d, want 12", got)
	}
	if got := detail.episodeCount(99); got != 0 {
		t.Errorf("missing season = %d, want 0", got)
	}

	singleSeasonNoList := &tmdbTVDetail{
		NumberOfEpisodes: 13,
		NumberOfSeasons:  1,
	}
	if got := singleSeasonNoList.episodeCount(1); got != 13 {
		t.Errorf("single season fallback = %d, want 13", got)
	}
}

func TestBGMTVResetAuthCooldown(t *testing.T) {
	p := NewBGMTVProvider("tok-1", []string{"example.invalid"})
	p.authCooldownDuration = 5 * time.Minute
	p.recordAuthFailure("tok-1", http.StatusUnauthorized)

	p.mu.RLock()
	if p.authCooldownUntil.IsZero() || p.authCooldownToken != "tok-1" {
		p.mu.RUnlock()
		t.Fatalf("expected auth cooldown to be set")
	}
	p.mu.RUnlock()

	p.ResetAuthCooldown()
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.authCooldownUntil.IsZero() || p.authCooldownToken != "" || p.authCooldownSkipped != 0 {
		t.Fatalf("expected auth cooldown to be cleared after ResetAuthCooldown")
	}
}

func TestBGMTVGetCalendarAndCacheFallback(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/calendar" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"weekday":{"id":1},"items":[
				{"id":101,"name":"Orig Name","name_cn":"中文名","air_date":"2026-10-01","images":{"large":"https://img.example/1.jpg"}},
				{"id":102,"name":"Fallback Orig","name_cn":"","air_date":"2026-10-02","images":{"large":""}}
			]}
		]`))
	}))
	defer srv.Close()

	p := NewBGMTVProvider("", []string{srv.URL})
	items, err := p.GetCalendar(context.Background())
	if err != nil {
		t.Fatalf("GetCalendar failed: %v", err)
	}
	if len(items) != 2 || items[0].Title != "中文名" || items[1].Title != "Fallback Orig" {
		t.Fatalf("unexpected calendar items: %#v", items)
	}
	if items[0].EpisodeURL != "1" || items[0].BangumiID != "101" {
		t.Fatalf("unexpected weekday/id metadata: %#v", items[0])
	}

	// Expire cache and force server failure -> should fall back to stale cache
	fail.Store(true)
	p.calMu.Lock()
	p.calTime = time.Now().Add(-2 * time.Hour)
	p.calMu.Unlock()

	fallback, err := p.GetCalendar(context.Background())
	if err != nil {
		t.Fatalf("expected stale cache fallback, got error: %v", err)
	}
	if len(fallback) != 2 {
		t.Fatalf("expected 2 fallback items, got %d", len(fallback))
	}
}

func TestBGMTVGetCollectionsPaginationAnd401(t *testing.T) {
	// Empty username validation
	pEmpty := NewBGMTVProvider("", []string{"http://127.0.0.1:1"})
	if _, err := pEmpty.GetCollections(context.Background(), "  "); err == nil {
		t.Fatalf("expected error for empty username")
	}

	var statusMode atomic.Int32 // 0 = ok paginated, 1 = 401
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if statusMode.Load() == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		typ := q.Get("type")
		offset, _ := strconv.Atoi(q.Get("offset"))
		if typ == "1" && offset == 0 {
			// Return full page of 30 items to trigger second request
			data := make([]map[string]any, 30)
			for i := 0; i < 30; i++ {
				data[i] = map[string]any{
					"subject": map[string]any{
						"id":      i + 1,
						"name":    "Anime " + strconv.Itoa(i+1),
						"name_cn": "番剧 " + strconv.Itoa(i+1),
						"eps":     12,
					},
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total": 31, "data": data})
			return
		}
		if typ == "1" && offset == 30 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 31,
				"data": []map[string]any{
					{"subject": map[string]any{"id": 31, "name": "Anime 31", "name_cn": "番剧 31", "eps": 12}},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total": 0, "data": []any{}})
	}))
	defer srv.Close()

	p := NewBGMTVProvider("tok-ok", []string{srv.URL})
	got, err := p.GetCollections(context.Background(), "tester")
	if err != nil {
		t.Fatalf("GetCollections pagination failed: %v", err)
	}
	if len(got) != 31 {
		t.Fatalf("expected 31 items across 2 pages, got %d", len(got))
	}

	// 401 path
	statusMode.Store(1)
	p.ResetAuthCooldown()
	if _, err := p.GetCollections(context.Background(), "tester"); err == nil {
		t.Fatalf("expected error on 401")
	}
}

func TestBGMTVGetUserSubjectEpisodesAndFallbackUnwatched(t *testing.T) {
	noTok := NewBGMTVProvider("", []string{"http://127.0.0.1:1"})
	if _, err := noTok.GetUserSubjectEpisodes(context.Background(), "123"); !errors.Is(err, ErrBGMTokenUnconfigured) {
		t.Fatalf("expected ErrBGMTokenUnconfigured, got %v", err)
	}
	if _, err := noTok.GetUserSubjectEpisodes(context.Background(), "  "); err == nil {
		t.Fatalf("expected error for blank subjectID")
	}

	var mode atomic.Int32 // 0 = 200 user episodes, 1 = 404 -> fallback /v0/episodes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v0/users/-/collections/") && strings.HasSuffix(r.URL.Path, "/episodes") {
			if mode.Load() == 1 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 1,
				"data": []map[string]any{
					{
						"type": 2,
						"episode": map[string]any{
							"id":         9001,
							"subject_id": 123,
							"type":       0,
							"ep":         1,
							"sort":       1,
							"name":       "Ep 1",
							"name_cn":    "第 1 话",
						},
					},
				},
			})
			return
		}
		if r.URL.Path == "/v0/episodes" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 1,
				"data": []map[string]any{
					{
						"id":         9002,
						"subject_id": 123,
						"type":       0,
						"ep":         2,
						"sort":       2,
						"name":       "Ep 2",
						"name_cn":    "第 2 话",
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := NewBGMTVProvider("tok-valid", []string{srv.URL})
	eps, err := p.GetUserSubjectEpisodes(context.Background(), "123")
	if err != nil {
		t.Fatalf("GetUserSubjectEpisodes failed: %v", err)
	}
	if len(eps) != 1 || eps[0].EpisodeID != 9001 || eps[0].UserStatus != 2 {
		t.Fatalf("unexpected user episodes: %#v", eps)
	}

	mode.Store(1)
	unwatched, err := p.GetUserSubjectEpisodes(context.Background(), "123")
	if err != nil {
		t.Fatalf("404 fallback to unwatched failed: %v", err)
	}
	if len(unwatched) != 1 || unwatched[0].EpisodeID != 9002 || unwatched[0].UserStatus != 0 {
		t.Fatalf("unexpected unwatched fallback episodes: %#v", unwatched)
	}
}
