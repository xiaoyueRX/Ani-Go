package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mcp"
)

func setupMCPPolicyHTTPHandler(t *testing.T) (*Server, *mcp.Server, http.Handler, string) {
	t.Helper()
	s, mcpSrv := setupMCPWiringTestServer(t)
	s.loadMCPToolPolicy()

	// Seed admin user for JWT auth middleware check
	user := database.User{Username: "admin", PasswordHash: "dummy", TokenVersion: 1}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create test user: %v", err)
	}
	jwtToken, err := auth.GenerateToken(user.Username, user.TokenVersion)
	if err != nil {
		t.Fatalf("generate jwt: %v", err)
	}

	mux := http.NewServeMux()
	s.registerRoutes(mux)
	handler := auth.AuthMiddleware(mux)
	return s, mcpSrv, handler, jwtToken
}

func TestMCPPolicyAPI_AuthDefaultAndFullCatalogCoverage(t *testing.T) {
	_, _, handler, jwtToken := setupMCPPolicyHTTPHandler(t)

	// Unauthenticated GET & PUT must return 401
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req := httptest.NewRequest(method, "/api/mcp/tools/policy", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s /api/mcp/tools/policy without JWT expected 401, got %d", method, rec.Code)
		}
	}

	// Authenticated GET returns default compact snapshot covering all 111 real tools
	req := httptest.NewRequest(http.MethodGet, "/api/mcp/tools/policy", nil)
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mcp/tools/policy expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	var snap mcp.PolicySnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.Policy.Profile != mcp.PolicyProfileCompact {
		t.Fatalf("expected default profile compact, got %s", snap.Policy.Profile)
	}
	if snap.Summary.TotalTools != 111 || snap.Summary.EnabledCount != 111 || snap.Summary.DisabledCount != 0 {
		t.Fatalf("unexpected summary totals: %+v", snap.Summary)
	}
	if snap.Summary.DirectCount != 20 || snap.Summary.SearchOnlyCount != 91 {
		t.Fatalf("expected direct=20 search_only=91, got %+v", snap.Summary)
	}
	if len(snap.Categories) != 11 {
		t.Fatalf("expected 11 categories, got %d", len(snap.Categories))
	}
	if len(snap.Tools) != 111 {
		t.Fatalf("expected 111 tool items, got %d", len(snap.Tools))
	}
	if snap.Summary.SavedPct <= 50 {
		t.Fatalf("expected >50%% token savings in compact mode, got %.1f%%", snap.Summary.SavedPct)
	}
	for _, tl := range snap.Tools {
		if tl.Category == "" || tl.CategoryLabel == "" || len(tl.Keywords) == 0 || tl.EstimatedTokens < 40 {
			t.Fatalf("incomplete metadata for real tool %s: %+v", tl.Name, tl)
		}
	}
}

func TestMCPPolicyAPI_UpdateValidationPersistenceAndLiveMCP(t *testing.T) {
	s, mcpSrv, handler, jwtToken := setupMCPPolicyHTTPHandler(t)

	doPut := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/mcp/tools/policy", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+jwtToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Reject invalid profile, unknown tool, and meta tool
	if rec := doPut(`{"profile":"invalid"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid profile, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doPut(`{"profile":"compact","disabled_tools":["no_such_tool"]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown tool, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doPut(`{"profile":"compact","disabled_tools":["search_tools"]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for meta tool, got %d: %s", rec.Code, rec.Body.String())
	}

	// Valid custom policy update
	payload := `{"profile":"custom","direct_tools":["search_anime","get_downloads"],"disabled_tools":["restore_backup","cloud115_export_strm"]}`
	rec := doPut(payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid PUT, got %d: %s", rec.Code, rec.Body.String())
	}
	var snap mcp.PolicySnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode updated snapshot: %v", err)
	}
	if snap.Policy.Profile != mcp.PolicyProfileCustom || snap.Summary.DirectCount != 2 || snap.Summary.DisabledCount != 2 || snap.Summary.SearchOnlyCount != 107 {
		t.Fatalf("unexpected updated snapshot summary: %+v policy=%+v", snap.Summary, snap.Policy)
	}

	// Confirm persisted in DB settings table
	var st database.Setting
	if err := database.DB.Where("key = ?", mcp.SettingKeyToolPolicy).First(&st).Error; err != nil {
		t.Fatalf("expected persisted setting %s: %v", mcp.SettingKeyToolPolicy, err)
	}
	if !strings.Contains(st.Value, "restore_backup") {
		t.Fatalf("persisted setting missing disabled tool: %s", st.Value)
	}

	// Confirm hot-reload took effect immediately via /mcp Streamable HTTP
	initReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`))
	initReq.Header.Set("Authorization", "Bearer test-mcp-secret-token-123")
	initReq.Header.Set("Content-Type", "application/json")
	initRec := httptest.NewRecorder()
	handler.ServeHTTP(initRec, initReq)
	if initRec.Code != http.StatusOK {
		t.Fatalf("POST /mcp initialize failed: %d %s", initRec.Code, initRec.Body.String())
	}
	sessionID := initRec.Header().Get("Mcp-Session-Id")

	rpcPost := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer test-mcp-secret-token-123")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Mcp-Session-Id", sessionID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	listRec := rpcPost(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if listRec.Code != http.StatusOK {
		t.Fatalf("tools/list failed: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Result struct {
			Tools []mcp.Tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listResp.Result.Tools) != 4 {
		t.Fatalf("expected 4 tools on live /mcp (2 direct + 2 meta), got %d", len(listResp.Result.Tools))
	}

	// Disabled tool blocked via tools/call
	callDisabledRec := rpcPost(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"restore_backup","arguments":{}}}`)
	if !strings.Contains(callDisabledRec.Body.String(), "已在 MCP 设置中禁用") {
		t.Fatalf("expected disabled block on /mcp tools/call, got %s", callDisabledRec.Body.String())
	}

	// Disabled tool blocked via search_tools
	searchRec := rpcPost(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search_tools","arguments":{"query":"网盘 strm"}}}`)
	if strings.Contains(searchRec.Body.String(), "cloud115_export_strm") {
		t.Fatalf("disabled tool cloud115_export_strm leaked in /mcp search_tools: %s", searchRec.Body.String())
	}
	if !strings.Contains(searchRec.Body.String(), "cloud115_get_strm_config") {
		t.Fatalf("expected enabled cloud115_get_strm_config in /mcp search_tools: %s", searchRec.Body.String())
	}

	// Simulate restart: reset policy via fresh loadMCPToolPolicy() and confirm DB restore
	mcpSrv.SetToolPolicy(mcp.ToolPolicy{Profile: mcp.PolicyProfileFull})
	s.loadMCPToolPolicy()
	reloaded := mcpSrv.ListPolicySnapshot()
	if reloaded.Policy.Profile != mcp.PolicyProfileCustom || reloaded.Summary.DisabledCount != 2 || reloaded.Summary.DirectCount != 2 {
		t.Fatalf("expected reloaded policy from DB to match saved custom policy, got %+v %+v", reloaded.Policy, reloaded.Summary)
	}

	// Confirm generic PUT /api/settings ignores MCP_TOOL_POLICY_JSON
	setBody, _ := json.Marshal(map[string]map[string]string{"settings": {mcp.SettingKeyToolPolicy: `{"profile":"full"}`}})
	setReq := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewReader(setBody))
	setReq.Header.Set("Authorization", "Bearer "+jwtToken)
	setReq.Header.Set("Content-Type", "application/json")
	setRec := httptest.NewRecorder()
	handler.ServeHTTP(setRec, setReq)
	if err := database.DB.Where("key = ?", mcp.SettingKeyToolPolicy).First(&st).Error; err != nil {
		t.Fatalf("query setting after generic PUT: %v", err)
	}
	if strings.Contains(st.Value, `"profile":"full"`) {
		t.Fatalf("generic PUT /api/settings must not overwrite %s, got %s", mcp.SettingKeyToolPolicy, st.Value)
	}
}
