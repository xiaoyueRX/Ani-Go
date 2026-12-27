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

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"gorm.io/gorm"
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

func doIntegrationMCPRequest(t *testing.T, method, url string, headers map[string]string, body string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request failed: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http %s %s failed: %v", method, url, err)
	}
	return resp
}

func initTestSession(t *testing.T, endpoint, token, protoVersion string) (string, string) {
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
		t.Fatalf("initialize failed: status=%d body=%s", resp.StatusCode, raw)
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
	sid := resp.Header.Get(headerMCPSessionID)
	if sid == "" {
		t.Fatal("missing Mcp-Session-Id header")
	}
	return sid, negotiated
}

func TestStreamableHTTP_AuthHeaderAndTokenEdges(t *testing.T) {
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`

	// Empty configured token must fail closed on POST, GET, DELETE
	_, emptyTS := newTestStreamableServer(t, "")
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		resp := doIntegrationMCPRequest(t, method, emptyTS.URL+"/mcp", map[string]string{
			"Authorization": "Bearer any-token",
			"Accept":        "text/event-stream",
			"Content-Type":  "application/json",
		}, initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("empty configured token %s expected 401, got %d", method, resp.StatusCode)
		}
	}

	const token = "edge-auth-token"
	_, ts := newTestStreamableServer(t, token)
	endpoint := ts.URL + "/mcp"

	invalidAuthHeaders := []string{
		"",
		"Basic dXNlcjpwYXNz",
		"Bearer",
		"Bearer   ",
		"Bearer " + token + " extra",
		"Token " + token,
	}
	for _, authVal := range invalidAuthHeaders {
		headers := map[string]string{
			"Content-Type": "application/json",
			"Accept":       "application/json",
		}
		if authVal != "" {
			headers["Authorization"] = authVal
		}
		resp := doIntegrationMCPRequest(t, http.MethodPost, endpoint, headers, initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("Authorization=%q expected 401, got %d", authVal, resp.StatusCode)
		}
		if resp.Header.Get("WWW-Authenticate") == "" {
			t.Fatalf("Authorization=%q missing WWW-Authenticate", authVal)
		}
	}

	// Wrong query token rejected; valid query token allowed (legacy fallback)
	qWrong := doIntegrationMCPRequest(t, http.MethodPost, endpoint+"?token=wrong", map[string]string{
		"Content-Type": "application/json",
	}, initBody)
	qWrong.Body.Close()
	if qWrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong query token expected 401, got %d", qWrong.StatusCode)
	}

	qOk := doIntegrationMCPRequest(t, http.MethodPost, endpoint+"?token="+token, map[string]string{
		"Content-Type": "application/json",
	}, initBody)
	qOk.Body.Close()
	if qOk.StatusCode != http.StatusOK {
		t.Fatalf("valid query token expected 200, got %d", qOk.StatusCode)
	}

	// Lowercase bearer scheme and Content-Type with charset accepted
	lowerResp := doIntegrationMCPRequest(t, http.MethodPost, endpoint, map[string]string{
		"Authorization": "bearer " + token,
		"Content-Type":  "Application/JSON; charset=utf-8",
		"Accept":        "application/json",
	}, initBody)
	lowerResp.Body.Close()
	if lowerResp.StatusCode != http.StatusOK {
		t.Fatalf("lowercase bearer + charset content-type expected 200, got %d", lowerResp.StatusCode)
	}

	// Non-application/json and malformed Content-Type rejected with 415
	for _, ct := range []string{"text/json", "application/xml", "invalid/;;"} {
		resp := doIntegrationMCPRequest(t, http.MethodPost, endpoint, map[string]string{
			"Authorization": "Bearer " + token,
			"Content-Type":  ct,
		}, initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type=%q expected 415, got %d", ct, resp.StatusCode)
		}
	}
}

func TestStreamableHTTP_OriginAndAcceptBoundaries(t *testing.T) {
	const token = "origin-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.SetAllowedOrigins([]string{"https://allowed.example:443"})
	endpoint := ts.URL + "/mcp"
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`

	// Normalized default port whitelist match
	wlResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "https://allowed.example", "application/json", initBody)
	wlResp.Body.Close()
	if wlResp.StatusCode != http.StatusOK {
		t.Fatalf("normalized https:443 whitelist expected 200, got %d", wlResp.StatusCode)
	}

	// Disallowed / malformed Origin forms
	badOrigins := []string{
		"ftp://allowed.example",
		"https://user:pass@allowed.example",
		"https://allowed.example/path",
		"https://allowed.example?q=1",
		"https://allowed.example#frag",
		"not-a-url",
	}
	for _, origin := range badOrigins {
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", origin, "application/json", initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("origin %q expected 403, got %d", origin, resp.StatusCode)
		}
	}

	// Direct VerifyOrigin edge cases: X-Forwarded-Proto default port & IPv6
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

	// Accept q=0 must exclude disallowed media type
	sseOnlyResp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json;q=0, text/event-stream;q=1", initBody)
	defer sseOnlyResp.Body.Close()
	if sseOnlyResp.StatusCode != http.StatusOK || !strings.HasPrefix(sseOnlyResp.Header.Get("Content-Type"), "text/event-stream") {
		raw, _ := io.ReadAll(sseOnlyResp.Body)
		t.Fatalf("Accept json;q=0,sse;q=1 expected 200 text/event-stream, got %d %q body=%s", sseOnlyResp.StatusCode, sseOnlyResp.Header.Get("Content-Type"), raw)
	}

	for _, accept := range []string{"*/*;q=0", "text/event-stream;q=0, application/json;q=0"} {
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", accept, initBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotAcceptable {
			t.Fatalf("Accept=%q expected 406, got %d", accept, resp.StatusCode)
		}
	}

	// Unsupported HTTP methods -> 405 with Allow header
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodHead} {
		resp := doMCPRequest(t, method, endpoint, token, "", "", "", "application/json", "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("method %s expected 405, got %d", method, resp.StatusCode)
		}
		if allow := resp.Header.Get("Allow"); allow != "GET, POST, DELETE" {
			t.Fatalf("method %s unexpected Allow=%q", method, allow)
		}
	}
}

func TestStreamableHTTP_SessionAndProtocolBoundaries(t *testing.T) {
	const token = "session-token"
	srv, ts := newTestStreamableServer(t, token)
	endpoint := ts.URL + "/mcp"

	// All supported protocol versions + unsupported fallback
	for _, ver := range []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"} {
		sid, negotiated := initTestSession(t, endpoint, token, ver)
		if negotiated != ver {
			t.Fatalf("expected negotiated protocol %q, got %q", ver, negotiated)
		}
		del := doMCPRequest(t, http.MethodDelete, endpoint, token, sid, ver, "", "", "")
		del.Body.Close()
		if del.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE session %s expected 204, got %d", ver, del.StatusCode)
		}
	}

	sidFallback, fallbackVer := initTestSession(t, endpoint, token, "2099-01-01")
	if fallbackVer != StreamableHTTPDefaultProtocolVersion {
		t.Fatalf("unsupported protocol expected fallback %q, got %q", StreamableHTTPDefaultProtocolVersion, fallbackVer)
	}

	// Invalid MCP-Protocol-Version header on GET and DELETE -> 400
	badGetVer := doMCPRequest(t, http.MethodGet, endpoint, token, sidFallback, "1999-12-31", "", "text/event-stream", "")
	badGetVer.Body.Close()
	if badGetVer.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET invalid protocol header expected 400, got %d", badGetVer.StatusCode)
	}
	badDelVer := doMCPRequest(t, http.MethodDelete, endpoint, token, sidFallback, "1999-12-31", "", "", "")
	badDelVer.Body.Close()
	if badDelVer.StatusCode != http.StatusBadRequest {
		t.Fatalf("DELETE invalid protocol header expected 400, got %d", badDelVer.StatusCode)
	}

	// Missing / unknown Mcp-Session-Id on GET and DELETE
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		miss := doMCPRequest(t, method, endpoint, token, "", "", "", "text/event-stream", "")
		miss.Body.Close()
		if miss.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s missing session expected 400, got %d", method, miss.StatusCode)
		}
		unknown := doMCPRequest(t, method, endpoint, token, "nonexistent-session", "", "", "text/event-stream", "")
		unknown.Body.Close()
		if unknown.StatusCode != http.StatusNotFound {
			t.Fatalf("%s unknown session expected 404, got %d", method, unknown.StatusCode)
		}
	}

	// Double DELETE -> 204 then 404
	del1 := doMCPRequest(t, http.MethodDelete, endpoint, token, sidFallback, "", "", "", "")
	del1.Body.Close()
	if del1.StatusCode != http.StatusNoContent {
		t.Fatalf("first DELETE expected 204, got %d", del1.StatusCode)
	}
	del2 := doMCPRequest(t, http.MethodDelete, endpoint, token, sidFallback, "", "", "", "")
	del2.Body.Close()
	if del2.StatusCode != http.StatusNotFound {
		t.Fatalf("second DELETE expected 404, got %d", del2.StatusCode)
	}

	// maxSessions cap -> 503, then recovers after DELETE
	srv.maxSessions = 2
	s1, _ := initTestSession(t, endpoint, token, "")
	s2, _ := initTestSession(t, endpoint, token, "")
	overCap := doMCPRequest(t, http.MethodPost, endpoint, token, "", "", "", "application/json", `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{}}`)
	overCap.Body.Close()
	if overCap.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("over maxSessions expected 503, got %d", overCap.StatusCode)
	}
	rel := doMCPRequest(t, http.MethodDelete, endpoint, token, s1, "", "", "", "")
	rel.Body.Close()
	if rel.StatusCode != http.StatusNoContent {
		t.Fatalf("release session expected 204, got %d", rel.StatusCode)
	}
	s3, _ := initTestSession(t, endpoint, token, "")
	for _, sid := range []string{s2, s3} {
		d := doMCPRequest(t, http.MethodDelete, endpoint, token, sid, "", "", "", "")
		d.Body.Close()
	}
}

func TestStreamableHTTP_DispatchAndFlusherEdges(t *testing.T) {
	const token = "rpc-edge-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.RegisterTool(Tool{
		Name:        "fail_tool",
		Description: "always returns error",
		InputSchema: InputSchema{Type: "object"},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return nil, errors.New("boom-tool-error")
	})

	endpoint := ts.URL + "/mcp"
	sid, _ := initTestSession(t, endpoint, token, "")

	parseCases := []struct {
		name     string
		body     string
		wantCode int
	}{
		{"empty_body", "", -32700},
		{"whitespace_only", "   \n\t ", -32700},
		{"json_string", `"hello"`, -32600},
		{"json_number", `123`, -32600},
		{"json_bool", `true`, -32600},
		{"json_null", `null`, -32600},
		{"trailing_garbage", `{"jsonrpc":"2.0","id":1,"method":"ping"}{"extra":1}`, -32600},
	}
	for _, tc := range parseCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doIntegrationMCPRequest(t, http.MethodPost, endpoint, map[string]string{
				"Authorization":  "Bearer " + token,
				"Content-Type":   "application/json",
				"Mcp-Session-Id": sid,
			}, tc.body)
			defer resp.Body.Close()
			var rpc JSONRPCResponse
			if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil {
				t.Fatalf("decode failed: %v", err)
			}
			if resp.StatusCode != http.StatusBadRequest || rpc.Error == nil || rpc.Error.Code != tc.wantCode {
				t.Fatalf("%s expected HTTP 400 / code %d, got HTTP %d / %+v", tc.name, tc.wantCode, resp.StatusCode, rpc.Error)
			}
		})
	}

	dispatchCases := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   int
	}{
		{"missing_jsonrpc", `{"id":1,"method":"ping"}`, http.StatusBadRequest, -32600},
		{"wrong_jsonrpc_version", `{"jsonrpc":"1.0","id":2,"method":"ping"}`, http.StatusBadRequest, -32600},
		{"empty_method", `{"jsonrpc":"2.0","id":3,"method":"   "}`, http.StatusBadRequest, -32600},
		{"unknown_method", `{"jsonrpc":"2.0","id":"abc","method":"resources/list"}`, http.StatusOK, -32601},
		{"tool_missing_params", `{"jsonrpc":"2.0","id":4,"method":"tools/call"}`, http.StatusOK, -32602},
		{"tool_null_params", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":null}`, http.StatusOK, -32602},
		{"tool_array_params", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":[]}`, http.StatusOK, -32602},
		{"tool_empty_name", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"  "}}`, http.StatusOK, -32602},
		{"tool_unknown", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"no_such_tool"}}`, http.StatusOK, -32602},
		{"tool_internal_error", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"fail_tool","arguments":{}}}`, http.StatusOK, 0},
	}
	for _, tc := range dispatchCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doMCPRequest(t, http.MethodPost, endpoint, token, sid, "", "", "application/json", tc.body)
			defer resp.Body.Close()
			var rpc JSONRPCResponse
			if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil {
				t.Fatalf("decode failed: %v", err)
			}
			if tc.wantCode == 0 {
				raw, _ := json.Marshal(rpc.Result)
				var tr ToolCallResult
				_ = json.Unmarshal(raw, &tr)
				if resp.StatusCode != tc.wantStatus || rpc.Error != nil || !tr.IsError {
					t.Fatalf("%s expected HTTP %d / tool IsError=true, got HTTP %d err=%+v res=%s", tc.name, tc.wantStatus, resp.StatusCode, rpc.Error, string(raw))
				}
				return
			}
			if resp.StatusCode != tc.wantStatus || rpc.Error == nil || rpc.Error.Code != tc.wantCode {
				t.Fatalf("%s expected HTTP %d / code %d, got HTTP %d / %+v", tc.name, tc.wantStatus, tc.wantCode, resp.StatusCode, rpc.Error)
			}
			if tc.name == "unknown_method" && rpc.ID != "abc" {
				t.Fatalf("expected id \"abc\" preserved, got %#v", rpc.ID)
			}
		})
	}

	// Unknown notification -> 202 Accepted with empty body
	notifResp := doMCPRequest(t, http.MethodPost, endpoint, token, sid, "", "", "application/json", `{"jsonrpc":"2.0","method":"notifications/custom"}`)
	notifBody, _ := io.ReadAll(notifResp.Body)
	notifResp.Body.Close()
	if notifResp.StatusCode != http.StatusAccepted || len(notifBody) != 0 {
		t.Fatalf("notification expected 202 empty body, got %d %q", notifResp.StatusCode, notifBody)
	}

	// Non-flusher writer on GET /mcp and SSE-only POST /mcp -> 500
	getReq := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getReq.Header.Set("Accept", "text/event-stream")
	getReq.Header.Set(headerMCPSessionID, sid)
	getRec := newNonFlushResponseRecorder()
	srv.HandleStreamableHTTP(getRec, getReq)
	if getRec.code != http.StatusInternalServerError {
		t.Fatalf("non-flusher GET /mcp expected 500, got %d", getRec.code)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":10,"method":"ping"}`))
	postReq.Header.Set("Authorization", "Bearer "+token)
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("Accept", "text/event-stream")
	postReq.Header.Set(headerMCPSessionID, sid)
	postRec := newNonFlushResponseRecorder()
	srv.HandleStreamableHTTP(postRec, postReq)
	if postRec.code != http.StatusInternalServerError {
		t.Fatalf("non-flusher SSE POST /mcp expected 500, got %d", postRec.code)
	}
}

func TestStreamableHTTP_ConcurrentLifecycleAndCancel(t *testing.T) {
	const token = "conc-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.maxSessions = 5

	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	srv.RegisterTool(Tool{
		Name:        "slow_tool",
		Description: "waits for ctx cancellation",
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
		case <-time.After(3 * time.Second):
			return TextResult("timeout-not-canceled"), nil
		}
	})

	endpoint := ts.URL + "/mcp"

	// 1. Burst initialize respects maxSessions=5
	var okCount, rejectCount atomic.Int32
	var initMu sync.Mutex
	var created []string
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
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
	wg.Wait()
	if okCount.Load() != 5 || rejectCount.Load() != 7 {
		t.Fatalf("burst maxSessions=5 expected 5 ok / 7 503, got %d ok / %d 503", okCount.Load(), rejectCount.Load())
	}

	// 2. Concurrent SSE listener + POST calls + broadcast + tool register/unregister + eviction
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

	// 3. DELETE cancels in-flight tools/call promptly
	callDone := make(chan struct{})
	go func() {
		defer close(callDone)
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, sid, "", "", "application/json", `{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"slow_tool","arguments":{}}}`)
		resp.Body.Close()
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow_tool did not start")
	}
	delResp := doMCPRequest(t, http.MethodDelete, endpoint, token, sid, "", "", "", "")
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE active session expected 204, got %d", delResp.StatusCode)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight slow_tool ctx was not canceled by DELETE")
	}
	<-callDone

	for _, id := range created[1:] {
		d := doMCPRequest(t, http.MethodDelete, endpoint, token, id, "", "", "", "")
		d.Body.Close()
	}
}

func TestStreamableHTTP_QBHealthToolsViaMockQB(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.Episode{}, &database.DownloadRecord{}, &database.Setting{}); err != nil {
		t.Fatal(err)
	}
	origDB := database.DB
	database.DB = db
	defer func() { database.DB = origDB }()

	var deleteHits atomic.Int64
	freeBytes := int64(2 * 1024 * 1024 * 1024) // 2 GiB -> critical warning
	oldUnix := time.Now().Add(-2 * time.Hour).Unix()
	hOrphan := strings.Repeat("d", 40)

	mockQB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "secret-sid-mcp"})
			w.WriteHeader(http.StatusNoContent)
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.3.1"))
		case "/api/v2/transfer/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connection_status": "connected",
				"dht_nodes":         42,
				"dl_info_speed":     8192,
				"up_info_speed":     2048,
			})
		case "/api/v2/sync/maindata":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"server_state": map[string]any{"free_space_on_disk": freeBytes},
			})
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"hash": hOrphan, "name": "mcp-orphan-ep", "state": "stoppedDL", "progress": 0.1, "category": "ani-go", "added_on": oldUnix},
			})
		case "/api/v2/torrents/delete":
			deleteHits.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockQB.Close()

	qb := downloader.NewQBittorrent(mockQB.URL, "admin", "secret-pass-mcp", "ani-go")
	const token = "mcp-qb-token"
	srv, ts := newTestStreamableServer(t, token)
	srv.RegisterGovernanceTools(GovernanceDeps{Downloader: qb, Version: "0.8.0"})

	endpoint := ts.URL + "/mcp"
	sid, _ := initTestSession(t, endpoint, token, "2025-06-18")

	// notifications/initialized
	nResp := doMCPRequest(t, http.MethodPost, endpoint, token, sid, "2025-06-18", "", "application/json", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	nResp.Body.Close()
	if nResp.StatusCode != http.StatusAccepted {
		t.Fatalf("initialized notification expected 202, got %d", nResp.StatusCode)
	}

	// tools/call qb_health_check
	callTool := func(body string) ToolCallResult {
		t.Helper()
		resp := doMCPRequest(t, http.MethodPost, endpoint, token, sid, "2025-06-18", "", "application/json", body)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("tools/call HTTP status=%d", resp.StatusCode)
		}
		var rpc struct {
			Result ToolCallResult `json:"result"`
			Error  *JSONRPCError  `json:"error"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil {
			t.Fatal(err)
		}
		if rpc.Error != nil {
			t.Fatalf("unexpected RPC error: %+v", rpc.Error)
		}
		return rpc.Result
	}

	healthRes := callTool(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"qb_health_check","arguments":{}}}`)
	if healthRes.IsError || len(healthRes.Content) == 0 {
		t.Fatalf("qb_health_check failed: %+v", healthRes)
	}
	text := healthRes.Content[0].Text
	if !strings.Contains(text, "v5.3.1") || !strings.Contains(text, "DHT: 42") || !strings.Contains(text, "critical") {
		t.Fatalf("unexpected qb_health_check text: %s", text)
	}
	if strings.Contains(text, "secret-pass-mcp") || strings.Contains(text, "secret-sid-mcp") {
		t.Fatalf("qb_health_check leaked credentials: %s", text)
	}

	// Boundary arg validation for qb_orphan_preview
	for _, args := range []string{
		`{"limit":0}`,
		`{"limit":"bad"}`,
		`{"check_local_files":"yes"}`,
	} {
		res := callTool(fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"qb_orphan_preview","arguments":%s}}`, args))
		if !res.IsError {
			t.Fatalf("expected IsError for qb_orphan_preview args=%s, got %+v", args, res)
		}
	}

	// Valid qb_orphan_preview (strictly dry-run)
	previewRes := callTool(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"qb_orphan_preview","arguments":{"limit":10}}}`)
	if previewRes.IsError || !strings.Contains(previewRes.Content[0].Text, "mcp-orphan-ep") {
		t.Fatalf("unexpected qb_orphan_preview result: %+v", previewRes)
	}
	if deleteHits.Load() != 0 {
		t.Fatalf("qb_orphan_preview must never call delete, got %d hits", deleteHits.Load())
	}

	// database.DB == nil returns tool error safely
	database.DB = nil
	noDBRes := callTool(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"qb_orphan_preview","arguments":{}}}`)
	if !noDBRes.IsError {
		t.Fatalf("expected IsError when database.DB is nil, got %+v", noDBRes)
	}
}
