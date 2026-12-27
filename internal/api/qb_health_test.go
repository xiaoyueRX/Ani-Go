package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

type qbHealthAPIStub struct {
	stubDownloader
	category string
	version  string
	snap     core.QBTransferSnapshot
	tasks    []core.DownloadTask
	deleted  []string
}

func (s *qbHealthAPIStub) Name() string     { return "qBittorrent" }
func (s *qbHealthAPIStub) Category() string { return s.category }
func (s *qbHealthAPIStub) GetAppVersion(context.Context) (string, error) {
	return s.version, nil
}
func (s *qbHealthAPIStub) GetTransferSnapshot(context.Context) (core.QBTransferSnapshot, error) {
	return s.snap, nil
}
func (s *qbHealthAPIStub) List(context.Context) ([]core.DownloadTask, error) {
	return s.tasks, nil
}
func (s *qbHealthAPIStub) Delete(_ context.Context, hash string, _ bool) error {
	s.deleted = append(s.deleted, hash)
	return nil
}

func TestQBHealthAndOrphanEndpoints(t *testing.T) {
	setupTestDB(t)
	oldTime := time.Now().Add(-2 * time.Hour).UTC()
	hOrphan := strings.Repeat("a", 40)
	hTracked := strings.Repeat("b", 40)
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: 1,
		Number:         1,
		Status:         "downloading",
		TorrentHash:    hTracked,
	}).Error; err != nil {
		t.Fatal(err)
	}

	stub := &qbHealthAPIStub{
		category: "ani-go",
		version:  "v5.3.1",
		snap: core.QBTransferSnapshot{
			ConnectionStatus: "connected",
			DHTNodes:         120,
			DownloadSpeed:    2048,
			UploadSpeed:      4096,
		},
		tasks: []core.DownloadTask{
			{Hash: hTracked, Name: "tracked", Status: "downloading", Category: "ani-go", SpeedDown: 2048, AddedAt: &oldTime},
			{Hash: hOrphan, Name: "orphan", Status: "stoppedDL", Category: "ani-go", Progress: 0.1, AddedAt: &oldTime},
			{Hash: strings.Repeat("c", 40), Name: "GTA6.Xbox", Status: "missingFiles", Category: "", Progress: 0, AddedAt: &oldTime},
		},
	}
	srv := &Server{downloader: downloader.NewDynamicDownloader(stub)}

	// 1. GET /api/downloads/qb/health
	w := webRequest(srv, http.MethodGet, "/api/downloads/qb/health", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("health 响应异常: code=%d cc=%q body=%s", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
	}
	var report core.QBHealthReport
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Connected || report.Version != "v5.3.1" || report.Stats.Total != 2 || report.Stats.Active != 1 || report.Stats.Paused != 1 {
		t.Fatalf("health 诊断结果异常: %+v", report)
	}

	// 2. GET /api/downloads/orphans (只读预览 + 参数校验)
	w = webRequest(srv, http.MethodGet, "/api/downloads/orphans?grace_minutes=bad", "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("期望 400，实际 %d", w.Code)
	}
	w = webRequest(srv, http.MethodGet, "/api/downloads/orphans", "")
	if w.Code != http.StatusOK {
		t.Fatalf("orphans 扫描异常: %d %s", w.Code, w.Body.String())
	}
	var scan core.OrphanScanReport
	if err := json.Unmarshal(w.Body.Bytes(), &scan); err != nil {
		t.Fatal(err)
	}
	if !scan.DryRun || scan.OrphanCount != 1 || scan.Orphans[0].Hash != hOrphan {
		t.Fatalf("orphans 结果异常: %+v", scan)
	}

	// 3. POST /api/downloads/orphans/cleanup 默认 dry_run=true（空 body）
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", "")
	if w.Code != http.StatusOK {
		t.Fatalf("默认 dry-run 异常: %d %s", w.Code, w.Body.String())
	}
	var dryRes core.OrphanCleanupResult
	if err := json.Unmarshal(w.Body.Bytes(), &dryRes); err != nil {
		t.Fatal(err)
	}
	if !dryRes.DryRun || len(stub.deleted) != 0 || len(dryRes.Candidates) != 1 {
		t.Fatalf("默认 dry-run 不应删除: res=%+v deleted=%v", dryRes, stub.deleted)
	}

	// 4. 未知字段与安全边界校验
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"unknown_field":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应返回 400，实际 %d", w.Code)
	}
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"dry_run":false}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("dry_run=false 空 hashes 应返回 400，实际 %d", w.Code)
	}
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"dry_run":false,"hashes":["`+hOrphan+`"],"delete_files":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未确认 delete_files 应返回 400，实际 %d", w.Code)
	}

	// 5. 断网返回 409
	stub.snap.ConnectionStatus = "disconnected"
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"dry_run":false,"hashes":["`+hOrphan+`"]}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("断网状态应返回 409，实际 %d body=%s", w.Code, w.Body.String())
	}
	stub.snap.ConnectionStatus = "connected"

	// 6. 显式 dry_run=false + 明确孤儿 hash -> 执行清理
	w = webRequest(srv, http.MethodPost, "/api/downloads/orphans/cleanup", `{"dry_run":false,"hashes":["`+hOrphan+`"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("清理孤儿失败: %d %s", w.Code, w.Body.String())
	}
	if len(stub.deleted) != 1 || stub.deleted[0] != hOrphan {
		t.Fatalf("期望删除 %s，实际 %v", hOrphan, stub.deleted)
	}

	// 7. 未配置下载器返回 503
	srv.downloader = nil
	if w = webRequest(srv, http.MethodGet, "/api/downloads/qb/health", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil 下载器应返回 503，实际 %d", w.Code)
	}
}

func TestDownloadQueueFiltersUnmanagedTorrentsByDefault(t *testing.T) {
	setupTestDB(t)
	oldTime := time.Now().Add(-2 * time.Hour).UTC()
	hManaged := strings.Repeat("d", 40)
	hUnmanaged := strings.Repeat("e", 40)
	stub := &qbHealthAPIStub{
		category: "ani-go",
		tasks: []core.DownloadTask{
			{Hash: hManaged, Name: "Frieren EP01", Status: "downloading", Category: "ani-go", AddedAt: &oldTime},
			{Hash: hUnmanaged, Name: "GTA6.Xbox", Status: "missingFiles", Category: "", AddedAt: &oldTime},
		},
	}
	srv := &Server{downloader: downloader.NewDynamicDownloader(stub)}

	w := webRequest(srv, http.MethodGet, "/api/downloads", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/downloads failed: %d %s", w.Code, w.Body.String())
	}
	var managedList []struct{ Hash string }
	if err := json.Unmarshal(w.Body.Bytes(), &managedList); err != nil {
		t.Fatal(err)
	}
	if len(managedList) != 1 || managedList[0].Hash != hManaged {
		t.Fatalf("expected only Ani-Go managed torrent, got %+v", managedList)
	}

	wAll := webRequest(srv, http.MethodGet, "/api/downloads?scope=all", "")
	var allList []struct{ Hash string }
	if err := json.Unmarshal(wAll.Body.Bytes(), &allList); err != nil {
		t.Fatal(err)
	}
	if len(allList) != 2 {
		t.Fatalf("expected 2 torrents with scope=all, got %+v", allList)
	}
}
