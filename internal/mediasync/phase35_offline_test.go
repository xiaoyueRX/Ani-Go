package mediasync

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type stubSyncAdapterP35 struct {
	adapterType AdapterType
	name        string
	items       []WatchedEpisode
	err         error
}

func (s *stubSyncAdapterP35) Type() AdapterType                                        { return s.adapterType }
func (s *stubSyncAdapterP35) Name() string                                             { return s.name }
func (s *stubSyncAdapterP35) TestConnection(context.Context) ConnectionTestResult {
	return ConnectionTestResult{OK: true}
}
func (s *stubSyncAdapterP35) FetchWatchedEpisodes(context.Context) ([]WatchedEpisode, error) {
	return s.items, s.err
}
func (s *stubSyncAdapterP35) AlignWatchedState(context.Context, []StateAlignItem) (StateAlignResult, error) {
	return StateAlignResult{}, nil
}

func TestPhase35_RunSyncDefensiveBranches(t *testing.T) {
	// nil DB
	rep, err := RunSync(nil, nil, Config{Adapter: AdapterEmby}, nil, nil)
	if err == nil || rep.Message != "数据库未就绪" {
		t.Fatalf("expected db not ready error, got rep=%+v err=%v", rep, err)
	}

	if err := database.Init(filepath.Join(t.TempDir(), "p35_sync.db")); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}

	// nil / disabled adapter
	rep, err = RunSync(context.Background(), database.DB, Config{Adapter: AdapterDisabled}, nil, nil)
	if err != nil || !strings.Contains(rep.Message, "停用") {
		t.Fatalf("expected disabled skip, got rep=%+v err=%v", rep, err)
	}

	// FetchWatchedEpisodes error
	failAdapter := &stubSyncAdapterP35{
		adapterType: AdapterEmby,
		name:        "Emby",
		err:         errors.New("upstream 502"),
	}
	rep, err = RunSync(context.Background(), database.DB, Config{Adapter: AdapterEmby}, failAdapter, nil)
	if err == nil || len(rep.Errors) == 0 {
		t.Fatalf("expected fetch error, got rep=%+v err=%v", rep, err)
	}

	// Context already cancelled during watched loop
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	okAdapter := &stubSyncAdapterP35{
		adapterType: AdapterEmby,
		name:        "Emby",
		items:       []WatchedEpisode{{SeriesTitle: "Frieren", Season: 1, Episode: 1, Watched: true}},
	}
	_, err = RunSync(cctx, database.DB, Config{Adapter: AdapterEmby}, okAdapter, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestPhase35_FnMediaSQLiteHelpers(t *testing.T) {
	if got := coalesceNumExpr("0", "b"); got != "b" {
		t.Fatalf("coalesceNumExpr(0, b) = %q", got)
	}
	if got := coalesceNumExpr("a", "0"); got != "a" {
		t.Fatalf("coalesceNumExpr(a, 0) = %q", got)
	}
	if got := coalesceNumExpr("a", "b"); !strings.Contains(got, "CASE WHEN a > 0 THEN a ELSE b END") {
		t.Fatalf("coalesceNumExpr(a, b) = %q", got)
	}

	// openReadOnlySQLite error branches
	if _, err := openReadOnlySQLite(""); err == nil {
		t.Fatal("expected error for empty sqlite path")
	}
	if _, err := openReadOnlySQLite(filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("expected error for missing sqlite file")
	}

	// Create a flat custom SQLite DB to exercise queryFlatFnMediaTable fallback scan
	dbPath := filepath.Join(t.TempDir(), "fnmedia_flat.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE custom_anime_watch (
			series_title TEXT,
			season_number INTEGER,
			episode_number INTEGER,
			is_watched INTEGER,
			progress_pct REAL,
			updated_at TEXT
		);
		INSERT INTO custom_anime_watch VALUES ('Frieren', 1, 5, 1, 100.0, '2026-12-28T00:00:00Z');
	`)
	if err != nil {
		rawDB.Close()
		t.Fatalf("create table failed: %v", err)
	}
	rawDB.Close()

	roDB, err := openReadOnlySQLite(dbPath)
	if err != nil {
		t.Fatalf("openReadOnlySQLite failed: %v", err)
	}
	defer roDB.Close()

	adapter := &FnMediaAdapter{cfg: Config{Adapter: AdapterFnMedia, SQLitePath: dbPath}}
	tables, err := listSQLiteTables(context.Background(), roDB)
	if err != nil {
		t.Fatalf("listSQLiteTables failed: %v", err)
	}
	eps, ok, err := adapter.queryFlatFnMediaTable(context.Background(), roDB, tables)
	if err != nil || !ok || len(eps) != 1 || eps[0].Episode != 5 {
		t.Fatalf("expected 1 flat watched episode, got ok=%v eps=%+v err=%v", ok, eps, err)
	}

	// Empty table map -> ok=false
	_, ok, err = adapter.queryFlatFnMediaTable(context.Background(), roDB, map[string]map[string]bool{
		"unrelated": {"foo": true},
	})
	if err != nil || ok {
		t.Fatalf("expected no match for unrelated table, got ok=%v err=%v", ok, err)
	}
}

func TestPhase35_EmbyFindEpisodeAndRefreshLibrary(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Library/Refresh" {
			if mode == "refresh-500" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch mode {
		case "http-500":
			w.WriteHeader(http.StatusInternalServerError)
		case "bad-json":
			_, _ = w.Write([]byte("{invalid"))
		case "match":
			_, _ = w.Write([]byte(`{"Items":[{"Id":"ep-108","SeriesName":"Frieren","ParentIndexNumber":0,"IndexNumber":8}]}`))
		default:
			_, _ = w.Write([]byte(`{"Items":[]}`))
		}
	}))
	defer srv.Close()

	adapter := &embyLikeAdapter{
		kind:       AdapterEmby,
		cfg:        Config{Adapter: AdapterEmby, URL: srv.URL, Token: "tok-123"},
		httpClient: srv.Client(),
	}

	// Empty title / episode <= 0
	if id := adapter.findEpisodeItemID(context.Background(), srv.URL, "u1", StateAlignItem{SeriesTitle: "", Episode: 1}); id != "" {
		t.Fatalf("expected empty id, got %q", id)
	}
	if id := adapter.findEpisodeItemID(context.Background(), srv.URL, "u1", StateAlignItem{SeriesTitle: "Frieren", Episode: 0}); id != "" {
		t.Fatalf("expected empty id for ep=0, got %q", id)
	}

	mode = "http-500"
	if id := adapter.findEpisodeItemID(context.Background(), srv.URL, "u1", StateAlignItem{SeriesTitle: "Frieren", Season: 1, Episode: 8}); id != "" {
		t.Fatalf("expected empty id on 500, got %q", id)
	}

	mode = "bad-json"
	if id := adapter.findEpisodeItemID(context.Background(), srv.URL, "u1", StateAlignItem{SeriesTitle: "Frieren", Season: 1, Episode: 8}); id != "" {
		t.Fatalf("expected empty id on bad json, got %q", id)
	}

	mode = "match"
	if id := adapter.findEpisodeItemID(context.Background(), srv.URL, "u1", StateAlignItem{SeriesTitle: "Frieren", Season: 0, Episode: 8}); id != "ep-108" {
		t.Fatalf("expected ep-108, got %q", id)
	}

	mode = "empty"
	if id := adapter.findEpisodeItemID(context.Background(), srv.URL, "u1", StateAlignItem{SeriesTitle: "Frieren", Season: 2, Episode: 9}); id != "" {
		t.Fatalf("expected empty id on no match, got %q", id)
	}

	// RefreshLibrary missing config
	emptyAdapter := &embyLikeAdapter{kind: AdapterJellyfin, cfg: Config{Adapter: AdapterJellyfin}}
	if err := emptyAdapter.RefreshLibrary(nil); err == nil {
		t.Fatal("expected error when URL/Token missing")
	}

	// RefreshLibrary 500
	mode = "refresh-500"
	if err := adapter.RefreshLibrary(context.Background()); err == nil {
		t.Fatal("expected error on refresh 500")
	}

	// RefreshLibrary OK + TriggerLibraryRefresh
	mode = "ok"
	if err := adapter.RefreshLibrary(nil); err != nil {
		t.Fatalf("expected refresh success, got %v", err)
	}
	triggered, err := TriggerLibraryRefresh(context.Background(), Config{Adapter: AdapterEmby, URL: srv.URL, Token: "tok"}, srv.Client())
	if err != nil || !triggered {
		t.Fatalf("expected TriggerLibraryRefresh=true, got %v err=%v", triggered, err)
	}
	triggered, err = TriggerLibraryRefresh(context.Background(), Config{Adapter: AdapterDisabled}, srv.Client())
	if err != nil || triggered {
		t.Fatalf("expected TriggerLibraryRefresh=false for disabled, got %v err=%v", triggered, err)
	}
}

func TestPhase35_ConfigHistoryAndAdapterEdges(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p35_edges.db")); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}

	// ListHistory nil db + normal db with limit clamp
	if hist, err := ListHistory(nil, 10); err != nil || len(hist) != 0 {
		t.Fatal("expected error for nil db in ListHistory")
	}
	if hist, err := ListHistory(database.DB, 0); err != nil || len(hist) != 0 {
		t.Fatalf("expected empty history, got %d err=%v", len(hist), err)
	}
	if hist, err := ListHistory(database.DB, 9999); err != nil || len(hist) != 0 {
		t.Fatalf("expected empty history with clamped limit, got %d err=%v", len(hist), err)
	}

	// SaveConfig nil db error + normal update
	if _, _, err := SaveConfig(nil, ConfigUpdate{}); err == nil {
		t.Fatal("expected error for nil db in SaveConfig")
	}
	badAdapter := "unknown_server"
	if _, _, err := SaveConfig(database.DB, ConfigUpdate{Adapter: &badAdapter}); err == nil {
		t.Fatal("expected error for invalid adapter type")
	}
	emby := string(AdapterEmby)
	u := "http://127.0.0.1:8096"
	tok := "secret-tok"
	cfg, _, err := SaveConfig(database.DB, ConfigUpdate{Adapter: &emby, URL: &u, Token: &tok})
	if err != nil || cfg.Adapter != AdapterEmby || cfg.URL != u {
		t.Fatalf("SaveConfig failed: cfg=%+v err=%v", cfg, err)
	}

	// FnMediaAdapter TestConnection without URL/SQLitePath
	fnEmpty := &FnMediaAdapter{cfg: Config{Adapter: AdapterFnMedia}}
	res := fnEmpty.TestConnection(context.Background())
	if res.OK {
		t.Fatalf("expected FnMedia TestConnection to fail when unconfigured: %+v", res)
	}

	// Emby TestConnection without URL/Token
	embyEmpty := &embyLikeAdapter{kind: AdapterEmby, cfg: Config{Adapter: AdapterEmby}}
	res = embyEmpty.TestConnection(context.Background())
	if res.OK {
		t.Fatalf("expected Emby TestConnection to fail when unconfigured: %+v", res)
	}

	// Emby AlignWatchedState with empty items returns early
	_, err = embyEmpty.AlignWatchedState(context.Background(), nil)
	if err != nil {
		t.Fatalf("expected empty AlignWatchedState no-op, got %v", err)
	}

	// FnMedia AlignWatchedState with empty items returns early
	_, err = fnEmpty.AlignWatchedState(context.Background(), nil)
	if err != nil {
		t.Fatalf("expected empty FnMedia AlignWatchedState no-op, got %v", err)
	}

	// NewAdapter unknown falls back to disabled
	if adp, _ := NewAdapter(Config{Adapter: AdapterType("weird")}, nil); adp != nil && adp.Type() != AdapterDisabled {
		t.Fatalf("expected disabled adapter for unknown type, got %v", adp.Type())
	}
}

func TestPhase35_LocalMatcherBranches(t *testing.T) {
	subs := []database.Subscription{
		{TitleCN: "葬送的芙莉莲", TitleJP: "葬送のフリーレン", Season: 1, MetadataProvider: "BGM.tv", MetadataID: "400602", TMDBID: "tv/209867", IMDBID: "tt22248376"},
		{TitleCN: "进击的巨人", TitleEN: "Attack on Titan", Season: 2, TMDBID: "1429", IMDBID: "tt2560140"},
	}
	subs[0].ID = 10
	subs[1].ID = 20
	eps := []database.Episode{
		{SubscriptionID: 10, Season: 1, Number: 1, FinalPath: "/media/Frieren/S01E01.mkv"},
	}
	matcher := buildLocalMatcher(subs, eps)

	// 1. BGM ID match
	if sub, ok := matcher.matchWatched(WatchedEpisode{BangumiID: "400602"}); !ok || sub.ID != 10 {
		t.Fatalf("expected BGM ID match, got ok=%v id=%d", ok, sub.ID)
	}
	// 2. Full path & basename match
	if sub, ok := matcher.matchWatched(WatchedEpisode{FilePath: "/media/Frieren/S01E01.mkv"}); !ok || sub.ID != 10 {
		t.Fatalf("expected full path match, got ok=%v id=%d", ok, sub.ID)
	}
	if sub, ok := matcher.matchWatched(WatchedEpisode{FilePath: "/other/dir/S01E01.mkv"}); !ok || sub.ID != 10 {
		t.Fatalf("expected basename match, got ok=%v id=%d", ok, sub.ID)
	}
	// 3. TMDB exact season & fallback season
	if sub, ok := matcher.matchWatched(WatchedEpisode{TMDBID: "209867", Season: 1}); !ok || sub.ID != 10 {
		t.Fatalf("expected TMDB exact season match, got ok=%v id=%d", ok, sub.ID)
	}
	if sub, ok := matcher.matchWatched(WatchedEpisode{TMDBID: "1429", Season: 9}); !ok || sub.ID != 20 {
		t.Fatalf("expected TMDB fallback match, got ok=%v id=%d", ok, sub.ID)
	}
	// 4. IMDB match
	if sub, ok := matcher.matchWatched(WatchedEpisode{IMDBID: "tt2560140", Season: 2}); !ok || sub.ID != 20 {
		t.Fatalf("expected IMDB match, got ok=%v id=%d", ok, sub.ID)
	}
	// 5. Title & OriginalTitle match + empty miss
	if sub, ok := matcher.matchWatched(WatchedEpisode{OriginalTitle: "Attack on Titan", Season: 2}); !ok || sub.ID != 20 {
		t.Fatalf("expected OriginalTitle match, got ok=%v id=%d", ok, sub.ID)
	}
	if _, ok := matcher.matchWatched(WatchedEpisode{}); ok {
		t.Fatal("expected empty watched episode not to match")
	}
	if _, ok := matcher.matchWatched(WatchedEpisode{SeriesTitle: "Totally Unknown Anime"}); ok {
		t.Fatal("expected unknown title not to match")
	}
}
