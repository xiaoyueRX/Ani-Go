package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"gorm.io/gorm"
)

func TestPhase4A_RemoveSubscriptionDryRunConfirmAndDeleteMu(t *testing.T) {
	setupMCPTestDB(t)
	enabled := true
	sub := database.Subscription{TitleCN: "葬送的芙莉莲", Season: 1, Enabled: &enabled}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	ep := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "pending"}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatalf("create ep: %v", err)
	}

	var mu sync.Mutex
	s := NewServer(func() string { return "tok" })
	s.RegisterAnimeOpsTools(AnimeOpsDeps{DeleteMu: &mu})

	// 1. Default dry_run=true previews without modifying DB
	res := callRegisteredTool(t, s, "remove_subscription", map[string]any{
		"subscription_id": float64(sub.ID),
	})
	if res.IsError {
		t.Fatalf("dry_run preview failed: %+v", res)
	}
	var preview map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &preview); err != nil {
		t.Fatalf("unmarshal preview: %v", err)
	}
	if preview["dry_run"] != true || int(preview["episode_count"].(float64)) != 1 {
		t.Fatalf("unexpected dry_run preview: %+v", preview)
	}
	var cnt int64
	database.DB.Model(&database.Subscription{}).Where("id = ?", sub.ID).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("dry_run must not delete subscription, got count=%d", cnt)
	}

	// 2. dry_run=false without confirm=true must be blocked
	resNoConfirm := callRegisteredTool(t, s, "remove_subscription", map[string]any{
		"subscription_id": float64(sub.ID),
		"dry_run":         false,
	})
	if !resNoConfirm.IsError || !strings.Contains(resNoConfirm.Content[0].Text, "confirm=true") {
		t.Fatalf("expected confirm=true guard, got: %+v", resNoConfirm)
	}

	// 3. DeleteMu serializes actual deletion
	mu.Lock()
	var finished atomic.Bool
	done := make(chan *ToolCallResult, 1)
	go func() {
		r := callRegisteredTool(t, s, "remove_subscription", map[string]any{
			"subscription_id": float64(sub.ID),
			"dry_run":         false,
			"confirm":         true,
		})
		finished.Store(true)
		done <- r
	}()
	time.Sleep(40 * time.Millisecond)
	if finished.Load() {
		mu.Unlock()
		t.Fatal("remove_subscription must wait on DeleteMu")
	}
	mu.Unlock()

	resDel := <-done
	if resDel.IsError {
		t.Fatalf("confirmed remove_subscription failed: %+v", resDel)
	}
	var delOut map[string]any
	if err := json.Unmarshal([]byte(resDel.Content[0].Text), &delOut); err != nil {
		t.Fatalf("unmarshal delete result: %v", err)
	}
	if delOut["dry_run"] != false || delOut["deleted"] != true || int(delOut["deleted_episodes"].(float64)) != 1 {
		t.Fatalf("unexpected delete result: %+v", delOut)
	}

	// 4. Verify soft-delete semantics preserved (Unscoped row still exists with DeletedAt)
	var activeCnt, unscopedCnt int64
	database.DB.Model(&database.Subscription{}).Where("id = ?", sub.ID).Count(&activeCnt)
	database.DB.Unscoped().Model(&database.Subscription{}).Where("id = ? AND deleted_at IS NOT NULL", sub.ID).Count(&unscopedCnt)
	if activeCnt != 0 || unscopedCnt != 1 {
		t.Fatalf("expected soft-deleted subscription, active=%d unscopedDeleted=%d", activeCnt, unscopedCnt)
	}
	database.DB.Unscoped().Model(&database.Episode{}).Where("id = ? AND deleted_at IS NOT NULL", ep.ID).Count(&unscopedCnt)
	if unscopedCnt != 1 {
		t.Fatalf("expected soft-deleted episode, unscopedDeleted=%d", unscopedCnt)
	}

	// 5. Also verify SetDeleteMu works when AnimeOpsDeps.DeleteMu is nil
	sub2 := database.Subscription{TitleCN: "药屋少女", Season: 1, Enabled: &enabled}
	database.DB.Create(&sub2)
	var sharedMu sync.Mutex
	s2 := NewServer(func() string { return "tok" })
	s2.RegisterAnimeOpsTools(AnimeOpsDeps{})
	s2.SetDeleteMu(&sharedMu)

	sharedMu.Lock()
	var finished2 atomic.Bool
	done2 := make(chan *ToolCallResult, 1)
	go func() {
		r := callRegisteredTool(t, s2, "remove_subscription", map[string]any{
			"subscription_id": float64(sub2.ID),
			"dry_run":         false,
			"confirm":         true,
		})
		finished2.Store(true)
		done2 <- r
	}()
	time.Sleep(40 * time.Millisecond)
	if finished2.Load() {
		sharedMu.Unlock()
		t.Fatal("remove_subscription must wait on Server.SetDeleteMu lock")
	}
	sharedMu.Unlock()
	if r2 := <-done2; r2.IsError {
		t.Fatalf("expected remove_subscription with SetDeleteMu to succeed, got: %+v", r2)
	}
}

func TestPhase4A_ConfigAllowlistProtectionAndRedactedEcho(t *testing.T) {
	setupMCPTestDB(t)
	s := NewServer(func() string { return "tok" })
	s.RegisterGovernanceTools(GovernanceDeps{})

	blocked := []string{
		"AUTHORIZATION",
		"AUTH",
		"SESSION",
		"CERT",
		"CERT_PATH",
		"RELAY_HOST",
		"RELAY_TOKEN",
		"RELAY_ENABLED",
		"MIKAN_DOMAIN",
		"BGMTV_DOMAIN",
		"MIKAN_MIRROR_DOMAINS",
		"BGMTV_MIRROR_DOMAINS",
		"TV_BASE_PATH",
		"MOVIE_BASE_PATH",
		"OVA_BASE_PATH",
		"DOWNLOAD_PATH",
		"BACKUP_PATH",
		"ALLOWED_ORIGINS",
		"HTTP_PROXY",
		"mikan-domain",
		"tv-base-path",
	}
	for _, k := range blocked {
		if !isProtectedConfigKey(k) {
			t.Errorf("expected isProtectedConfigKey(%q)=true", k)
		}
		res := callRegisteredTool(t, s, "update_system_config", map[string]any{"key": k, "value": "override"})
		if !res.IsError {
			t.Errorf("expected update_system_config(%q) rejected, got: %+v", k, res)
		}
		var cnt int64
		database.DB.Model(&database.Setting{}).Where("key = ?", k).Count(&cnt)
		if cnt != 0 {
			t.Errorf("blocked key %q was written to DB", k)
		}
	}

	// Unlisted arbitrary key is also rejected by safe allowlist
	resUnknown := callRegisteredTool(t, s, "update_system_config", map[string]any{"key": "UNLISTED_ARBITRARY_KEY", "value": "x"})
	if !resUnknown.IsError || !strings.Contains(resUnknown.Content[0].Text, "白名单") {
		t.Fatalf("expected unlisted key rejected by allowlist, got: %+v", resUnknown)
	}

	// Allowed key succeeds and NEVER echoes plaintext value
	rawVal := "super-secret-like-value-987654"
	resOK := callRegisteredTool(t, s, "update_system_config", map[string]any{"key": "UI_THEME_PACK", "value": rawVal})
	if resOK.IsError {
		t.Fatalf("expected UI_THEME_PACK allowed, got: %+v", resOK)
	}
	if strings.Contains(resOK.Content[0].Text, rawVal) || !strings.Contains(resOK.Content[0].Text, "[REDACTED]") {
		t.Fatalf("expected redacted echo without plaintext value, got: %s", resOK.Content[0].Text)
	}
}

func TestPhase4A_RedactionRulesAndGovernanceOutputs(t *testing.T) {
	// P2-2 redaction regex coverage
	cases := []struct {
		name   string
		input  string
		secret string
	}{
		{"authorization bearer", "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig", "eyJhbGciOiJIUzI1NiJ9"},
		{"authorization basic", "Authorization: Basic dXNlcjpwYXNzMTIz", "dXNlcjpwYXNzMTIz"},
		{"standalone basic", "header Basic c2VjcmV0dG9rZW4=", "c2VjcmV0dG9rZW4="},
		{"authorization raw", "authorization=raw-auth-value-123", "raw-auth-value-123"},
		{"x-api-key", "X-API-Key: my-secret-api-key-999", "my-secret-api-key-999"},
		{"session", "session=sess-cookie-value-888&ok=1", "sess-cookie-value-888"},
		{"bot_token", "https://example.com/hook?bot_token=998877:AAZZXX", "998877:AAZZXX"},
		{"client_secret", "client_secret=cs-value-777", "cs-value-777"},
		{"webhook_secret", "webhook_secret: ws-value-666", "ws-value-666"},
		{"refresh_token", "refresh_token=rt-value-555", "rt-value-555"},
		{"url userinfo", "https://admin:topsecret@example.com/api/webhook", "topsecret"},
	}
	for _, tc := range cases {
		got := sanitizeLogLine(tc.input)
		if strings.Contains(got, tc.secret) {
			t.Errorf("[%s] secret leaked! input=%q output=%q", tc.name, tc.input, got)
		}
	}

	// P1-3: formatPluginStatus + list_plugins + get_system_status redact URLs & errors
	statusText := formatPluginStatus(plugin.PluginInfo{
		ID:     "bad-webhook",
		Name:   "Bad Webhook",
		Status: plugin.StateError,
		Error:  "POST https://user:pass99@hook.example.com/?bot_token=tg-secret-1 failed: Authorization: Basic dXNlcjpwYXNz",
	})
	for _, leaked := range []string{"pass99", "tg-secret-1", "dXNlcjpwYXNz"} {
		if strings.Contains(statusText, leaked) {
			t.Fatalf("formatPluginStatus leaked %q: %s", leaked, statusText)
		}
	}

	setupMCPTestDB(t)
	customPlugins := `[{"id":"hook-1","name":"Hook1","is_builtin":false,"enabled":true,"url":"https://hookuser:hookpass@notify.example.com/send?token=tok123&x-api-key=k456","events":["download_complete"]}]`
	database.DB.Save(&database.Setting{Key: "CUSTOM_PLUGINS", Value: customPlugins})
	mgr := plugin.NewManager(nil)
	if err := mgr.Load(); err != nil {
		t.Fatalf("mgr.Load: %v", err)
	}
	t.Cleanup(mgr.StopAll)

	srv := NewServer(func() string { return "tok" })
	srv.RegisterGovernanceTools(GovernanceDeps{
		PluginManager: mgr,
		Downloader: &stubMCPDownloader{
			err: errors.New("GET https://qbadmin:qbpass@10.0.0.5:8080/api?session=sid999 failed: Bearer dl-secret-token"),
		},
		Version: "1.0.0",
	})

	pluginsRes := callRegisteredTool(t, srv, "list_plugins", nil)
	for _, leaked := range []string{"hookpass", "tok123", "k456"} {
		if strings.Contains(pluginsRes.Content[0].Text, leaked) {
			t.Fatalf("list_plugins leaked %q: %s", leaked, pluginsRes.Content[0].Text)
		}
	}

	sysRes := callRegisteredTool(t, srv, "get_system_status", nil)
	for _, leaked := range []string{"qbpass", "sid999", "dl-secret-token"} {
		if strings.Contains(sysRes.Content[0].Text, leaked) {
			t.Fatalf("get_system_status leaked %q: %s", leaked, sysRes.Content[0].Text)
		}
	}
}

func TestPhase4A_URLValidationAndRSSSSRFWithMockDNS(t *testing.T) {
	// P2-1: validateOptionalHTTPURL rejects embedded userinfo and missing hostname
	for _, bad := range []string{
		"http://user:pass@example.com/rss",
		"https://token@example.com/feed",
		"http://:8080/rss",
		"ftp://example.com/file",
	} {
		if _, err := validateOptionalHTTPURL(bad); err == nil {
			t.Errorf("expected validateOptionalHTTPURL(%q) to fail", bad)
		}
	}
	if u, err := validateOptionalHTTPURL(""); err != nil || u != "" {
		t.Errorf("expected empty URL allowed, got u=%q err=%v", u, err)
	}
	if u, err := validateOptionalHTTPURL("https://example.com/rss.xml"); err != nil || u == "" {
		t.Errorf("expected valid URL allowed, got u=%q err=%v", u, err)
	}

	// P2-3: validatePublicRSSURL resolves DNS and blocks private/loopback/link-local/unspecified/mixed IPs
	origLookup := lookupRSSIPs
	t.Cleanup(func() { lookupRSSIPs = origLookup })
	lookupRSSIPs = func(host string) ([]net.IP, error) {
		switch host {
		case "pub.example":
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		case "priv.example":
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		case "loop.example":
			return []net.IP{net.ParseIP("::1")}, nil
		case "meta.example":
			return []net.IP{net.ParseIP("169.254.169.254")}, nil
		case "unspec.example":
			return []net.IP{net.ParseIP("0.0.0.0")}, nil
		case "mixed.example":
			return []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("192.168.1.1")}, nil
		case "empty.example":
			return nil, nil
		default:
			return nil, errors.New("dns failure")
		}
	}

	for _, bad := range []string{
		"http://user:pass@pub.example/rss",
		"http://localhost/rss",
		"http://localhost./rss",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://127.0.0.1/rss",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]/rss",
		"http://0.0.0.0/rss",
		"https://priv.example/rss",
		"https://loop.example/rss",
		"https://meta.example/rss",
		"https://unspec.example/rss",
		"https://mixed.example/rss",
		"https://empty.example/rss",
		"https://missing.example/rss",
	} {
		if err := validatePublicRSSURL(bad); err == nil {
			t.Errorf("expected validatePublicRSSURL(%q) blocked", bad)
		}
	}
	if err := validatePublicRSSURL("https://pub.example/rss.xml"); err != nil {
		t.Errorf("expected public RSS URL allowed, got err=%v", err)
	}
}

func TestPhase4A_NoDuplicateEpisodeDeleteWhenCallbackDeletes(t *testing.T) {
	setupMCPTestDB(t)
	enabled := true
	sub := database.Subscription{TitleCN: "DelOnce", Season: 1, Enabled: &enabled}
	database.DB.Create(&sub)
	ep1 := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "pending"}
	ep2 := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "pending"}
	database.DB.Create(&ep1)
	database.DB.Create(&ep2)

	var epDeleteCalls int64
	if err := database.DB.Callback().Delete().After("gorm:delete").Register("phase4a_count_ep_deletes", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "episodes" {
			atomic.AddInt64(&epDeleteCalls, 1)
		}
	}); err != nil {
		t.Fatalf("register gorm callback: %v", err)
	}

	srv := NewServer(func() string { return "tok" })
	srv.RegisterSubscriptionTools(SubscriptionDeps{
		DeleteMu: &sync.Mutex{},
		DeleteSubscriptionFiles: func(ctx context.Context, subIDs []uint) (int, error) {
			res := database.DB.WithContext(ctx).Where("subscription_id IN ?", subIDs).Delete(&database.Episode{})
			return int(res.RowsAffected), res.Error
		},
	})
	srv.RegisterEpisodeTools(EpisodeDeps{
		DeleteMu: &sync.Mutex{},
		DeleteEpisodeFiles: func(ctx context.Context, subID uint, episodes []database.Episode) (int, error) {
			ids := make([]uint, 0, len(episodes))
			for _, e := range episodes {
				ids = append(ids, e.ID)
			}
			res := database.DB.WithContext(ctx).Where("subscription_id = ? AND id IN ?", subID, ids).Delete(&database.Episode{})
			return int(res.RowsAffected), res.Error
		},
	})

	// 1. batch_delete_episodes with delete_files=true -> exactly 1 episode DELETE statement
	atomic.StoreInt64(&epDeleteCalls, 0)
	resEp := callRegisteredTool(t, srv, "batch_delete_episodes", map[string]any{
		"subscription_id": float64(sub.ID),
		"ids":             []any{float64(ep1.ID)},
		"delete_files":    true,
		"dry_run":         false,
		"confirm":         true,
	})
	if resEp.IsError {
		t.Fatalf("batch_delete_episodes failed: %+v", resEp)
	}
	if got := atomic.LoadInt64(&epDeleteCalls); got != 1 {
		t.Fatalf("expected exactly 1 episode DELETE with delete_files=true, got %d", got)
	}

	// 2. batch_delete_subscriptions with delete_files=true -> exactly 1 episode DELETE statement
	atomic.StoreInt64(&epDeleteCalls, 0)
	resSub := callRegisteredTool(t, srv, "batch_delete_subscriptions", map[string]any{
		"ids":          []any{float64(sub.ID)},
		"delete_files": true,
		"dry_run":      false,
		"confirm":      true,
	})
	if resSub.IsError {
		t.Fatalf("batch_delete_subscriptions failed: %+v", resSub)
	}
	if got := atomic.LoadInt64(&epDeleteCalls); got != 1 {
		t.Fatalf("expected exactly 1 episode DELETE with delete_files=true, got %d", got)
	}
}

func TestPhase4A_ValidateBackupArchiveHeaderLargeFiles(t *testing.T) {
	dir := t.TempDir()
	pad := strings.Repeat("x", 4*1024*1024+128)

	cases := []struct {
		name    string
		content string
		want    bool
	}{
		{"small_valid", `{"format_version":1,"version":"v1","settings":{}}`, true},
		{"small_non_backup", `{"hello":"world"}`, false},
		{"small_empty", ``, false},
		{"large_valid_v1", "{\n  \"format_version\": 1,\n  \"version\": \"v1\",\n  \"pad\": \"" + pad + "\"\n}\n", true},
		{"large_valid_legacy", `{"version":"v0.5.0","pad":"` + pad + `"}`, true},
		{"large_valid_settings", `{"settings":{"k":"` + pad + `"}}`, true},
		{"large_invalid_text", `{not valid json ` + pad + `}`, false},
		{"large_unknown_key", `{"foo":"bar","pad":"` + pad + `"}`, false},
		{"large_wrong_type", `{"format_version":"1","pad":"` + pad + `"}`, false},
		{"large_truncated_tail", `{"format_version":1,"pad":"` + pad, false},
	}
	for _, tc := range cases {
		p := filepath.Join(dir, tc.name+".json")
		if err := os.WriteFile(p, []byte(tc.content), 0600); err != nil {
			t.Fatalf("write %s: %v", tc.name, err)
		}
		if got := validateBackupArchiveHeader(p); got != tc.want {
			t.Errorf("[%s] validateBackupArchiveHeader=%v, want %v", tc.name, got, tc.want)
		}
	}
}
