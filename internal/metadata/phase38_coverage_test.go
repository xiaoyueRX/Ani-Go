package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func openPhase38MetaDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Subscription{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func TestPhase38TMDBMirrorsAndErrorBranches(t *testing.T) {
	if NormalizeFranchiseName("   ") != "" {
		t.Fatal("expected empty normalized franchise name")
	}
	if NormalizeFranchiseName("Frieren Season 2") == "" {
		t.Fatal("expected non-empty normalized franchise name")
	}

	// Mirror 1 always returns 500; Mirror 2 serves endpoints and edge codes
	badMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer badMirror.Close()

	goodMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		switch {
		case r.URL.Path == "/search/tv" && q == "badjson":
			_, _ = w.Write([]byte("{bad"))
		case r.URL.Path == "/search/tv" && q == "unauth":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/search/tv":
			_, _ = w.Write([]byte(`{"results":[{"id":101,"name":"Frieren","original_name":"Sousou","first_air_date":"2023-09-29","poster_path":"/p.jpg","overview":"desc"}]}`))
		case r.URL.Path == "/search/movie" && q == "badjson":
			_, _ = w.Write([]byte("{bad"))
		case r.URL.Path == "/search/movie":
			_, _ = w.Write([]byte(`{"results":[{"id":202,"title":"MovieA","original_title":"MovieJP","release_date":"2024-05-01","poster_path":"/m.jpg","overview":"ov"}]}`))
		case r.URL.Path == "/search/collection" && q == "badjson":
			_, _ = w.Write([]byte("{bad"))
		case r.URL.Path == "/search/collection":
			_, _ = w.Write([]byte(`{"results":[{"id":303,"name":"Series Collection"}]}`))
		case r.URL.Path == "/collection/404":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/collection/999":
			_, _ = w.Write([]byte("{bad"))
		case r.URL.Path == "/collection/303":
			_, _ = w.Write([]byte(`{"id":303,"name":"Series Collection","parts":[{"id":202,"title":"MovieA"}]}`))
		case r.URL.Path == "/tv/404/season/1":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/tv/999/season/1":
			_, _ = w.Write([]byte("{bad"))
		case r.URL.Path == "/tv/101/season/1":
			_, _ = w.Write([]byte(`{"episodes":[{"episode_number":1,"name":"EP1","air_date":"2023-09-29"}]}`))
		case r.URL.Path == "/tv/404/external_ids":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/tv/999/external_ids":
			_, _ = w.Write([]byte("{bad"))
		case r.URL.Path == "/tv/101/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"tt1234567"}`))
		case r.URL.Path == "/tv/404":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/tv/999":
			_, _ = w.Write([]byte("{bad"))
		case r.URL.Path == "/movie/404":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/movie/999":
			_, _ = w.Write([]byte("{bad"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer goodMirror.Close()

	p := NewTMDBProvider("test-key", "zh-CN", []string{badMirror.URL, goodMirror.URL})
	p.mu.Lock()
	p.baseURL = badMirror.URL
	p.mirrorDomains = []string{badMirror.URL, goodMirror.URL}
	p.mu.Unlock()

	// SearchAnime: empty, failover to goodMirror, badjson, 401
	if res, err := p.SearchAnime(context.Background(), "   "); err != nil || len(res) != 0 {
		t.Fatalf("empty SearchAnime: %v %v", res, err)
	}
	if res, err := p.SearchAnime(nil, "Frieren"); err != nil || len(res) != 1 || res[0].Year != 2023 {
		t.Fatalf("SearchAnime failover failed: %+v %v", res, err)
	}
	if _, err := p.SearchAnime(context.Background(), "badjson"); err == nil {
		t.Fatal("expected SearchAnime badjson error")
	}
	if _, err := p.SearchAnime(context.Background(), "unauth"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}

	// SearchMovies
	if res, err := p.SearchMovies(context.Background(), ""); err != nil || len(res) != 0 {
		t.Fatalf("empty SearchMovies: %v %v", res, err)
	}
	if res, err := p.SearchMovies(context.Background(), "MovieA"); err != nil || len(res) != 1 || res[0].TMDBID != "movie/202" {
		t.Fatalf("SearchMovies failed: %+v %v", res, err)
	}
	if _, err := p.SearchMovies(context.Background(), "badjson"); err == nil {
		t.Fatal("expected SearchMovies badjson error")
	}

	// SearchCollections & GetCollection
	if res, err := p.SearchCollections(context.Background(), ""); err != nil || len(res) != 0 {
		t.Fatalf("empty SearchCollections: %v %v", res, err)
	}
	if res, err := p.SearchCollections(context.Background(), "Series"); err != nil || len(res) != 1 {
		t.Fatalf("SearchCollections failed: %+v %v", res, err)
	}
	if _, err := p.SearchCollections(context.Background(), "badjson"); err == nil {
		t.Fatal("expected SearchCollections badjson error")
	}
	if _, err := p.GetCollection(context.Background(), 0); err == nil {
		t.Fatal("expected invalid collectionID error")
	}
	if _, err := p.GetCollection(context.Background(), 404); err == nil {
		t.Fatal("expected 404 collection error")
	}
	if _, err := p.GetCollection(context.Background(), 999); err == nil {
		t.Fatal("expected badjson collection error")
	}
	if coll, err := p.GetCollection(context.Background(), 303); err != nil || coll.ID != 303 {
		t.Fatalf("GetCollection failed: %+v %v", coll, err)
	}

	// GetEpisodes
	if _, err := p.GetEpisodes(context.Background(), "", 1); err == nil {
		t.Fatal("expected empty animeID error")
	}
	if eps, err := p.GetEpisodes(context.Background(), "movie/202", 1); err != nil || len(eps) != 0 {
		t.Fatalf("movie GetEpisodes should return empty: %+v %v", eps, err)
	}
	if _, err := p.GetEpisodes(context.Background(), "tv/404", 1); err == nil {
		t.Fatal("expected 404 GetEpisodes error")
	}
	if _, err := p.GetEpisodes(context.Background(), "tv/999", 1); err == nil {
		t.Fatal("expected badjson GetEpisodes error")
	}
	if eps, err := p.GetEpisodes(context.Background(), "tv/101", 1); err != nil || len(eps) != 1 {
		t.Fatalf("GetEpisodes failed: %+v %v", eps, err)
	}

	// GetExternalIDs & GetCollections
	if _, err := p.GetExternalIDs(context.Background(), ""); err == nil {
		t.Fatal("expected empty ID error")
	}
	if _, err := p.GetExternalIDs(context.Background(), "tv/404"); err == nil {
		t.Fatal("expected 404 GetExternalIDs error")
	}
	if _, err := p.GetExternalIDs(context.Background(), "tv/999"); err == nil {
		t.Fatal("expected badjson GetExternalIDs error")
	}
	if imdb, err := p.GetExternalIDs(context.Background(), "tv/101"); err != nil || imdb != "tt1234567" {
		t.Fatalf("GetExternalIDs failed: %q %v", imdb, err)
	}
	if _, err := p.GetCollections(context.Background(), "u"); err == nil {
		t.Fatal("expected GetCollections unsupported error")
	}

	// getTVDetail & getMovieDetail error branches via GetAnimeForSeason
	if _, err := p.GetAnimeForSeason(context.Background(), "tv/404", 1); err == nil {
		t.Fatal("expected tv 404 error")
	}
	if _, err := p.GetAnimeForSeason(context.Background(), "tv/999", 1); err == nil {
		t.Fatal("expected tv badjson error")
	}
	if _, err := p.GetAnimeForSeason(context.Background(), "movie/404", 1); err == nil {
		t.Fatal("expected movie 404 error")
	}
	if _, err := p.GetAnimeForSeason(context.Background(), "movie/999", 1); err == nil {
		t.Fatal("expected movie badjson error")
	}

	// Empty mirror list & all mirrors failing
	emptyP := NewTMDBProvider("k", "zh-CN", nil)
	emptyP.mu.Lock()
	emptyP.baseURL = ""
	emptyP.mirrorDomains = nil
	emptyP.mu.Unlock()
	if _, err := emptyP.tryMirrors(context.Background(), "/search/tv"); err == nil {
		t.Fatal("expected error when no mirrors configured")
	}

	failP := NewTMDBProvider("k", "zh-CN", []string{badMirror.URL})
	failP.mu.Lock()
	failP.baseURL = badMirror.URL
	failP.mirrorDomains = []string{badMirror.URL}
	failP.mu.Unlock()
	if _, err := failP.SearchAnime(context.Background(), "x"); err == nil {
		t.Fatal("expected error when all mirrors return 500")
	}
}

func TestPhase38CollectionMergerDBPaths(t *testing.T) {
	// Nil DB errors
	nilMerger := NewCollectionMerger(nil, nil)
	if _, err := nilMerger.ResolveSingleSubscription(context.Background(), nil); err == nil {
		t.Fatal("expected nil subscription error")
	}
	if _, err := nilMerger.GenerateMergePlansFromDB(context.Background(), false); err == nil {
		t.Fatal("expected nil DB error in GenerateMergePlansFromDB")
	}
	if _, err := nilMerger.ApplyMergePlans(context.Background(), nil); err == nil {
		t.Fatal("expected nil DB error in ApplyMergePlans")
	}
	if _, err := nilMerger.AutoMergeSubscriptions(context.Background(), false); err == nil {
		t.Fatal("expected nil DB error in AutoMergeSubscriptions")
	}

	// ResolveSingleSubscription fallback to TitleJP + MetadataProvider=TMDB + blank fallback
	infoJP, err := nilMerger.ResolveSingleSubscription(context.Background(), &database.Subscription{
		TitleJP:          "葬送のフリーレン 第2期",
		MetadataProvider: "TMDB",
		MetadataID:       "101",
	})
	if err != nil || infoJP.Source != "normalized_franchise" || infoJP.TMDBID != "tv/101" {
		t.Fatalf("unexpected infoJP: %+v %v", infoJP, err)
	}
	infoBlank, err := nilMerger.ResolveSingleSubscription(context.Background(), &database.Subscription{})
	if err != nil || infoBlank.Source != "fallback_title" {
		t.Fatalf("unexpected infoBlank: %+v %v", infoBlank, err)
	}

	// End-to-end AutoMergeSubscriptions with in-memory SQLite
	db := openPhase38MetaDB(t)
	_ = db.Create(&database.Subscription{TitleCN: "葬送的芙莉莲 第一季", Season: 1}).Error
	_ = db.Create(&database.Subscription{TitleCN: "葬送的芙莉莲 第二季", Season: 2}).Error

	merger := NewCollectionMerger(db, nil)
	summary, err := merger.AutoMergeSubscriptions(context.Background(), true)
	if err != nil || summary.TotalProcessed != 2 || summary.TotalApplied < 1 {
		t.Fatalf("AutoMergeSubscriptions failed: %+v %v", summary, err)
	}

	// ApplyMergePlans skips non-apply plans
	applied, err := merger.ApplyMergePlans(context.Background(), []CollectionMergePlan{
		{SubscriptionID: 1, ShouldApply: false, NewSeriesID: "X"},
		{SubscriptionID: 1, ShouldApply: true, NewSeriesID: ""},
	})
	if err != nil || applied != 0 {
		t.Fatalf("expected 0 applied for skipped plans, got %d %v", applied, err)
	}

	// Closed DB triggers query & update errors
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	if _, err := merger.GenerateMergePlansFromDB(context.Background(), false); err == nil {
		t.Fatal("expected closed DB error in GenerateMergePlansFromDB")
	}
	if _, err := merger.ApplyMergePlans(context.Background(), []CollectionMergePlan{
		{SubscriptionID: 1, ShouldApply: true, NewSeriesID: "SeriesX"},
	}); err == nil {
		t.Fatal("expected closed DB error in ApplyMergePlans")
	}
}

func TestPhase38BGMTVOfflineEdgeCases(t *testing.T) {
	// Malformed JSON / 404 / 500 server for BangumiProvider
	mode := "badjson"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "404":
			w.WriteHeader(http.StatusNotFound)
		case "401":
			w.WriteHeader(http.StatusUnauthorized)
		case "badjson":
			_, _ = w.Write([]byte("{invalid-json"))
		case "unwatched_ok":
			if strings.Contains(r.URL.Path, "/users/-/collections/") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"id":1,"sort":1,"ep":1,"name":"E1","name_cn":"第一集","type":0,"airdate":"2024-01-01"}]}`))
		}
	}))
	defer srv.Close()

	p := NewBGMTVProvider("tok-1", []string{srv.URL})

	// Test cleanDomains & buildMirrorURL edge cases
	if got := cleanDomains([]string{"", "  ", "https://a.test/", "https://a.test"}); len(got) != 1 {
		t.Fatalf("cleanDomains unexpected: %v", got)
	}
	if u := buildMirrorURL("https://a.test/", "/v0/me"); u != "https://a.test/v0/me" {
		t.Fatalf("buildMirrorURL unexpected: %q", u)
	}

	// Malformed JSON branches across BGM methods
	mode = "badjson"
	if _, err := p.SearchAnime(context.Background(), "Frieren"); err == nil {
		t.Fatal("expected SearchAnime badjson error")
	}
	if _, err := p.GetAnime(context.Background(), "100"); err == nil {
		t.Fatal("expected GetAnime badjson error")
	}
	if _, err := p.GetEpisodes(context.Background(), "100", 1); err == nil {
		t.Fatal("expected GetEpisodes badjson error")
	}
	if _, err := p.GetCalendar(context.Background()); err == nil {
		t.Fatal("expected GetCalendar badjson error")
	}
	if _, err := p.GetCollections(context.Background(), "alice"); err == nil {
		t.Fatal("expected GetCollections badjson error")
	}
	if _, _, err := p.ValidateToken(context.Background()); err == nil {
		t.Fatal("expected ValidateToken badjson error")
	}
	if _, err := p.GetUserSubjectEpisodes(context.Background(), "100"); err == nil {
		t.Fatal("expected GetUserSubjectEpisodes badjson error")
	}

	// 404 fallback in GetUserSubjectEpisodes -> getSubjectEpisodesAsUnwatched
	mode = "unwatched_ok"
	eps, err := p.GetUserSubjectEpisodes(context.Background(), "100")
	if err != nil || len(eps) != 1 {
		t.Fatalf("expected unwatched fallback 1 episode, got %+v %v", eps, err)
	}

	// 404 branches
	mode = "404"
	if _, err := p.GetAnime(context.Background(), "100"); err == nil {
		t.Fatal("expected GetAnime 404 error")
	}
	if _, err := p.GetEpisodes(context.Background(), "100", 1); err == nil {
		t.Fatal("expected GetEpisodes 404 error")
	}
	if _, err := p.GetCollections(context.Background(), "alice"); err == nil {
		t.Fatal("expected GetCollections 404 error")
	}

	// Empty token ValidateToken
	noTok := NewBGMTVProvider("", []string{srv.URL})
	if _, _, err := noTok.ValidateToken(context.Background()); err == nil {
		t.Fatal("expected ValidateToken empty token error")
	}
}
