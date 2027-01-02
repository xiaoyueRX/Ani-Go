package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
)

type fakeMCPDownloader struct {
	mu           sync.Mutex
	name         string
	tasks        map[string]core.DownloadTask
	available    bool
	added        []core.TorrentItem
	paused       []string
	resumed      []string
	deleted      []string
	deleteFiles  map[string]bool
	onDeleteHook func()
}

func newFakeMCPDownloader() *fakeMCPDownloader {
	return &fakeMCPDownloader{
		name:        "qbittorrent",
		tasks:       make(map[string]core.DownloadTask),
		available:   true,
		deleteFiles: make(map[string]bool),
	}
}

func (f *fakeMCPDownloader) Name() string { return f.name }

func (f *fakeMCPDownloader) Add(_ context.Context, item core.TorrentItem, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, item)
	return nil
}

func (f *fakeMCPDownloader) AddWithID(_ context.Context, item core.TorrentItem, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, item)
	return "fake-id-001", nil
}

func (f *fakeMCPDownloader) List(_ context.Context) ([]core.DownloadTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]core.DownloadTask, 0, len(f.tasks))
	for _, t := range f.tasks {
		out = append(out, t)
	}
	return out, nil
}

func (f *fakeMCPDownloader) GetStatus(_ context.Context, hash string) (core.DownloadTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.tasks[strings.ToLower(hash)]; ok {
		return t, nil
	}
	if t, ok := f.tasks[hash]; ok {
		return t, nil
	}
	return core.DownloadTask{}, fmt.Errorf("not found: %s", hash)
}

func (f *fakeMCPDownloader) Delete(_ context.Context, hash string, deleteFiles bool) error {
	if f.onDeleteHook != nil {
		f.onDeleteHook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, hash)
	f.deleteFiles[hash] = deleteFiles
	delete(f.tasks, strings.ToLower(hash))
	return nil
}

func (f *fakeMCPDownloader) Pause(_ context.Context, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paused = append(f.paused, hash)
	return nil
}

func (f *fakeMCPDownloader) Resume(_ context.Context, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resumed = append(f.resumed, hash)
	return nil
}

func (f *fakeMCPDownloader) IsAvailable(_ context.Context) bool { return f.available }

func (f *fakeMCPDownloader) GetAppVersion(_ context.Context) (string, error) { return "5.0.0", nil }

func (f *fakeMCPDownloader) GetTransferSnapshot(_ context.Context) (core.QBTransferSnapshot, error) {
	return core.QBTransferSnapshot{ConnectionStatus: "connected", DHTNodes: 100}, nil
}

func (f *fakeMCPDownloader) Category() string { return "ani-go" }

func TestDownloadTools_AddControlDeleteAndGuards(t *testing.T) {
	setupMCPTestDB(t)
	dl := newFakeMCPDownloader()
	oldTime := time.Now().Add(-2 * time.Hour)

	const (
		hashManaged = "1111111111111111111111111111111111111111"
		hashSeed    = "2222222222222222222222222222222222222222"
		hashPaused  = "3333333333333333333333333333333333333333"
		hashOrphan  = "4444444444444444444444444444444444444444"
	)

	dl.tasks[hashManaged] = core.DownloadTask{
		Hash: hashManaged, Name: "Managed Show 01", Status: "downloading",
		Category: "ani-go", SavePath: "/downloads/show1", Progress: 0.5, AddedAt: &oldTime,
	}
	dl.tasks[hashSeed] = core.DownloadTask{
		Hash: hashSeed, Name: "Seeding Show 02", Status: "uploading",
		Category: "ani-go", SavePath: "/TV/Show2", Progress: 1.0, Ratio: 1.5, SeedingTime: 3600, AddedAt: &oldTime,
	}
	dl.tasks[hashPaused] = core.DownloadTask{
		Hash: hashPaused, Name: "Other Paused", Status: "pausedDL",
		Category: "other", SavePath: "/downloads/other", Progress: 0.2, AddedAt: &oldTime,
	}

	// Episode references hashManaged so delete_files must be blocked.
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: 1, Season: 1, Number: 1, Status: "organized",
		TorrentHash: hashManaged, FinalPath: "/TV/Show1/S01E01.mkv",
	}).Error; err != nil {
		t.Fatalf("seed episode: %v", err)
	}

	deleteMu := &sync.Mutex{}
	var deleteMuHeld bool
	dl.onDeleteHook = func() {
		if deleteMu.TryLock() {
			deleteMu.Unlock()
			deleteMuHeld = false
			return
		}
		deleteMuHeld = true
	}

	srv := NewServer(func() string { return "tok" })
	srv.RegisterDownloadTools(DownloadToolsDeps{Downloader: dl, DeleteMu: deleteMu})

	// 1. add_download validation + success
	if r := callRegisteredTool(t, srv, "add_download", map[string]any{}); !r.IsError {
		t.Fatalf("expected missing url/magnet error, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "add_download", map[string]any{"magnet": "http://not-magnet"}); !r.IsError {
		t.Fatalf("expected invalid magnet error, got %+v", r)
	}
	r := callRegisteredTool(t, srv, "add_download", map[string]any{
		"magnet": "magnet:?xt=urn:btih:1111111111111111111111111111111111111111",
		"title":  "Frieren",
	})
	if r.IsError || !strings.Contains(r.Content[0].Text, "fake-id-001") {
		t.Fatalf("unexpected add_download: %+v", r)
	}

	// 2. pause_download / resume_download
	if r := callRegisteredTool(t, srv, "pause_download", map[string]any{"hash": hashManaged}); r.IsError {
		t.Fatalf("pause_download failed: %+v", r)
	}
	if r := callRegisteredTool(t, srv, "resume_download", map[string]any{"hash": hashPaused}); r.IsError {
		t.Fatalf("resume_download failed: %+v", r)
	}

	// 3. pause_all_downloads scope=all guard
	if r := callRegisteredTool(t, srv, "pause_all_downloads", map[string]any{"scope": "all"}); !r.IsError || !strings.Contains(r.Content[0].Text, "confirm_all=true") {
		t.Fatalf("expected scope=all without confirm_all blocked, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "pause_all_downloads", map[string]any{"scope": "all", "confirm_all": true}); r.IsError {
		t.Fatalf("pause_all scope=all failed: %+v", r)
	}
	if r := callRegisteredTool(t, srv, "resume_all_downloads", map[string]any{"scope": "managed"}); r.IsError {
		t.Fatalf("resume_all managed failed: %+v", r)
	}

	// 4. test_downloader rejects credentials & draft fields
	for _, bad := range []map[string]any{
		{"password": "pw"},
		{"secret": "sec"},
		{"token": "tok"},
		{"host": "http://127.0.0.1:8080"},
		{"use_saved_credentials": true},
	} {
		if res := callRegisteredTool(t, srv, "test_downloader", bad); !res.IsError || !strings.Contains(res.Content[0].Text, "安全拦截") {
			t.Fatalf("expected test_downloader reject %v, got %+v", bad, res)
		}
	}
	if res := callRegisteredTool(t, srv, "test_downloader", map[string]any{}); res.IsError || !strings.Contains(res.Content[0].Text, `"success": true`) {
		t.Fatalf("test_downloader saved failed: %+v", res)
	}

	// 5. delete_download: default dry_run=true, missing confirm, seeding protection, tracked file protection, DeleteMu held
	res := callRegisteredTool(t, srv, "delete_download", map[string]any{"hash": hashManaged})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"dry_run": true`) || len(dl.deleted) != 0 {
		t.Fatalf("expected dry_run zero delete, got %+v deleted=%v", res, dl.deleted)
	}
	res = callRegisteredTool(t, srv, "delete_download", map[string]any{"hash": hashManaged, "dry_run": false})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "confirm=true") {
		t.Fatalf("expected confirm guard, got %+v", res)
	}
	res = callRegisteredTool(t, srv, "delete_download", map[string]any{"hash": hashSeed, "dry_run": false, "confirm": true})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "做种保护") {
		t.Fatalf("expected seeding protection, got %+v", res)
	}
	res = callRegisteredTool(t, srv, "delete_download", map[string]any{"hash": hashManaged, "dry_run": false, "confirm": true, "delete_files": true})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "剧集记录引用") {
		t.Fatalf("expected tracked episode file guard, got %+v", res)
	}
	// /TV path guard when deleting files on unmanaged torrent
	dl.tasks[hashOrphan] = core.DownloadTask{
		Hash: hashOrphan, Name: "TV Path Orphan", Status: "pausedDL",
		Category: "ani-go", SavePath: "/TV/SomeShow", Progress: 0.1, AddedAt: &oldTime,
	}
	res = callRegisteredTool(t, srv, "delete_download", map[string]any{"hash": hashOrphan, "dry_run": false, "confirm": true, "delete_files": true})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "路径防线") {
		t.Fatalf("expected /TV path guard, got %+v", res)
	}
	// Safe real delete (delete_files=false, non-seeding) holds DeleteMu
	res = callRegisteredTool(t, srv, "delete_download", map[string]any{"hash": hashManaged, "dry_run": false, "confirm": true})
	if res.IsError || !deleteMuHeld {
		t.Fatalf("expected safe delete holding DeleteMu, err=%+v held=%v", res, deleteMuHeld)
	}
}

func TestDownloadTools_OrphanCleanupAndSeedCleanup(t *testing.T) {
	setupMCPTestDB(t)
	dl := newFakeMCPDownloader()
	oldTime := time.Now().Add(-3 * time.Hour)
	const hashOrphan = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	dl.tasks[hashOrphan] = core.DownloadTask{
		Hash: hashOrphan, Name: "Orphan Torrent", Status: "pausedDL",
		Category: "ani-go", SavePath: "/downloads/orphan", Progress: 0.1, AddedAt: &oldTime,
	}

	deleteMu := &sync.Mutex{}
	var deleteMuHeld bool
	dl.onDeleteHook = func() {
		if deleteMu.TryLock() {
			deleteMu.Unlock()
			deleteMuHeld = false
			return
		}
		deleteMuHeld = true
	}
	reloaded := false
	srv := NewServer(func() string { return "tok" })
	srv.RegisterDownloadTools(DownloadToolsDeps{
		Downloader:      dl,
		DeleteMu:        deleteMu,
		SettingsMu:      &sync.Mutex{},
		ReloadIntervals: func() { reloaded = true },
	})

	// 1. qb_orphan_cleanup preview -> issues confirm_token, zero deletes
	prev := callRegisteredTool(t, srv, "qb_orphan_cleanup", map[string]any{"grace_minutes": float64(10)})
	if prev.IsError || len(dl.deleted) != 0 {
		t.Fatalf("orphan preview failed: %+v", prev)
	}
	var prevObj map[string]any
	if err := json.Unmarshal([]byte(prev.Content[0].Text), &prevObj); err != nil {
		t.Fatalf("unmarshal preview: %v", err)
	}
	tok, _ := prevObj["confirm_token"].(string)
	if tok == "" {
		t.Fatalf("expected confirm_token issued, got %+v", prevObj)
	}

	// Missing confirm, missing token, delete_files escalation, wrong hash all blocked
	if r := callRegisteredTool(t, srv, "qb_orphan_cleanup", map[string]any{"dry_run": false, "hashes": []any{hashOrphan}, "confirm_token": tok}); !r.IsError {
		t.Fatalf("expected missing confirm blocked, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "qb_orphan_cleanup", map[string]any{"dry_run": false, "confirm": true, "hashes": []any{hashOrphan}}); !r.IsError {
		t.Fatalf("expected missing token blocked, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "qb_orphan_cleanup", map[string]any{"dry_run": false, "confirm": true, "confirm_token": tok, "hashes": []any{hashOrphan}, "delete_files": true, "confirm_delete_files": true}); !r.IsError {
		t.Fatalf("expected delete_files escalation blocked, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "qb_orphan_cleanup", map[string]any{"dry_run": false, "confirm": true, "confirm_token": tok, "hashes": []any{"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}); !r.IsError {
		t.Fatalf("expected out-of-scope hash blocked, got %+v", r)
	}

	// Valid execute consumes token and holds DeleteMu
	execRes := callRegisteredTool(t, srv, "qb_orphan_cleanup", map[string]any{
		"dry_run": false, "confirm": true, "confirm_token": tok, "hashes": []any{hashOrphan},
	})
	if execRes.IsError || !deleteMuHeld || !strings.Contains(execRes.Content[0].Text, hashOrphan) {
		t.Fatalf("expected orphan cleanup success holding DeleteMu, res=%+v held=%v", execRes, deleteMuHeld)
	}
	// Replay of consumed token must fail
	if r := callRegisteredTool(t, srv, "qb_orphan_cleanup", map[string]any{"dry_run": false, "confirm": true, "confirm_token": tok, "hashes": []any{hashOrphan}}); !r.IsError {
		t.Fatalf("expected replayed token blocked, got %+v", r)
	}

	// 2. seed cleanup config / update / preview / run guards
	if r := callRegisteredTool(t, srv, "get_seed_cleanup_config", map[string]any{}); r.IsError {
		t.Fatalf("get_seed_cleanup_config failed: %+v", r)
	}
	if r := callRegisteredTool(t, srv, "update_seed_cleanup_config", map[string]any{"api_key": "x"}); !r.IsError {
		t.Fatalf("expected sensitive key rejected, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "update_seed_cleanup_config", map[string]any{"interval": "12h", "min_seed_days": float64(5)}); r.IsError || !reloaded {
		t.Fatalf("expected seed config updated & reloaded, res=%+v reloaded=%v", r, reloaded)
	}
	if got := seedcleanup.LoadConfig(database.DB); got.Interval != "12h" || got.MinSeedDays != 5 {
		t.Fatalf("unexpected saved seed cleanup config: %+v", got)
	}
	if r := callRegisteredTool(t, srv, "preview_seed_cleanup", map[string]any{"dry_run": false}); r.IsError || !strings.Contains(r.Content[0].Text, `"dry_run": true`) {
		t.Fatalf("expected preview_seed_cleanup forced dry_run=true, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "run_seed_cleanup", map[string]any{}); r.IsError || !strings.Contains(r.Content[0].Text, `"dry_run": true`) {
		t.Fatalf("expected run_seed_cleanup default dry_run=true, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "run_seed_cleanup", map[string]any{"dry_run": false}); !r.IsError || !strings.Contains(r.Content[0].Text, "confirm=true") {
		t.Fatalf("expected run_seed_cleanup confirm guard, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "run_seed_cleanup", map[string]any{"dry_run": false, "confirm": true}); r.IsError {
		t.Fatalf("expected run_seed_cleanup execute ok, got %+v", r)
	}
}

func TestDownloadTools_NilDepsGraceful(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	srv := NewServer(func() string { return "tok" })
	srv.RegisterDownloadTools(DownloadToolsDeps{})

	cases := map[string]map[string]any{
		"add_download":               {"magnet": "magnet:?xt=urn:btih:1111111111111111111111111111111111111111"},
		"pause_download":             {"hash": "abc"},
		"resume_download":            {"hash": "abc"},
		"pause_all_downloads":        {},
		"resume_all_downloads":       {},
		"delete_download":            {"hash": "abc"},
		"test_downloader":            {},
		"qb_orphan_cleanup":          {},
		"get_seed_cleanup_config":    {},
		"update_seed_cleanup_config": {},
		"preview_seed_cleanup":       {},
		"run_seed_cleanup":           {},
	}
	for name, args := range cases {
		res := callRegisteredTool(t, srv, name, args)
		if !res.IsError {
			t.Fatalf("expected graceful error for nil deps on %s, got %+v", name, res)
		}
	}
}
