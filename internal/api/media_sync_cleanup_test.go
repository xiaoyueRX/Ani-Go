package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
)

type seedCleanupAPIStub struct {
	stubDownloader
	tasks       []core.DownloadTask
	deleted     []string
	deleteFiles []bool
}

func (s *seedCleanupAPIStub) Name() string { return "qBittorrent" }
func (s *seedCleanupAPIStub) List(context.Context) ([]core.DownloadTask, error) {
	return s.tasks, nil
}
func (s *seedCleanupAPIStub) Delete(_ context.Context, hash string, deleteFiles bool) error {
	s.deleted = append(s.deleted, hash)
	s.deleteFiles = append(s.deleteFiles, deleteFiles)
	return nil
}

func TestBGMTokenGuardAPIAndHotSettingsCheck(t *testing.T) {
	setupTestDB(t)
	var activeToken atomic.Value
	activeToken.Store("tok-live-1")

	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v0/me" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+activeToken.Load().(string) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":7,"username":"tester","nickname":"测试者"}`))
	}))
	defer bgmSrv.Close()

	srv := &Server{md: metadata.NewBGMTVProvider("", []string{bgmSrv.URL})}

	// 1. 初始未配置状态 -> unconfigured
	w := webRequest(srv, http.MethodGet, "/api/bgm/token/status", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status 响应异常: %d %s", w.Code, w.Body.String())
	}
	var st mediasync.BGMTokenStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Status != mediasync.BGMTokenStatusUnconfigured {
		t.Fatalf("预期 unconfigured，得到: %+v err=%v", st, err)
	}

	// 2. 通过设置页 PUT /api/settings 热更新 BGMTV_USER_TOKEN，立即触发热校验生效
	payload := `{"settings":{"BGMTV_USER_TOKEN":"tok-live-1","BGMTV_MIRROR_DOMAINS":"` + bgmSrv.URL + `"}}`
	w = webRequest(srv, http.MethodPut, "/api/settings", payload)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings 失败: %d %s", w.Code, w.Body.String())
	}
	var updateResp struct {
		Message        string                   `json:"message"`
		BGMTokenStatus mediasync.BGMTokenStatus `json:"bgm_token_status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &updateResp); err != nil || updateResp.BGMTokenStatus.Status != mediasync.BGMTokenStatusValid || updateResp.BGMTokenStatus.Username != "tester" {
		t.Fatalf("热更新 Token 未立即触发有效校验: %s", w.Body.String())
	}

	// 3. 模拟远端令牌失效 (401)，调用 POST /api/bgm/token/check 立即检测到 expired 并持久化
	activeToken.Store("tok-rotated-2")
	w = webRequest(srv, http.MethodPost, "/api/bgm/token/check", `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/bgm/token/check 失败: %d %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Status != mediasync.BGMTokenStatusExpired || st.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("预期 expired/401，得到: %+v", st)
	}
	var alertCount int64
	if err := database.DB.Model(&database.NotificationAlert{}).Where("event_type = ?", notify.EventFaultBGMToken401).Count(&alertCount).Error; err != nil {
		t.Fatal(err)
	}
	if alertCount != 1 {
		t.Fatalf("预期触发 1 条 fault.bgm_token_401 站内告警，实际 %d", alertCount)
	}

	// 4. 临时探测一个新令牌（不覆盖 DB 持久化状态）
	w = webRequest(srv, http.MethodPost, "/api/bgm/token/check", `{"token":"tok-rotated-2"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("临时令牌探测失败: %d %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Status != mediasync.BGMTokenStatusValid {
		t.Fatalf("临时令牌探测预期 valid，得到: %+v", st)
	}
	// DB 中持久化状态仍保持 expired（未被临时探测覆盖）
	w = webRequest(srv, http.MethodGet, "/api/bgm/token/status", "")
	_ = json.Unmarshal(w.Body.Bytes(), &st)
	if st.Status != mediasync.BGMTokenStatusExpired {
		t.Fatalf("临时探测不应篡改已持久化状态，实际: %+v", st)
	}
}

func TestMediaSyncEndpoints_HotSwitchAndIdempotentRun(t *testing.T) {
	setupTestDB(t)
	now := time.Now().UTC()

	sub := database.Subscription{
		TitleCN:          "孤独摇滚！",
		Season:           1,
		MetadataProvider: "BGM.tv",
		MetadataID:       "328609",
		TMDBID:           "197067",
	}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Status:         "organized",
		FinalPath:      "/TV/Bocchi/S01E01.mkv",
		OrganizedAt:    &now,
	}).Error; err != nil {
		t.Fatal(err)
	}

	var bgmPutCount atomic.Int32
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v0/users/-/collections/328609/episodes":
			_, _ = w.Write([]byte(`{"total":1,"data":[{"episode":{"id":5501,"subject_id":328609,"type":0,"ep":1,"sort":1},"type":0}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v0/users/-/collections/328609":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/v0/users/-/collections/-/episodes/5501":
			bgmPutCount.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer bgmSrv.Close()

	fnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v/api/v1/sys/info":
			_, _ = w.Write([]byte(`{"code":0,"data":{"server_name":"FN-Mock","version":"2.0.0"}}`))
		case "/v/api/v1/play/list":
			_, _ = w.Write([]byte(`{"code":0,"data":{"list":[{"series_title":"孤独摇滚！","season":1,"episode":1,"watched":true,"tmdb_id":"197067"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fnSrv.Close()

	var reloadCalls int
	srv := &Server{
		md:              metadata.NewBGMTVProvider("bgm-tok", []string{bgmSrv.URL}),
		reloadIntervals: func() { reloadCalls++ },
	}

	// 1. 拒绝非法适配器
	w := webRequest(srv, http.MethodPut, "/api/mediasync/config", `{"adapter":"unknown_srv"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法适配器应返回 400，实际 %d", w.Code)
	}

	// 2. 热切换为 fnmedia 并保存脱敏凭据
	w = webRequest(srv, http.MethodPut, "/api/mediasync/config", `{
		"adapter":"fnmedia",
		"url":"`+fnSrv.URL+`",
		"token":"fn-secret",
		"sync_enabled":true,
		"sync_direction":"bidirectional",
		"sync_interval":"15m"
	}`)
	if w.Code != http.StatusOK || reloadCalls != 1 {
		t.Fatalf("保存 mediasync 配置失败: code=%d reload=%d body=%s", w.Code, reloadCalls, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "fn-secret") {
		t.Fatal("响应中禁止泄露明文媒体服务器 Token")
	}

	// 3. 测试连接
	w = webRequest(srv, http.MethodPost, "/api/mediasync/test", `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("测试连接失败: %d %s", w.Code, w.Body.String())
	}
	var connRes mediasync.ConnectionTestResult
	if err := json.Unmarshal(w.Body.Bytes(), &connRes); err != nil || !connRes.OK || connRes.ServerName != "FN-Mock" {
		t.Fatalf("连通测试响应异常: %+v", connRes)
	}

	// 4. 首次手动同步 -> 推送 BGM 点格子 1 次
	w = webRequest(srv, http.MethodPost, "/api/mediasync/run", `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("首次手动同步失败: %d %s", w.Code, w.Body.String())
	}
	var rep mediasync.SyncReport
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil || rep.PushedToBGM != 1 || bgmPutCount.Load() != 1 {
		t.Fatalf("首次同步结果异常: %+v puts=%d", rep, bgmPutCount.Load())
	}

	// 5. 第二次手动同步 -> 幂等跳过，不重复提交
	w = webRequest(srv, http.MethodPost, "/api/mediasync/run", `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("二次手动同步失败: %d %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rep)
	if rep.PushedToBGM != 0 || rep.SkippedDuplicate != 1 || bgmPutCount.Load() != 1 {
		t.Fatalf("二次同步幂等失败: %+v puts=%d", rep, bgmPutCount.Load())
	}

	// 6. 查询同步历史
	w = webRequest(srv, http.MethodGet, "/api/mediasync/history?limit=10", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"total":1`) {
		t.Fatalf("同步历史查询异常: %d %s", w.Code, w.Body.String())
	}
}

func TestSeedCleanupEndpoints_DryRunAndPathGuardProtection(t *testing.T) {
	setupTestDB(t)
	now := time.Now().UTC()
	oldOrg := now.Add(-20 * 24 * time.Hour)

	hSafe := strings.Repeat("a", 40)
	hDangerTV := strings.Repeat("b", 40)

	if err := database.DB.Create(&database.Episode{
		SubscriptionID: 1, Season: 1, Number: 1, Status: "organized",
		TorrentHash: hSafe, FinalPath: "/TV/Anime/Safe/S01E01.mkv", OrganizedAt: &oldOrg, Watched: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: 1, Season: 1, Number: 2, Status: "organized",
		TorrentHash: hDangerTV, FinalPath: "/TV/Anime/Danger/S01E02.mkv", OrganizedAt: &oldOrg, Watched: true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	stub := &seedCleanupAPIStub{
		tasks: []core.DownloadTask{
			{Hash: hSafe, Name: "Safe-Download-Seed", Progress: 1, Status: "uploading", SavePath: "/downloads/anime", ContentPath: "/downloads/anime/s01e01.mkv", Size: 1024, Ratio: 1.5, SeedingTime: 10 * 86400},
			{Hash: hDangerTV, Name: "Danger-Media-Seed", Progress: 1, Status: "uploading", SavePath: "/TV/Anime/Danger", ContentPath: "/TV/Anime/Danger/S01E02.mkv", Size: 2048, Ratio: 3.0, SeedingTime: 20 * 86400},
		},
	}
	srv := &Server{downloader: downloader.NewDynamicDownloader(stub)}

	// 1. 热更新配置 + 校验非法模式
	w := webRequest(srv, http.MethodPut, "/api/seedcleanup/config", `{"mode":"bad_mode"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法清种模式应返回 400，实际 %d", w.Code)
	}
	w = webRequest(srv, http.MethodPut, "/api/seedcleanup/config", `{"enabled":true,"dry_run":true,"mode":"either","min_seed_days":7,"imported_age_days":14,"min_ratio":1.0,"delete_files":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("更新清旧种配置失败: %d %s", w.Code, w.Body.String())
	}

	// 2. POST /api/seedcleanup/preview 始终 dry_run=true，绝不删除
	w = webRequest(srv, http.MethodPost, "/api/seedcleanup/preview", `{"dry_run":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("preview 失败: %d %s", w.Code, w.Body.String())
	}
	var preview seedcleanup.CleanupReport
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.DryRun || preview.EligibleCount != 1 || preview.RejectedPathCount != 1 || len(stub.deleted) != 0 {
		t.Fatalf("preview 结果异常: %+v deleted=%v", preview, stub.deleted)
	}

	// 3. POST /api/seedcleanup/run 不传 dry_run 时默认 dry_run=true（安全默认）
	w = webRequest(srv, http.MethodPost, "/api/seedcleanup/run", `{}`)
	if w.Code != http.StatusOK || len(stub.deleted) != 0 {
		t.Fatalf("未传 dry_run 时不得触发实删: code=%d deleted=%v", w.Code, stub.deleted)
	}

	// 4. 显式 dry_run=false 执行：仅删除下载目录 hSafe，硬拒绝 /TV 下的 hDangerTV
	w = webRequest(srv, http.MethodPost, "/api/seedcleanup/run", `{"dry_run":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("实删执行失败: %d %s", w.Code, w.Body.String())
	}
	var execRep seedcleanup.CleanupReport
	if err := json.Unmarshal(w.Body.Bytes(), &execRep); err != nil {
		t.Fatal(err)
	}
	if execRep.DryRun || execRep.DeletedCount != 1 || execRep.RejectedPathCount != 1 || len(stub.deleted) != 1 || stub.deleted[0] != hSafe {
		t.Fatalf("实删结果异常（必须只删安全下载目录并硬拒绝 /TV）: %+v deleted=%v", execRep, stub.deleted)
	}
	if !stub.deleteFiles[0] {
		t.Fatalf("下载目录安全种子应允许 deleteFiles=true，实际 %v", stub.deleteFiles)
	}
}
