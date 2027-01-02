package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

type fakeCloud115Client struct {
	addCalls int
	lastMag  string
	tasks    cloud115.TaskPage
	videos   []cloud115.CloudFile
	listErr  error
	addErr   error
}

func (f *fakeCloud115Client) Add(_ context.Context, _ string, magnet string) error {
	f.addCalls++
	f.lastMag = magnet
	return f.addErr
}

func (f *fakeCloud115Client) List(_ context.Context, _ string, _ int) (cloud115.TaskPage, error) {
	if f.listErr != nil {
		return cloud115.TaskPage{}, f.listErr
	}
	return f.tasks, nil
}

func (f *fakeCloud115Client) CollectTaskVideos(_ context.Context, _, _ string) ([]cloud115.CloudFile, error) {
	return f.videos, nil
}

type fakePanelRunner struct {
	err    error
	result plugin.PanelResult
}

func (r fakePanelRunner) Run(_ context.Context, _ plugin.PanelAction, _ string, _ string, _ int) (plugin.PanelResult, error) {
	if r.err != nil {
		return plugin.PanelResult{}, r.err
	}
	return r.result, nil
}

func setupCloud115TestManager(t *testing.T, client *fakeCloud115Client, runner plugin.PanelRunner, token string) *plugin.Manager {
	t.Helper()
	t.Setenv(plugin.Cloud115TokenKey, token)
	mgr := plugin.NewManager(nil)
	t.Cleanup(mgr.StopAll)
	// Enable cloud-115 via Manager API so DB setting key matches plugin.Manager convention
	if err := mgr.Load(); err != nil {
		t.Fatalf("mgr.Load failed: %v", err)
	}
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatalf("mgr.Enable(cloud-115) failed: %v", err)
	}
	pctx := mgr.GetPluginContext(plugin.Cloud115ID)
	if pctx == nil {
		t.Fatalf("cloud-115 plugin context missing")
	}
	if client != nil {
		pctx.RegisterService(plugin.Cloud115Service, client)
	}
	if runner != nil {
		pctx.RegisterService(plugin.PanelService, runner)
	}
	return mgr
}

func TestPluginsCloud115Tools_GuardsStrmAndRedaction(t *testing.T) {
	setupMCPTestDB(t)

	const secret115Token = "CLOUD115_SUPER_SECRET_TOKEN_XYZ999"
	const validMagnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"

	fakeClient := &fakeCloud115Client{
		tasks: cloud115.TaskPage{
			Page:      1,
			PageCount: 1,
			Tasks: []cloud115.Task{{
				InfoHash: "0123456789abcdef0123456789abcdef01234567",
				FileID:   "fid-1",
				Name:     "Frieren",
				Status:   "completed",
			}},
		},
		videos: []cloud115.CloudFile{{
			FileID:    "vid-1",
			Name:      "[SubsPlease] Frieren - 01 [1080p].mkv",
			CloudPath: "/downloads/Frieren/[SubsPlease] Frieren - 01 [1080p].mkv",
			Size:      1024 * 1024 * 500,
		}},
	}
	runner := fakePanelRunner{
		err: errors.New("upstream exploded with " + secret115Token),
	}
	mgr := setupCloud115TestManager(t, fakeClient, runner, secret115Token)

	var notifierReloads, intervalReloads int
	var strmOutRoot string
	s := NewServer(func() string { return "test-token" })
	s.RegisterPluginsCloud115Tools(PluginsCloud115Deps{
		PluginManager:   mgr,
		ReloadNotifiers: func() { notifierReloads++ },
		ReloadIntervals: func() { intervalReloads++ },
		StrmPathResolver: func(_ context.Context, filePath string, _ core.Anime, _ core.Episode) (cloud115.StrmPathPlan, error) {
			p := filepath.Join(strmOutRoot, "Frieren", filepath.Base(filePath))
			return cloud115.StrmPathPlan{RenderedPath: p, FinalPath: p}, nil
		},
	})

	// Ensure forbidden credential tools are NOT registered
	tools := s.ListTools()
	for _, tl := range tools {
		if strings.Contains(tl.Name, "credential") || strings.Contains(tl.Name, "cloud115_config") || strings.Contains(tl.Name, "cloud115_get_config") || strings.Contains(tl.Name, "cloud115_set_config") {
			t.Fatalf("forbidden credential tool registered: %s", tl.Name)
		}
	}

	// 1. reload_plugins returns redacted summary and calls ReloadNotifiers
	res := callRegisteredTool(t, s, "reload_plugins", nil)
	if res.IsError {
		t.Fatalf("reload_plugins failed: %s", res.Content[0].Text)
	}
	if notifierReloads != 1 || strings.Contains(res.Content[0].Text, secret115Token) {
		t.Fatalf("unexpected reload_plugins result: reloads=%d text=%s", notifierReloads, res.Content[0].Text)
	}

	// Re-register fakes after Load() replaced runtime instances
	pctx := mgr.GetPluginContext(plugin.Cloud115ID)
	pctx.RegisterService(plugin.Cloud115Service, fakeClient)
	pctx.RegisterService(plugin.PanelService, runner)

	// 2. run_plugin_panel_action hides upstream error text & secret token
	res = callRegisteredTool(t, s, "run_plugin_panel_action", map[string]any{
		"plugin_id": plugin.Cloud115ID,
		"action":    "tasks",
		"page":      1,
	})
	if !res.IsError {
		t.Fatalf("expected error from failing panel action")
	}
	if strings.Contains(res.Content[0].Text, secret115Token) || strings.Contains(res.Content[0].Text, "exploded") {
		t.Fatalf("panel action leaked upstream error/secret: %s", res.Content[0].Text)
	}

	// Reject page param on non-tasks action
	res = callRegisteredTool(t, s, "run_plugin_panel_action", map[string]any{
		"plugin_id": plugin.Cloud115ID,
		"action":    "add",
		"input":     validMagnet,
		"page":      2,
	})
	if !res.IsError {
		t.Fatalf("expected error when passing page to non-tasks action")
	}

	// 3. cloud115_list_tasks succeeds without leaking token
	res = callRegisteredTool(t, s, "cloud115_list_tasks", map[string]any{"page": 1})
	if res.IsError || strings.Contains(res.Content[0].Text, secret115Token) {
		t.Fatalf("cloud115_list_tasks failed or leaked: err=%v text=%s", res.IsError, res.Content[0].Text)
	}

	// 4. cloud115_add_task rejects invalid magnet
	res = callRegisteredTool(t, s, "cloud115_add_task", map[string]any{"magnet": "http://evil.example/a.torrent"})
	if !res.IsError {
		t.Fatalf("expected invalid magnet rejection")
	}

	// Defaults dry_run=true -> zero Add calls
	res = callRegisteredTool(t, s, "cloud115_add_task", map[string]any{"magnet": validMagnet})
	if res.IsError || fakeClient.addCalls != 0 {
		t.Fatalf("expected dry_run=true zero side effect: err=%v calls=%d text=%s", res.IsError, fakeClient.addCalls, res.Content[0].Text)
	}

	// dry_run=false without confirm -> blocked
	res = callRegisteredTool(t, s, "cloud115_add_task", map[string]any{"magnet": validMagnet, "dry_run": false})
	if !res.IsError || fakeClient.addCalls != 0 {
		t.Fatalf("expected missing confirm blocked: err=%v calls=%d", res.IsError, fakeClient.addCalls)
	}

	// dry_run=false && confirm=true -> executes
	res = callRegisteredTool(t, s, "cloud115_add_task", map[string]any{"magnet": validMagnet, "dry_run": false, "confirm": true})
	if res.IsError || fakeClient.addCalls != 1 {
		t.Fatalf("expected add execution: err=%v calls=%d text=%s", res.IsError, fakeClient.addCalls, res.Content[0].Text)
	}

	// 5. cloud115_update_strm_config rejects sensitive keys
	res = callRegisteredTool(t, s, "cloud115_update_strm_config", map[string]any{
		"config": map[string]any{"enabled": true, "access_token": "no"},
	})
	if !res.IsError {
		t.Fatalf("expected sensitive key rejection in strm config")
	}

	outDir := filepath.Join(t.TempDir(), "strm_out")
	strmOutRoot = outDir
	res = callRegisteredTool(t, s, "cloud115_update_strm_config", map[string]any{
		"config": map[string]any{
			"enabled":     true,
			"preset":      "openlist",
			"base_prefix": "https://openlist.example.com/d",
			"output_dir":  outDir,
			"url_encode":  true,
			"overwrite":   true,
		},
	})
	if res.IsError {
		t.Fatalf("cloud115_update_strm_config failed: %s", res.Content[0].Text)
	}
	if intervalReloads != 1 {
		t.Fatalf("expected ReloadIntervals called once, got %d", intervalReloads)
	}

	// cloud115_get_strm_config returns saved config
	res = callRegisteredTool(t, s, "cloud115_get_strm_config", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, "openlist.example.com") {
		t.Fatalf("cloud115_get_strm_config unexpected: err=%v text=%s", res.IsError, res.Content[0].Text)
	}

	// 6. cloud115_export_strm defaults dry_run=true -> no files written
	res = callRegisteredTool(t, s, "cloud115_export_strm", map[string]any{"file_id": "fid-1", "task_name": "Frieren"})
	if res.IsError {
		t.Fatalf("cloud115_export_strm dry_run failed: %s", res.Content[0].Text)
	}
	if entries, _ := os.ReadDir(outDir); len(entries) != 0 {
		t.Fatalf("expected zero files written in dry_run, got %d", len(entries))
	}

	// dry_run=false without confirm -> blocked
	res = callRegisteredTool(t, s, "cloud115_export_strm", map[string]any{"file_id": "fid-1", "dry_run": false})
	if !res.IsError {
		t.Fatalf("expected export blocked without confirm=true")
	}

	// dry_run=false && confirm=true -> writes .strm file
	res = callRegisteredTool(t, s, "cloud115_export_strm", map[string]any{"file_id": "fid-1", "task_name": "Frieren", "dry_run": false, "confirm": true})
	if res.IsError {
		t.Fatalf("cloud115_export_strm real failed: %s", res.Content[0].Text)
	}
	var expRes cloud115.StrmExportResult
	if err := json.Unmarshal([]byte(res.Content[0].Text), &expRes); err != nil {
		t.Fatalf("decode export result failed: %v", err)
	}
	if expRes.Generated != 1 {
		t.Fatalf("expected 1 generated .strm file, got %d (%s)", expRes.Generated, res.Content[0].Text)
	}
}

func TestPluginsCloud115Tools_NilDepsGraceful(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	s := NewServer(func() string { return "test-token" })
	s.RegisterPluginsCloud115Tools(PluginsCloud115Deps{})

	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"reload_plugins", nil},
		{"run_plugin_panel_action", map[string]any{"plugin_id": "cloud-115", "action": "tasks"}},
		{"cloud115_list_tasks", nil},
		{"cloud115_add_task", map[string]any{"magnet": "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", "dry_run": false, "confirm": true}},
		{"cloud115_update_strm_config", map[string]any{"config": map[string]any{"enabled": false}}},
		{"cloud115_export_strm", map[string]any{"file_id": "fid-1"}},
	} {
		res := callRegisteredTool(t, s, tc.name, tc.args)
		if !res.IsError {
			t.Fatalf("expected %s to return graceful error when deps are nil", tc.name)
		}
	}
	// cloud115_get_strm_config gracefully returns defaults when DB is nil
	res := callRegisteredTool(t, s, "cloud115_get_strm_config", nil)
	if res.IsError {
		t.Fatalf("expected cloud115_get_strm_config to degrade cleanly, got: %s", res.Content[0].Text)
	}
}
