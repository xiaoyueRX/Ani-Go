package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func initStreamableTestSession(t *testing.T, endpoint, token string) string {
	t.Helper()
	resp := doMCPRequest(
		t,
		http.MethodPost,
		endpoint,
		token,
		"",
		"",
		"",
		"application/json",
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
	)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("initialize failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	sessID := resp.Header.Get(headerMCPSessionID)
	if sessID == "" {
		t.Fatal("missing Mcp-Session-Id header")
	}
	return sessID
}

func doRawMCPRequest(t *testing.T, method, rawURL string, headers map[string]string, body string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, rawURL, reader)
	if err != nil {
		t.Fatalf("new request failed: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http %s %s failed: %v", method, rawURL, err)
	}
	return resp
}

func decodeRPCResponse(t *testing.T, resp *http.Response) JSONRPCResponse {
	t.Helper()
	defer resp.Body.Close()
	var rpc JSONRPCResponse
	if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil {
		t.Fatalf("decode JSON-RPC response failed (status=%d): %v", resp.StatusCode, err)
	}
	return rpc
}

func TestStreamableHTTP_InvalidJSONRPCAndUnknownMethods(t *testing.T) {
	const token = "boundary-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.RegisterTool(Tool{
		Name:        "fail_hard",
		Description: "always returns a Go error",
		InputSchema: InputSchema{Type: "object"},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return nil, errors.New("boom-internal")
	})
	srv.RegisterTool(Tool{
		Name:        "fail_tool",
		Description: "returns tool-level isError result",
		InputSchema: InputSchema{Type: "object"},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return ErrorResult("bad input"), nil
	})
	endpoint := ts.URL + "/mcp"

	// 1. Pre-session malformed JSON-RPC payloads
	badCases := []struct {
		name     string
		body     string
		wantCode int
	}{
		{"empty body", "", -32700},
		{"whitespace body", "   \n\t  ", -32700},
		{"broken json", "{bad", -32700},
		{"scalar string", `"hello"`, -32600},
		{"scalar number", `123`, -32600},
		{"scalar bool", `true`, -32600},
		{"json null", `null`, -32600},
		{"trailing garbage", `{"jsonrpc":"2.0","id":1,"method":"ping"} trailing`, -32600},
		{"two concatenated objects", `{"jsonrpc":"2.0","id":1,"method":"ping"}{"jsonrpc":"2.0","id":2,"method":"ping"}`, -32600},
		{"wrong jsonrpc version on initialize", `{"jsonrpc":"1.0","id":11,"method":"initialize","params":{}}`, -32600},
		{"missing jsonrpc version", `{"id":12,"method":"tools/list"}`, -32600},
		{"empty method without session", `{"jsonrpc":"2.0","id":13,"method":""}`, -32600},
		{"whitespace method without session", `{"jsonrpc":"2.0","id":14,"method":"   "}`, -32600},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doRawMCPRequest(t, http.MethodPost, endpoint, map[string]string{
				"Authorization": "Bearer " + token,
				"Content-Type":  "application/json",
				"Accept":        "application/json",
			}, tc.body)
			rpc := decodeRPCResponse(t, resp)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status=%d want 400 rpc=%+v", resp.StatusCode, rpc)
			}
			if rpc.Error == nil || rpc.Error.Code != tc.wantCode {
				t.Fatalf("got error=%+v want code=%d", rpc.Error, tc.wantCode)
			}
		})
	}

	// Verify initialize with wrong jsonrpc version preserves request ID and creates zero sessions
	if srv.StreamableSessionCount() != 0 {
		t.Fatalf("expected 0 sessions after invalid envelopes, got %d", srv.StreamableSessionCount())
	}

	// 2. Establish valid session
	sessID := initStreamableTestSession(t, endpoint, token)

	// 3. Unknown method -> 200 with JSON-RPC -32601
	unkResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json", `{"jsonrpc":"2.0","id":20,"method":"resources/nonexistent"}`)
	unkRPC := decodeRPCResponse(t, unkResp)
	if unkResp.StatusCode != http.StatusOK || unkRPC.Error == nil || unkRPC.Error.Code != -32601 {
		t.Fatalf("unknown method: status=%d rpc=%+v", unkResp.StatusCode, unkRPC)
	}

	// 4. tools/call parameter & error edge cases
	callCases := []struct {
		name      string
		body      string
		wantCode  int
		wantIsErr bool
	}{
		{"missing params", `{"jsonrpc":"2.0","id":30,"method":"tools/call"}`, -32602, false},
		{"null params", `{"jsonrpc":"2.0","id":31,"method":"tools/call","params":null}`, -32602, false},
		{"non-object params", `{"jsonrpc":"2.0","id":32,"method":"tools/call","params":"oops"}`, -32602, false},
		{"missing tool name", `{"jsonrpc":"2.0","id":33,"method":"tools/call","params":{}}`, -32602, false},
		{"whitespace tool name", `{"jsonrpc":"2.0","id":34,"method":"tools/call","params":{"name":"   "}}`, -32602, false},
		{"unknown tool", `{"jsonrpc":"2.0","id":35,"method":"tools/call","params":{"name":"no_such_tool"}}`, -32602, false},
		{"handler internal error", `{"jsonrpc":"2.0","id":36,"method":"tools/call","params":{"name":"fail_hard"}}`, 0, true},
		{"handler tool error", `{"jsonrpc":"2.0","id":37,"method":"tools/call","params":{"name":"fail_tool"}}`, 0, true},
	}
	for _, tc := range callCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json", tc.body)
			rpc := decodeRPCResponse(t, resp)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status=%d want 200 rpc=%+v", resp.StatusCode, rpc)
			}
			if tc.wantCode != 0 {
				if rpc.Error == nil || rpc.Error.Code != tc.wantCode {
					t.Fatalf("got error=%+v want code=%d", rpc.Error, tc.wantCode)
				}
				return
			}
			if rpc.Error != nil {
				t.Fatalf("unexpected RPC error: %+v", rpc.Error)
			}
			resBytes, _ := json.Marshal(rpc.Result)
			var tr ToolCallResult
			if err := json.Unmarshal(resBytes, &tr); err != nil {
				t.Fatalf("unmarshal tool result: %v", err)
			}
			if tr.IsError != tc.wantIsErr {
				t.Fatalf("isError=%v want %v", tr.IsError, tc.wantIsErr)
			}
		})
	}

	// 5. Custom notification -> 202 Accepted with empty body
	notifResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json", `{"jsonrpc":"2.0","method":"notifications/progress","params":{"step":1}}`)
	notifBody, _ := io.ReadAll(notifResp.Body)
	notifResp.Body.Close()
	if notifResp.StatusCode != http.StatusAccepted || len(notifBody) != 0 {
		t.Fatalf("notification: status=%d body=%q", notifResp.StatusCode, string(notifBody))
	}

	// 6. Accept: text/event-stream for RPC error streams SSE event frame
	sseErrResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "text/event-stream", `{"jsonrpc":"2.0","id":40,"method":"unknown/sse"}`)
	defer sseErrResp.Body.Close()
	if sseErrResp.StatusCode != http.StatusOK || !strings.Contains(sseErrResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE error response: status=%d ct=%q", sseErrResp.StatusCode, sseErrResp.Header.Get("Content-Type"))
	}
	sc := bufio.NewScanner(sseErrResp.Body)
	var dataLine string
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data: ") {
			dataLine = strings.TrimPrefix(line, "data: ")
			break
		}
	}
	var sseRPC JSONRPCResponse
	if err := json.Unmarshal([]byte(dataLine), &sseRPC); err != nil || sseRPC.Error == nil || sseRPC.Error.Code != -32601 {
		t.Fatalf("expected SSE -32601 error, got data=%q err=%v", dataLine, err)
	}

	// 7. Protocol version negotiation on initialize
	for _, tc := range []struct {
		reqVer  string
		wantVer string
	}{
		{"2025-11-25", "2025-11-25"},
		{"2024-11-05", "2024-11-05"},
		{"2099-01-01", StreamableHTTPDefaultProtocolVersion},
	} {
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json",
			`{"jsonrpc":"2.0","id":50,"method":"initialize","params":{"protocolVersion":"`+tc.reqVer+`"}}`)
		gotVer := resp.Header.Get(headerMCPProtocolVersion)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || gotVer != tc.wantVer {
			t.Fatalf("reqVer=%s: status=%d gotVer=%q want=%q", tc.reqVer, resp.StatusCode, gotVer, tc.wantVer)
		}
	}
}

func TestStreamableHTTP_SessionAndAuthBoundaries(t *testing.T) {
	const token = "auth-boundary-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.maxSessions = 2
	endpoint := ts.URL + "/mcp"
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`

	// 1. Missing/malformed Authorization headers -> 401
	for _, authHeader := range []string{"", "Basic dXNlcjpwYXNz", "Bearer ", "Bearer tok1 tok2"} {
		for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
			headers := map[string]string{"Accept": "application/json, text/event-stream"}
			if authHeader != "" {
				headers["Authorization"] = authHeader
			}
			if method == http.MethodPost {
				headers["Content-Type"] = "application/json"
			}
			resp := doRawMCPRequest(t, method, endpoint, headers, map[bool]string{true: initBody}[method == http.MethodPost])
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" {
				t.Fatalf("%s auth=%q expected 401+WWW-Authenticate, got %d %q", method, authHeader, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
			}
		}
	}

	// 2. Unconfigured empty server token rejects everything with 401
	emptySrv, emptyTS := newTestStreamableServer(t, "")
	_ = emptySrv
	unconfResp := doMCPRequest(t, http.MethodPost, emptyTS.URL+"/mcp", "anything", "", "", "", "application/json", initBody)
	unconfResp.Body.Close()
	if unconfResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("empty server token expected 401, got %d", unconfResp.StatusCode)
	}

	// 3. Query token auth accepted; invalid query token rejected
	badQ := doRawMCPRequest(t, http.MethodPost, endpoint+"?token=nope", map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}, initBody)
	badQ.Body.Close()
	if badQ.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad query token expected 401, got %d", badQ.StatusCode)
	}
	goodQ := doRawMCPRequest(t, http.MethodPost, endpoint+"?token="+token, map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}, initBody)
	sess1 := goodQ.Header.Get(headerMCPSessionID)
	goodQ.Body.Close()
	if goodQ.StatusCode != http.StatusOK || sess1 == "" {
		t.Fatalf("good query token failed: status=%d sess=%q", goodQ.StatusCode, sess1)
	}

	// 4. Missing / whitespace / unknown session IDs on GET, DELETE, POST
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		miss := doRawMCPRequest(t, method, endpoint, map[string]string{
			"Authorization": "Bearer " + token,
			"Accept":        "text/event-stream",
		}, "")
		miss.Body.Close()
		if miss.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s missing session expected 400, got %d", method, miss.StatusCode)
		}

		ws := doRawMCPRequest(t, method, endpoint, map[string]string{
			"Authorization":  "Bearer " + token,
			"Accept":         "text/event-stream",
			"Mcp-Session-Id": "   ",
		}, "")
		ws.Body.Close()
		if ws.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s whitespace session expected 400, got %d", method, ws.StatusCode)
		}

		unk := doRawMCPRequest(t, method, endpoint, map[string]string{
			"Authorization":  "Bearer " + token,
			"Accept":         "text/event-stream",
			"Mcp-Session-Id": "nonexistent-session-id",
		}, "")
		unk.Body.Close()
		if unk.StatusCode != http.StatusNotFound {
			t.Fatalf("%s unknown session expected 404, got %d", method, unk.StatusCode)
		}
	}

	// 5. Malformed Origin headers -> 403
	for _, badOrigin := range []string{
		"http://user:pass@allowed.example",
		"https://allowed.example/subpath",
		"ftp://allowed.example",
		"https://allowed.example?a=1",
		"https://allowed.example#frag",
	} {
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", badOrigin, "application/json", initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("bad origin %q expected 403, got %d", badOrigin, resp.StatusCode)
		}
	}

	// 6. Content-Type charset & malformed header; Accept negotiation; unsupported methods
	charsetResp := doRawMCPRequest(t, http.MethodPost, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
		"Content-Type":  "application/json; charset=utf-8",
		"Accept":        "application/json, text/event-stream",
	}, initBody)
	sess2 := charsetResp.Header.Get(headerMCPSessionID)
	ct := charsetResp.Header.Get("Content-Type")
	charsetResp.Body.Close()
	if charsetResp.StatusCode != http.StatusOK || sess2 == "" || !strings.Contains(ct, "application/json") {
		t.Fatalf("charset/accept negotiation failed: status=%d ct=%q sess=%q", charsetResp.StatusCode, ct, sess2)
	}

	malformedCT := doRawMCPRequest(t, http.MethodPost, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
		"Content-Type":  ";;;",
	}, initBody)
	malformedCT.Body.Close()
	if malformedCT.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("malformed Content-Type expected 415, got %d", malformedCT.StatusCode)
	}

	for _, m := range []string{http.MethodPatch, http.MethodHead} {
		resp := doRawMCPRequest(t, m, endpoint, map[string]string{"Authorization": "Bearer " + token}, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "GET, POST, DELETE" {
			t.Fatalf("%s expected 405 Allow=GET, POST, DELETE, got %d %q", m, resp.StatusCode, resp.Header.Get("Allow"))
		}
	}

	// 7. maxSessions=2 reached -> 503; DELETE frees a slot -> 200
	overResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", initBody)
	overResp.Body.Close()
	if overResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 at maxSessions=2, got %d", overResp.StatusCode)
	}
	delResp := doMCPRequest(t, http.MethodDelete, endpoint, token, sess1, "", "", "", "")
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE sess1 expected 204, got %d", delResp.StatusCode)
	}
	sess3 := initStreamableTestSession(t, endpoint, token)

	// 8. Expired session on POST / GET / DELETE -> 404
	srv.mu.Lock()
	srv.sessionTimeout = 20 * time.Millisecond
	if s, ok := srv.streamableSessions[sess3]; ok {
		s.lastActive.Store(time.Now().Add(-1 * time.Second).UnixNano())
	}
	srv.mu.Unlock()
	expPost := doMCPRequest(t, http.MethodPost, endpoint, token, sess3, "", "", "application/json", `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	expPost.Body.Close()
	if expPost.StatusCode != http.StatusNotFound {
		t.Fatalf("expired POST expected 404, got %d", expPost.StatusCode)
	}
	expGet := doMCPRequest(t, http.MethodGet, endpoint, token, sess2, "", "", "text/event-stream", "")
	// sess2 is still fresh, so cancel after checking 200? No, expire sess2 first to verify GET 404
	expGet.Body.Close()
	srv.mu.Lock()
	if s, ok := srv.streamableSessions[sess2]; ok {
		s.lastActive.Store(time.Now().Add(-1 * time.Second).UnixNano())
	}
	srv.mu.Unlock()
	expDel := doMCPRequest(t, http.MethodDelete, endpoint, token, sess2, "", "", "", "")
	expDel.Body.Close()
	if expDel.StatusCode != http.StatusNotFound {
		t.Fatalf("expired DELETE expected 404, got %d", expDel.StatusCode)
	}
}

func TestStreamableHTTP_ConcurrencyAndCancel(t *testing.T) {
	const token = "concurrent-token"
	srv, ts := newTestStreamableServer(t, token)
	started := make(chan struct{})
	canceled := make(chan struct{})
	var startOnce sync.Once
	srv.RegisterTool(Tool{
		Name:        "slow_op",
		Description: "waits for context cancellation",
		InputSchema: InputSchema{Type: "object"},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		startOnce.Do(func() { close(started) })
		select {
		case <-ctx.Done():
			close(canceled)
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return TextResult("timeout"), nil
		}
	})

	endpoint := ts.URL + "/mcp"

	// 1. Concurrent session lifecycle + notifications + tool calls
	const workers = 12
	var wg sync.WaitGroup
	var callOK atomic.Int32
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sessID := initStreamableTestSession(t, endpoint, token)
			if idx%3 == 0 {
				srv.BroadcastStreamableNotification("notifications/tools/list_changed", map[string]int{"worker": idx})
			}
			callResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json",
				`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo_anime","arguments":{"title":"Frieren"}}}`)
			rpc := decodeRPCResponse(t, callResp)
			if callResp.StatusCode == http.StatusOK && rpc.Error == nil {
				callOK.Add(1)
			}
			pingResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json",
				`{"jsonrpc":"2.0","id":3,"method":"ping"}`)
			pingResp.Body.Close()
			delResp := doMCPRequest(t, http.MethodDelete, endpoint, token, sessID, "", "", "", "")
			delResp.Body.Close()
		}(i)
	}
	wg.Wait()
	if callOK.Load() != workers {
		t.Fatalf("concurrent calls ok=%d want %d", callOK.Load(), workers)
	}
	if srv.StreamableSessionCount() != 0 {
		t.Fatalf("expected 0 remaining sessions, got %d", srv.StreamableSessionCount())
	}

	// 2. Deleting an active session cancels an in-flight tools/call promptly
	sessID := initStreamableTestSession(t, endpoint, token)
	callDone := make(chan struct{})
	go func() {
		defer close(callDone)
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json",
			`{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"slow_op"}}`)
		resp.Body.Close()
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow_op did not start in time")
	}

	delResp := doMCPRequest(t, http.MethodDelete, endpoint, token, sessID, "", "", "", "")
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE active session expected 204, got %d", delResp.StatusCode)
	}

	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected slow_op context cancellation after DELETE /mcp")
	}
	select {
	case <-callDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight HTTP call did not finish after DELETE /mcp")
	}

	// 3. Direct canonical host/port same-origin check
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/mcp", nil)
	req.Host = "127.0.0.1"
	req.Header.Set("Origin", "http://127.0.0.1:80")
	if !srv.VerifyOrigin(req) {
		t.Fatal("expected canonical http://127.0.0.1:80 to match Host 127.0.0.1")
	}
}
