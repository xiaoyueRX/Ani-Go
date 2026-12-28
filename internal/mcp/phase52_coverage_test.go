package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type nonFlushingResponseWriter struct {
	header http.Header
	code   int
	body   []byte
}

func (n *nonFlushingResponseWriter) Header() http.Header {
	if n.header == nil {
		n.header = make(http.Header)
	}
	return n.header
}
func (n *nonFlushingResponseWriter) Write(b []byte) (int, error) {
	n.body = append(n.body, b...)
	return len(b), nil
}
func (n *nonFlushingResponseWriter) WriteHeader(statusCode int) {
	n.code = statusCode
}

func TestPhase52_ServerAndQBHealthEdgeCases(t *testing.T) {
	srv := NewServer(func() string { return "secret-token" })

	// 1. RegisterTool ignores empty name or nil handler
	srv.RegisterTool(Tool{Name: "   "}, func(context.Context, map[string]interface{}) (*ToolCallResult, error) {
		return TextResult("ok"), nil
	})
	srv.RegisterTool(Tool{Name: "valid_name"}, nil)
	if len(srv.tools) != 0 {
		t.Fatalf("expected 0 tools registered, got %d", len(srv.tools))
	}

	// 2. sseSession.isClosed transitions from false -> true
	sess := &sseSession{id: "s1", msgChan: make(chan string, 1), done: make(chan struct{})}
	if sess.isClosed() {
		t.Fatal("expected new sseSession not closed")
	}
	sess.close()
	if !sess.isClosed() {
		t.Fatal("expected closed sseSession to report isClosed=true")
	}

	// 3. HandleSSE method not allowed, unauthorized, and non-flushing writer
	rec := httptest.NewRecorder()
	srv.HandleSSE(rec, httptest.NewRequest(http.MethodPost, "/mcp/sse", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.HandleSSE(rec, httptest.NewRequest(http.MethodGet, "/mcp/sse", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	nf := &nonFlushingResponseWriter{}
	req := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	srv.HandleSSE(nf, req)
	if nf.code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for non-flushing writer, got %d", nf.code)
	}

	// 4. HandleSSE maxSessions limit
	srv.maxSessions = 1
	srv.sessions["existing"] = &sseSession{id: "existing", done: make(chan struct{})}
	srv.sessions["existing"].touch()
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/mcp/sse", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	srv.HandleSSE(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when maxSessions reached, got %d", rec.Code)
	}

	// 5. RegisterQBHealthTools nil downloader / nil DB guard branches
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	srv.RegisterQBHealthTools(nil)
	res, err := srv.CallTool(context.Background(), "qb_health", map[string]interface{}{})
	if err != nil || !res.IsError {
		t.Fatalf("expected qb_health error result when dl=nil, got res=%+v err=%v", res, err)
	}
	res, err = srv.CallTool(context.Background(), "qb_orphan_preview", map[string]interface{}{})
	if err != nil || !res.IsError {
		t.Fatalf("expected qb_orphan_preview error result when dl=nil, got res=%+v err=%v", res, err)
	}
}
