package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/mcp"
)

func TestMCPStreamableRouteAndMiddleware(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	if !shouldBypassGzip(req) {
		t.Fatal("GET /mcp must bypass gzip buffering")
	}
	legacyReq := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil)
	legacyReq.Header.Set("Accept-Encoding", "gzip")
	if !shouldBypassGzip(legacyReq) {
		t.Fatal("GET /mcp/sse must bypass gzip buffering")
	}

	mcpSrv := mcp.NewServer(func() string { return "route-token" })
	mcpSrv.SetAllowedOrigins([]string{"https://client.example"})
	t.Cleanup(mcpSrv.Close)

	s := &Server{mcpServer: mcpSrv}
	mux := http.NewServeMux()
	s.registerRoutes(mux)

	handler := auth.CORSMiddleware([]string{"https://client.example"})(
		gzipMiddleware(
			auth.AuthMiddleware(mux),
		),
	)

	// CORS preflight exposes and allows Mcp-Session-Id & MCP-Protocol-Version
	preflight := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
	preflight.Header.Set("Origin", "https://client.example")
	preRec := httptest.NewRecorder()
	handler.ServeHTTP(preRec, preflight)
	if preRec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS /mcp status=%d", preRec.Code)
	}
	if !strings.Contains(preRec.Header().Get("Access-Control-Allow-Headers"), "Mcp-Session-Id") {
		t.Fatalf("missing Mcp-Session-Id in Allow-Headers: %q", preRec.Header().Get("Access-Control-Allow-Headers"))
	}
	if !strings.Contains(preRec.Header().Get("Access-Control-Expose-Headers"), "Mcp-Session-Id") {
		t.Fatalf("missing Mcp-Session-Id in Expose-Headers: %q", preRec.Header().Get("Access-Control-Expose-Headers"))
	}

	// POST /mcp bypasses JWT AuthMiddleware and authenticates via MCP Bearer token
	initReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`))
	initReq.Header.Set("Authorization", "Bearer route-token")
	initReq.Header.Set("Content-Type", "application/json")
	initReq.Header.Set("Origin", "https://client.example")
	initRec := httptest.NewRecorder()
	handler.ServeHTTP(initRec, initReq)
	if initRec.Code != http.StatusOK {
		t.Fatalf("POST /mcp status=%d body=%s", initRec.Code, initRec.Body.String())
	}
	if initRec.Header().Get("Mcp-Session-Id") == "" {
		t.Fatal("expected Mcp-Session-Id header from /mcp route")
	}

	// Disallowed origin rejected with 403
	evilReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{}}`))
	evilReq.Header.Set("Authorization", "Bearer route-token")
	evilReq.Header.Set("Content-Type", "application/json")
	evilReq.Header.Set("Origin", "https://evil.example")
	evilRec := httptest.NewRecorder()
	handler.ServeHTTP(evilRec, evilReq)
	if evilRec.Code != http.StatusForbidden {
		t.Fatalf("evil origin POST /mcp expected 403, got %d", evilRec.Code)
	}
}
