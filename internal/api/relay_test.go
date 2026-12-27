package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/relay"
)

type relayLocalDLStub struct {
	stubDownloader
	tasks   []core.DownloadTask
	paused  []string
	resumed []string
	deleted []string
}

func (s *relayLocalDLStub) List(context.Context) ([]core.DownloadTask, error) {
	return s.tasks, nil
}
func (s *relayLocalDLStub) Pause(_ context.Context, hash string) error {
	s.paused = append(s.paused, hash)
	return nil
}
func (s *relayLocalDLStub) Resume(_ context.Context, hash string) error {
	s.resumed = append(s.resumed, hash)
	return nil
}
func (s *relayLocalDLStub) Delete(_ context.Context, hash string, _ bool) error {
	s.deleted = append(s.deleted, hash)
	return nil
}

func TestRelayConfigReadWriteRedactionAndHotSwitch(t *testing.T) {
	setupTestDB(t)
	srv := &Server{downloader: downloader.NewDynamicDownloader(&relayLocalDLStub{})}

	// 1. 默认配置检查
	w := webRequest(srv, http.MethodGet, "/api/relay/config", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /api/relay/config 异常: code=%d cc=%q body=%s", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
	}
	var cfg relay.ConfigView
	if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.MinSpeedKBps != 50 || cfg.StallMinutes != 25 || cfg.MaxConcurrent != 2 || cfg.TransferMode != "http_pull" || !cfg.CleanupRemoteAfterVerify {
		t.Fatalf("默认配置不符合预期: %+v", cfg)
	}
	if cfg.RemoteQBPass != "" || cfg.RemoteQBPassConfigured || cfg.TransferPass != "" || cfg.TransferPassConfigured {
		t.Fatalf("初始密码状态异常: %+v", cfg)
	}

	// 2. 写入敏感密码并检查脱敏返回
	updateBody := `{
		"enabled": true,
		"dry_run": true,
		"remote_qb_url": "https://remote-qb.example.com:8080",
		"remote_qb_user": "relay-admin",
		"remote_qb_pass": "qb-top-secret-123",
		"min_speed_kbps": 64,
		"stall_minutes": 20,
		"max_concurrent": 3,
		"transfer_mode": "webdav",
		"transfer_base_url": "https://dav.example.com/files",
		"transfer_user": "dav-user",
		"transfer_pass": "dav-top-secret-456",
		"remote_dir": "/downloads/relay",
		"bandwidth_limit_kbps": 2048,
		"cleanup_remote_after_verify": true
	}`
	w = webRequest(srv, http.MethodPut, "/api/relay/config", updateBody)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT /api/relay/config 失败: code=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "qb-top-secret-123") || strings.Contains(w.Body.String(), "dav-top-secret-456") {
		t.Fatalf("PUT 响应泄露明文密码: %s", w.Body.String())
	}
	var saved relay.ConfigView
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.RemoteQBPass != relay.RedactedSecret || !saved.RemoteQBPassConfigured || saved.TransferPass != relay.RedactedSecret || !saved.TransferPassConfigured {
		t.Fatalf("PUT 脱敏字段异常: %+v", saved)
	}

	// 3. GET 脱敏检查 + 通用 /api/settings 也不得泄露密码
	w = webRequest(srv, http.MethodGet, "/api/relay/config", "")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "qb-top-secret-123") || strings.Contains(w.Body.String(), "dav-top-secret-456") {
		t.Fatalf("GET /api/relay/config 泄露密码或失败: %d %s", w.Code, w.Body.String())
	}
	wSettings := webRequest(srv, http.MethodGet, "/api/settings", "")
	if strings.Contains(wSettings.Body.String(), "qb-top-secret-123") || strings.Contains(wSettings.Body.String(), "dav-top-secret-456") {
		t.Fatalf("GET /api/settings 泄露中转密码: %s", wSettings.Body.String())
	}

	// 4. 留空密码或传脱敏掩码更新其他字段，必须保留原密码并热切换 transfer_mode
	w = webRequest(srv, http.MethodPut, "/api/relay/config", `{
		"transfer_mode": "sftp_rsync",
		"ssh_host": "relay.example.com",
		"ssh_port": 2222,
		"ssh_key_path": "/root/.ssh/id_ed25519",
		"remote_qb_pass": "",
		"transfer_pass": "********"
	}`)
	if w.Code != http.StatusOK {
		t.Fatalf("热切换 sftp_rsync 失败: %d %s", w.Code, w.Body.String())
	}
	rawCfg, err := relay.LoadConfig(database.DB)
	if err != nil {
		t.Fatal(err)
	}
	if rawCfg.RemoteQBPass != "qb-top-secret-123" || rawCfg.TransferPass != "dav-top-secret-456" {
		t.Fatalf("留空或掩码覆盖了原密码: qb=%q tx=%q", rawCfg.RemoteQBPass, rawCfg.TransferPass)
	}
	if rawCfg.TransferMode != "sftp_rsync" || rawCfg.SSHPort != 2222 || rawCfg.SSHHost != "relay.example.com" {
		t.Fatalf("热切换字段未持久化: %+v", rawCfg)
	}

	// 5. 参数边界校验 & 未知字段拒绝
	for _, badBody := range []string{
		`{"transfer_mode":"ftp"}`,
		`{"max_concurrent":0}`,
		`{"remote_qb_url":"ftp://invalid.example.com"}`,
		`{"unknown_relay_field":true}`,
	} {
		w = webRequest(srv, http.MethodPut, "/api/relay/config", badBody)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("非法请求 %s 应返回 400，实际 %d %s", badBody, w.Code, w.Body.String())
		}
	}
}

func TestRelayTestScanAndTaskControlEndpoints(t *testing.T) {
	setupTestDB(t)

	// Mock 远程 qB 与 WebDAV 端点（仅本地 httptest.Server）
	mockQB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_ = r.ParseForm()
			if r.FormValue("username") == "admin" && r.FormValue("password") == "qbpass" {
				http.SetCookie(w, &http.Cookie{Name: "SID", Value: "ok", Path: "/"})
				_, _ = w.Write([]byte("Ok."))
				return
			}
			_, _ = w.Write([]byte("Fails."))
		case "/api/v2/app/version":
			if c, err := r.Cookie("SID"); err != nil || c.Value != "ok" {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("v5.1.0"))
		case "/api/v2/torrents/delete":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockQB.Close()

	mockDAV := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "dav" || p != "davpass" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMultiStatus)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer mockDAV.Close()

	oldTime := time.Now().Add(-40 * time.Minute).UTC()
	slowHash := strings.Repeat("a", 40)
	localStub := &relayLocalDLStub{
		tasks: []core.DownloadTask{
			{
				Hash:           slowHash,
				Name:           "Slow Show - 01",
				Status:         "stalledDL",
				SpeedDown:      0,
				Progress:       0.05,
				Size:           4096,
				SavePath:       t.TempDir(),
				AddedAt:        &oldTime,
				LastActivityAt: &oldTime,
			},
		},
	}
	srv := &Server{downloader: downloader.NewDynamicDownloader(localStub)}

	// 保存配置并通过 POST /api/relay/test 验证连通性
	saveBody := `{
		"enabled": true,
		"dry_run": false,
		"remote_qb_url": "` + mockQB.URL + `",
		"remote_qb_user": "admin",
		"remote_qb_pass": "qbpass",
		"transfer_mode": "webdav",
		"transfer_base_url": "` + mockDAV.URL + `",
		"transfer_user": "dav",
		"transfer_pass": "davpass"
	}`
	if w := webRequest(srv, http.MethodPut, "/api/relay/config", saveBody); w.Code != http.StatusOK {
		t.Fatalf("save failed: %d %s", w.Code, w.Body.String())
	}

	w := webRequest(srv, http.MethodPost, "/api/relay/test", `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/relay/test 失败: %d %s", w.Code, w.Body.String())
	}
	var testRes relay.TestResult
	if err := json.Unmarshal(w.Body.Bytes(), &testRes); err != nil {
		t.Fatal(err)
	}
	if !testRes.Success || !testRes.RemoteQB.OK || testRes.RemoteQB.Version != "v5.1.0" || !testRes.Transfer.OK || testRes.Transfer.Mode != "webdav" {
		t.Fatalf("连通性测试结果异常: %+v", testRes)
	}

	// 手动 dry-run 慢种扫描：不应暂停本地任务
	w = webRequest(srv, http.MethodPost, "/api/relay/scan", `{"dry_run":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/relay/scan 失败: %d %s", w.Code, w.Body.String())
	}
	var scanRep relay.ScanReport
	if err := json.Unmarshal(w.Body.Bytes(), &scanRep); err != nil {
		t.Fatal(err)
	}
	if !scanRep.DryRun || len(scanRep.Eligible) != 1 || len(localStub.paused) != 0 {
		t.Fatalf("dry-run 扫描异常: rep=%+v paused=%v", scanRep, localStub.paused)
	}

	// 插入一条活动任务，测试列表查询、取消、重试与 404/409 边界
	row := database.RelayTask{
		TorrentName:   "Relay Item",
		LocalHash:     slowHash,
		RemoteHash:    slowHash,
		TransferMode:  "webdav",
		State:         relay.StateRemoteDownloading,
		LocalSavePath: t.TempDir(),
	}
	if err := database.DB.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	w = webRequest(srv, http.MethodGet, "/api/relay/tasks?status=active", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/relay/tasks 失败: %d %s", w.Code, w.Body.String())
	}
	var listRes relay.TaskListResponse
	if err := json.Unmarshal(w.Body.Bytes(), &listRes); err != nil {
		t.Fatal(err)
	}
	if listRes.ActiveCount != 1 || len(listRes.Tasks) != 1 || listRes.Tasks[0].ID != row.ID {
		t.Fatalf("任务列表响应异常: %+v", listRes)
	}

	// 活动任务不允许直接重试 -> 409
	w = webRequest(srv, http.MethodPost, "/api/relay/tasks/1/retry", "")
	if w.Code != http.StatusConflict {
		t.Fatalf("活动任务重试应返回 409，实际 %d %s", w.Code, w.Body.String())
	}

	// 取消任务 -> 200 & 本地恢复
	w = webRequest(srv, http.MethodPost, "/api/relay/tasks/1/cancel", "")
	if w.Code != http.StatusOK {
		t.Fatalf("取消任务失败: %d %s", w.Code, w.Body.String())
	}
	var cancelled relay.TaskView
	if err := json.Unmarshal(w.Body.Bytes(), &cancelled); err != nil {
		t.Fatal(err)
	}
	if cancelled.State != relay.StateCancelled || len(localStub.resumed) != 1 {
		t.Fatalf("取消后状态或本地恢复异常: view=%+v resumed=%v", cancelled, localStub.resumed)
	}

	// 取消后的任务支持重试 -> 200
	w = webRequest(srv, http.MethodPost, "/api/relay/tasks/1/retry", "")
	if w.Code != http.StatusOK {
		t.Fatalf("重试已取消任务失败: %d %s", w.Code, w.Body.String())
	}
	var retried relay.TaskView
	if err := json.Unmarshal(w.Body.Bytes(), &retried); err != nil {
		t.Fatal(err)
	}
	if retried.RetryCount != 1 || retried.State != relay.StateDetectedSlow {
		t.Fatalf("重试状态异常: %+v", retried)
	}

	// 不存在的任务 ID -> 404
	w = webRequest(srv, http.MethodPost, "/api/relay/tasks/999/cancel", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("不存在任务应返回 404，实际 %d", w.Code)
	}
}
