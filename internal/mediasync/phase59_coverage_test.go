package mediasync

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/glebarez/sqlite"
)

func TestPhase59ExtractItemSliceAndWatchedKeys(t *testing.T) {
	// Nested data.list
	got := extractItemSlice(map[string]any{
		"data": map[string]any{
			"list": []any{
				map[string]any{"title": "Show A"},
				"skip-non-map",
				map[string]any{"title": "Show B"},
			},
		},
	})
	if len(got) != 2 || got[0]["title"] != "Show A" || got[1]["title"] != "Show B" {
		t.Fatalf("unexpected nested data.list extraction: %+v", got)
	}

	// Direct data array
	gotDirect := extractItemSlice(map[string]any{
		"data": []any{map[string]any{"id": 1}},
	})
	if len(gotDirect) != 1 {
		t.Fatalf("expected 1 item from direct data slice, got %d", len(gotDirect))
	}

	// Fallback top-level records
	gotRecords := extractItemSlice(map[string]any{
		"records": []any{map[string]any{"id": 2}},
	})
	if len(gotRecords) != 1 {
		t.Fatalf("expected 1 item from records slice, got %d", len(gotRecords))
	}

	// Empty envelope
	if gotNil := extractItemSlice(map[string]any{"status": "ok"}); gotNil != nil {
		t.Fatalf("expected nil for envelope without slices, got %+v", gotNil)
	}

	// watchedKey and subjectWatchedKey
	if k := watchedKey(42, 2, 7); k != "sub:42:s2:e7" {
		t.Fatalf("unexpected watchedKey: %q", k)
	}
	if sk := subjectWatchedKey(" 123456 ", 9); sk != "bgm:123456:e9" {
		t.Fatalf("unexpected subjectWatchedKey: %q", sk)
	}
}

func TestPhase59ReadOnlySQLiteProbeJoinAndScan(t *testing.T) {
	ctx := context.Background()
	adapter := NewFnMediaAdapter(Config{WatchedThreshold: 85}, nil)

	// Non-existent sqlite file
	if _, err := adapter.probeReadOnlySQLite(ctx, filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("expected error for missing sqlite path")
	}

	// Empty sqlite database (no tables)
	emptyPath := filepath.Join(t.TempDir(), "empty.db")
	emptyDB, err := sql.Open("sqlite", emptyPath)
	if err != nil {
		t.Fatalf("open empty db failed: %v", err)
	}
	if err := emptyDB.Ping(); err != nil {
		t.Fatalf("ping empty db failed: %v", err)
	}
	_ = emptyDB.Close()

	if _, err := adapter.probeReadOnlySQLite(ctx, emptyPath); err == nil {
		t.Fatal("expected error for empty sqlite database")
	}

	// Joined fnmedia schema: item_user_play + item
	joinedPath := filepath.Join(t.TempDir(), "fnmedia_joined.db")
	jdb, err := sql.Open("sqlite", joinedPath)
	if err != nil {
		t.Fatalf("open joined db failed: %v", err)
	}
	schema := `
	CREATE TABLE item (
		guid TEXT PRIMARY KEY,
		series_title TEXT,
		original_title TEXT,
		title TEXT,
		season_number REAL,
		episode_number REAL,
		duration REAL,
		year REAL,
		tmdb_id TEXT,
		imdb_id TEXT,
		bangumi_id TEXT,
		file_path TEXT
	);
	CREATE TABLE item_user_play (
		item_guid TEXT,
		watched REAL,
		progress REAL,
		ts REAL,
		duration REAL,
		watched_at TEXT
	);
	INSERT INTO item VALUES
		('g1', 'Frieren', 'Sousou no Frieren', 'Episode 1', 1, 1, 1440, 2023, '209867', 'tt1', '400602', '/TV/Frieren/S01E01.mkv'),
		('g2', 'Frieren', 'Sousou no Frieren', 'Episode 2', 1, 2, 1440, 2023, '209867', 'tt1', '400602', '/TV/Frieren/S01E02.mkv'),
		('g3', 'Frieren', 'Sousou no Frieren', 'Episode 3', 1, 3, 1440, 2023, '209867', 'tt1', '400602', '/TV/Frieren/S01E03.mkv');
	INSERT INTO item_user_play VALUES
		('g1', 1, 100, 1440, 1440, '2026-12-28T10:00:00Z'),
		('g2', 0, 0.92, 1325, 1440, '2026-12-28T11:00:00Z'),
		('g3', 0, 0.20, 288, 1440, '2026-12-28T12:00:00Z');
	`
	if _, err := jdb.Exec(schema); err != nil {
		_ = jdb.Close()
		t.Fatalf("seed joined db failed: %v", err)
	}
	_ = jdb.Close()

	count, err := adapter.probeReadOnlySQLite(ctx, joinedPath)
	if err != nil {
		t.Fatalf("probeReadOnlySQLite joined db failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 watched episodes (g1 watched=1, g2 progress=92%% >= 85%%), got %d", count)
	}

	// Direct queryJoinedFnMediaTables unmatched case & scanSQLiteWatchedRows error case
	roDB, err := openReadOnlySQLite(joinedPath)
	if err != nil {
		t.Fatalf("openReadOnlySQLite failed: %v", err)
	}
	defer roDB.Close()

	if _, matched, err := adapter.queryJoinedFnMediaTables(ctx, roDB, map[string]map[string]bool{
		"unrelated_table": {"id": true},
	}); err != nil || matched {
		t.Fatalf("expected unmatched=false, err=nil for unrelated tables, got matched=%v err=%v", matched, err)
	}

	if _, err := adapter.scanSQLiteWatchedRows(ctx, roDB, "SELECT * FROM non_existent_table"); err == nil {
		t.Fatal("expected error from scanSQLiteWatchedRows on invalid SQL")
	}
}
