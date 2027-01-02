package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/relay"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
)

func TestWashTools_LifecycleGuardsAndOverrides(t *testing.T) {
	setupMCPTestDB(t)
	dl := newFakeMCPDownloader()
	const hashOld = "5555555555555555555555555555555555555555"
	dl.tasks[hashOld] = core.DownloadTask{
		Hash: hashOld, Name: "Old Release", Status: "uploading",
		Ratio: 1.2, SeedingTime: 1800, Progress: 1.0,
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

	enabled := true
	sub := database.Subscription{TitleCN: "Test Anime", Season: 1, Enabled: &enabled}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	audit := database.WashAuditLog{
		SubscriptionID: sub.ID, Season: 1, EpisodeNumber: 1,
		OldTitle: "[GroupA] Show - 01 [720p]", NewTitle: "[LoliHouse] Show - 01 [1080p HEVC]",
		OldTorrentHash: hashOld, Status: wash.StatusPendingCleanup,
	}
	if err := database.DB.Create(&audit).Error; err != nil {
		t.Fatalf("create audit: %v", err)
	}
	auditCancel := database.WashAuditLog{
		SubscriptionID: sub.ID, Season: 1, EpisodeNumber: 2,
		OldTitle: "[GroupA] Show - 02 [720p]", Status: wash.StatusPendingCleanup,
	}
	if err := database.DB.Create(&auditCancel).Error; err != nil {
		t.Fatalf("create cancel audit: %v", err)
	}

	srv := NewServer(func() string { return "tok" })
	srv.RegisterWashTools(WashDeps{Downloader: dl, DeleteMu: deleteMu, SettingsMu: &sync.Mutex{}})

	// 1. wash config get/update + sensitive rejection
	if r := callRegisteredTool(t, srv, "get_wash_config", map[string]any{}); r.IsError {
		t.Fatalf("get_wash_config failed: %+v", r)
	}
	if r := callRegisteredTool(t, srv, "update_wash_config", map[string]any{"secret": "nope"}); !r.IsError {
		t.Fatalf("expected sensitive key rejected, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "update_wash_config", map[string]any{"min_score_delta": float64(80), "cleanup_policy": "delayed", "cleanup_delay_hours": float64(12)}); r.IsError {
		t.Fatalf("update_wash_config failed: %+v", r)
	}

	// 2. score_wash_candidate
	scoreRes := callRegisteredTool(t, srv, "score_wash_candidate", map[string]any{
		"title":         "[LoliHouse] Show - 01 [1080p HEVC]",
		"compare_title": "[Unknown] Show - 01 [720p]",
	})
	if scoreRes.IsError || !strings.Contains(scoreRes.Content[0].Text, `"comparison"`) || !strings.Contains(scoreRes.Content[0].Text, "关闭状态") {
		t.Fatalf("unexpected score_wash_candidate: %+v", scoreRes)
	}

	// 3. list_wash_audits
	listRes := callRegisteredTool(t, srv, "list_wash_audits", map[string]any{"status": "pending_cleanup"})
	if listRes.IsError || !strings.Contains(listRes.Content[0].Text, `"total": 2`) {
		t.Fatalf("unexpected list_wash_audits: %+v", listRes)
	}

	// 4. cleanup_wash_audit: default dry_run=true, missing confirm, seeding guard, real cleanup holding DeleteMu
	prev := callRegisteredTool(t, srv, "cleanup_wash_audit", map[string]any{"audit_id": float64(audit.ID)})
	if prev.IsError || !strings.Contains(prev.Content[0].Text, `"dry_run": true`) || !strings.Contains(prev.Content[0].Text, `"seeding_protected": true`) || len(dl.deleted) != 0 {
		t.Fatalf("unexpected cleanup dry_run: %+v deleted=%v", prev, dl.deleted)
	}
	if r := callRegisteredTool(t, srv, "cleanup_wash_audit", map[string]any{"audit_id": float64(audit.ID), "dry_run": false}); !r.IsError || !strings.Contains(r.Content[0].Text, "confirm=true") {
		t.Fatalf("expected confirm guard, got %+v", r)
	}
	if r := callRegisteredTool(t, srv, "cleanup_wash_audit", map[string]any{"audit_id": float64(audit.ID), "dry_run": false, "confirm": true}); !r.IsError || !strings.Contains(r.Content[0].Text, "正在做种") {
		t.Fatalf("expected seeding protection, got %+v", r)
	}
	res := callRegisteredTool(t, srv, "cleanup_wash_audit", map[string]any{"audit_id": float64(audit.ID), "dry_run": false, "confirm": true, "allow_seeding": true})
	if res.IsError || !deleteMuHeld {
		t.Fatalf("expected cleanup_wash_audit success holding DeleteMu, res=%+v held=%v", res, deleteMuHeld)
	}

	// 5. cancel_wash_audit
	cancelRes := callRegisteredTool(t, srv, "cancel_wash_audit", map[string]any{"audit_id": float64(auditCancel.ID), "reason": "keep old"})
	if cancelRes.IsError || !strings.Contains(cancelRes.Content[0].Text, `"cleanup_cancelled": true`) {
		t.Fatalf("unexpected cancel_wash_audit: %+v", cancelRes)
	}

	// 6. subscription wash get/update/reset
	if r := callRegisteredTool(t, srv, "update_subscription_wash", map[string]any{
		"subscription_id": float64(sub.ID),
		"override":        map[string]any{"min_score_delta": float64(120)},
	}); r.IsError || !strings.Contains(r.Content[0].Text, `"has_override": true`) {
		t.Fatalf("update_subscription_wash failed: %+v", r)
	}
	if r := callRegisteredTool(t, srv, "get_subscription_wash", map[string]any{"subscription_id": float64(sub.ID)}); r.IsError || !strings.Contains(r.Content[0].Text, `"has_override": true`) {
		t.Fatalf("get_subscription_wash failed: %+v", r)
	}
	if r := callRegisteredTool(t, srv, "reset_subscription_wash", map[string]any{"subscription_id": float64(sub.ID)}); r.IsError || !strings.Contains(r.Content[0].Text, `"has_override": false`) {
		t.Fatalf("reset_subscription_wash failed: %+v", r)
	}
}

func TestRelayTools_RedactionSecretRejectAndDryRun(t *testing.T) {
	setupMCPTestDB(t)
	dl := newFakeMCPDownloader()
	oldTime := time.Now().Add(-2 * time.Hour)
	dl.tasks["6666666666666666666666666666666666666666"] = core.DownloadTask{
		Hash: "6666666666666666666666666666666666666666", Name: "Slow Torrent",
		Status: "downloading", SpeedDown: 1024, Progress: 0.2, AddedAt: &oldTime,
	}

	// Seed relay config with plaintext secret in DB directly; MCP must NEVER echo it.
	const qbSecret = "SUPER_SECRET_QB_PASS_999"
	const trSecret = "SUPER_SECRET_TR_PASS_888"
	qbURL := "http://remote-qb.example.com:8080"
	qbUser := "admin"
	qbPass := qbSecret
	trURL := "http://files.example.com"
	trPass := trSecret
	enabled := true
	dryRun := false
	mgr := relay.NewManager(database.DB, dl, nil)
	if _, err := mgr.UpdateConfig(relay.ConfigUpdate{
		Enabled:         &enabled,
		DryRun:          &dryRun,
		RemoteQBURL:     &qbURL,
		RemoteQBUser:    &qbUser,
		RemoteQBPass:    &qbPass,
		TransferBaseURL: &trURL,
		TransferPass:    &trPass,
	}); err != nil {
		t.Fatalf("seed relay config: %v", err)
	}

	// Seed a cancelled/failed task so retry_relay_task works and active task for cancel_relay_task.
	activeTask := database.RelayTask{
		LocalHash: "7777777777777777777777777777777777777777", TorrentName: "Active Relay",
		State: relay.StateRemoteDownloading, TransferMode: relay.TransferModeHTTPPull,
	}
	failedTask := database.RelayTask{
		LocalHash: "8888888888888888888888888888888888888888", TorrentName: "Failed Relay",
		State: relay.StateFailed, TransferMode: relay.TransferModeHTTPPull,
	}
	database.DB.Create(&activeTask)
	database.DB.Create(&failedTask)

	srv := NewServer(func() string { return "tok" })
	srv.RegisterRelayTools(RelayDeps{Manager: mgr})

	// Ensure no AI tools sneaked in
	for _, forbidden := range []string{"smart_search", "ai_models", "parse_title_ai", "search_smart"} {
		if srv.HasTool(forbidden) {
			t.Fatalf("forbidden AI tool registered: %s", forbidden)
		}
	}

	// 1. get_relay_config returns redacted view, zero plaintext leak
	cfgRes := callRegisteredTool(t, srv, "get_relay_config", map[string]any{})
	if cfgRes.IsError {
		t.Fatalf("get_relay_config failed: %+v", cfgRes)
	}
	txt := cfgRes.Content[0].Text
	if strings.Contains(txt, qbSecret) || strings.Contains(txt, trSecret) {
		t.Fatalf("CRITICAL: plaintext secret leaked in get_relay_config: %s", txt)
	}
	if !strings.Contains(txt, `"remote_qb_pass": "********"`) || !strings.Contains(txt, `"remote_qb_pass_configured": true`) {
		t.Fatalf("expected redacted placeholder, got: %s", txt)
	}

	// 2. update_relay_config rejects all sensitive credential fields
	for _, bad := range []map[string]any{
		{"remote_qb_pass": "newpass"},
		{"clear_remote_qb_pass": true},
		{"transfer_pass": "newpass"},
		{"ssh_key_path": "/root/.ssh/id_rsa"},
		{"password": "abc"},
		{"token": "abc"},
		{"secret": "abc"},
		{"api_key": "abc"},
		{"cookie": "sid=1"},
	} {
		r := callRegisteredTool(t, srv, "update_relay_config", bad)
		if !r.IsError || !strings.Contains(r.Content[0].Text, "安全拦截") {
			t.Fatalf("expected update_relay_config reject %v, got %+v", bad, r)
		}
	}
	// Non-sensitive update succeeds and stays redacted
	updRes := callRegisteredTool(t, srv, "update_relay_config", map[string]any{"min_speed_kbps": float64(120), "stall_minutes": float64(15)})
	if updRes.IsError || strings.Contains(updRes.Content[0].Text, qbSecret) || !strings.Contains(updRes.Content[0].Text, `"min_speed_kbps": 120`) {
		t.Fatalf("unexpected update_relay_config: %+v", updRes)
	}

	// 3. test_relay rejects sensitive keys & draft overrides
	for _, bad := range []map[string]any{
		{"remote_qb_pass": "draft"},
		{"password": "draft"},
		{"remote_qb_url": "http://evil.example.com"},
	} {
		r := callRegisteredTool(t, srv, "test_relay", bad)
		if !r.IsError || !strings.Contains(r.Content[0].Text, "安全拦截") {
			t.Fatalf("expected test_relay reject %v, got %+v", bad, r)
		}
	}

	// 4. list_relay_tasks
	listRes := callRegisteredTool(t, srv, "list_relay_tasks", map[string]any{"status": "all"})
	if listRes.IsError || !strings.Contains(listRes.Content[0].Text, `"total": 2`) {
		t.Fatalf("unexpected list_relay_tasks: %+v", listRes)
	}

	// 5. trigger_relay_scan defaults to dry_run=true even though saved config has dry_run=false
	scanRes := callRegisteredTool(t, srv, "trigger_relay_scan", map[string]any{})
	if scanRes.IsError {
		t.Fatalf("trigger_relay_scan failed: %+v", scanRes)
	}
	var scanObj map[string]any
	if err := json.Unmarshal([]byte(scanRes.Content[0].Text), &scanObj); err != nil {
		t.Fatalf("unmarshal scan: %v", err)
	}
	if dr, ok := scanObj["dry_run"].(bool); !ok || !dr {
		t.Fatalf("expected trigger_relay_scan default dry_run=true, got %+v", scanObj)
	}
	if len(dl.paused) != 0 {
		t.Fatalf("dry_run scan must not pause local torrents, paused=%v", dl.paused)
	}

	// 6. cancel_relay_task & retry_relay_task
	cancelRes := callRegisteredTool(t, srv, "cancel_relay_task", map[string]any{"task_id": float64(activeTask.ID)})
	if cancelRes.IsError || !strings.Contains(cancelRes.Content[0].Text, `"state": "cancelled"`) {
		t.Fatalf("unexpected cancel_relay_task: %+v", cancelRes)
	}
	retryRes := callRegisteredTool(t, srv, "retry_relay_task", map[string]any{"task_id": float64(failedTask.ID)})
	if retryRes.IsError || !strings.Contains(retryRes.Content[0].Text, `"state": "detected_slow"`) {
		t.Fatalf("unexpected retry_relay_task: %+v", retryRes)
	}
}

func TestWashAndRelayTools_NilDepsGraceful(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	srv := NewServer(func() string { return "tok" })
	srv.RegisterWashTools(WashDeps{})
	srv.RegisterRelayTools(RelayDeps{})

	cases := map[string]map[string]any{
		"get_wash_config":          {},
		"update_wash_config":       {"enabled": true},
		"list_wash_audits":         {},
		"cleanup_wash_audit":       {"audit_id": float64(1)},
		"cancel_wash_audit":        {"audit_id": float64(1)},
		"get_subscription_wash":    {"subscription_id": float64(1)},
		"update_subscription_wash": {"subscription_id": float64(1), "override": map[string]any{}},
		"reset_subscription_wash":  {"subscription_id": float64(1)},
		"get_relay_config":         {},
		"update_relay_config":      {"enabled": false},
		"test_relay":               {},
		"list_relay_tasks":         {},
		"trigger_relay_scan":       {},
		"cancel_relay_task":        {"task_id": float64(1)},
		"retry_relay_task":         {"task_id": float64(1)},
	}
	for name, args := range cases {
		res := callRegisteredTool(t, srv, name, args)
		if !res.IsError {
			t.Fatalf("expected graceful error for nil deps on %s, got %+v", name, res)
		}
	}

	// Ensure score_wash_candidate still degrades gracefully when DB is nil
	if res := callRegisteredTool(t, srv, "score_wash_candidate", map[string]any{"title": "[LoliHouse] A 01 [1080p]"}); res.IsError {
		// wash.LoadGlobalConfig(nil) may return error or default; either way no panic is required.
		_ = context.Background()
	}
}
