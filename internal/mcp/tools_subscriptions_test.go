package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func setupMCPTestDB(t *testing.T) {
	t.Helper()
	origDB := database.DB
	dbPath := filepath.Join(t.TempDir(), "mcp_test.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = origDB
	})
}

func TestHelpersAndRedaction(t *testing.T) {
	// Nested Property JSON serialization backward compatibility
	prop := Property{
		Type:  "array",
		Items: &Property{Type: "string"},
	}
	raw, err := json.Marshal(prop)
	if err != nil || !strings.Contains(string(raw), `"items":{"type":"string"`) {
		t.Fatalf("unexpected Property marshal: %s err=%v", string(raw), err)
	}

	// parseUintSliceArg & parseStringSliceArg
	ids, ok, err := parseUintSliceArg(map[string]any{"ids": []any{float64(2), float64(1), float64(2)}}, "ids", 10)
	if err != nil || !ok || len(ids) != 2 || ids[0] != 2 || ids[1] != 1 {
		t.Fatalf("unexpected uint slice: %v ok=%v err=%v", ids, ok, err)
	}
	if _, _, err := parseUintSliceArg(map[string]any{"ids": []any{float64(0)}}, "ids", 10); err == nil {
		t.Fatal("expected zero id error")
	}
	strs, ok, err := parseStringSliceArg(map[string]any{"g": []any{" LoliHouse ", "ANi", "LoliHouse", ""}}, "g", 10)
	if err != nil || !ok || len(strs) != 2 || strs[0] != "LoliHouse" || strs[1] != "ANi" {
		t.Fatalf("unexpected string slice: %v ok=%v err=%v", strs, ok, err)
	}

	// sanitizePathComponent & requireConfirmToken
	if _, err := sanitizePathComponent("../secret.db"); err == nil {
		t.Fatal("expected path traversal blocked")
	}
	if _, err := sanitizePathComponent("a/b"); err == nil {
		t.Fatal("expected slash blocked")
	}
	if got, err := sanitizePathComponent("backup-2027.tar.gz"); err != nil || got != "backup-2027.tar.gz" {
		t.Fatalf("unexpected valid filename: %q err=%v", got, err)
	}
	if err := requireConfirmToken(map[string]any{"confirm_token": "bad"}, "good"); err == nil {
		t.Fatal("expected mismatched token error")
	}
	if err := requireConfirmToken(map[string]any{"confirm_token": "good"}, "good"); err != nil {
		t.Fatalf("expected matching token ok, got %v", err)
	}

	// Expanded sensitive key protection & redaction
	for _, k := range []string{"HTTP_COOKIE", "DISCORD_WEBHOOK", "SMTP_PASS", "CLOUD115_AUTH", "BGMTV_USER_TOKEN", "TMDB_API_KEY"} {
		if !isProtectedConfigKey(k) {
			t.Fatalf("expected %s to be protected", k)
		}
	}
	redacted := sanitizeLogLine("Authorization: Bearer abcdef123456 url=https://api.telegram.org/bot123:xyz/send")
	if strings.Contains(redacted, "abcdef123456") || strings.Contains(redacted, "123:xyz") {
		t.Fatalf("expected credentials redacted, got: %s", redacted)
	}
	ch := redactChannelConfig(map[string]any{
		"name":    "my-bot",
		"secret":  "top-secret",
		"webhook": "https://api.day.app/MYKEY123/hi",
		"nested":  map[string]any{"cookie": "sid=abc"},
	})
	if ch["secret"] != "[REDACTED]" || strings.Contains(ch["webhook"].(string), "MYKEY123") || ch["nested"].(map[string]any)["cookie"] != "[REDACTED]" {
		t.Fatalf("channel config not properly redacted: %+v", ch)
	}
	if key, found := containsSensitiveKey(map[string]any{"outer": map[string]any{"smtp_pass": "x"}}); !found || key != "smtp_pass" {
		t.Fatalf("expected nested sensitive key detected, got key=%q found=%v", key, found)
	}
}

func TestSubscriptionTools_MultiSubgroupConfirmAndNilDeps(t *testing.T) {
	setupMCPTestDB(t)

	srv := NewServer(func() string { return "tok" })
	srv.RegisterAnimeOpsTools(AnimeOpsDeps{})
	srv.RegisterSubscriptionTools(SubscriptionDeps{
		DeleteMu: &sync.Mutex{},
		FetchMikanSubgroups: func(ctx context.Context, id string) ([]source.SubgroupInfo, error) {
			return []source.SubgroupInfo{{Name: "LoliHouse", RSSURL: "https://mikanani.me/RSS?bangumiId=" + id}}, nil
		},
	})
	srv.RegisterGovernanceTools(GovernanceDeps{})

	// Ensure no AI-inception tools registered
	for _, forbidden := range []string{"smart_search", "ai_models", "parse_title_ai", "search_smart"} {
		if srv.HasTool(forbidden) {
			t.Fatalf("forbidden AI tool registered: %s", forbidden)
		}
	}

	// 1. add_subscription with single subgroup & multi subgroups
	res := callRegisteredTool(t, srv, "add_subscription", map[string]any{
		"title":     "葬送的芙莉莲",
		"subgroups": []any{"LoliHouse"},
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, `subgroup="LoliHouse"`) {
		t.Fatalf("single subgroup add failed: %+v", res)
	}
	res = callRegisteredTool(t, srv, "add_subscription", map[string]any{
		"title":     "药屋少女的呢喃",
		"subgroups": []any{"LoliHouse", "ANi"},
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, `subgroup=""`) || !strings.Contains(res.Content[0].Text, "LoliHouse") || !strings.Contains(res.Content[0].Text, "ANi") {
		t.Fatalf("multi subgroup add failed: %+v", res)
	}

	// 2. batch_add_subscriptions
	res = callRegisteredTool(t, srv, "batch_add_subscriptions", map[string]any{
		"items": []any{
			map[string]any{"title_cn": "迷宫饭", "subgroups": []any{"喵萌奶茶屋", "桜都字幕组"}},
			map[string]any{"title_cn": ""},
		},
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"success": 1`) || !strings.Contains(res.Content[0].Text, `"failed": 1`) {
		t.Fatalf("batch_add_subscriptions unexpected: %+v", res)
	}

	// 3. update_subscription & get_subscription
	res = callRegisteredTool(t, srv, "update_subscription", map[string]any{
		"subscription_id": float64(1),
		"subgroups":       []any{"ANi", "SweetSub"},
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, "SweetSub") {
		t.Fatalf("update_subscription failed: %+v", res)
	}
	res = callRegisteredTool(t, srv, "get_subscription", map[string]any{"subscription_id": float64(1)})
	if res.IsError || !strings.Contains(res.Content[0].Text, "葬送的芙莉莲") {
		t.Fatalf("get_subscription failed: %+v", res)
	}

	// 4. list_mikan_groups & list_subgroups
	res = callRegisteredTool(t, srv, "list_mikan_groups", map[string]any{"mikan_id": "3141"})
	if res.IsError || !strings.Contains(res.Content[0].Text, "LoliHouse") {
		t.Fatalf("list_mikan_groups failed: %+v", res)
	}
	res = callRegisteredTool(t, srv, "list_subgroups", map[string]any{})
	if res.IsError {
		t.Fatalf("list_subgroups failed: %+v", res)
	}

	// 5. batch_delete_subscriptions: default dry_run=true, missing confirm blocked, real delete + restore
	res = callRegisteredTool(t, srv, "batch_delete_subscriptions", map[string]any{"ids": []any{float64(1)}})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"dry_run": true`) {
		t.Fatalf("expected dry_run default true, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_delete_subscriptions", map[string]any{"ids": []any{float64(1)}, "dry_run": false})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "confirm=true") {
		t.Fatalf("expected missing confirm error, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_delete_subscriptions", map[string]any{"ids": []any{float64(1)}, "dry_run": false, "delete_files": true, "confirm": true})
	if !res.IsError {
		t.Fatalf("expected delete_files without callback blocked, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_delete_subscriptions", map[string]any{"ids": []any{float64(1)}, "dry_run": false, "confirm": true})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"deleted_subscriptions": 1`) {
		t.Fatalf("expected real delete success, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "list_deleted_subscriptions", map[string]any{})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"total": 1`) {
		t.Fatalf("expected 1 deleted subscription, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_restore_subscriptions", map[string]any{"ids": []any{float64(1)}})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"restored_subscriptions": 1`) {
		t.Fatalf("expected restore success, got: %+v", res)
	}

	// 6. merge_collections confirm guard & preview_rss SSRF guard & heal_subscription_covers dry_run
	res = callRegisteredTool(t, srv, "merge_collections", map[string]any{"apply": true})
	if !res.IsError {
		t.Fatalf("expected merge_collections apply=true without confirm blocked, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "merge_collections", map[string]any{})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"apply": false`) {
		t.Fatalf("expected merge_collections dry_run ok, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "preview_rss", map[string]any{"url": "http://127.0.0.1:8080/rss"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "安全拦截") {
		t.Fatalf("expected SSRF blocked, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "heal_subscription_covers", map[string]any{})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"dry_run": true`) {
		t.Fatalf("expected heal_subscription_covers dry_run ok, got: %+v", res)
	}

	// 7. Sensitive key blocked via update_system_config
	res = callRegisteredTool(t, srv, "update_system_config", map[string]any{"key": "TMDB_API_KEY", "value": "x"})
	if !res.IsError {
		t.Fatalf("expected TMDB_API_KEY blocked, got: %+v", res)
	}

	// 8. Nil deps graceful degradation
	nilSrv := NewServer(func() string { return "tok" })
	nilSrv.RegisterSubscriptionTools(SubscriptionDeps{})
	for _, toolName := range []string{"get_schedule", "preview_organize", "trigger_subscription_supplement", "list_mikan_groups"} {
		args := map[string]any{}
		switch toolName {
		case "trigger_subscription_supplement":
			args["subscription_id"] = float64(1)
		case "list_mikan_groups":
			args["mikan_id"] = "1"
		case "preview_organize":
			args["file_path"] = "/tmp/a.mkv"
		}
		r := callRegisteredTool(t, nilSrv, toolName, args)
		if !r.IsError {
			t.Fatalf("expected graceful error for nil deps on %s, got: %+v", toolName, r)
		}
	}
}
