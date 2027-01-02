package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

func TestMediaSyncTools_RedactionGuardsAndLocking(t *testing.T) {
	setupMCPTestDB(t)

	const secretBGMToken = "BGM_SUPER_SECRET_TOKEN_987654"
	const secretMediaPass = "MEDIA_SUPER_SECRET_PASS_123456"
	const secretMediaToken = "MEDIA_SUPER_SECRET_TOKEN_654321"

	// Seed sensitive settings into DB
	for k, v := range map[string]string{
		mediasync.SettingAdapter:  "emby",
		mediasync.SettingURL:      "http://127.0.0.1:8096",
		mediasync.SettingToken:    secretMediaToken,
		mediasync.SettingPassword: secretMediaPass,
	} {
		database.DB.Save(&database.Setting{Key: k, Value: v})
	}

	// Mock Bangumi server returning 401
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"title":"Unauthorized","description":"bad token"}`))
	}))
	defer bgmSrv.Close()

	provider := metadata.NewBGMTVProvider(secretBGMToken, []string{bgmSrv.URL})
	var reloadCalls int
	var notify401Calls int
	var lockHeld bool
	var mu sync.Mutex

	s := NewServer(func() string { return "test-token" })
	s.RegisterMediaSyncTools(MediaSyncDeps{
		ResolveBGMProvider: func() *metadata.BGMTVProvider { return provider },
		NotifyBGMToken401: func(ctx context.Context, trigger string, st mediasync.BGMTokenStatus, detail string) {
			mu.Lock()
			notify401Calls++
			mu.Unlock()
		},
		ReloadIntervals: func() {
			mu.Lock()
			reloadCalls++
			mu.Unlock()
		},
		TryAcquireMediaSync: func() (func(), bool) {
			mu.Lock()
			defer mu.Unlock()
			if lockHeld {
				return nil, false
			}
			lockHeld = true
			return func() {
				mu.Lock()
				lockHeld = false
				mu.Unlock()
			}, true
		},
	})

	// 1. bgm_token_status never leaks plaintext token
	res := callRegisteredTool(t, s, "bgm_token_status", nil)
	if res.IsError {
		t.Fatalf("bgm_token_status failed: %s", res.Content[0].Text)
	}
	if strings.Contains(res.Content[0].Text, secretBGMToken) {
		t.Fatalf("bgm_token_status leaked plaintext token: %s", res.Content[0].Text)
	}
	if !strings.Contains(res.Content[0].Text, `"configured": true`) {
		t.Fatalf("expected configured=true, got: %s", res.Content[0].Text)
	}

	// 2. bgm_token_check deliberately rejects token param
	res = callRegisteredTool(t, s, "bgm_token_check", map[string]any{"token": "leak-me"})
	if !res.IsError {
		t.Fatalf("expected bgm_token_check to reject token parameter")
	}

	// 3. bgm_token_check triggers 401 notification callback without leaking token
	res = callRegisteredTool(t, s, "bgm_token_check", nil)
	if res.IsError {
		t.Fatalf("bgm_token_check failed: %s", res.Content[0].Text)
	}
	if strings.Contains(res.Content[0].Text, secretBGMToken) {
		t.Fatalf("bgm_token_check leaked plaintext token: %s", res.Content[0].Text)
	}
	if notify401Calls != 1 {
		t.Fatalf("expected NotifyBGMToken401 called once, got %d", notify401Calls)
	}

	// 4. get_mediasync_config never leaks media token/password
	res = callRegisteredTool(t, s, "get_mediasync_config", nil)
	if res.IsError {
		t.Fatalf("get_mediasync_config failed: %s", res.Content[0].Text)
	}
	txt := res.Content[0].Text
	if strings.Contains(txt, secretMediaPass) || strings.Contains(txt, secretMediaToken) {
		t.Fatalf("get_mediasync_config leaked secret: %s", txt)
	}
	if !strings.Contains(txt, `"token_configured": true`) || !strings.Contains(txt, `"password_configured": true`) {
		t.Fatalf("expected configured flags true, got: %s", txt)
	}

	// 5. update_mediasync_config rejects sensitive keys
	for _, badKey := range []string{"api_key", "password", "token", "clear_token", "clear_password"} {
		r := callRegisteredTool(t, s, "update_mediasync_config", map[string]any{badKey: "bad"})
		if !r.IsError {
			t.Fatalf("expected update_mediasync_config to reject %s", badKey)
		}
	}

	// Reject non-http URL
	res = callRegisteredTool(t, s, "update_mediasync_config", map[string]any{"url": "file:///etc/passwd"})
	if !res.IsError {
		t.Fatalf("expected update_mediasync_config to reject non-http url")
	}

	// Accept non-sensitive update and trigger ReloadIntervals
	res = callRegisteredTool(t, s, "update_mediasync_config", map[string]any{
		"adapter":       "disabled",
		"sync_enabled":  true,
		"sync_interval": "45m",
	})
	if res.IsError {
		t.Fatalf("update_mediasync_config failed: %s", res.Content[0].Text)
	}
	if reloadCalls != 1 {
		t.Fatalf("expected ReloadIntervals called once, got %d", reloadCalls)
	}

	// 6. test_mediasync_connection rejects sensitive keys & runs cleanly for disabled
	res = callRegisteredTool(t, s, "test_mediasync_connection", map[string]any{"password": "nope"})
	if !res.IsError {
		t.Fatalf("expected test_mediasync_connection to reject password")
	}
	res = callRegisteredTool(t, s, "test_mediasync_connection", map[string]any{"adapter": "disabled"})
	if res.IsError {
		t.Fatalf("test_mediasync_connection failed: %s", res.Content[0].Text)
	}

	// 7. run_mediasync enforces concurrency lock
	mu.Lock()
	lockHeld = true
	mu.Unlock()
	res = callRegisteredTool(t, s, "run_mediasync", nil)
	if !res.IsError || !strings.Contains(res.Content[0].Text, "正在执行中") {
		t.Fatalf("expected concurrency conflict, got isErr=%v text=%s", res.IsError, res.Content[0].Text)
	}
	mu.Lock()
	lockHeld = false
	mu.Unlock()

	// 8. list_mediasync_history returns rows and validates limit
	database.DB.Create(&database.MediaSyncHistory{
		SyncKey:     "k1",
		Direction:   "media_to_bgm",
		Adapter:     "emby",
		SeriesTitle: "Frieren",
		Season:      1,
		Episode:     1,
		Status:      "synced",
		SyncedAt:    time.Now(),
	})
	res = callRegisteredTool(t, s, "list_mediasync_history", map[string]any{"limit": 10})
	if res.IsError {
		t.Fatalf("list_mediasync_history failed: %s", res.Content[0].Text)
	}
	var histResp struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].Text), &histResp); err != nil || histResp.Total != 1 {
		t.Fatalf("expected 1 history item, err=%v resp=%s", err, res.Content[0].Text)
	}
	res = callRegisteredTool(t, s, "list_mediasync_history", map[string]any{"limit": 999})
	if !res.IsError {
		t.Fatalf("expected list_mediasync_history to reject limit > 200")
	}
}

func TestMediaSyncTools_NilDepsGraceful(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	s := NewServer(func() string { return "test-token" })
	s.RegisterMediaSyncTools(MediaSyncDeps{})

	for _, name := range []string{
		"bgm_token_status", "bgm_token_check", "get_mediasync_config",
		"update_mediasync_config", "test_mediasync_connection", "run_mediasync", "list_mediasync_history",
	} {
		res := callRegisteredTool(t, s, name, nil)
		if !res.IsError {
			t.Fatalf("expected %s to return graceful error when DB is nil", name)
		}
	}
}
