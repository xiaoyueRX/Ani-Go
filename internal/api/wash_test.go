package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
)

type washDeleteRecorder struct {
	stubDownloader
	deleted []string
}

func (d *washDeleteRecorder) Delete(_ context.Context, hash string, _ bool) error {
	d.deleted = append(d.deleted, hash)
	return nil
}

func writeValidMKVForAPI(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, size)
	copy(data, []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x86, 0x81, 0x01, 0x42, 0xF7, 0x81})
	for i := 12; i < len(data); i++ {
		data[i] = byte((i % 251) + 1)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWashConfigHotSwitchAndProtection(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	// 1. 默认配置：关闭、delayed 模式、24h 缓冲
	w := webRequest(s, http.MethodGet, "/api/wash/config", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /api/wash/config 失败: code=%d body=%s", w.Code, w.Body.String())
	}
	var got washConfigResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Config.Enabled || got.Config.DryRun || got.Config.CleanupPolicy != wash.CleanupPolicyDelayed || got.Config.CleanupDelayHours != 24 {
		t.Fatalf("默认配置不符合预期: %+v", got.Config)
	}

	// 2. 热切换为 immediate + 开启洗版 + 自定义字幕组权重
	updateBody := `{
		"enabled": true,
		"dry_run": true,
		"min_score_delta": 80,
		"cleanup_policy": "immediate",
		"cleanup_delay_hours": 12,
		"subgroup_weights": [
			{"name": "LoliHouse", "aliases": ["SweetSub"], "score": 320},
			{"name": "ANi", "score": 150}
		]
	}`
	w = webRequest(s, http.MethodPut, "/api/wash/config", updateBody)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT /api/wash/config 失败: code=%d body=%s", w.Code, w.Body.String())
	}
	var updated washConfigResponse
	if err := json.Unmarshal(w.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if !updated.Config.Enabled || !updated.Config.DryRun || updated.Config.CleanupPolicy != wash.CleanupPolicyImmediate || updated.Config.MinScoreDelta != 80 {
		t.Fatalf("热更新后配置不匹配: %+v", updated.Config)
	}

	// 3. 热切回 delayed 且 delay<=0 时自动回落 24h
	w = webRequest(s, http.MethodPut, "/api/wash/config", `{"enabled":true,"dry_run":false,"min_score_delta":60,"cleanup_policy":"delayed","cleanup_delay_hours":0}`)
	if w.Code != http.StatusOK {
		t.Fatalf("切回 delayed 失败: code=%d body=%s", w.Code, w.Body.String())
	}
	var backDelayed washConfigResponse
	if err := json.Unmarshal(w.Body.Bytes(), &backDelayed); err != nil {
		t.Fatal(err)
	}
	if backDelayed.Config.CleanupPolicy != wash.CleanupPolicyDelayed || backDelayed.Config.CleanupDelayHours != 24 {
		t.Fatalf("delayed 默认 24h 缓冲未生效: %+v", backDelayed.Config)
	}

	// 4. 非法 cleanup_policy 返回 400
	w = webRequest(s, http.MethodPut, "/api/wash/config", `{"cleanup_policy":"purge_now"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法策略应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}

	// 5. 通用 PUT /api/settings 不得覆盖 WASH_CONFIG_JSON
	w = webRequest(s, http.MethodPut, "/api/settings", `{"settings":{"WASH_CONFIG_JSON":"{\"enabled\":false,\"cleanup_policy\":\"broken\"}"}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings 响应异常: %d %s", w.Code, w.Body.String())
	}
	w = webRequest(s, http.MethodGet, "/api/wash/config", "")
	var afterGeneric washConfigResponse
	if err := json.Unmarshal(w.Body.Bytes(), &afterGeneric); err != nil {
		t.Fatal(err)
	}
	if !afterGeneric.Config.Enabled || afterGeneric.Config.CleanupPolicy != wash.CleanupPolicyDelayed {
		t.Fatalf("WASH_CONFIG_JSON 被通用 settings 接口覆盖: %+v", afterGeneric.Config)
	}
}

func TestSubscriptionWashOverrideAndReset(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()
	sub := seedSubscription(t, database.Subscription{TitleCN: "葬送的芙莉莲"})

	// 全局先开启 delayed 24h
	w := webRequest(s, http.MethodPut, "/api/wash/config", `{"enabled":true,"dry_run":false,"min_score_delta":50,"cleanup_policy":"delayed","cleanup_delay_hours":24}`)
	if w.Code != http.StatusOK {
		t.Fatalf("设置全局洗版失败: %d %s", w.Code, w.Body.String())
	}

	// 初始无覆盖
	path := fmt.Sprintf("/api/subscriptions/%d/wash", sub.ID)
	w = webRequest(s, http.MethodGet, path, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET 订阅洗版失败: %d %s", w.Code, w.Body.String())
	}
	var got subscriptionWashResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.HasOverride || !got.Effective.Enabled || got.Effective.CleanupPolicy != wash.CleanupPolicyDelayed {
		t.Fatalf("订阅初始洗版配置不符: %+v", got)
	}

	// 单订阅覆盖为 immediate + dry_run=true + min_score_delta=120
	w = webRequest(s, http.MethodPut, path, `{"dry_run":true,"min_score_delta":120,"cleanup_policy":"immediate"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT 订阅洗版覆盖失败: %d %s", w.Code, w.Body.String())
	}
	var overridden subscriptionWashResponse
	if err := json.Unmarshal(w.Body.Bytes(), &overridden); err != nil {
		t.Fatal(err)
	}
	if !overridden.HasOverride || !overridden.Effective.DryRun || overridden.Effective.MinScoreDelta != 120 || overridden.Effective.CleanupPolicy != wash.CleanupPolicyImmediate {
		t.Fatalf("单订阅覆盖未生效: %+v", overridden)
	}

	// 非法覆盖返回 400
	w = webRequest(s, http.MethodPut, path, `{"cleanup_policy":"invalid"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法单订阅覆盖应返回 400，实际 %d", w.Code)
	}

	// 重置覆盖回到全局继承
	w = webRequest(s, http.MethodDelete, path, "")
	if w.Code != http.StatusOK {
		t.Fatalf("DELETE 重置覆盖失败: %d %s", w.Code, w.Body.String())
	}
	var resetResp subscriptionWashResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resetResp); err != nil {
		t.Fatal(err)
	}
	if resetResp.HasOverride || resetResp.Effective.DryRun || resetResp.Effective.CleanupPolicy != wash.CleanupPolicyDelayed {
		t.Fatalf("重置后未恢复全局继承: %+v", resetResp)
	}

	// 不存在的订阅返回 404
	w = webRequest(s, http.MethodGet, "/api/subscriptions/99999/wash", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("不存在订阅应返回 404，实际 %d", w.Code)
	}
}

func TestWashScoreSimulationEndpoint(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	// 空标题拒绝
	w := webRequest(s, http.MethodPost, "/api/wash/score", `{"title":"   "}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("空标题应返回 400，实际 %d", w.Code)
	}

	// 对比试算：ANi 720p WEB-DL vs LoliHouse 1080p BDRip HEVC-10bit 简繁内封
	body := `{
		"title": "[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit FLAC][简繁内封]",
		"compare_title": "[ANi] Frieren - 01 [720P][WEB-DL][AVC][CHS]"
	}`
	w = webRequest(s, http.MethodPost, "/api/wash/score", body)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/wash/score 失败: %d %s", w.Code, w.Body.String())
	}
	var resp washScoreResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Comparison == nil || !resp.Comparison.ShouldUpgrade || resp.Comparison.ScoreDelta <= 0 {
		t.Fatalf("高配 BDRip 应判定可洗版升级: %+v", resp)
	}
	if resp.Breakdown.TotalScore <= resp.Comparison.Old.TotalScore {
		t.Fatalf("新版总分应高于旧版: new=%d old=%d", resp.Breakdown.TotalScore, resp.Comparison.Old.TotalScore)
	}

	// 传入临时草稿配置，设置高 min_score_delta 触发防抖拦截
	debounceBody := `{
		"title": "[ANi] Frieren - 01 [1080P][WEB-DL][CHS]",
		"compare_title": "[ANi] Frieren - 01 [1080P][WEB-DL][CHT]",
		"config": {
			"enabled": true,
			"min_score_delta": 100,
			"cleanup_policy": "delayed",
			"cleanup_delay_hours": 24
		}
	}`
	w = webRequest(s, http.MethodPost, "/api/wash/score", debounceBody)
	if w.Code != http.StatusOK {
		t.Fatalf("防抖试算失败: %d %s", w.Code, w.Body.String())
	}
	var debounceResp washScoreResponse
	if err := json.Unmarshal(w.Body.Bytes(), &debounceResp); err != nil {
		t.Fatal(err)
	}
	if debounceResp.Comparison == nil || debounceResp.Comparison.ShouldUpgrade {
		t.Fatalf("微小分差应被 min_score_delta 防抖拦截: %+v", debounceResp.Comparison)
	}
}

func TestWashAuditListCleanupAndCancelEndpoints(t *testing.T) {
	setupTestDB(t)
	dl := &washDeleteRecorder{}
	s := newTestServer()
	s.downloader = dl

	sub := seedSubscription(t, database.Subscription{TitleCN: "孤独摇滚"})
	tmpDir := t.TempDir()

	// 构造两条待清理记录（一触发立即清理，一触发取消保留）
	oldFileA := filepath.Join(tmpDir, "ep01_old.mkv")
	newFileA := filepath.Join(tmpDir, "ep01_new.mkv")
	oldFileB := filepath.Join(tmpDir, "ep02_old.mkv")
	newFileB := filepath.Join(tmpDir, "ep02_new.mkv")
	writeValidMKVForAPI(t, oldFileA, 4096)
	writeValidMKVForAPI(t, newFileA, 8192)
	writeValidMKVForAPI(t, oldFileB, 4096)
	writeValidMKVForAPI(t, newFileB, 8192)

	after := time.Now().Add(24 * time.Hour)
	auditA := database.WashAuditLog{
		SubscriptionID:    sub.ID,
		Season:            1,
		EpisodeNumber:     1,
		OldTitle:          "[ANi] Bocchi - 01 [720p]",
		NewTitle:          "[LoliHouse] Bocchi - 01 [BDRip 1080p]",
		OldScore:          300,
		NewScore:          950,
		ScoreDelta:        650,
		OldFilePath:       oldFileA,
		NewFilePath:       newFileA,
		OldTorrentHash:    strings.Repeat("a", 40),
		NewTorrentHash:    strings.Repeat("b", 40),
		CleanupPolicy:     wash.CleanupPolicyDelayed,
		CleanupDelayHours: 24,
		CleanupAfter:      &after,
		Status:            wash.StatusPendingCleanup,
	}
	auditB := database.WashAuditLog{
		SubscriptionID:    sub.ID,
		Season:            1,
		EpisodeNumber:     2,
		OldTitle:          "[ANi] Bocchi - 02 [720p]",
		NewTitle:          "[LoliHouse] Bocchi - 02 [BDRip 1080p]",
		OldScore:          300,
		NewScore:          950,
		ScoreDelta:        650,
		OldFilePath:       oldFileB,
		NewFilePath:       newFileB,
		OldTorrentHash:    strings.Repeat("c", 40),
		NewTorrentHash:    strings.Repeat("d", 40),
		CleanupPolicy:     wash.CleanupPolicyDelayed,
		CleanupDelayHours: 24,
		CleanupAfter:      &after,
		Status:            wash.StatusPendingCleanup,
	}
	if err := database.DB.Create(&auditA).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&auditB).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 列表查询与统计
	w := webRequest(s, http.MethodGet, "/api/wash/audits?status=pending_cleanup", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/wash/audits 失败: %d %s", w.Code, w.Body.String())
	}
	var listResp washAuditListResponse
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Total != 2 || listResp.PendingCleanupCount != 2 || len(listResp.Items) != 2 {
		t.Fatalf("待清理列表计数异常: %+v", listResp)
	}
	if listResp.Items[0].SubscriptionTitle != "孤独摇滚" {
		t.Fatalf("未补全订阅标题: %+v", listResp.Items[0])
	}

	// 2. 立即清理 auditA：旧文件与旧种子被删除，状态转为 cleaned
	w = webRequest(s, http.MethodPost, fmt.Sprintf("/api/wash/audits/%d/cleanup", auditA.ID), "")
	if w.Code != http.StatusOK {
		t.Fatalf("立即清理失败: %d %s", w.Code, w.Body.String())
	}
	var cleanedItem washAuditItemResponse
	if err := json.Unmarshal(w.Body.Bytes(), &cleanedItem); err != nil {
		t.Fatal(err)
	}
	if cleanedItem.Status != wash.StatusCleaned || cleanedItem.CleanedAt == nil {
		t.Fatalf("清理后状态异常: %+v", cleanedItem)
	}
	if _, err := os.Stat(oldFileA); !os.IsNotExist(err) {
		t.Fatalf("旧版文件未被清理: %v", err)
	}
	if _, err := os.Stat(newFileA); err != nil {
		t.Fatalf("新版文件被误伤: %v", err)
	}
	if len(dl.deleted) != 1 || dl.deleted[0] != auditA.OldTorrentHash {
		t.Fatalf("旧种子清理记录异常: %v", dl.deleted)
	}

	// 重复清理返回 409 Conflict
	w = webRequest(s, http.MethodPost, fmt.Sprintf("/api/wash/audits/%d/cleanup", auditA.ID), "")
	if w.Code != http.StatusConflict {
		t.Fatalf("重复清理应返回 409，实际 %d", w.Code)
	}

	// 3. 取消 auditB 清理：旧文件保留，不删旧种子，状态转为 upgraded + cleanup_cancelled=true
	w = webRequest(s, http.MethodPost, fmt.Sprintf("/api/wash/audits/%d/cancel", auditB.ID), `{"reason":"保留旧版作对比"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("取消清理失败: %d %s", w.Code, w.Body.String())
	}
	var cancelledItem washAuditItemResponse
	if err := json.Unmarshal(w.Body.Bytes(), &cancelledItem); err != nil {
		t.Fatal(err)
	}
	if cancelledItem.Status != wash.StatusUpgraded || !cancelledItem.CleanupCancelled || cancelledItem.Reason != "保留旧版作对比" {
		t.Fatalf("取消后状态异常: %+v", cancelledItem)
	}
	if _, err := os.Stat(oldFileB); err != nil {
		t.Fatalf("取消清理后旧文件应保留: %v", err)
	}
	if len(dl.deleted) != 1 {
		t.Fatalf("取消清理不应删除旧种子: %v", dl.deleted)
	}

	// 不存在的审计 ID 返回 404
	w = webRequest(s, http.MethodPost, "/api/wash/audits/99999/cancel", `{}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("不存在审计记录应返回 404，实际 %d", w.Code)
	}
}
