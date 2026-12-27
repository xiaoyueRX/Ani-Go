package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type nonFlushResponseRecorder struct {
	header http.Header
	code   int
	body   strings.Builder
}

func newNonFlushResponseRecorder() *nonFlushResponseRecorder {
	return &nonFlushResponseRecorder{header: make(http.Header), code: http.StatusOK}
}

func (r *nonFlushResponseRecorder) Header() http.Header         { return r.header }
func (r *nonFlushResponseRecorder) WriteHeader(statusCode int)  { r.code = statusCode }
func (r *nonFlushResponseRecorder) Write(p []byte) (int, error) { return r.body.Write(p) }

func initStreamableTestSession(t *testing.T, endpoint, token string) string {
	t.Helper()
	sessID, _ := initStreamableTestSessionWithVersion(t, endpoint, token, "2025-06-18")
	return sessID
}

func initStreamableTestSessionWithVersion(t *testing.T, endpoint, token, protoVersion string) (string, string) {
	t.Helper()
	params := `{}`
	if protoVersion != "" {
		params = fmt.Sprintf(`{"protocolVersion":%q}`, protoVersion)
	}
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":%s}`, params)
	resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("initialize failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	var rpc JSONRPCResponse
	if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil {
		t.Fatalf("decode initialize response failed: %v", err)
	}
	resultMap, ok := rpc.Result.(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected initialize result: %#v", rpc.Result)
	}
	negotiated, _ := resultMap["protocolVersion"].(string)
	sessID := resp.Header.Get(headerMCPSessionID)
	if sessID == "" {
		t.Fatal("missing Mcp-Session-Id header")
	}
	return sessID, negotiated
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

	// 1. Pre-session malformed JSON-RPC payloads -> HTTP 400
	badCases := []struct {
		name     string
		body     string
		wantCode int
		wantID   interface{}
	}{
		{"empty body", "", -32700, nil},
		{"whitespace body", "   \n\t  ", -32700, nil},
		{"broken json", "{bad", -32700, nil},
		{"scalar string", `"hello"`, -32600, nil},
		{"scalar number", `123`, -32600, nil},
		{"scalar bool", `true`, -32600, nil},
		{"json null", `null`, -32600, nil},
		{"trailing garbage", `{"jsonrpc":"2.0","id":1,"method":"ping"} trailing`, -32600, nil},
		{"two concatenated objects", `{"jsonrpc":"2.0","id":1,"method":"ping"}{"jsonrpc":"2.0","id":2,"method":"ping"}`, -32600, nil},
		{"wrong jsonrpc version on initialize", `{"jsonrpc":"1.0","id":11,"method":"initialize","params":{}}`, -32600, float64(11)},
		{"missing jsonrpc version", `{"id":12,"method":"tools/list"}`, -32600, float64(12)},
		{"empty method without session", `{"jsonrpc":"2.0","id":13,"method":""}`, -32600, float64(13)},
		{"whitespace method without session", `{"jsonrpc":"2.0","id":14,"method":"   "}`, -32600, float64(14)},
	}
	for _, tc := range badCases {
		t.Run("pre_session/"+tc.name, func(t *testing.T) {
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
			if tc.wantID != nil && rpc.ID != tc.wantID {
				t.Fatalf("got id=%#v want %#v", rpc.ID, tc.wantID)
			}
		})
	}
	if srv.StreamableSessionCount() != 0 {
		t.Fatalf("expected 0 sessions after invalid envelopes, got %d", srv.StreamableSessionCount())
	}

	// 2. Establish valid session and verify in-session invalid JSON-RPC also returns HTTP 400
	sessID := initStreamableTestSession(t, endpoint, token)
	inSessionBad := []struct {
		name     string
		body     string
		wantCode int
	}{
		{"empty body", "", -32700},
		{"trailing object", `{"jsonrpc":"2.0","id":1,"method":"ping"}{"extra":1}`, -32600},
		{"missing jsonrpc", `{"id":1,"method":"ping"}`, -32600},
		{"wrong jsonrpc version", `{"jsonrpc":"1.0","id":2,"method":"ping"}`, -32600},
		{"whitespace method", `{"jsonrpc":"2.0","id":3,"method":"   "}`, -32600},
	}
	for _, tc := range inSessionBad {
		t.Run("in_session/"+tc.name, func(t *testing.T) {
			resp := doRawMCPRequest(t, http.MethodPost, endpoint, map[string]string{
				"Authorization":  "Bearer " + token,
				"Content-Type":   "application/json",
				"Accept":         "application/json",
				"Mcp-Session-Id": sessID,
			}, tc.body)
			rpc := decodeRPCResponse(t, resp)
			if resp.StatusCode != http.StatusBadRequest || rpc.Error == nil || rpc.Error.Code != tc.wantCode {
				t.Fatalf("in_session %s: status=%d rpc=%+v want 400/%d", tc.name, resp.StatusCode, rpc, tc.wantCode)
			}
		})
	}

	// 3. Unknown method -> HTTP 200 with JSON-RPC -32601 and string ID preserved
	unkResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json", `{"jsonrpc":"2.0","id":"abc","method":"resources/nonexistent"}`)
	unkRPC := decodeRPCResponse(t, unkResp)
	if unkResp.StatusCode != http.StatusOK || unkRPC.Error == nil || unkRPC.Error.Code != -32601 {
		t.Fatalf("unknown method: status=%d rpc=%+v", unkResp.StatusCode, unkRPC)
	}
	if unkRPC.ID != "abc" {
		t.Fatalf("expected string id \"abc\" preserved, got %#v", unkRPC.ID)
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
		{"non-object string params", `{"jsonrpc":"2.0","id":32,"method":"tools/call","params":"oops"}`, -32602, false},
		{"array params", `{"jsonrpc":"2.0","id":33,"method":"tools/call","params":[]}`, -32602, false},
		{"missing tool name", `{"jsonrpc":"2.0","id":34,"method":"tools/call","params":{}}`, -32602, false},
		{"whitespace tool name", `{"jsonrpc":"2.0","id":35,"method":"tools/call","params":{"name":"   "}}`, -32602, false},
		{"unknown tool", `{"jsonrpc":"2.0","id":36,"method":"tools/call","params":{"name":"no_such_tool"}}`, -32602, false},
		{"handler internal error", `{"jsonrpc":"2.0","id":37,"method":"tools/call","params":{"name":"fail_hard"}}`, 0, true},
		{"handler tool error", `{"jsonrpc":"2.0","id":38,"method":"tools/call","params":{"name":"fail_tool"}}`, 0, true},
	}
	for _, tc := range callCases {
		t.Run("tools_call/"+tc.name, func(t *testing.T) {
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

	// 5. initialized & custom notifications -> 202 Accepted with empty body
	for _, notifBody := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/progress","params":{"step":1}}`,
	} {
		notifResp := doMCPRequest(t, http.MethodPost, endpoint, token, sessID, "", "", "application/json", notifBody)
		rawBody, _ := io.ReadAll(notifResp.Body)
		notifResp.Body.Close()
		if notifResp.StatusCode != http.StatusAccepted || len(rawBody) != 0 {
			t.Fatalf("notification %s: status=%d body=%q", notifBody, notifResp.StatusCode, string(rawBody))
		}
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

	// 7. Non-flusher ResponseWriter on GET /mcp and SSE-only POST /mcp -> 500
	getReq := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getReq.Header.Set("Accept", "text/event-stream")
	getReq.Header.Set(headerMCPSessionID, sessID)
	getRec := newNonFlushResponseRecorder()
	srv.HandleStreamableHTTP(getRec, getReq)
	if getRec.code != http.StatusInternalServerError {
		t.Fatalf("non-flusher GET /mcp expected 500, got %d", getRec.code)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":10,"method":"ping"}`))
	postReq.Header.Set("Authorization", "Bearer "+token)
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("Accept", "text/event-stream")
	postReq.Header.Set(headerMCPSessionID, sessID)
	postRec := newNonFlushResponseRecorder()
	srv.HandleStreamableHTTP(postRec, postReq)
	if postRec.code != http.StatusInternalServerError {
		t.Fatalf("non-flusher SSE POST /mcp expected 500, got %d", postRec.code)
	}

	// 8. Protocol version negotiation (all supported versions + unsupported fallback)
	for _, tc := range []struct {
		reqVer  string
		wantVer string
	}{
		{"2025-11-25", "2025-11-25"},
		{"2025-06-18", "2025-06-18"},
		{"2025-03-26", "2025-03-26"},
		{"2024-11-05", "2024-11-05"},
		{"2099-01-01", StreamableHTTPDefaultProtocolVersion},
	} {
		sid, gotBodyVer := initStreamableTestSessionWithVersion(t, endpoint, token, tc.reqVer)
		if gotBodyVer != tc.wantVer {
			t.Fatalf("reqVer=%s: body protocolVersion=%q want=%q", tc.reqVer, gotBodyVer, tc.wantVer)
		}
		del := doMCPRequest(t, http.MethodDelete, endpoint, token, sid, tc.wantVer, "", "", "")
		del.Body.Close()
		if del.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE session %s expected 204, got %d", tc.reqVer, del.StatusCode)
		}
	}
}

func TestStreamableHTTP_SessionAndAuthBoundaries(t *testing.T) {
	const token = "auth-boundary-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.SetAllowedOrigins([]string{"https://allowed.example:443"})
	srv.maxSessions = 2
	endpoint := ts.URL + "/mcp"
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`

	// 1. Missing/malformed Authorization headers -> 401 + WWW-Authenticate on POST, GET, DELETE
	for _, authHeader := range []string{
		"",
		"Basic dXNlcjpwYXNz",
		"Bearer",
		"Bearer   ",
		"Bearer tok1 tok2",
		"Token " + token,
	} {
		for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
			headers := map[string]string{"Accept": "application/json, text/event-stream"}
			if authHeader != "" {
				headers["Authorization"] = authHeader
			}
			body := ""
			if method == http.MethodPost {
				headers["Content-Type"] = "application/json"
				body = initBody
			}
			resp := doRawMCPRequest(t, method, endpoint, headers, body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" {
				t.Fatalf("%s auth=%q expected 401+WWW-Authenticate, got %d %q", method, authHeader, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
			}
		}
	}

	// 2. Unconfigured empty server token fails closed on POST, GET, DELETE
	_, emptyTS := newTestStreamableServer(t, "")
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		resp := doRawMCPRequest(t, method, emptyTS.URL+"/mcp", map[string]string{
			"Authorization": "Bearer any-token",
			"Accept":        "text/event-stream",
			"Content-Type":  "application/json",
		}, initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("empty server token %s expected 401, got %d", method, resp.StatusCode)
		}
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

	// 4. Lowercase bearer scheme + mixed-case Content-Type with charset accepted
	lowerResp := doRawMCPRequest(t, http.MethodPost, endpoint, map[string]string{
		"Authorization": "bearer " + token,
		"Content-Type":  "Application/JSON; charset=utf-8",
		"Accept":        "application/json, text/event-stream",
	}, initBody)
	sess2 := lowerResp.Header.Get(headerMCPSessionID)
	ct := lowerResp.Header.Get("Content-Type")
	lowerResp.Body.Close()
	if lowerResp.StatusCode != http.StatusOK || sess2 == "" || !strings.Contains(ct, "application/json") {
		t.Fatalf("lowercase bearer/charset/accept failed: status=%d ct=%q sess=%q", lowerResp.StatusCode, ct, sess2)
	}

	// 5. Missing / whitespace / unknown session IDs on POST (non-init), GET, DELETE
	missPost := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	missPost.Body.Close()
	if missPost.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST non-init missing session expected 400, got %d", missPost.StatusCode)
	}
	unkPost := doMCPRequest(t, http.MethodPost, endpoint, token, "nonexistent-session-id", "", "", "application/json", `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	unkPost.Body.Close()
	if unkPost.StatusCode != http.StatusNotFound {
		t.Fatalf("POST non-init unknown session expected 404, got %d", unkPost.StatusCode)
	}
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

	// 6. Invalid MCP-Protocol-Version header on GET and DELETE -> 400
	badGetVer := doMCPRequest(t, http.MethodGet, endpoint, token, sess2, "1999-12-31", "", "text/event-stream", "")
	badGetVer.Body.Close()
	if badGetVer.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET invalid protocol header expected 400, got %d", badGetVer.StatusCode)
	}
	badDelVer := doMCPRequest(t, http.MethodDelete, endpoint, token, sess2, "1999-12-31", "", "", "")
	badDelVer.Body.Close()
	if badDelVer.StatusCode != http.StatusBadRequest {
		t.Fatalf("DELETE invalid protocol header expected 400, got %d", badDelVer.StatusCode)
	}

	// 7. Normalized default-port whitelist match + malformed Origins -> 403 + direct VerifyOrigin checks
	srv.maxSessions = 10
	wlResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "https://allowed.example", "application/json", initBody)
	wlSess := wlResp.Header.Get(headerMCPSessionID)
	wlResp.Body.Close()
	if wlResp.StatusCode != http.StatusOK || wlSess == "" {
		t.Fatalf("normalized https:443 whitelist expected 200, got %d", wlResp.StatusCode)
	}
	delWL := doMCPRequest(t, http.MethodDelete, endpoint, token, wlSess, "", "", "", "")
	delWL.Body.Close()

	for _, badOrigin := range []string{
		"http://user:pass@allowed.example",
		"https://allowed.example/subpath",
		"ftp://allowed.example",
		"https://allowed.example?a=1",
		"https://allowed.example#frag",
		"not-a-url",
	} {
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", badOrigin, "application/json", initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("bad origin %q expected 403, got %d", badOrigin, resp.StatusCode)
		}
	}

	canonReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/mcp", nil)
	canonReq.Host = "127.0.0.1"
	canonReq.Header.Set("Origin", "http://127.0.0.1:80")
	if !srv.VerifyOrigin(canonReq) {
		t.Fatal("expected canonical http://127.0.0.1:80 to match Host 127.0.0.1")
	}
	fwdReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	fwdReq.Host = "proxy.example:443"
	fwdReq.Header.Set("X-Forwarded-Proto", "https, http")
	fwdReq.Header.Set("Origin", "https://proxy.example")
	if !srv.VerifyOrigin(fwdReq) {
		t.Fatal("expected X-Forwarded-Proto https default port same-origin to pass")
	}
	v6Req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	v6Req.Host = "[::1]:8080"
	v6Req.Header.Set("Origin", "http://[::1]:8080")
	if !srv.VerifyOrigin(v6Req) {
		t.Fatal("expected IPv6 same-origin to pass")
	}

	// 8. Accept q=0 negotiation
	sseOnlyResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json;q=0, text/event-stream;q=1", initBody)
	sseOnlySess := sseOnlyResp.Header.Get(headerMCPSessionID)
	sseOnlyCT := sseOnlyResp.Header.Get("Content-Type")
	rawSSE, _ := io.ReadAll(sseOnlyResp.Body)
	sseOnlyResp.Body.Close()
	if sseOnlyResp.StatusCode != http.StatusOK || !strings.HasPrefix(sseOnlyCT, "text/event-stream") {
		t.Fatalf("Accept json;q=0,sse;q=1 expected 200 text/event-stream, got %d %q body=%s", sseOnlyResp.StatusCode, sseOnlyCT, rawSSE)
	}
	if sseOnlySess != "" {
		d := doMCPRequest(t, http.MethodDelete, endpoint, token, sseOnlySess, "", "", "", "")
		d.Body.Close()
	}
	for _, accept := range []string{"*/*;q=0", "text/event-stream;q=0, application/json;q=0"} {
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", accept, initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotAcceptable {
			t.Fatalf("Accept=%q expected 406, got %d", accept, resp.StatusCode)
		}
	}

	// 9. Non-application/json and malformed Content-Type -> 415; unsupported methods -> 405
	for _, badCT := range []string{"text/json", "application/xml", ";;;", "invalid/;;"} {
		resp := doRawMCPRequest(t, http.MethodPost, endpoint, map[string]string{
			"Authorization": "Bearer " + token,
			"Content-Type":  badCT,
		}, initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type=%q expected 415, got %d", badCT, resp.StatusCode)
		}
	}
	for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodHead} {
		resp := doRawMCPRequest(t, m, endpoint, map[string]string{"Authorization": "Bearer " + token}, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "GET, POST, DELETE" {
			t.Fatalf("%s expected 405 Allow=GET, POST, DELETE, got %d %q", m, resp.StatusCode, resp.Header.Get("Allow"))
		}
	}

	// 10. maxSessions=2 cap -> 503; double DELETE -> 204 then 404; slot released -> 200
	srv.maxSessions = 2
	overResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", initBody)
	overResp.Body.Close()
	if overResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 at maxSessions=2, got %d", overResp.StatusCode)
	}
	del1 := doMCPRequest(t, http.MethodDelete, endpoint, token, sess1, "", "", "", "")
	del1.Body.Close()
	if del1.StatusCode != http.StatusNoContent {
		t.Fatalf("first DELETE sess1 expected 204, got %d", del1.StatusCode)
	}
	del2 := doMCPRequest(t, http.MethodDelete, endpoint, token, sess1, "", "", "", "")
	del2.Body.Close()
	if del2.StatusCode != http.StatusNotFound {
		t.Fatalf("second DELETE sess1 expected 404, got %d", del2.StatusCode)
	}
	sess3 := initStreamableTestSession(t, endpoint, token)

	// 11. Expired session on POST, GET, DELETE -> 404
	srv.mu.Lock()
	srv.sessionTimeout = 20 * time.Millisecond
	if s, ok := srv.streamableSessions[sess3]; ok {
		s.lastActive.Store(time.Now().Add(-1 * time.Second).UnixNano())
	}
	if s, ok := srv.streamableSessions[sess2]; ok {
		s.lastActive.Store(time.Now().Add(-1 * time.Second).UnixNano())
	}
	srv.mu.Unlock()
	expPost := doMCPRequest(t, http.MethodPost, endpoint, token, sess3, "", "", "application/json", `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	expPost.Body.Close()
	if expPost.StatusCode != http.StatusNotFound {
		t.Fatalf("expired POST expected 404, got %d", expPost.StatusCode)
	}
	expGet := doMCPRequest(t, http.MethodGet, endpoint, token, sess2, "", "", "text/event-stream", "")
	expGet.Body.Close()
	if expGet.StatusCode != http.StatusNotFound {
		t.Fatalf("expired GET expected 404, got %d", expGet.StatusCode)
	}
	expDel := doMCPRequest(t, http.MethodDelete, endpoint, token, sess2, "", "", "", "")
	expDel.Body.Close()
	if expDel.StatusCode != http.StatusNotFound {
		t.Fatalf("expired DELETE expected 404, got %d", expDel.StatusCode)
	}
}

func TestStreamableHTTP_ConcurrencyAndCancel(t *testing.T) {
	const token = "concurrent-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.maxSessions = 5

	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	srv.RegisterTool(Tool{
		Name:        "slow_op",
		Description: "waits for context cancellation",
		InputSchema: InputSchema{Type: "object"},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-ctx.Done():
			select {
			case canceled <- struct{}{}:
			default:
			}
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return TextResult("timeout"), nil
		}
	})

	endpoint := ts.URL + "/mcp"

	// 1. Burst initialize respects maxSessions=5
	var okCount, rejectCount atomic.Int32
	var initMu sync.Mutex
	var created []string
	var burstWG sync.WaitGroup
	for i := 0; i < 12; i++ {
		burstWG.Add(1)
		go func() {
			defer burstWG.Done()
			resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
			defer resp.Body.Close()
			switch resp.StatusCode {
			case http.StatusOK:
				okCount.Add(1)
				initMu.Lock()
				created = append(created, resp.Header.Get(headerMCPSessionID))
				initMu.Unlock()
			case http.StatusServiceUnavailable:
				rejectCount.Add(1)
			default:
				t.Errorf("unexpected burst initialize status: %d", resp.StatusCode)
			}
		}()
	}
	burstWG.Wait()
	if okCount.Load() != 5 || rejectCount.Load() != 7 {
		t.Fatalf("burst maxSessions=5 expected 5 ok / 7 503, got %d ok / %d 503", okCount.Load(), rejectCount.Load())
	}

	// 2. Concurrent SSE listener + POST calls + broadcast + eviction + tool register/unregister
	sid := created[0]
	streamCtx, streamCancel := context.WithCancel(context.Background())
	defer streamCancel()
	getReq, _ := http.NewRequestWithContext(streamCtx, http.MethodGet, endpoint, nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getReq.Header.Set("Accept", "text/event-stream")
	getReq.Header.Set(headerMCPSessionID, sid)
	streamResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatalf("open stream failed: %v", err)
	}
	streamDone := make(chan struct{})
	go func() {
		defer close(streamDone)
		defer streamResp.Body.Close()
		scanner := bufio.NewScanner(streamResp.Body)
		for scanner.Scan() {
			_ = scanner.Text()
		}
	}()

	var opsWG sync.WaitGroup
	for i := 0; i < 8; i++ {
		idx := i
		opsWG.Add(1)
		go func() {
			defer opsWG.Done()
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"echo_anime","arguments":{"title":"t-%d"}}}`, idx, idx)
			resp := doMCPRequest(t, http.MethodPost, endpoint, token, sid, "", "", "application/json", body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("concurrent tools/call status=%d", resp.StatusCode)
			}
		}()
	}
	opsWG.Add(2)
	go func() {
		defer opsWG.Done()
		for i := 0; i < 5; i++ {
			srv.BroadcastStreamableNotification("notifications/ping", map[string]int{"i": i})
			srv.EvictStaleSessions()
		}
	}()
	go func() {
		defer opsWG.Done()
		for i := 0; i < 3; i++ {
			name := fmt.Sprintf("temp_tool_%d", i)
			srv.RegisterTool(Tool{Name: name, InputSchema: InputSchema{Type: "object"}}, func(context.Context, map[string]interface{}) (*ToolCallResult, error) {
				return TextResult("ok"), nil
			})
			srv.UnregisterTool(name)
		}
	}()
	opsWG.Wait()
	streamCancel()
	<-streamDone

	// 3. Deleting an active session cancels an in-flight tools/call promptly
	callDone := make(chan struct{})
	go func() {
		defer close(callDone)
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, sid, "", "", "application/json",
			`{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"slow_op"}}`)
		resp.Body.Close()
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow_op did not start in time")
	}
	delResp := doMCPRequest(t, http.MethodDelete, endpoint, token, sid, "", "", "", "")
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
	for _, id := range created[1:] {
		d := doMCPRequest(t, http.MethodDelete, endpoint, token, id, "", "", "", "")
		d.Body.Close()
	}

	// 4. Concurrent session lifecycle + notifications + tool calls leave 0 remaining sessions
	srv.maxSessions = 64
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
			d := doMCPRequest(t, http.MethodDelete, endpoint, token, sessID, "", "", "", "")
			d.Body.Close()
		}(i)
	}
	wg.Wait()
	if callOK.Load() != workers {
		t.Fatalf("concurrent calls ok=%d want %d", callOK.Load(), workers)
	}
	if srv.StreamableSessionCount() != 0 {
		t.Fatalf("expected 0 remaining sessions, got %d", srv.StreamableSessionCount())
	}
}
