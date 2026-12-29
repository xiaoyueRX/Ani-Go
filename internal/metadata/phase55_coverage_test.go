package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPhase55_BGMMirrorCooldownAndAuthReset(t *testing.T) {
	// verify package-level helper
	// nil receiver safety
	var nilP *BGMTVProvider
	if active, remain, skipped := nilP.AuthCooldownStatus(); active || remain != 0 || skipped != 0 {
		t.Fatalf("expected zero status on nil provider, got %v %v %d", active, remain, skipped)
	}

	now := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	p := NewBGMTVProvider("tok-a", []string{"http://mirror1.invalid", "http://mirror2.invalid"})
	p.nowFunc = func() time.Time { return now }

	// Mirror URL building & cooldown duration progression
	if got := buildMirrorURL("http://mirror1.invalid/", "/v0/me"); got != "http://mirror1.invalid/v0/me" {
		t.Fatalf("unexpected mirror url: %s", got)
	}
	if d := p.mirrorCooldownDuration(); d <= 0 {
		t.Fatalf("expected positive base cooldown, got %v", d)
	}
	if d := p.authCooldownDurForStep(99); d != 30*time.Minute {
		t.Fatalf("expected capped 30m auth cooldown, got %v", d)
	}

	// Trigger auth failure then reset for matching vs non-matching token
	p.recordAuthFailure("tok-a", http.StatusUnauthorized)
	if active, _, _ := p.AuthCooldownStatus(); !active {
		t.Fatal("expected auth cooldown active after 401")
	}
	p.resetAuthCooldownForToken("tok-other")
	if active, _, _ := p.AuthCooldownStatus(); !active {
		t.Fatal("mismatched token must not clear cooldown")
	}
	p.resetAuthCooldownForToken("tok-a")
	if active, _, _ := p.AuthCooldownStatus(); active {
		t.Fatal("matching token must clear cooldown")
	}

	// Mirror failure recording triggers cooldown after threshold
	p.recordMirrorFailure("http://mirror1.invalid", context.DeadlineExceeded)
	p.recordMirrorFailure("http://mirror1.invalid", context.DeadlineExceeded)
	p.recordMirrorFailure("http://mirror1.invalid", context.DeadlineExceeded)
	p.mu.Lock()
	until := p.mirrorCooldownUntil["http://mirror1.invalid"]
	p.mu.Unlock()
	if !until.After(now) {
		t.Fatalf("expected mirror1 cooldown after failures, got %v", until)
	}
}

func TestPhase55_BGMGetSubjectEpisodesAsUnwatchedBranches(t *testing.T) {
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "404":
			w.WriteHeader(http.StatusNotFound)
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
		case "badjson":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{invalid"))
		case "ok":
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.URL.RawQuery, "offset=100") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"total": 101,
					"data": []map[string]any{
						{"id": 201, "type": 0, "ep": 2, "sort": 2, "name": "Ep 2", "name_cn": "第2话"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 101,
				"data": []map[string]any{
					{"id": 200, "type": 0, "ep": 1, "sort": 1, "name": "Ep 1", "name_cn": "第1话"},
				},
			})
		}
	}))
	defer srv.Close()

	p := NewBGMTVProvider("", []string{srv.URL})
	eps, err := p.getSubjectEpisodesAsUnwatched(context.Background(), "12345")
	if err != nil || len(eps) != 2 || eps[0].EpisodeID != 200 || eps[1].EpisodeID != 201 {
		t.Fatalf("expected 2 paginated unwatched episodes, got len=%d err=%v", len(eps), err)
	}

	for _, tc := range []string{"404", "500", "badjson"} {
		mode = tc
		if _, err := p.getSubjectEpisodesAsUnwatched(context.Background(), "12345"); err == nil {
			t.Fatalf("expected error for mode %s", tc)
		}
	}
}

func TestPhase55_TMDBCollectionPartsAndEnrich(t *testing.T) {
	if ids := extractCollectionPartIDs(nil); ids != nil {
		t.Fatalf("expected nil for nil collection, got %v", ids)
	}
	if ids := extractCollectionPartIDs(&TMDBCollection{}); ids != nil {
		t.Fatalf("expected nil for empty collection, got %v", ids)
	}
	got := extractCollectionPartIDs(&TMDBCollection{
		Parts: []TMDBCollectionPart{
			{ID: 0, MediaType: "movie"},
			{ID: 10, MediaType: "TV"},
			{ID: 20, MediaType: ""},
		},
	})
	if len(got) != 2 || got[0] != "tv/10" || got[1] != "movie/20" {
		t.Fatalf("unexpected part IDs: %v", got)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/search/collection"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 77, "name": "Fate Series Collection"},
				},
			})
		case strings.Contains(r.URL.Path, "/collection/77"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   77,
				"name": "Fate Series Collection",
				"parts": []map[string]any{
					{"id": 101, "media_type": "movie"},
					{"id": 102, "media_type": "tv"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := NewTMDBProvider("test-key", "zh-CN", []string{srv.URL})
	info := &SeriesCollectionInfo{}
	p.enrichByCollectionSearch(context.Background(), "", info)
	if info.CollectionID != 0 {
		t.Fatal("empty title should be no-op")
	}
	p.enrichByCollectionSearch(context.Background(), "Fate Series Collection", info)
	if info.CollectionID != 77 || info.Source != "collection_search" || len(info.PartTMDBIDs) != 2 {
		t.Fatalf("unexpected enriched info: %+v", info)
	}
}
