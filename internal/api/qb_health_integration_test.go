package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

func TestQBHealthAndOrphanHTTPIntegrationWithMockQB(t *testing.T) {
	setupTestDB(t)
	oldUnix := time.Now().Add(-3 * time.Hour).Unix()
	hTracked := strings.Repeat("1", 40)
	hTrackedMissing := strings.Repeat("2", 40)
	hOrphan := strings.Repeat("3", 40)
	hFailDel := strings.Repeat("4", 40)

	if err := database.DB.Create(&[]database.Episode{
		{SubscriptionID: 1, Number: 1, Status: "downloading", TorrentHash: hTracked},
		{SubscriptionID: 1, Number: 2, Status: "downloading", TorrentHash: hTrackedMissing},
	}).Error; err != nil {
		t.Fatal(err)
	}

	var (
		mu             sync.Mutex
		connStatus     = "connected"
		listStatusCode = http.StatusOK
		deleteCalls    []url.Values
		deleteFailHash = hFailDel
	)
	var loginHits atomic.Int32

	mockQB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cs := connStatus
		lCode := listStatusCode
		failHash := deleteFailHash
		mu.Unlock()

		switch r.URL.Path {
		case "/api/v2/auth/login":
			loginHits.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "mock-cookie-secret"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.3.0-integration"))
		case "/api/v2/transfer/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"connection_status": cs,
				"dht_nodes":         64,
				"dl_info_speed":     4096,
				"up_info_speed":     1024,
			})
		case "/api/v2/sync/maindata":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"server_state":{"free_space_on_disk":32212254720}}`))
		case "/api/v2/torrents/info":
			if lCode != http.StatusOK {
				http.Error(w, "upstream failure password=leakpw", lCode)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"hash": hTracked, "name": "Tracked-OK", "category": "ani-go", "state": "downloading", "progress": 0.4, "dlspeed": 4096, "added_on": oldUnix},
				{"hash": hTrackedMissing, "name": "Tracked-Missing", "category": "ani-go", "state": "missingFiles", "progress": 0.5, "added_on": oldUnix},
				{"hash": hOrphan, "name": "Orphan-OK", "category": "ani-go", "state": "stoppedDL", "progress": 0.1, "added_on": oldUnix},
				{"hash": hFailDel, "name": "Orphan-Fail", "category": "ani-go", "state": "stoppedDL", "progress": 0.1, "added_on": oldUnix},
			})
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			vals := r.PostForm
			mu.Lock()
			deleteCalls = append(deleteCalls, vals)
			mu.Unlock()
			if vals.Get("hashes") == failHash {
				http.Error(w, "delete failed cookie=topsecret", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mockQB.Close)

	srv := &Server{downloader: downloader.NewDynamicDownloader(downloader.NewQBittorrent(mockQB.URL, "admin", "secretpw", "ani-go"))}

	// 1. GET /api/downloads/qb/health backed by real QBittorrent client + httptest.Server
	w := webRequest(srv, http.MethodGet, "/api/downloads/qb/health", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("health unexpected: code=%d cc=%q body=%s", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
	}
	var report core.QBHealthReport
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Connected || report.Version != "v5.3.0-integration" || report.Stats.Total != 4 || report.Stats.MissingFiles != 1 {
		t.Fatalf("unexpected health report: %+v", report)
	}
	if loginHits.Load() < 1 {
		t.Fatal("expected mock qB login endpoint to be called")
	}

	// 2. GET /api/downloads/orphans invalid query params -> 400
	for _, q := range []string{
		"grace_minutes=-1",
		"grace_minutes=notanint",
		"protect_progress=0",
		"protect_progress=1.5",
		"protect_progress=NaN",
		"protect_progress=+Inf",
		"protect_progress=bad",
	} {
		w = webRequest(srv, http.MethodGet, "/api/downloads/orphans?"+q, "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("query %s expected 400, got %d body=%s", q, w.Code, w.Body.String())
		}
	}

	// Valid boundary protect_progress=1 succeeds
	w = webRequest(srv, http.MethodGet, "/api/downloads/orphans?protect_progress=1&check_local_files=true", "")
	if w.Code != http.StatusOK {
		t.Fatalf("valid boundary scan failed: %d %s", w.Code, w.Body.String())
	}

	// 3. POST /api/downloads/orphans/cleanup invalid JSON / trailing garbage / oversized / bounds -> 400
	badBodies := []string{
		`{invalid`,
		`{"dry_run":true}{"dry_run":false}`,
		`{"dry_run":true} trailing`,
		`{"grace_minutes":-5}`,
		`{"protect_progress":0}`,
		`{"protect_progress":1.2}`,
		`{"dry_run":false,"hashes":["not-a-hex-hash"]}`,
	}
	for _, body := range badBodies {
		w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("body=%q expected 400, got %d resp=%s", body, w.Code, w.Body.String())
		}
	}
	oversized := `{"hashes":["` + strings.Repeat("a", (1<<20)+64) + `"]}`
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", oversized)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("oversized body expected 400, got %d", w.Code)
	}

	// 4. dry_run=true with tracked non-orphan hash -> skipped as not_an_orphan_or_missing, 0 deletes
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"dry_run":true,"hashes":["`+hTracked+`"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("dry_run tracked expected 200, got %d %s", w.Code, w.Body.String())
	}
	var dryRes core.OrphanCleanupResult
	if err := json.Unmarshal(w.Body.Bytes(), &dryRes); err != nil {
		t.Fatal(err)
	}
	if len(dryRes.Skipped) != 1 || dryRes.Skipped[0].Reason != "not_an_orphan_or_missing" {
		t.Fatalf("unexpected dry_run skipped: %+v", dryRes.Skipped)
	}

	// 5. Disconnected qB: dry_run=true stays 200, dry_run=false returns 409
	mu.Lock()
	connStatus = "disconnected"
	mu.Unlock()
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"dry_run":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("disconnected dry_run=true expected 200, got %d %s", w.Code, w.Body.String())
	}
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"dry_run":false,"hashes":["`+hOrphan+`"]}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("disconnected dry_run=false expected 409, got %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	connStatus = "connected"
	mu.Unlock()

	// 6. Tracked missingFiles refuses delete_files=true even with confirm_delete_files=true
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup",
		`{"dry_run":false,"delete_files":true,"confirm_delete_files":true,"hashes":["`+hTrackedMissing+`"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("tracked missingFiles cleanup expected 200, got %d %s", w.Code, w.Body.String())
	}
	var refuseRes core.OrphanCleanupResult
	_ = json.Unmarshal(w.Body.Bytes(), &refuseRes)
	if len(refuseRes.Deleted) != 0 || len(refuseRes.Skipped) != 1 || !strings.Contains(refuseRes.Skipped[0].Reason, "refuse_delete_files_for_tracked_record") {
		t.Fatalf("expected refuse_delete_files_for_tracked_record skip, got %+v", refuseRes)
	}

	// 7. Mixed real delete: hOrphan succeeds (deleteFiles=false), hFailDel recorded in Failed with sanitized error
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup",
		`{"dry_run":false,"hashes":["`+hOrphan+`","`+hFailDel+`"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("mixed cleanup expected 200, got %d %s", w.Code, w.Body.String())
	}
	var mixRes core.OrphanCleanupResult
	_ = json.Unmarshal(w.Body.Bytes(), &mixRes)
	if len(mixRes.Deleted) != 1 || mixRes.Deleted[0].Hash != hOrphan || len(mixRes.Failed) != 1 || mixRes.Failed[0].Hash != hFailDel {
		t.Fatalf("unexpected mixed cleanup result: %+v", mixRes)
	}
	if strings.Contains(mixRes.Failed[0].Error, "topsecret") {
		t.Fatalf("failed error leaked cookie secret: %q", mixRes.Failed[0].Error)
	}
	mu.Lock()
	if len(deleteCalls) != 2 || deleteCalls[0].Get("deleteFiles") != "false" {
		mu.Unlock()
		t.Fatalf("unexpected mock qB delete calls: %+v", deleteCalls)
	}
	mu.Unlock()

	// 8. Upstream torrents/info 500 -> 502 Bad Gateway with sanitized error
	mu.Lock()
	listStatusCode = http.StatusInternalServerError
	mu.Unlock()
	w = webRequest(srv, http.MethodGet, "/api/downloads/orphans", "")
	if w.Code != http.StatusBadGateway {
		t.Fatalf("upstream 500 expected 502, got %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "leakpw") {
		t.Fatalf("upstream error leaked password: %s", w.Body.String())
	}

	// 9. Nil database -> 503 on orphan endpoints; nil downloader -> 503 on orphan endpoints
	origDB := database.DB
	database.DB = nil
	if w = webRequest(srv, http.MethodGet, "/api/downloads/orphans", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil DB scan expected 503, got %d", w.Code)
	}
	if w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil DB cleanup expected 503, got %d", w.Code)
	}
	database.DB = origDB

	srv.downloader = nil
	if w = webRequest(srv, http.MethodGet, "/api/downloads/orphans", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil downloader scan expected 503, got %d", w.Code)
	}
	if w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil downloader cleanup expected 503, got %d", w.Code)
	}
}
