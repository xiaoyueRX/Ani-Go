package mcp

import (
	"context"
	"encoding/json"
	"math"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

func TestPhase43ParseArgsAndGovernanceHelpers(t *testing.T) {
	if v, err := parseBoolArg(nil, "flag", true); err != nil || !v {
		t.Fatalf("nil args default failed: %v, %v", v, err)
	}
	if _, err := parseBoolArg(map[string]interface{}{"flag": "yes"}, "flag", false); err == nil {
		t.Fatal("expected error for non-bool arg")
	}
	if v, err := parseBoolArg(map[string]interface{}{"flag": true}, "flag", false); err != nil || !v {
		t.Fatalf("bool true failed: %v, %v", v, err)
	}

	if v, ok, err := parseBoundedIntArg(nil, "n", 7, 1, 10, false); err != nil || ok || v != 7 {
		t.Fatalf("nil bounded int failed: %v %v %v", v, ok, err)
	}
	for name, val := range map[string]interface{}{
		"nan":   math.NaN(),
		"inf":   math.Inf(1),
		"float": 1.5,
		"str":   "5",
		"low":   0,
		"high":  20,
		"int64": int64(3),
	} {
		v, _, err := parseBoundedIntArg(map[string]interface{}{"n": val}, "n", 1, 1, 10, false)
		if name == "int64" {
			if err != nil || v != 3 {
				t.Fatalf("int64 failed: %v %v", v, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("expected error for %s", name)
		}
	}
	if v, _, err := parseBoundedIntArg(map[string]interface{}{"n": 99}, "n", 1, 1, 10, true); err != nil || v != 10 {
		t.Fatalf("clampMax failed: %v %v", v, err)
	}

	if _, err := parseRequiredPositiveUint(nil, "id"); err == nil {
		t.Fatal("expected error for nil args")
	}
	if _, err := parseRequiredPositiveUint(map[string]interface{}{"id": float64(-1)}, "id"); err == nil {
		t.Fatal("expected error for negative float")
	}
	if _, err := parseRequiredPositiveUint(map[string]interface{}{"id": math.NaN()}, "id"); err == nil {
		t.Fatal("expected error for NaN")
	}

	cases := []plugin.PluginInfo{
		{Status: plugin.StateActive},
		{Status: plugin.StateInactive},
		{Status: plugin.StateLoading},
		{Status: plugin.StateDisposing},
		{Status: plugin.StateSuspended, MissingDependencies: []core.ServiceType{"media-index"}},
		{Status: plugin.StateError, Error: "boom"},
		{Status: plugin.PluginState("weird")},
	}
	for _, p := range cases {
		if s := formatPluginStatus(p); s == "" {
			t.Fatalf("empty status for %+v", p)
		}
	}

	if got := canonicalHostPort("https", "example.com"); got != "example.com" {
		t.Fatalf("unexpected canonical host port: %s", got)
	}
	if got := canonicalHostPort("https", "example.com:8443"); got != "example.com:8443" {
		t.Fatalf("unexpected canonical host port with port: %s", got)
	}
	if got := canonicalHostPort("http", "[::1]"); got != "[::1]" {
		t.Fatalf("unexpected bracket ipv6: %q", got)
	}
	if got := canonicalHostPort("http", "bad:host:name"); got == "" {
		t.Fatal("expected bare ipv6 preserved")
	}
	if got := canonicalHostPort("http", "[bad:80"); got != "" {
		t.Fatalf("expected empty for malformed colon hostport, got %q", got)
	}
	if got := canonicalHostPort("http", ""); got != "" {
		t.Fatalf("expected empty for empty hostport, got %q", got)
	}

	req := httptest.NewRequest("GET", "https://example.com/mcp", nil)
	if origin, ok := requestOrigin(req); !ok || origin == "" {
		t.Fatalf("expected requestOrigin, got %q %v", origin, ok)
	}
	req2 := httptest.NewRequest("GET", "/mcp", nil)
	req2.Header.Set("X-Forwarded-Proto", "https")
	req2.Host = "proxy.example.com"
	if origin, ok := requestOrigin(req2); !ok || origin == "" {
		t.Fatalf("expected forwarded requestOrigin, got %q %v", origin, ok)
	}
	req3 := httptest.NewRequest("GET", "/mcp", nil)
	req3.Host = ""
	if _, ok := requestOrigin(req3); ok {
		t.Fatal("expected empty host to return false")
	}

	if got := negotiateProtocolVersion(json.RawMessage(`{}`)); got == "" {
		t.Fatal("expected default protocol version")
	}
	if got := negotiateProtocolVersion(json.RawMessage(`{"protocolVersion":"2024-11-05"}`)); got != "2024-11-05" {
		t.Fatalf("unexpected negotiated version: %s", got)
	}
	if got := negotiateProtocolVersion(json.RawMessage(`{bad`)); got == "" {
		t.Fatal("expected default on bad json")
	}
	if sid, err := generateSessionID(); err != nil || len(sid) < 8 {
		t.Fatalf("unexpected session id: %q %v", sid, err)
	}

	ss := &sseSession{msgChan: make(chan string, 1), done: make(chan struct{})}
	if ss.isClosed() {
		t.Fatal("new sseSession should not be closed")
	}

	if !isProtectedConfigKey("JWT_SECRET") || !isProtectedConfigKey("MCP_TOKEN") {
		t.Fatal("expected secret keys to be protected")
	}
	if isProtectedConfigKey("CUSTOM_SAFE_LABEL") {
		t.Fatal("did not expect harmless key to be protected")
	}

	srv := NewServer(func() string { return "tok" })
	srv.RegisterGovernanceTools(GovernanceDeps{})
	srv.RegisterQBHealthTools(nil)
	srv.RegisterAnimeOpsTools(AnimeOpsDeps{})
	srv.mu.RLock()
	handlers := make(map[string]ToolHandler, len(srv.tools))
	for name, entry := range srv.tools {
		handlers[name] = entry.handler
	}
	srv.mu.RUnlock()
	for _, call := range []struct {
		name string
		args map[string]interface{}
	}{
		{"list_plugins", nil},
		{"toggle_plugin", map[string]interface{}{"id": "x", "enabled": true}},
		{"get_system_status", nil},
		{"update_system_config", map[string]interface{}{"key": "JWT_SECRET", "value": "x"}},
		{"qb_health_check", nil},
		{"search_anime", map[string]interface{}{"keyword": "frieren"}},
		{"get_downloads", nil},
		{"trigger_refresh", nil},
	} {
		if h, ok := handlers[call.name]; ok {
			_, _ = h(context.Background(), call.args)
		}
	}
}
