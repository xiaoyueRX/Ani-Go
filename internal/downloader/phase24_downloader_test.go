package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestConfiguredAndStatusHelpers(t *testing.T) {
	cfg := config.DownloadersConfig{
		Default:      "transmission",
		Transmission: config.TransmissionConfig{Host: "http://127.0.0.1:19091"},
		Aria2:        config.Aria2Config{Host: "http://127.0.0.1:16800"},
		QBittorrent:  config.QBittorrentConfig{Host: "http://127.0.0.1:18080"},
	}
	if dl := NewConfigured(cfg); dl.Name() != "Transmission" {
		t.Fatalf("expected Transmission, got %s", dl.Name())
	}
	cfg.Default = "aria2"
	if dl := NewConfigured(cfg); dl.Name() != "Aria2" {
		t.Fatalf("expected Aria2, got %s", dl.Name())
	}
	cfg.Default = "qbittorrent"
	if dl := NewConfigured(cfg); dl.Name() != "qBittorrent" {
		t.Fatalf("expected qBittorrent, got %s", dl.Name())
	}

	if !CanPause("downloading") || !CanPause("stalledDL") || CanPause("pausedDL") {
		t.Fatal("unexpected CanPause classification")
	}
	if !CanResume("pausedUP") || !CanResume("stopped") || CanResume("active") {
		t.Fatal("unexpected CanResume classification")
	}
}

type stubDownloader struct {
	name string
	add  func(ctx context.Context, item core.TorrentItem, savePath string) error
}

func (s *stubDownloader) Name() string { return s.name }
func (s *stubDownloader) Add(ctx context.Context, item core.TorrentItem, savePath string) error {
	if s.add != nil {
		return s.add(ctx, item, savePath)
	}
	return nil
}
func (s *stubDownloader) List(context.Context) ([]core.DownloadTask, error)       { return nil, nil }
func (s *stubDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (s *stubDownloader) Delete(context.Context, string, bool) error { return nil }
func (s *stubDownloader) Pause(context.Context, string) error        { return nil }
func (s *stubDownloader) Resume(context.Context, string) error       { return nil }
func (s *stubDownloader) IsAvailable(context.Context) bool           { return true }

type stubTrackedDownloader struct {
	stubDownloader
	trackedID string
}

func (s *stubTrackedDownloader) AddWithID(_ context.Context, _ core.TorrentItem, _ string) (string, error) {
	return s.trackedID, nil
}

func TestDynamicDownloaderAddWithID(t *testing.T) {
	dyn := NewDynamicDownloader(nil)
	if _, err := dyn.AddWithID(context.Background(), core.TorrentItem{}, t.TempDir()); err == nil {
		t.Fatal("expected error for nil underlying downloader")
	}

	dyn.Swap(&stubTrackedDownloader{stubDownloader: stubDownloader{name: "tracked"}, trackedID: "gid-123"})
	id, err := dyn.AddWithID(context.Background(), core.TorrentItem{InfoHash: "orig"}, t.TempDir())
	if err != nil || id != "gid-123" {
		t.Fatalf("expected tracked id gid-123, got id=%q err=%v", id, err)
	}

	called := false
	dyn.Swap(&stubDownloader{name: "plain", add: func(_ context.Context, _ core.TorrentItem, _ string) error {
		called = true
		return nil
	}})
	id, err = dyn.AddWithID(context.Background(), core.TorrentItem{InfoHash: "hash-abc"}, "")
	if err != nil || !called || id != "hash-abc" {
		t.Fatalf("expected fallback AddWithID to call Add and return InfoHash, got id=%q called=%v err=%v", id, called, err)
	}
}

func TestQBittorrentGetTorrentHashByURL(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "u", "p", "ani")

	body = `[{"hash":"first","name":"a","tags":"ani-go","category":"ani","added_on":1700000100},{"hash":"latest","name":"b","tags":"ani-go","category":"ani","added_on":1700000200}]`
	h, err := qb.GetTorrentHashByURL(context.Background(), "http://example.invalid/b.torrent")
	if err != nil || h != "latest" {
		t.Fatalf("expected latest hash, got %q err=%v", h, err)
	}

	body = `[]`
	if _, err := qb.GetTorrentHashByURL(context.Background(), "http://example.invalid/missing.torrent"); err == nil {
		t.Fatal("expected error when list is empty")
	}

	srv.Close()
	if _, err := qb.GetTorrentHashByURL(context.Background(), "http://example.invalid/err.torrent"); err == nil {
		t.Fatal("expected error when server is unreachable")
	}
}

func TestAria2AddAndConfirmSubmission(t *testing.T) {
	var calls []string
	var tellStatusResp any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		calls = append(calls, req.Method)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "aria2.addUri":
			params := req.Params
			// params = [uris, options]
			opts, _ := params[len(params)-1].(map[string]any)
			gid, _ := opts["gid"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": gid})
		case "aria2.tellStatus":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": tellStatusResp})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -1, "message": "err"}})
		}
	}))
	defer srv.Close()

	a := NewAria2(srv.URL, "")
	if a.Name() != "Aria2" {
		t.Fatalf("expected name Aria2, got %q", a.Name())
	}

	if err := a.Add(context.Background(), core.TorrentItem{Title: "ep1", URL: "http://example.invalid/ep1.torrent"}, ""); err != nil {
		t.Fatalf("unexpected Add error: %v", err)
	}

	// confirmSubmission: direct infoHash match
	tellStatusResp = map[string]any{
		"gid":      "1111222233334444",
		"status":   "active",
		"infoHash": "0123456789abcdef0123456789abcdef01234567",
	}
	if !a.confirmSubmission(context.Background(), "1111222233334444", "http://example.invalid/a.torrent", "0123456789ABCDEF0123456789ABCDEF01234567") {
		t.Fatal("expected confirmSubmission to match infoHash")
	}

	// confirmSubmission: URI match
	tellStatusResp = map[string]any{
		"gid":    "1111222233334444",
		"status": "waiting",
		"files":  []any{map[string]any{"uris": []any{map[string]any{"uri": "http://example.invalid/ep2.torrent"}}}},
	}
	if !a.confirmSubmission(context.Background(), "1111222233334444", "http://example.invalid/ep2.torrent", "") {
		t.Fatal("expected confirmSubmission to match URI")
	}

	// confirmSubmission: invalid status
	tellStatusResp = map[string]any{"gid": "1111222233334444", "status": "error"}
	if a.confirmSubmission(context.Background(), "1111222233334444", "http://example.invalid/ep2.torrent", "") {
		t.Fatal("expected confirmSubmission to reject error status")
	}

	// confirmSubmission: mismatched gid
	tellStatusResp = map[string]any{"gid": "other", "status": "active"}
	if a.confirmSubmission(context.Background(), "1111222233334444", "http://example.invalid/ep2.torrent", "") {
		t.Fatal("expected confirmSubmission to reject mismatched gid")
	}
}

func TestTransmissionNameAddDelete(t *testing.T) {
	var addMode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "torrent-add":
			switch addMode {
			case "added":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"result":    "success",
					"arguments": map[string]any{"torrent-added": map[string]any{"hashString": "hash-added"}},
				})
			case "duplicate":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"result":    "success",
					"arguments": map[string]any{"torrent-duplicate": map[string]any{"hashString": "hash-dup"}},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"result": "success", "arguments": map[string]any{}})
			}
		case "torrent-remove":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "success", "arguments": map[string]any{}})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	tr := NewTransmission(srv.URL, "", "")
	if tr.Name() != "Transmission" {
		t.Fatalf("expected name Transmission, got %q", tr.Name())
	}

	addMode = "added"
	if err := tr.Add(context.Background(), core.TorrentItem{Title: "ep1", MagnetURL: "magnet:?xt=urn:btih:abc"}, ""); err != nil {
		t.Fatalf("unexpected Add error: %v", err)
	}
	addMode = "duplicate"
	id, err := tr.AddWithID(context.Background(), core.TorrentItem{Title: "ep2", URL: "http://example.invalid/ep2.torrent"}, "")
	if err != nil || id != "hash-dup" {
		t.Fatalf("expected duplicate hash hash-dup, got id=%q err=%v", id, err)
	}
	addMode = "fallback"
	id, err = tr.AddWithID(context.Background(), core.TorrentItem{Title: "ep3", InfoHash: "fallback-hash", URL: "http://example.invalid/ep3.torrent"}, "")
	if err != nil || id != "fallback-hash" {
		t.Fatalf("expected fallback-hash, got id=%q err=%v", id, err)
	}

	if err := tr.Delete(context.Background(), "   ", false); err == nil {
		t.Fatal("expected error when deleting empty hash")
	}
	if err := tr.Delete(context.Background(), "hash-dup", true); err != nil {
		t.Fatalf("unexpected Delete error: %v", err)
	}
}

func TestPhase24FindExistingAncestor(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(filePath, []byte("ok"), 0o600); err != nil {
		t.Fatalf("write sample file: %v", err)
	}

	if got := findExistingAncestor(dir); got != dir {
		t.Fatalf("expected dir %q, got %q", dir, got)
	}
	if got := findExistingAncestor(filePath); got != dir {
		t.Fatalf("expected parent dir %q for file, got %q", dir, got)
	}
	nested := filepath.Join(dir, "a", "b", "c")
	if got := findExistingAncestor(nested); got != dir {
		t.Fatalf("expected ancestor %q for nested path, got %q", dir, got)
	}
	if got := findExistingAncestor("   "); got != "." {
		t.Fatalf("expected '.' for empty path, got %q", got)
	}
	if got := findExistingAncestor("/nonexistent-root-segment-xyz/sub"); !strings.HasPrefix(got, "/") {
		t.Fatalf("expected absolute root ancestor, got %q", got)
	}
}
