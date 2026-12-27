package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestStreamableServer(t *testing.T, token string) (*Server, *httptest.Server) {
	t.Helper()
	srv := NewServer(func() string { return token })
	srv.heartbeatInterval = 100 * time.Millisecond
	srv.RegisterTool(Tool{
		Name:        "echo_anime",
		Description: "回显测试番剧标题",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"title": {Type: "string", Description: "番剧标题"},
			},
			Required: []string{"title"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		title, _ := args["title"].(string)
		return TextResult("echo:" + title), nil
	})

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mcp":
			srv.HandleStreamableHTTP(w, r)
		case "/mcp/sse":
			srv.HandleSSE(w, r)
		case "/mcp/messages":
			srv.HandleMessages(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		srv.Close()
		ts.Close()
	})
	return srv, ts
}

func doMCPRequest(t *testing.T, method, url, token, sessionID, protoVersion, origin, accept, body string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request failed: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	if protoVersion != "" {
		req.Header.Set("MCP-Protocol-Version", protoVersion)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http %s %s failed: %v", method, url, err)
	}
	return resp
}

func TestStreamableHTTP_FullLifecycle(t *testing.T) {
	const token = "test-streamable-token-123"
	srv, ts := newTestStreamableServer(t, token)
	endpoint := ts.URL + "/mcp"

	// 1. initialize
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"unit-test","version":"1.0"}}}`
	resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json, text/event-stream", initBody)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("initialize status=%d body=%s", resp.StatusCode, b)
	}
	sessionID := resp.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("expected Mcp-Session-Id header on initialize")
	}
	if got := resp.Header.Get("MCP-Protocol-Version"); got != "2025-03-26" {
		t.Fatalf("expected MCP-Protocol-Version=2025-03-26, got %q", got)
	}
	if srv.StreamableSessionCount() != 1 {
		t.Fatalf("expected 1 streamable session, got %d", srv.StreamableSessionCount())
	}

	var initResp struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int    `json:"id"`
		Result  struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities    struct {
				Tools struct {
					ListChanged bool `json:"listChanged"`
				} `json:"tools"`
			} `json:"capabilities"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&initResp); err != nil {
		t.Fatalf("decode initialize failed: %v", err)
	}
	if initResp.Result.ProtocolVersion != "2025-03-26" || !initResp.Result.Capabilities.Tools.ListChanged {
		t.Fatalf("unexpected initialize result: %+v", initResp)
	}

	// 2. notifications/initialized -> 202 Accepted
	notifResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessionID, "2025-03-26", "", "application/json, text/event-stream", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	defer notifResp.Body.Close()
	if notifResp.StatusCode != http.StatusAccepted {
		b, _ := io.ReadAll(notifResp.Body)
		t.Fatalf("notifications/initialized status=%d body=%s", notifResp.StatusCode, b)
	}
	if notifBody, _ := io.ReadAll(notifResp.Body); len(bytes.TrimSpace(notifBody)) != 0 {
		t.Fatalf("expected empty body for notification, got %q", notifBody)
	}

	// 3. tools/list
	listResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessionID, "2025-03-26", "", "application/json", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(listResp.Body)
		t.Fatalf("tools/list status=%d body=%s", listResp.StatusCode, b)
	}
	var listPayload struct {
		Result struct {
			Tools []Tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listPayload); err != nil {
		t.Fatalf("decode tools/list failed: %v", err)
	}
	if len(listPayload.Result.Tools) != 1 || listPayload.Result.Tools[0].Name != "echo_anime" {
		t.Fatalf("unexpected tools/list result: %+v", listPayload.Result.Tools)
	}

	// 4. tools/call
	callBody := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo_anime","arguments":{"title":"Frieren"}}}`
	callResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessionID, "2025-03-26", "", "application/json", callBody)
	defer callResp.Body.Close()
	if callResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(callResp.Body)
		t.Fatalf("tools/call status=%d body=%s", callResp.StatusCode, b)
	}
	var callPayload struct {
		Result ToolCallResult `json:"result"`
	}
	if err := json.NewDecoder(callResp.Body).Decode(&callPayload); err != nil {
		t.Fatalf("decode tools/call failed: %v", err)
	}
	if callPayload.Result.IsError || len(callPayload.Result.Content) != 1 || callPayload.Result.Content[0].Text != "echo:Frieren" {
		t.Fatalf("unexpected tools/call result: %+v", callPayload.Result)
	}

	// 5. ping
	pingResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessionID, "2025-03-26", "", "application/json", `{"jsonrpc":"2.0","id":4,"method":"ping"}`)
	defer pingResp.Body.Close()
	if pingResp.StatusCode != http.StatusOK {
		t.Fatalf("ping status=%d", pingResp.StatusCode)
	}

	// 6. DELETE /mcp
	delResp := doMCPRequest(t, http.MethodDelete, endpoint, token, sessionID, "2025-03-26", "", "", "")
	defer delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(delResp.Body)
		t.Fatalf("DELETE /mcp status=%d body=%s", delResp.StatusCode, b)
	}
	if srv.StreamableSessionCount() != 0 {
		t.Fatalf("expected 0 sessions after DELETE, got %d", srv.StreamableSessionCount())
	}

	// 7. Reusing deleted session returns 404
	afterDel := doMCPRequest(t, http.MethodPost, endpoint, token, sessionID, "2025-03-26", "", "application/json", `{"jsonrpc":"2.0","id":5,"method":"tools/list"}`)
	defer afterDel.Body.Close()
	if afterDel.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after DELETE, got %d", afterDel.StatusCode)
	}
}

func TestStreamableHTTP_NotificationStreamAndDeleteClose(t *testing.T) {
	const token = "stream-notify-token"
	srv, ts := newTestStreamableServer(t, token)
	endpoint := ts.URL + "/mcp"

	// Initialize session (omitting protocolVersion defaults to StreamableHTTPDefaultProtocolVersion)
	initResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	sessionID := initResp.Header.Get("Mcp-Session-Id")
	proto := initResp.Header.Get("MCP-Protocol-Version")
	initResp.Body.Close()
	if sessionID == "" || proto != StreamableHTTPDefaultProtocolVersion {
		t.Fatalf("unexpected init headers: session=%q proto=%q", sessionID, proto)
	}

	// Open GET /mcp notification stream
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Mcp-Session-Id", sessionID)
	req.Header.Set("Accept", "text/event-stream")

	sseResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /mcp failed: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /mcp status=%d", sseResp.StatusCode)
	}
	if !strings.HasPrefix(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", sseResp.Header.Get("Content-Type"))
	}

	reader := bufio.NewReader(sseResp.Body)
	firstLine, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(firstLine, ": connected") {
		t.Fatalf("expected initial connected frame, got %q err=%v", firstLine, err)
	}

	// Trigger dynamic tool registration notification
	srv.RegisterTool(Tool{Name: "new_tool", Description: "dynamic"}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return TextResult("ok"), nil
	})

	found := false
	for i := 0; i < 10; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading notification stream failed: %v", err)
		}
		if strings.Contains(line, "notifications/tools/list_changed") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("did not receive notifications/tools/list_changed on GET /mcp stream")
	}

	// DELETE /mcp should close the active GET /mcp stream cleanly
	delResp := doMCPRequest(t, http.MethodDelete, endpoint, token, sessionID, "", "", "", "")
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE status=%d", delResp.StatusCode)
	}

	eofCh := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, reader)
		close(eofCh)
	}()
	select {
	case <-eofCh:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("GET /mcp stream did not close after DELETE /mcp")
	}
}

func TestStreamableHTTP_SSEResponseMode(t *testing.T) {
	const token = "sse-post-token"
	_, ts := newTestStreamableServer(t, token)
	endpoint := ts.URL + "/mcp"

	resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "text/event-stream", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", resp.Header.Get("Content-Type"))
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "event: message") || !strings.Contains(string(body), `"protocolVersion":"2025-06-18"`) {
		t.Fatalf("unexpected SSE response body: %s", body)
	}
}

func TestStreamableHTTP_AuthOriginAndValidation(t *testing.T) {
	const token = "secure-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.SetAllowedOrigins([]string{"https://allowed.example"})
	endpoint := ts.URL + "/mcp"
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`

	// Unauthorized
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		resp := doMCPRequest(t, method, endpoint, "wrong-token", "", "", "", "text/event-stream", "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s wrong token expected 401, got %d", method, resp.StatusCode)
		}
		if resp.Header.Get("WWW-Authenticate") == "" {
			t.Fatalf("%s missing WWW-Authenticate header", method)
		}
	}

	// Disallowed Origin (DNS rebinding guard)
	for _, origin := range []string{"https://evil.example", "null"} {
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", origin, "application/json", initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("origin %q expected 403, got %d", origin, resp.StatusCode)
		}
	}

	// Same-origin allowed
	sameResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", ts.URL, "application/json", initBody)
	sameResp.Body.Close()
	if sameResp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin expected 200, got %d", sameResp.StatusCode)
	}

	// Whitelisted origin allowed
	wlResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "https://allowed.example", "application/json", initBody)
	wlResp.Body.Close()
	if wlResp.StatusCode != http.StatusOK {
		t.Fatalf("whitelisted origin expected 200, got %d", wlResp.StatusCode)
	}

	// Missing Mcp-Session-Id on non-initialize
	missResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	missResp.Body.Close()
	if missResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing session expected 400, got %d", missResp.StatusCode)
	}

	// Unsupported protocol version header
	badVer := doMCPRequest(t, http.MethodPost, endpoint, token, "", "1999-01-01", "", "application/json", initBody)
	badVer.Body.Close()
	if badVer.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad protocol header expected 400, got %d", badVer.StatusCode)
	}

	// Wrong Content-Type
	req, _ := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(initBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "text/plain")
	ctResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	ctResp.Body.Close()
	if ctResp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong content-type expected 415, got %d", ctResp.StatusCode)
	}

	// Unacceptable Accept on POST and GET
	badAccept := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "text/xml", initBody)
	badAccept.Body.Close()
	if badAccept.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("POST bad Accept expected 406, got %d", badAccept.StatusCode)
	}
	badGetAccept := doMCPRequest(t, http.MethodGet, endpoint, token, "", "", "", "application/json", "")
	badGetAccept.Body.Close()
	if badGetAccept.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("GET bad Accept expected 406, got %d", badGetAccept.StatusCode)
	}

	// Parse error (-32700) and batch rejection (-32600)
	badJSON := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `{invalid`)
	defer badJSON.Body.Close()
	var parseErrResp JSONRPCResponse
	_ = json.NewDecoder(badJSON.Body).Decode(&parseErrResp)
	if badJSON.StatusCode != http.StatusBadRequest || parseErrResp.Error == nil || parseErrResp.Error.Code != -32700 {
		t.Fatalf("expected 400/-32700, got %d %+v", badJSON.StatusCode, parseErrResp)
	}

	batchResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`)
	defer batchResp.Body.Close()
	var batchErrResp JSONRPCResponse
	_ = json.NewDecoder(batchResp.Body).Decode(&batchErrResp)
	if batchResp.StatusCode != http.StatusBadRequest || batchErrResp.Error == nil || batchErrResp.Error.Code != -32600 {
		t.Fatalf("expected 400/-32600, got %d %+v", batchResp.StatusCode, batchErrResp)
	}

	// Oversized body -> 413
	srv.maxBodyBytes = 64
	bigResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"pad":"`+strings.Repeat("a", 128)+`"}}`)
	bigResp.Body.Close()
	if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body expected 413, got %d", bigResp.StatusCode)
	}

	// Unsupported HTTP method -> 405
	putResp := doMCPRequest(t, http.MethodPut, endpoint, token, "", "", "", "", "")
	putResp.Body.Close()
	if putResp.StatusCode != http.StatusMethodNotAllowed || putResp.Header.Get("Allow") != "GET, POST, DELETE" {
		t.Fatalf("PUT expected 405 Allow=GET, POST, DELETE, got %d %q", putResp.StatusCode, putResp.Header.Get("Allow"))
	}
}

func TestStreamableHTTP_GracefulCloseAndLegacyCoexistence(t *testing.T) {
	const token = "coexist-token"
	srv, ts := newTestStreamableServer(t, token)

	// Open Streamable HTTP session + GET stream
	initResp := doMCPRequest(t, http.MethodPost, ts.URL+"/mcp", token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	sid := initResp.Header.Get("Mcp-Session-Id")
	initResp.Body.Close()

	streamReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/mcp", nil)
	streamReq.Header.Set("Authorization", "Bearer "+token)
	streamReq.Header.Set("Mcp-Session-Id", sid)
	streamReq.Header.Set("Accept", "text/event-stream")
	streamResp, err := http.DefaultClient.Do(streamReq)
	if err != nil {
		t.Fatal(err)
	}
	defer streamResp.Body.Close()

	// Simultaneously open legacy SSE session
	legacyReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/mcp/sse", nil)
	legacyReq.Header.Set("Authorization", "Bearer "+token)
	legacyResp, err := http.DefaultClient.Do(legacyReq)
	if err != nil {
		t.Fatal(err)
	}
	defer legacyResp.Body.Close()
	legacyReader := bufio.NewReader(legacyResp.Body)
	var msgPath string
	for i := 0; i < 4; i++ {
		line, err := legacyReader.ReadString('\n')
		if err != nil {
			t.Fatalf("read legacy SSE failed: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			msgPath = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
			break
		}
	}
	if !strings.HasPrefix(msgPath, "/mcp/messages?session_id=") {
		t.Fatalf("unexpected legacy endpoint event: %q", msgPath)
	}

	// Legacy initialize still reports 2024-11-05
	postResp := doMCPRequest(t, http.MethodPost, ts.URL+msgPath, token, "", "", "", "", `{"jsonrpc":"2.0","id":10,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusAccepted {
		t.Fatalf("legacy POST expected 202, got %d", postResp.StatusCode)
	}
	foundLegacy := false
	for i := 0; i < 10; i++ {
		line, err := legacyReader.ReadString('\n')
		if err != nil {
			t.Fatalf("read legacy init response failed: %v", err)
		}
		if strings.Contains(line, `"protocolVersion":"2024-11-05"`) {
			foundLegacy = true
			break
		}
	}
	if !foundLegacy {
		t.Fatal("legacy SSE initialize did not preserve protocolVersion 2024-11-05")
	}

	// Close() tears down both transports cleanly
	srv.Close()
	if srv.StreamableSessionCount() != 0 || srv.SessionCount() != 0 {
		t.Fatalf("expected 0 sessions after Close, got streamable=%d legacy=%d", srv.StreamableSessionCount(), srv.SessionCount())
	}

	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, streamResp.Body)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("Close() did not unblock GET /mcp stream")
	}
}

func TestStreamableHTTP_EvictStaleSessions(t *testing.T) {
	const token = "evict-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.sessionTimeout = 20 * time.Millisecond

	resp := doMCPRequest(t, http.MethodPost, ts.URL+"/mcp", token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	sid := resp.Header.Get("Mcp-Session-Id")
	resp.Body.Close()

	time.Sleep(40 * time.Millisecond)
	if evicted := srv.EvictStaleSessions(); evicted != 1 {
		t.Fatalf("expected 1 evicted session, got %d", evicted)
	}

	after := doMCPRequest(t, http.MethodPost, ts.URL+"/mcp", token, sid, "", "", "application/json", `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	after.Body.Close()
	if after.StatusCode != http.StatusNotFound {
		t.Fatalf("expired session expected 404, got %d", after.StatusCode)
	}
}
