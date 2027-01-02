package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func newCatalogTestServer(t *testing.T, called *[]string, mu *sync.Mutex) *Server {
	t.Helper()
	srv := NewServer(func() string { return "policy-test-token" })
	for name := range toolMetaCatalog {
		toolName := name
		srv.RegisterTool(Tool{
			Name:        toolName,
			Description: "测试工具 " + toolName + "，用于验证策略与本地检索",
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]Property{
					"id": {Type: "string", Description: "可选标识"},
				},
			},
		}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
			if called != nil {
				if mu != nil {
					mu.Lock()
					*called = append(*called, toolName)
					mu.Unlock()
				} else {
					*called = append(*called, toolName)
				}
			}
			return TextResult("ok:" + toolName), nil
		})
	}
	return srv
}

func toolNames(tools []Tool) map[string]bool {
	m := make(map[string]bool, len(tools))
	for _, t := range tools {
		m[t.Name] = true
	}
	return m
}

func decodeSearchResults(t *testing.T, res *ToolCallResult) []searchToolResultItem {
	t.Helper()
	if res == nil || res.IsError || len(res.Content) == 0 {
		t.Fatalf("unexpected search_tools error result: %+v", res)
	}
	var payload struct {
		Results []searchToolResultItem `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].Text), &payload); err != nil {
		t.Fatalf("decode search_tools output: %v (raw=%s)", err, res.Content[0].Text)
	}
	return payload.Results
}

func TestPolicyProfilesAndTokenEstimate(t *testing.T) {
	srv := newCatalogTestServer(t, nil, nil)

	// Verify static catalog covers 111 tools and 20 default direct
	if len(toolMetaCatalog) != 111 {
		t.Fatalf("expected 111 tools in toolMetaCatalog, got %d", len(toolMetaCatalog))
	}

	// Minimum token estimate
	tiny := Tool{Name: "x", Description: "y", InputSchema: InputSchema{Type: "object"}}
	if est := EstimateToolTokens(tiny); est < 40 {
		t.Fatalf("expected min 40 tokens, got %d", est)
	}

	// 1. compact preset
	srv.SetToolPolicy(DefaultToolPolicy())
	snap := srv.ListPolicySnapshot()
	if snap.Policy.Profile != PolicyProfileCompact {
		t.Fatalf("expected compact profile, got %s", snap.Policy.Profile)
	}
	if snap.Summary.TotalTools != 111 || snap.Summary.EnabledCount != 111 || snap.Summary.DisabledCount != 0 {
		t.Fatalf("unexpected compact totals: %+v", snap.Summary)
	}
	if snap.Summary.DirectCount != 20 || snap.Summary.SearchOnlyCount != 91 {
		t.Fatalf("expected direct=20 search_only=91, got %+v", snap.Summary)
	}
	if !snap.Summary.MetaToolsExposed || snap.Summary.MetaToolsCount != 2 {
		t.Fatalf("expected 2 meta tools exposed in compact, got %+v", snap.Summary)
	}
	if snap.Summary.SavedPct <= 50 {
		t.Fatalf("expected compact mode to save >50%% tokens, got %.1f%% (%+v)", snap.Summary.SavedPct, snap.Summary)
	}
	compactList := srv.ListTools()
	if len(compactList) != 22 {
		t.Fatalf("expected 22 tools in compact tools/list (20 direct + 2 meta), got %d", len(compactList))
	}
	names := toolNames(compactList)
	if !names[MetaToolSearchTools] || !names[MetaToolCallTool] {
		t.Fatalf("expected meta tools in compact tools/list")
	}

	// 2. full preset
	srv.SetToolPolicy(ToolPolicy{Profile: PolicyProfileFull})
	fullSnap := srv.ListPolicySnapshot()
	if fullSnap.Summary.DirectCount != 111 || fullSnap.Summary.SearchOnlyCount != 0 {
		t.Fatalf("expected all 111 direct in full mode, got %+v", fullSnap.Summary)
	}
	if fullSnap.Summary.MetaToolsExposed {
		t.Fatalf("meta tools should not be exposed in full mode")
	}
	if len(srv.ListTools()) != 111 {
		t.Fatalf("expected 111 tools in full tools/list, got %d", len(srv.ListTools()))
	}

	// 3. custom preset (explicit direct_tools only -> others become search_only)
	srv.SetToolPolicy(ToolPolicy{
		Profile:       PolicyProfileCustom,
		DirectTools:   []string{"search_anime", "get_downloads"},
		DisabledTools: []string{"restore_backup", "cloud115_export_strm"},
	})
	customSnap := srv.ListPolicySnapshot()
	if customSnap.Summary.EnabledCount != 109 || customSnap.Summary.DisabledCount != 2 {
		t.Fatalf("unexpected custom enabled/disabled counts: %+v", customSnap.Summary)
	}
	if customSnap.Summary.DirectCount != 2 || customSnap.Summary.SearchOnlyCount != 107 {
		t.Fatalf("unexpected custom direct/search_only counts: %+v", customSnap.Summary)
	}
	if !customSnap.Summary.MetaToolsExposed {
		t.Fatalf("expected meta tools exposed when search_only > 0")
	}
	if len(srv.ListTools()) != 4 {
		t.Fatalf("expected 4 tools (2 direct + 2 meta), got %d", len(srv.ListTools()))
	}

	// 4. custom preset with all enabled tools direct -> no meta tools
	allDirect := make([]string, 0, len(toolMetaCatalog))
	for name := range toolMetaCatalog {
		if name != "restore_backup" {
			allDirect = append(allDirect, name)
		}
	}
	srv.SetToolPolicy(ToolPolicy{
		Profile:       PolicyProfileCustom,
		DirectTools:   allDirect,
		DisabledTools: []string{"restore_backup"},
	})
	customAllDir := srv.ListPolicySnapshot()
	if customAllDir.Summary.SearchOnlyCount != 0 || customAllDir.Summary.MetaToolsExposed {
		t.Fatalf("expected no meta tools when no search_only tools exist, got %+v", customAllDir.Summary)
	}
}

func TestPolicyDisabledHardBlockAllFourPaths(t *testing.T) {
	var called []string
	srv := newCatalogTestServer(t, &called, nil)
	ctx := context.Background()

	// Disable one default-direct tool and one search-only tool
	srv.SetToolPolicy(ToolPolicy{
		Profile:       PolicyProfileCompact,
		DisabledTools: []string{"search_anime", "restore_backup"},
	})

	// Path 1: tools/list (direct + JSON-RPC)
	listed := toolNames(srv.ListTools())
	if listed["search_anime"] || listed["restore_backup"] {
		t.Fatalf("disabled tools leaked into tools/list")
	}
	rpcList, _ := srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 1, Method: "tools/list"}, StreamableHTTPDefaultProtocolVersion)
	if rpcList.Error != nil {
		t.Fatalf("tools/list rpc error: %+v", rpcList.Error)
	}

	// Path 2: search_tools (default and include_direct=true)
	for _, includeDirect := range []bool{false, true} {
		for _, q := range []string{"restore_backup", "还原 备份", "search_anime", "搜番"} {
			res, err := srv.CallTool(ctx, MetaToolSearchTools, map[string]interface{}{
				"query":          q,
				"include_direct": includeDirect,
				"limit":          15,
			})
			if err != nil {
				t.Fatalf("search_tools err: %v", err)
			}
			for _, item := range decodeSearchResults(t, res) {
				if item.Name == "search_anime" || item.Name == "restore_backup" {
					t.Fatalf("disabled tool %s leaked in search_tools(query=%q, include_direct=%v)", item.Name, q, includeDirect)
				}
			}
		}
	}

	// Path 3: tools/call (direct CallTool + JSON-RPC tools/call)
	for _, disabled := range []string{"search_anime", "restore_backup"} {
		res, err := srv.CallTool(ctx, disabled, map[string]interface{}{})
		if err != nil || !res.IsError || !strings.Contains(res.Content[0].Text, "已在 MCP 设置中禁用") {
			t.Fatalf("CallTool(%s) expected disabled error, got res=%+v err=%v", disabled, res, err)
		}
		params, _ := json.Marshal(ToolCallParams{Name: disabled, Arguments: map[string]interface{}{}})
		rpcResp, _ := srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 2, Method: "tools/call", Params: params}, StreamableHTTPDefaultProtocolVersion)
		tr, ok := rpcResp.Result.(*ToolCallResult)
		if !ok || !tr.IsError || !strings.Contains(tr.Content[0].Text, "已在 MCP 设置中禁用") {
			t.Fatalf("JSON-RPC tools/call(%s) expected disabled error, got %+v", disabled, rpcResp)
		}

		// Path 4: call_tool meta tool
		metaRes, err := srv.CallTool(ctx, MetaToolCallTool, map[string]interface{}{
			"name":      disabled,
			"arguments": map[string]interface{}{},
		})
		if err != nil || !metaRes.IsError || !strings.Contains(metaRes.Content[0].Text, "已在 MCP 设置中禁用") {
			t.Fatalf("call_tool(%s) expected disabled error, got res=%+v err=%v", disabled, metaRes, err)
		}
	}

	if len(called) != 0 {
		t.Fatalf("disabled tools must never execute handlers, got called=%v", called)
	}
}

func TestPolicyCallToolPreventsRecursionAndExecutesEnabled(t *testing.T) {
	var called []string
	srv := newCatalogTestServer(t, &called, nil)
	srv.SetToolPolicy(DefaultToolPolicy())
	ctx := context.Background()

	// Recursive meta tool calls forbidden
	for _, meta := range []string{MetaToolSearchTools, MetaToolCallTool} {
		res, err := srv.CallTool(ctx, MetaToolCallTool, map[string]interface{}{"name": meta})
		if err != nil || !res.IsError || !strings.Contains(res.Content[0].Text, "递归") {
			t.Fatalf("expected recursion block for %s, got res=%+v err=%v", meta, res, err)
		}
	}

	// Enabled search_only tool executes normally via call_tool
	res, err := srv.CallTool(ctx, MetaToolCallTool, map[string]interface{}{
		"name":      "get_system_logs",
		"arguments": map[string]interface{}{"id": "1"},
	})
	if err != nil || res.IsError || res.Content[0].Text != "ok:get_system_logs" {
		t.Fatalf("expected ok:get_system_logs via call_tool, got res=%+v err=%v", res, err)
	}
	if len(called) != 1 || called[0] != "get_system_logs" {
		t.Fatalf("unexpected called slice: %v", called)
	}
}

func TestPolicyLocalSynonymSearchAcrossModules(t *testing.T) {
	srv := newCatalogTestServer(t, nil, nil)
	srv.SetToolPolicy(DefaultToolPolicy())
	ctx := context.Background()

	cases := []struct {
		query         string
		includeDirect bool
		category      string
		wantAny       []string
	}{
		{query: "报错 日志", wantAny: []string{"get_system_logs"}},
		{query: "网盘 strm", wantAny: []string{"cloud115_export_strm", "cloud115_get_strm_config", "cloud115_update_strm_config"}},
		{query: "洗版 画质", wantAny: []string{"score_wash_candidate", "get_wash_config", "list_wash_audits"}},
		{query: "字幕组", includeDirect: true, wantAny: []string{"list_mikan_groups", "list_subgroups"}},
		{query: "孤儿 清种", wantAny: []string{"qb_orphan_cleanup", "qb_orphan_preview", "run_seed_cleanup"}},
		{query: "备份 还原", wantAny: []string{"restore_backup", "create_backup", "list_backups"}},
		{query: "告警 冷却", wantAny: []string{"get_notification_config", "update_notification_config", "list_notification_alerts"}},
		{query: "正则", wantAny: []string{"get_custom_regex", "test_custom_regex", "reload_custom_regex"}},
		{query: "镜像", wantAny: []string{"test_mirrors", "select_mirror"}},
		{query: "下不动 卡住", wantAny: []string{"cleanup_stalled_episodes", "trigger_relay_scan"}},
		{query: "回收站", wantAny: []string{"list_deleted_subscriptions", "batch_restore_subscriptions"}},
		{query: "emby 双向同步", wantAny: []string{"run_mediasync", "get_mediasync_config"}},
		{query: "日志", category: "ops", wantAny: []string{"get_system_logs"}},
	}

	for _, tc := range cases {
		args := map[string]interface{}{
			"query":          tc.query,
			"include_direct": tc.includeDirect,
			"limit":          8,
		}
		if tc.category != "" {
			args["category"] = tc.category
		}
		res, err := srv.CallTool(ctx, MetaToolSearchTools, args)
		if err != nil {
			t.Fatalf("search(%q) err: %v", tc.query, err)
		}
		items := decodeSearchResults(t, res)
		if len(items) == 0 {
			t.Fatalf("search(%q) returned 0 results", tc.query)
		}
		found := false
		gotNames := make([]string, 0, len(items))
		for _, it := range items {
			gotNames = append(gotNames, it.Name)
			if tc.category != "" && it.Category != tc.category {
				t.Fatalf("search(%q, category=%s) returned wrong category %s (%s)", tc.query, tc.category, it.Category, it.Name)
			}
			for _, w := range tc.wantAny {
				if it.Name == w {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("search(%q) expected one of %v, got %v", tc.query, tc.wantAny, gotNames)
		}
	}

	// Verify limit clamping (max 15)
	res, _ := srv.CallTool(ctx, MetaToolSearchTools, map[string]interface{}{"query": "测试", "limit": 99})
	if items := decodeSearchResults(t, res); len(items) > 15 {
		t.Fatalf("expected limit clamped to 15, got %d", len(items))
	}
}

func TestPolicyValidationAndHotReloadConcurrency(t *testing.T) {
	srv := newCatalogTestServer(t, nil, nil)
	known := srv.KnownToolNames()

	if err := ValidateToolPolicy(ToolPolicy{Profile: "bogus"}, known); err == nil {
		t.Fatalf("expected invalid profile error")
	}
	if err := ValidateToolPolicy(ToolPolicy{Profile: PolicyProfileCompact, DisabledTools: []string{"nonexistent_tool"}}, known); err == nil {
		t.Fatalf("expected unknown tool error")
	}
	if err := ValidateToolPolicy(ToolPolicy{Profile: PolicyProfileCompact, DisabledTools: []string{MetaToolSearchTools}}, known); err == nil {
		t.Fatalf("expected meta tool error")
	}

	// Hot reload takes effect immediately and is race-free
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if (id+j)%2 == 0 {
					srv.SetToolPolicy(DefaultToolPolicy())
				} else {
					srv.SetToolPolicy(ToolPolicy{Profile: PolicyProfileFull, DisabledTools: []string{"restore_backup"}})
				}
				_ = srv.ListTools()
				_ = srv.ListPolicySnapshot()
				_, _ = srv.CallTool(context.Background(), "restore_backup", nil)
			}
		}(i)
	}
	wg.Wait()
}
