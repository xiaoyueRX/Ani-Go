package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type rewriteHostTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (r *rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = r.target.Scheme
	clone.URL.Host = r.target.Host
	return r.base.RoundTrip(clone)
}

func TestPhase28_BangumiTokenCollectionsAndEpisodes(t *testing.T) {
	var authStatus atomic.Int32
	authStatus.Store(http.StatusOK)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v0/me":
			code := int(authStatus.Load())
			w.WriteHeader(code)
			if code == http.StatusOK {
				_, _ = w.Write([]byte(`{"id":1,"username":"tester","nickname":"Tester"}`))
			}
		case strings.HasPrefix(r.URL.Path, "/v0/users/-/collections/") && r.Method == http.MethodPost:
			if strings.HasSuffix(r.URL.Path, "/999") {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case strings.HasPrefix(r.URL.Path, "/v0/users/-/collections/-/episodes/") && r.Method == http.MethodPut:
			if strings.HasSuffix(r.URL.Path, "/999") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/calendar" || r.URL.Path == "/v0/calendar" || strings.HasPrefix(r.URL.Path, "/v0/subjects/"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := NewBGMTVProvider("tok-a", []string{srv.URL})
	if p.Name() != "BGM.tv" {
		t.Fatalf("unexpected provider name: %s", p.Name())
	}
	p.SetMirrorDomains([]string{srv.URL})
	if len(p.MirrorDomains()) == 0 {
		t.Fatal("expected non-empty MirrorDomains")
	}

	ctx := context.Background()
	latencies := p.TestLatency(ctx)
	if len(latencies) == 0 || !latencies[0].OK {
		t.Fatalf("TestLatency expected OK mirror, got %+v", latencies)
	}

	// ValidateToken OK
	profile, statusCode, err := p.ValidateToken(ctx)
	if err != nil || statusCode != http.StatusOK || profile.Username != "tester" {
		t.Fatalf("ValidateToken expected tester/200, got %+v status=%d err=%v", profile, statusCode, err)
	}

	// EnsureSubjectCollection: empty ID, success with default type, server error
	if err := p.EnsureSubjectCollection(ctx, " ", 3); err == nil {
		t.Fatal("expected error for empty subjectID")
	}
	if err := p.EnsureSubjectCollection(ctx, "12345", 0); err != nil {
		t.Fatalf("EnsureSubjectCollection failed: %v", err)
	}
	if err := p.EnsureSubjectCollection(ctx, "999", 3); err == nil {
		t.Fatal("expected error for 500 subject collection")
	}

	// UpdateEpisodeCollection: invalid ID, success, error
	if err := p.UpdateEpisodeCollection(ctx, 0, 2); err == nil {
		t.Fatal("expected error for episodeID <= 0")
	}
	if err := p.UpdateEpisodeCollection(ctx, 555, 2); err != nil {
		t.Fatalf("UpdateEpisodeCollection failed: %v", err)
	}
	if err := p.UpdateEpisodeCollection(ctx, 999, 2); err == nil {
		t.Fatal("expected error for 400 episode update")
	}

	// Trigger 401 -> auth cooldown -> resetAuthCooldownForToken with new token
	authStatus.Store(http.StatusUnauthorized)
	if _, _, err := p.ValidateToken(ctx); !errors.Is(err, ErrBGMUnauthorized) {
		t.Fatalf("expected ErrBGMUnauthorized, got %v", err)
	}
	p.resetAuthCooldownForToken("tok-b")
	p.SetUserToken("tok-b")
	authStatus.Store(http.StatusOK)
	if _, _, err := p.ValidateToken(ctx); err != nil {
		t.Fatalf("ValidateToken after token rotation failed: %v", err)
	}

	// Unconfigured token errors
	pNoTok := NewBGMTVProvider("", []string{srv.URL})
	if !errors.Is(pNoTok.EnsureSubjectCollection(ctx, "123", 3), ErrBGMTokenUnconfigured) {
		t.Fatal("expected ErrBGMTokenUnconfigured on EnsureSubjectCollection")
	}
	if !errors.Is(pNoTok.UpdateEpisodeCollection(ctx, 123, 2), ErrBGMTokenUnconfigured) {
		t.Fatal("expected ErrBGMTokenUnconfigured on UpdateEpisodeCollection")
	}
	if _, _, err := pNoTok.ValidateToken(ctx); !errors.Is(err, ErrBGMTokenUnconfigured) {
		t.Fatal("expected ErrBGMTokenUnconfigured on ValidateToken")
	}
}

func TestPhase28_CollectionShouldGroupTogetherAndDBMerge(t *testing.T) {
	// All 5 shouldGroupTogether branches + false case
	cases := []struct {
		name string
		a, b subMeta
		want bool
	}{
		{
			name: "same collection id",
			a:    subMeta{info: SeriesCollectionInfo{CollectionID: 100}},
			b:    subMeta{info: SeriesCollectionInfo{CollectionID: 100}},
			want: true,
		},
		{
			name: "b in a part ids",
			a:    subMeta{info: SeriesCollectionInfo{CollectionID: 100, PartTMDBIDs: []string{"movie/200"}}},
			b:    subMeta{normTMDBID: "movie/200"},
			want: true,
		},
		{
			name: "a in b part ids",
			a:    subMeta{normTMDBID: "movie/300"},
			b:    subMeta{info: SeriesCollectionInfo{CollectionID: 101, PartTMDBIDs: []string{"movie/300"}}},
			want: true,
		},
		{
			name: "same normalized tmdb id",
			a:    subMeta{normTMDBID: "tv/777"},
			b:    subMeta{normTMDBID: "tv/777"},
			want: true,
		},
		{
			name: "same old series case insensitive",
			a:    subMeta{oldSeries: "Frieren"},
			b:    subMeta{oldSeries: "frieren"},
			want: true,
		},
		{
			name: "same franchise key",
			a:    subMeta{franchiseKey: "kimetsu"},
			b:    subMeta{franchiseKey: "kimetsu"},
			want: true,
		},
		{
			name: "disjoint",
			a:    subMeta{normTMDBID: "tv/1", franchiseKey: "alpha"},
			b:    subMeta{normTMDBID: "tv/2", franchiseKey: "beta"},
			want: false,
		},
	}
	for _, tc := range cases {
		if got := shouldGroupTogether(tc.a, tc.b); got != tc.want {
			t.Errorf("shouldGroupTogether(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}

	// Nil DB error branches
	nilMerger := NewCollectionMerger(nil, nil)
	if _, err := nilMerger.GenerateMergePlansFromDB(context.Background(), false); err == nil {
		t.Fatal("expected error for nil DB in GenerateMergePlansFromDB")
	}
	if _, err := nilMerger.ApplyMergePlans(context.Background(), nil); err == nil {
		t.Fatal("expected error for nil DB in ApplyMergePlans")
	}

	// Real SQLite in-memory DB end-to-end
	db := setupTestDB(t)
	db.Create(&database.Subscription{TitleCN: "葬送的芙莉莲 第一季", SeriesID: ""})
	db.Create(&database.Subscription{TitleCN: "葬送的芙莉莲 第二季", SeriesID: ""})
	merger := NewCollectionMerger(db, nil)
	summary, err := merger.AutoMergeSubscriptions(context.Background(), true)
	if err != nil {
		t.Fatalf("AutoMergeSubscriptions failed: %v", err)
	}
	if summary.TotalApplied < 2 {
		t.Fatalf("expected >=2 applied plans, got %+v", summary)
	}
}

func TestPhase28_MapperAndTMDBResolveAndMirrors(t *testing.T) {
	// Local ARM mock server
	var armMode atomic.Int32 // 0=hit, 1=404
	armSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if armMode.Load() == 1 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"tmdb_id": 12345, "imdb_id": "tt1234567"})
	}))
	defer armSrv.Close()

	// Local TMDB mock server
	var badMirrorHits atomic.Int32
	badMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		badMirrorHits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer badMirror.Close()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/3")
		switch p {
		case "/search/tv":
			q := r.URL.Query().Get("query")
			if strings.Contains(q, "MovieOnly") {
				_, _ = w.Write([]byte(`{"results":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"results":[{"id":2001,"name":"Test TV","original_name":"Test TV","first_air_date":"2024-04-01"}]}`))
		case "/search/movie":
			_, _ = w.Write([]byte(`{"results":[{"id":3001,"title":"MovieOnly Film","original_title":"MovieOnly Film","release_date":"2025-01-10"}]}`))
		case "/tv/2001/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"tt2001"}`))
		case "/movie/3001/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"tt3001"}`))
		case "/movie/3001":
			_, _ = w.Write([]byte(`{"id":3001,"title":"MovieOnly Film","belongs_to_collection":{"id":9001,"name":"MovieOnly Collection"}}`))
		case "/movie/3002":
			_, _ = w.Write([]byte(`{"id":3002,"title":"Standalone Film"}`))
		case "/collection/9001":
			_, _ = w.Write([]byte(`{"id":9001,"name":"MovieOnly Collection","parts":[{"id":3001},{"id":3003}]}`))
		case "/tv/2001":
			_, _ = w.Write([]byte(`{"id":2001,"name":"Test TV","belongs_to_collection":{"id":9001,"name":"MovieOnly Collection"}}`))
		case "/tv/2002":
			_, _ = w.Write([]byte(`{"id":2002,"name":"Plain TV"}`))
		case "/search/collection":
			_, _ = w.Write([]byte(`{"results":[{"id":9001,"name":"MovieOnly Collection"}]}`))
		case "/unauth":
			w.WriteHeader(http.StatusUnauthorized)
		case "/notfound":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tmdbSrv.Close()

	tmdb := NewTMDBProvider("test-key", "zh-CN", []string{badMirror.URL, tmdbSrv.URL})
	if tmdb.Name() != "TMDB" {
		t.Fatalf("unexpected TMDB name: %s", tmdb.Name())
	}

	ctx := context.Background()
	if _, err := tmdb.GetCollections(ctx, "user"); err == nil {
		t.Fatal("expected TMDB GetCollections unsupported error")
	}

	// tryMirrors failover from badMirror (502) -> tmdbSrv (200)
	movies, err := tmdb.SearchMovies(ctx, "MovieOnly")
	if err != nil || len(movies) != 1 || movies[0].ID != "3001" {
		t.Fatalf("SearchMovies failed: movies=%+v err=%v", movies, err)
	}
	if badMirrorHits.Load() < 1 {
		t.Fatal("expected failover to hit badMirror first")
	}

	// tryMirrors 401 & 404 & empty domains
	if _, err := tmdb.tryMirrors(ctx, "/3/unauth"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
	resp404, err := tmdb.tryMirrors(ctx, "/3/notfound")
	if err != nil || resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 pass-through, got resp=%v err=%v", resp404, err)
	}
	resp404.Body.Close()

	emptyTMDB := NewTMDBProvider("k", "zh-CN", nil)
	emptyTMDB.baseURL = ""
	emptyTMDB.mirrorDomains = nil
	if _, err := emptyTMDB.tryMirrors(ctx, "/3/x"); err == nil {
		t.Fatal("expected error when no TMDB mirrors configured")
	}

	// ResolveSeriesCollection: movie with collection, standalone movie, TV with collection, TV without collection, title-only
	infoMovieColl, err := tmdb.ResolveSeriesCollection(ctx, "movie/3001", "MovieOnly Film")
	if err != nil || infoMovieColl.CollectionID != 9001 || len(infoMovieColl.PartTMDBIDs) != 2 {
		t.Fatalf("ResolveSeriesCollection movie/3001 failed: %+v err=%v", infoMovieColl, err)
	}
	infoMoviePlain, err := tmdb.ResolveSeriesCollection(ctx, "movie/3002", "Standalone Film")
	if err != nil || infoMoviePlain.SeriesID == "" {
		t.Fatalf("ResolveSeriesCollection movie/3002 failed: %+v err=%v", infoMoviePlain, err)
	}
	infoTVColl, err := tmdb.ResolveSeriesCollection(ctx, "tv/2001", "Test TV")
	if err != nil || infoTVColl.CollectionID != 9001 || infoTVColl.Source != "tv_collection" {
		t.Fatalf("ResolveSeriesCollection tv/2001 failed: %+v err=%v", infoTVColl, err)
	}
	infoTVPlain, err := tmdb.ResolveSeriesCollection(ctx, "tv/2002", "Plain TV")
	if err != nil || infoTVPlain.Source != "tv_detail" {
		t.Fatalf("ResolveSeriesCollection tv/2002 failed: %+v err=%v", infoTVPlain, err)
	}
	infoTitleOnly, err := tmdb.ResolveSeriesCollection(ctx, "", "Some Franchise Season 2")
	if err != nil || infoTitleOnly.SeriesID == "" {
		t.Fatalf("ResolveSeriesCollection title-only failed: %+v err=%v", infoTitleOnly, err)
	}

	// Mapper: queryARM hit, miss -> TV fallback, miss -> Movie fallback
	armURL, _ := url.Parse(armSrv.URL)
	mapper := NewMapper(tmdb)
	mapper.httpClient = &http.Client{
		Timeout:   5 * time.Second,
		Transport: &rewriteHostTransport{target: armURL, base: http.DefaultTransport},
	}

	// Empty bgmID -> queryARM returns empty
	if tid, iid := mapper.queryARM(ctx, " "); tid != "" || iid != "" {
		t.Fatalf("expected empty for blank bgmID, got %q %q", tid, iid)
	}

	// Hit ARM directly
	tid, iid := mapper.MapBangumiToExternal(ctx, "100", "Any", 2024)
	if tid != "tv/12345" || iid != "tt1234567" {
		t.Fatalf("ARM hit mismatch: tid=%q iid=%q", tid, iid)
	}

	// Miss ARM -> TV fallback
	armMode.Store(1)
	tid, iid = mapper.MapBangumiToExternal(ctx, "101", "Test TV", 2024)
	if tid != "tv/2001" || iid != "tt2001" {
		t.Fatalf("TV fallback mismatch: tid=%q iid=%q", tid, iid)
	}

	// Miss ARM + TV -> Movie fallback
	tid, iid, sid := mapper.MapBangumiToExternalWithSeries(ctx, "102", "MovieOnly Film", 2025)
	if tid != "movie/3001" || iid != "tt3001" || sid == "" {
		t.Fatalf("Movie fallback mismatch: tid=%q iid=%q sid=%q", tid, iid, sid)
	}
}
