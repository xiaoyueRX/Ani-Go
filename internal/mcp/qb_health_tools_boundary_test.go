package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"gorm.io/gorm"
)

func TestStreamableHTTP_QBHealthToolsIntegrationWithMockQB(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.Episode{}, &database.DownloadRecord{}, &database.Setting{}); err != nil {
		t.Fatal(err)
	}
	origDB := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = origDB })

	var deleteHits atomic.Int32
	oldUnix := time.Now().Add(-3 * time.Hour).Unix()
	hOrphan := strings.Repeat("d", 40)
	hTracked := strings.Repeat("e", 40)
	if err := db.Create(&database.Episode{
		SubscriptionID: 1,
		Number:         1,
		Status:         "downloading",
		TorrentHash:    hTracked,
	}).Error; err != nil {
		t.Fatal(err)
	}

	mockQB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "mock-sid-secret"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.1.9-mock"))
		case "/api/v2/transfer/info":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"connection_status":"connected","dht_nodes":42,"dl_info_speed":8192,"up_info_speed":2048}`))
		case "/api/v2/sync/maindata":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"server_state":{"free_space_on_disk":21474836480}}`))
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{
					"hash":     hTracked,
					"name":     "Tracked-EP01",
					"category": "ani-go",
					"state":    "downloading",
					"progress": 0.5,
					"dlspeed":  8192,
					"added_on": oldUnix,
				},
				{
					"hash":     hOrphan,
					"name":     "Orphan-Mock-Item",
					"category": "ani-go",
					"state":    "stoppedDL",
					"progress": 0.1,
					"added_on": oldUnix,
				},
			})
		case "/api/v2/torrents/delete":
			deleteHits.Add(1)
			http.Error(w, "should never delete via MCP preview", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mockQB.Close)

	const token = "mcp-qb-token"
	dl := downloader.NewQBittorrent(mockQB.URL, "admin", "s3cr3t", "ani-go")
	srv := NewServer(func() string { return token })
	srv.RegisterQBHealthTools(dl)
	ts := httptest.NewServer(http.HandlerFunc(srv.HandleStreamableHTTP))
	t.Cleanup(func() {
		srv.Close()
		ts.Close()
	})

	sessID := initStreamableTestSession(t, ts.URL, token)

	// 1. qb_health_check via Streamable HTTP /mcp
	healthResp := doMCPRequest(t, http.MethodPost, ts.URL, token, sessID, "", "", "application/json",
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"qb_health_check","arguments":{}}}`)
	healthRPC := decodeRPCResponse(t, healthResp)
	if healthResp.StatusCode != http.StatusOK || healthRPC.Error != nil {
		t.Fatalf("qb_health_check RPC failed: status=%d rpc=%+v", healthResp.StatusCode, healthRPC)
	}
	healthRaw, _ := json.Marshal(healthRPC.Result)
	healthText := string(healthRaw)
	if !strings.Contains(healthText, "v5.1.9-mock") || !strings.Contains(healthText, "DHT: 42") {
		t.Fatalf("unexpected qb_health_check output: %s", healthText)
	}
	if strings.Contains(healthText, "s3cr3t") || strings.Contains(healthText, "mock-sid-secret") {
		t.Fatalf("qb_health_check leaked credential: %s", healthText)
	}

	// 2. qb_orphan_preview via Streamable HTTP /mcp (read-only, never hits delete endpoint)
	prevResp := doMCPRequest(t, http.MethodPost, ts.URL, token, sessID, "", "", "application/json",
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"qb_orphan_preview","arguments":{"limit":5}}}`)
	prevRPC := decodeRPCResponse(t, prevResp)
	if prevResp.StatusCode != http.StatusOK || prevRPC.Error != nil {
		t.Fatalf("qb_orphan_preview RPC failed: status=%d rpc=%+v", prevResp.StatusCode, prevRPC)
	}
	prevRaw, _ := json.Marshal(prevRPC.Result)
	if !strings.Contains(string(prevRaw), "Orphan-Mock-Item") || deleteHits.Load() != 0 {
		t.Fatalf("unexpected qb_orphan_preview output=%s deleteHits=%d", string(prevRaw), deleteHits.Load())
	}

	// 3. Invalid argument types/lower bound return tool error (isError=true); limit>50 clamps to 50
	clampResp := doMCPRequest(t, http.MethodPost, ts.URL, token, sessID, "", "", "application/json",
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"qb_orphan_preview","arguments":{"limit":51}}}`)
	clampRPC := decodeRPCResponse(t, clampResp)
	clampRaw, _ := json.Marshal(clampRPC.Result)
	var clampTR ToolCallResult
	_ = json.Unmarshal(clampRaw, &clampTR)
	if clampResp.StatusCode != http.StatusOK || clampRPC.Error != nil || clampTR.IsError {
		t.Fatalf("limit=51 should clamp cleanly, got status=%d rpc=%+v", clampResp.StatusCode, clampRPC)
	}
	for _, argsJSON := range []string{
		`{"limit":0}`,
		`{"limit":-5}`,
		`{"limit":"abc"}`,
		`{"check_local_files":"yes"}`,
	} {
		resp := doMCPRequest(t, http.MethodPost, ts.URL, token, sessID, "", "", "application/json",
			`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"qb_orphan_preview","arguments":`+argsJSON+`}}`)
		rpc := decodeRPCResponse(t, resp)
		if resp.StatusCode != http.StatusOK || rpc.Error != nil {
			t.Fatalf("args=%s unexpected RPC error: status=%d rpc=%+v", argsJSON, resp.StatusCode, rpc)
		}
		raw, _ := json.Marshal(rpc.Result)
		var tr ToolCallResult
		_ = json.Unmarshal(raw, &tr)
		if !tr.IsError {
			t.Fatalf("args=%s expected tool isError=true, got %s", argsJSON, string(raw))
		}
	}

	// 4. Nil database guard for qb_orphan_preview
	database.DB = nil
	nilDBResp := doMCPRequest(t, http.MethodPost, ts.URL, token, sessID, "", "", "application/json",
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"qb_orphan_preview","arguments":{}}}`)
	nilDBRPC := decodeRPCResponse(t, nilDBResp)
	raw, _ := json.Marshal(nilDBRPC.Result)
	var tr ToolCallResult
	_ = json.Unmarshal(raw, &tr)
	if !tr.IsError {
		t.Fatalf("expected isError=true when database is nil, got %s", string(raw))
	}

	// 5. Nil downloader guard
	nilSrv := NewServer(func() string { return token })
	nilSrv.RegisterQBHealthTools(nil)
	res, err := nilSrv.CallTool(context.Background(), "qb_health_check", nil)
	if err != nil || res == nil || !res.IsError {
		t.Fatalf("expected isError=true for nil downloader, got res=%+v err=%v", res, err)
	}
}
