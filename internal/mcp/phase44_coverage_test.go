package mcp

import (
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPhase44_ParseBoundedIntArg_EdgeCases(t *testing.T) {
	if v, ok, err := parseBoundedIntArg(nil, "limit", 10, 1, 100, false); err != nil || ok || v != 10 {
		t.Fatalf("nil args: got (%d,%v,%v)", v, ok, err)
	}
	if v, ok, err := parseBoundedIntArg(map[string]interface{}{"limit": nil}, "limit", 10, 1, 100, false); err != nil || ok || v != 10 {
		t.Fatalf("nil value: got (%d,%v,%v)", v, ok, err)
	}
	for _, bad := range []interface{}{math.NaN(), math.Inf(1), math.Inf(-1), 3.5, "abc", true, 1e30, -1e30} {
		if _, ok, err := parseBoundedIntArg(map[string]interface{}{"limit": bad}, "limit", 10, 1, 100, false); err == nil || !ok {
			t.Fatalf("expected error for bad=%v, got ok=%v err=%v", bad, ok, err)
		}
	}
	if v, ok, err := parseBoundedIntArg(map[string]interface{}{"limit": int(25)}, "limit", 10, 1, 100, false); err != nil || !ok || v != 25 {
		t.Fatalf("int: got (%d,%v,%v)", v, ok, err)
	}
	if v, ok, err := parseBoundedIntArg(map[string]interface{}{"limit": int64(30)}, "limit", 10, 1, 100, false); err != nil || !ok || v != 30 {
		t.Fatalf("int64: got (%d,%v,%v)", v, ok, err)
	}
	if _, _, err := parseBoundedIntArg(map[string]interface{}{"limit": 0}, "limit", 10, 1, 100, false); err == nil {
		t.Fatal("expected min bound error")
	}
	if _, _, err := parseBoundedIntArg(map[string]interface{}{"limit": 101}, "limit", 10, 1, 100, false); err == nil {
		t.Fatal("expected max bound error when clampMax=false")
	}
	if v, ok, err := parseBoundedIntArg(map[string]interface{}{"limit": 999}, "limit", 10, 1, 100, true); err != nil || !ok || v != 100 {
		t.Fatalf("clampMax=true: got (%d,%v,%v)", v, ok, err)
	}
}

func TestPhase44_StreamableGetAndRegistrations(t *testing.T) {
	srv := NewServer(func() string { return "test-token" })
	srv.RegisterAnimeOpsTools(AnimeOpsDeps{})
	srv.RegisterGovernanceTools(GovernanceDeps{})
	srv.RegisterQBHealthTools(nil)

	if len(srv.tools) == 0 {
		t.Fatal("expected registered tools")
	}

	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	w := httptest.NewRecorder()
	srv.handleStreamableGet(w, req)
	if w.Code != http.StatusMethodNotAllowed && w.Code != http.StatusNotAcceptable {
		t.Fatalf("unexpected status without SSE Accept: %d", w.Code)
	}
}
