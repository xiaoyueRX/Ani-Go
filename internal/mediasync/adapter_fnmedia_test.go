package mediasync

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	_ "github.com/glebarez/sqlite"
)

func TestFnMediaAdapter_EnsureTokenCachesAndHandlesErrors(t *testing.T) {
	var loginHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v/api/v1/login" {
			loginHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"token":"cached-tok-1"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	adapter := NewFnMediaAdapter(Config{
		Adapter:  AdapterFnMedia,
		URL:      srv.URL,
		Username: "demo",
		Password: "secret",
	}, srv.Client())

	tok1, err := adapter.ensureToken(context.Background(), srv.URL)
	if err != nil || tok1 != "cached-tok-1" {
		t.Fatalf("expected cached-tok-1, got tok=%q err=%v", tok1, err)
	}
	tok2, err := adapter.ensureToken(context.Background(), srv.URL)
	if err != nil || tok2 != "cached-tok-1" || loginHits.Load() != 1 {
		t.Fatalf("expected cached token reuse with 1 hit, got tok=%q hits=%d err=%v", tok2, loginHits.Load(), err)
	}

	// 401 login failure
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer failSrv.Close()
	failAdapter := NewFnMediaAdapter(Config{
		Adapter:  AdapterFnMedia,
		URL:      failSrv.URL,
		Username: "bad",
		Password: "wrong",
	}, failSrv.Client())
	if _, err := failAdapter.ensureToken(context.Background(), failSrv.URL); err == nil {
		t.Fatal("expected error on 401 login")
	}
}

func TestNormalizeFnMediaRecord_ThresholdAndDirtyFields(t *testing.T) {
	// Below threshold -> ignored
	if _, ok := normalizeFnMediaRecord(map[string]any{
		"series_title": "Demo Show",
		"episode":      3,
		"progress":     0.5,
	}, 80, "fnmedia_api"); ok {
		t.Fatal("expected record below threshold to be skipped")
	}

	// Fractional progress >= threshold & episode parsed from filename
	rec, ok := normalizeFnMediaRecord(map[string]any{
		"series_title": "Demo Show",
		"file_path":    "/media/Demo Show S02E05.mkv",
		"progress":     0.85,
		"updated_at":   float64(1735000000000),
	}, 80, "fnmedia_api")
	if !ok {
		t.Fatal("expected record >= threshold to be accepted")
	}
	if rec.Season != 2 || rec.Episode != 5 || rec.ProgressPct != 85 || rec.WatchedAt == nil {
		t.Fatalf("unexpected normalized record: %+v", rec)
	}

	// Dirty fields: missing episode everywhere -> skipped
	if _, ok := normalizeFnMediaRecord(map[string]any{
		"title":   "No Episode Number Here",
		"watched": true,
	}, 80, "fnmedia_api"); ok {
		t.Fatal("expected record without episode number to be skipped")
	}

	// Dirty progress > 100 clamped to 100
	rec, ok = normalizeFnMediaRecord(map[string]any{
		"series_title": "Clamped Show",
		"episode":      "1",
		"progress_pct": 145,
	}, 80, "fnmedia_api")
	if !ok || rec.ProgressPct != 100 || rec.Season != 1 {
		t.Fatalf("expected progress clamped to 100 and season=1, got ok=%v rec=%+v", ok, rec)
	}
}

func TestFnMediaAdapter_SQLiteFallback(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "fnmedia.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	_, err = db.Exec(`CREATE TABLE watched_episodes (
		id INTEGER PRIMARY KEY,
		series_title TEXT,
		season INTEGER,
		episode INTEGER,
		watched INTEGER,
		progress_pct REAL
	)`)
	if err != nil {
		db.Close()
		t.Fatalf("create table: %v", err)
	}
	_, err = db.Exec(`INSERT INTO watched_episodes (series_title, season, episode, watched, progress_pct) VALUES ('Fallback Anime', 1, 2, 1, 100), ('Unwatched Anime', 1, 3, 0, 20)`)
	db.Close()
	if err != nil {
		t.Fatalf("insert rows: %v", err)
	}

	// API returns 500 -> should fall back to read-only SQLite
	badAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer badAPI.Close()

	adapter := NewFnMediaAdapter(Config{
		Adapter:          AdapterFnMedia,
		URL:              badAPI.URL,
		SQLitePath:       dbPath,
		WatchedThreshold: 80,
	}, badAPI.Client())

	eps, err := adapter.FetchWatchedEpisodes(context.Background())
	if err != nil {
		t.Fatalf("expected sqlite fallback to succeed, got %v", err)
	}
	if len(eps) != 1 || eps[0].SeriesTitle != "Fallback Anime" || eps[0].Episode != 2 {
		t.Fatalf("unexpected fallback episodes: %+v", eps)
	}
}
