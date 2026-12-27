package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestAria2_JSONRPC_LifecycleAndErrors(t *testing.T) {
	t.Setenv("DISK_MIN_FREE_GB", "0")
	var (
		mu         sync.Mutex
		methods    []string
		authTokens []string
		pausedGID  string
		resumedGID string
		removedGID string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      int             `json:"id"`
			Method  string          `json:"method"`
			Params  []any           `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		mu.Lock()
		methods = append(methods, req.Method)
		if len(req.Params) > 0 {
			if tok, ok := req.Params[0].(string); ok && strings.HasPrefix(tok, "token:") {
				authTokens = append(authTokens, tok)
			}
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "aria2.addUri":
			opts := req.Params[2].(map[string]any)
			gid := opts["gid"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": gid})
		case "aria2.tellActive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": []map[string]any{
					{
						"gid":             "0123456789abcdef",
						"infoHash":        "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
						"status":          "active",
						"totalLength":     "1000",
						"completedLength": "500",
						"downloadSpeed":   "100",
						"dir":             "/downloads",
						"files":           []map[string]any{{"path": "/downloads/ep01.mkv"}},
					},
				},
			})
		case "aria2.tellWaiting":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": []any{}})
		case "aria2.tellStopped":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": []map[string]any{
					{
						"gid":             "fedcba9876543210",
						"status":          "complete",
						"totalLength":     "2000",
						"completedLength": "2000",
						"dir":             "/downloads",
						"bittorrent": map[string]any{
							"infoHash": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
							"info":     map[string]any{"name": "Completed Show"},
						},
					},
				},
			})
		case "aria2.pause":
			mu.Lock()
			pausedGID = req.Params[1].(string)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": pausedGID})
		case "aria2.unpause":
			mu.Lock()
			resumedGID = req.Params[1].(string)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": resumedGID})
		case "aria2.remove":
			target := req.Params[1].(string)
			if target == "fedcba9876543210" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0", "id": req.ID,
					"error": map[string]any{"code": 1, "message": "Active Download not found"},
				})
				return
			}
			mu.Lock()
			removedGID = target
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": target})
		case "aria2.removeDownloadResult":
			mu.Lock()
			removedGID = req.Params[1].(string)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": "OK"})
		case "aria2.tellStatus":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"error": map[string]any{"code": 1, "message": "GID not found"},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"error": map[string]any{"code": -32601, "message": "Method not found"},
			})
		}
	}))
	defer srv.Close()

	a := NewAria2(srv.URL, "secret123")
	ctx := context.Background()

	// Add
	gid, err := a.AddWithID(ctx, core.TorrentItem{
		Title:     "Test Anime",
		MagnetURL: "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}, t.TempDir())
	if err != nil {
		t.Fatalf("AddWithID failed: %v", err)
	}
	if len(gid) != 16 {
		t.Fatalf("expected 16-char hex GID, got %q", gid)
	}

	// Empty URL validation
	if _, err := a.AddWithID(ctx, core.TorrentItem{Title: "Empty"}, t.TempDir()); err == nil {
		t.Fatal("expected error for empty download URL")
	}

	// List
	tasks, err := a.List(ctx)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	if tasks[0].Status != "active" || tasks[0].Name != "ep01.mkv" || tasks[0].Progress != 0.5 {
		t.Fatalf("unexpected active task: %+v", tasks[0])
	}
	if tasks[1].Status != "completed" || tasks[1].Name != "Completed Show" {
		t.Fatalf("unexpected stopped task: %+v", tasks[1])
	}

	// Pause & Resume
	if err := a.Pause(ctx, "0123456789abcdef"); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if err := a.Resume(ctx, "0123456789abcdef"); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}

	// Delete active & stopped fallback
	if err := a.Delete(ctx, "0123456789abcdef", false); err != nil {
		t.Fatalf("Delete active failed: %v", err)
	}
	if err := a.Delete(ctx, "fedcba9876543210", false); err != nil {
		t.Fatalf("Delete stopped fallback failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if pausedGID != "0123456789abcdef" || resumedGID != "0123456789abcdef" || removedGID != "fedcba9876543210" {
		t.Fatalf("unexpected GIDs: paused=%s resumed=%s removed=%s", pausedGID, resumedGID, removedGID)
	}
	if len(authTokens) == 0 || authTokens[0] != "token:secret123" {
		t.Fatalf("expected token:secret123 prefix, got %v", authTokens)
	}
}

func TestAria2_ErrorCodeMappingAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "aria2.pause" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"error": map[string]any{"code": 22, "message": "Unauthorized"},
			})
			return
		}
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	a := NewAria2(srv.URL, "wrong")
	err := a.Pause(context.Background(), "0123456789abcdef")
	if err == nil || !strings.Contains(err.Error(), "[22]") || !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("expected mapped JSON-RPC error [22], got %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err = a.call(ctx, "aria2.getVersion", nil)
	if err == nil {
		t.Fatal("expected timeout error on slow RPC server")
	}
}
