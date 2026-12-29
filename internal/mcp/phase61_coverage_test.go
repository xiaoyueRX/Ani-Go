package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type nonFlusherRecorder struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func newNonFlusherRecorder() *nonFlusherRecorder {
	return &nonFlusherRecorder{header: make(http.Header)}
}

func (r *nonFlusherRecorder) Header() http.Header         { return r.header }
func (r *nonFlusherRecorder) WriteHeader(statusCode int)  { r.code = statusCode }
func (r *nonFlusherRecorder) Write(p []byte) (int, error) { return r.body.Write(p) }

func TestPhase61HasInvalidKeyChars(t *testing.T) {
	valid := []string{
		"MIKAN_DOMAIN",
		"UI_THEME_PACK",
		"ai.model-name",
		"CUSTOM_123",
		"",
	}
	for _, k := range valid {
		if hasInvalidKeyChars(k) {
			t.Fatalf("expected %q to be valid key", k)
		}
	}

	invalid := []string{
		"MIKAN DOMAIN",
		"KEY\tNAME",
		"KEY\nNAME",
		"KEY\rNAME",
		"KEY\x00NAME",
		"KEY\x1bNAME",
		"  LEADING",
		"TRAILING ",
	}
	for _, k := range invalid {
		if !hasInvalidKeyChars(k) {
			t.Fatalf("expected %q to be rejected as invalid key", k)
		}
	}
}

func TestPhase61NormalizeSourceNameAndFilterItemsBySource(t *testing.T) {
	normCases := [][2]string{
		{"  Mikan Project  ", "mikanproject"},
		{"ACG.RIP", "acgrip"},
		{"Anime-Tosho_Feed", "animetoshofeed"},
		{"nyaa.si", "nyaasi"},
		{"   ", ""},
	}
	for _, tc := range normCases {
		if got := normalizeSourceName(tc[0]); got != tc[1] {
			t.Fatalf("normalizeSourceName(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}

	items := []core.TorrentItem{
		{Title: "A", SourceName: "Mikan Project"},
		{Title: "B", SourceName: "ACG.RIP"},
		{Title: "C", SourceName: "Nyaa.si"},
		{Title: "D", SourceName: "   "},
		{Title: "E", SourceName: "Anime-Tosho"},
	}

	// 空过滤词原样返回
	all := filterItemsBySource(items, "   ")
	if len(all) != len(items) {
		t.Fatalf("blank filter should return all %d items, got %d", len(items), len(all))
	}

	// 精确归一化匹配
	acg := filterItemsBySource(items, "acg-rip")
	if len(acg) != 1 || acg[0].Title != "B" {
		t.Fatalf("acg-rip filter mismatch: %+v", acg)
	}

	// 子串包含匹配
	mikan := filterItemsBySource(items, "mikan")
	if len(mikan) != 1 || mikan[0].Title != "A" {
		t.Fatalf("mikan filter mismatch: %+v", mikan)
	}

	// 未知源返回空切片
	none := filterItemsBySource(items, "dmhy")
	if len(none) != 0 {
		t.Fatalf("unknown source should return 0 items, got %d", len(none))
	}
}

func TestPhase61ServerHasToolAndJSONRPCParsing(t *testing.T) {
	srv := NewServer(func() string { return "secret" })
	if srv.HasTool("demo_tool") {
		t.Fatalf("demo_tool should not exist before registration")
	}
	srv.RegisterTool(Tool{Name: "demo_tool", Description: "demo"}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return TextResult("ok"), nil
	})
	if !srv.HasTool("demo_tool") {
		t.Fatalf("demo_tool should exist after registration")
	}
	srv.UnregisterTool("demo_tool")
	if srv.HasTool("demo_tool") {
		t.Fatalf("demo_tool should not exist after unregister")
	}

	// parseJSONRPCRequest 边界测试
	badBodies := [][]byte{
		[]byte(""),
		[]byte("   "),
		[]byte("null"),
		[]byte("[]"),
		[]byte(`{"jsonrpc":"2.0","method":"ping"} {"extra":true}`),
		[]byte(`{"jsonrpc":`),
	}
	for _, b := range badBodies {
		if _, ok := parseJSONRPCRequest(b); ok {
			t.Fatalf("expected parseJSONRPCRequest(%q) to fail", string(b))
		}
	}

	req, ok := parseJSONRPCRequest([]byte(`  {"jsonrpc":"2.0","id":7,"method":"ping"}  `))
	if !ok || req.Method != "ping" || req.JSONRPC != "2.0" {
		t.Fatalf("expected valid parseJSONRPCRequest, got ok=%v req=%+v", ok, req)
	}
}

func TestPhase61ServerDispatchAndProcessJSONRPC(t *testing.T) {
	srv := NewServer(func() string { return "secret" })
	srv.version = ""
	srv.RegisterTool(Tool{Name: "echo", Description: "echo"}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return TextResult("hello"), nil
	})
	srv.RegisterTool(Tool{Name: "panic_tool", Description: "panic"}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		panic("boom")
	})

	ctx := context.Background()

	// 1. jsonrpc 版本非法
	resp, should := srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "1.0", ID: 1, Method: "ping"}, "")
	if !should || resp == nil || resp.Error == nil || resp.Error.Code != -32600 {
		t.Fatalf("expected -32600 for invalid jsonrpc version, got %+v", resp)
	}

	// 2. 空 method
	resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 2, Method: "   "}, "")
	if !should || resp.Error == nil || resp.Error.Code != -32600 {
		t.Fatalf("expected -32600 for empty method, got %+v", resp)
	}

	// 3. 通知消息不返回响应
	resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", Method: "notifications/initialized"}, "")
	if should || resp != nil {
		t.Fatalf("notifications should not respond, got should=%v resp=%+v", should, resp)
	}

	// 4. initialize 默认版本兜底
	resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 3, Method: "initialize"}, "")
	if !should || resp == nil || resp.Error != nil {
		t.Fatalf("initialize failed: %+v", resp)
	}
	initMap, _ := resp.Result.(map[string]interface{})
	if initMap["protocolVersion"] != LegacySSEProtocolVersion {
		t.Fatalf("expected fallback protocolVersion %s, got %v", LegacySSEProtocolVersion, initMap["protocolVersion"])
	}

	// 5. ping & tools/list
	resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 4, Method: "ping"}, StreamableHTTPDefaultProtocolVersion)
	if !should || resp.Error != nil {
		t.Fatalf("ping failed: %+v", resp)
	}
	resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 5, Method: "tools/list"}, StreamableHTTPDefaultProtocolVersion)
	if !should || resp.Error != nil {
		t.Fatalf("tools/list failed: %+v", resp)
	}

	// 6. tools/call 各类错误与成功分支
	callErrCases := []struct {
		name   string
		params json.RawMessage
		want   int
	}{
		{"empty_params", nil, -32602},
		{"null_params", json.RawMessage("null"), -32602},
		{"bad_json", json.RawMessage("{bad"), -32602},
		{"empty_name", json.RawMessage(`{"name":"  "}`), -32602},
		{"unknown_tool", json.RawMessage(`{"name":"no_such_tool"}`), -32602},
	}
	for _, tc := range callErrCases {
		resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: tc.name, Method: "tools/call", Params: tc.params}, "")
		if !should || resp.Error == nil || resp.Error.Code != tc.want {
			t.Fatalf("%s: got resp=%+v, want error code %d", tc.name, resp, tc.want)
		}
	}

	resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 6, Method: "tools/call", Params: json.RawMessage(`{"name":"echo","arguments":{}}`)}, "")
	if !should || resp.Error != nil {
		t.Fatalf("echo tools/call failed: %+v", resp)
	}

	// 7. 未知 method
	resp, should = srv.dispatchJSONRPC(ctx, JSONRPCRequest{JSONRPC: "2.0", ID: 7, Method: "unknown/method"}, "")
	if !should || resp.Error == nil || resp.Error.Code != -32601 {
		t.Fatalf("expected -32601 for unknown method, got %+v", resp)
	}

	// 8. processJSONRPC 投递到 SSE 会话通道、通知忽略与已取消上下文
	sess := &sseSession{id: "sse-1", msgChan: make(chan string, 2), done: make(chan struct{})}
	sess.touch()
	if sess.lastActiveTime().IsZero() {
		t.Fatalf("sseSession.lastActiveTime should not be zero")
	}

	srv.processJSONRPC(ctx, sess, JSONRPCRequest{JSONRPC: "2.0", ID: 10, Method: "ping"})
	select {
	case msg := <-sess.msgChan:
		if !strings.Contains(msg, `"id":10`) {
			t.Fatalf("unexpected sse payload: %s", msg)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for processJSONRPC payload")
	}

	// 通知类消息不写入 msgChan
	srv.processJSONRPC(ctx, sess, JSONRPCRequest{JSONRPC: "2.0", Method: "notifications/progress"})
	if len(sess.msgChan) != 0 {
		t.Fatalf("notification should not enqueue sse message")
	}

	// 已关闭会话直接退出，不阻塞
	fullSess := &sseSession{id: "sse-closed", msgChan: make(chan string), done: make(chan struct{})}
	fullSess.close()
	srv.processJSONRPC(ctx, fullSess, JSONRPCRequest{JSONRPC: "2.0", ID: 11, Method: "ping"})

	// 已取消 ctx 直接退出，不阻塞
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	unbufSess := &sseSession{id: "sse-cancel", msgChan: make(chan string), done: make(chan struct{})}
	srv.processJSONRPC(cancelCtx, unbufSess, JSONRPCRequest{JSONRPC: "2.0", ID: 12, Method: "ping"})
}

func TestPhase61SessionEvictionAndCloseLocked(t *testing.T) {
	srv := NewServer(func() string { return "tok" })
	srv.sessionTimeout = 50 * time.Millisecond

	now := time.Now()
	staleSSE := &sseSession{id: "sse-stale", msgChan: make(chan string, 1), done: make(chan struct{})}
	staleSSE.lastActive.Store(now.Add(-2 * time.Second).UnixNano())
	freshSSE := &sseSession{id: "sse-fresh", msgChan: make(chan string, 1), done: make(chan struct{})}
	freshSSE.lastActive.Store(now.UnixNano())

	staleStream := newStreamableSession("st-stale", StreamableHTTPDefaultProtocolVersion)
	staleStream.lastActive.Store(now.Add(-2 * time.Second).UnixNano())
	freshStream := newStreamableSession("st-fresh", StreamableHTTPDefaultProtocolVersion)
	freshStream.lastActive.Store(now.UnixNano())

	if staleStream.lastActiveTime().After(now) {
		t.Fatalf("streamableSession.lastActiveTime unexpected")
	}

	srv.mu.Lock()
	srv.sessions[staleSSE.id] = staleSSE
	srv.sessions[freshSSE.id] = freshSSE
	srv.streamableSessions[staleStream.id] = staleStream
	srv.streamableSessions[freshStream.id] = freshStream

	evSSE := srv.evictStaleSessionsLocked(now)
	evStream := srv.evictStaleStreamableSessionsLocked(now)
	srv.mu.Unlock()

	if evSSE != 1 || evStream != 1 {
		t.Fatalf("expected 1 evicted SSE and 1 evicted streamable, got %d, %d", evSSE, evStream)
	}
	if !staleSSE.isClosed() || freshSSE.isClosed() {
		t.Fatalf("SSE eviction state mismatch")
	}
	if !staleStream.isClosed() || freshStream.isClosed() {
		t.Fatalf("Streamable eviction state mismatch")
	}

	// lookupActiveStreamableSession: 活跃命中、超时自动淘汰、已关闭返回 false
	if got, ok := srv.lookupActiveStreamableSession("st-fresh"); !ok || got != freshStream {
		t.Fatalf("expected active streamable session lookup hit")
	}
	freshStream.lastActive.Store(now.Add(-3 * time.Second).UnixNano())
	if _, ok := srv.lookupActiveStreamableSession("st-fresh"); ok {
		t.Fatalf("expected expired streamable session to be evicted on lookup")
	}

	closedStream := newStreamableSession("st-closed", StreamableHTTPDefaultProtocolVersion)
	closedStream.close()
	srv.mu.Lock()
	srv.streamableSessions[closedStream.id] = closedStream
	srv.mu.Unlock()
	if _, ok := srv.lookupActiveStreamableSession("st-closed"); ok {
		t.Fatalf("expected closed streamable session lookup to return false")
	}

	// closeStreamableSessionsLocked 清理剩余会话
	s2 := newStreamableSession("st-rem", StreamableHTTPDefaultProtocolVersion)
	srv.mu.Lock()
	srv.streamableSessions[s2.id] = s2
	srv.closeStreamableSessionsLocked()
	remaining := len(srv.streamableSessions)
	srv.mu.Unlock()
	if remaining != 0 || !s2.isClosed() {
		t.Fatalf("closeStreamableSessionsLocked did not close/clear all sessions")
	}

	// sessionTimeout <= 0 时不淘汰
	srv.sessionTimeout = 0
	srv.mu.Lock()
	if n := srv.evictStaleSessionsLocked(now); n != 0 {
		t.Fatalf("expected 0 when sessionTimeout<=0, got %d", n)
	}
	if n := srv.evictStaleStreamableSessionsLocked(now); n != 0 {
		t.Fatalf("expected 0 when sessionTimeout<=0, got %d", n)
	}
	srv.mu.Unlock()
}

func TestPhase61StreamableAcceptParseAndWriteHelpers(t *testing.T) {
	acceptCases := []struct {
		header    string
		wantsJSON bool
		wantsSSE  bool
		ok        bool
	}{
		{"", true, false, true},
		{"application/json", true, false, true},
		{"text/event-stream", false, true, true},
		{"application/json, text/event-stream", true, true, true},
		{"*/*", true, false, true},
		{"application/*", true, false, true},
		{"text/*", false, true, true},
		{"application/json;q=0, text/event-stream;q=0.8", false, true, true},
		{"application/json;q=0, text/event-stream;q=0", false, false, false},
		{"text/html, image/png", false, false, false},
		{" , ; , ", false, false, false},
	}
	for _, tc := range acceptCases {
		wj, ws, ok := negotiateStreamableAccept(tc.header)
		if wj != tc.wantsJSON || ws != tc.wantsSSE || ok != tc.ok {
			t.Fatalf("negotiateStreamableAccept(%q) = (%v,%v,%v), want (%v,%v,%v)", tc.header, wj, ws, ok, tc.wantsJSON, tc.wantsSSE, tc.ok)
		}
	}

	// parseStreamableJSONRPC 覆盖空体、非对象合法 JSON、语法错误、尾部多余数据、合法对象
	parseCases := []struct {
		body     string
		wantCode int
	}{
		{"   ", -32700},
		{"not-json", -32700},
		{"[1,2,3]", -32600},
		{"null", -32600},
		{`{"jsonrpc":`, -32700},
		{`{"jsonrpc":"2.0","method":"ping"} 123`, -32600},
		{`{"jsonrpc":"2.0","id":1,"method":"ping"}`, 0},
	}
	for _, tc := range parseCases {
		_, rpcErr := parseStreamableJSONRPC([]byte(tc.body))
		if tc.wantCode == 0 {
			if rpcErr != nil {
				t.Fatalf("expected valid parse for %s, got %+v", tc.body, rpcErr)
			}
		} else if rpcErr == nil || rpcErr.Code != tc.wantCode {
			t.Fatalf("parseStreamableJSONRPC(%s) err=%+v, want code %d", tc.body, rpcErr, tc.wantCode)
		}
	}

	// writeJSONRPCResponse & writeMCPJSONError & writeStreamableResult
	rec := httptest.NewRecorder()
	writeJSONRPCResponse(rec, http.StatusOK, JSONRPCResponse{JSONRPC: "2.0", ID: 1, Result: map[string]string{"ok": "1"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":"1"`) {
		t.Fatalf("writeJSONRPCResponse unexpected: %d %s", rec.Code, rec.Body.String())
	}

	errRec := httptest.NewRecorder()
	writeMCPJSONError(errRec, http.StatusBadRequest, "bad input")
	if errRec.Code != http.StatusBadRequest || !strings.Contains(errRec.Body.String(), "bad input") {
		t.Fatalf("writeMCPJSONError unexpected: %d %s", errRec.Code, errRec.Body.String())
	}

	srv := NewServer(nil)
	// SSE 模式且支持 Flusher
	sseRec := httptest.NewRecorder()
	srv.writeStreamableResult(sseRec, &JSONRPCResponse{JSONRPC: "2.0", ID: 2, Result: map[string]bool{"ok": true}}, false, true)
	if !strings.Contains(sseRec.Header().Get("Content-Type"), "text/event-stream") || !strings.Contains(sseRec.Body.String(), "event: message") {
		t.Fatalf("writeStreamableResult SSE mismatch: ct=%q body=%q", sseRec.Header().Get("Content-Type"), sseRec.Body.String())
	}

	// SSE 模式但不支持 Flusher
	nf := newNonFlusherRecorder()
	srv.writeStreamableResult(nf, &JSONRPCResponse{JSONRPC: "2.0", ID: 3, Result: "x"}, false, true)
	if nf.code != http.StatusInternalServerError || !strings.Contains(nf.body.String(), "Streaming unsupported") {
		t.Fatalf("expected 500 Streaming unsupported for non-flusher, got %d %s", nf.code, nf.body.String())
	}
}

func TestPhase61StreamablePostInitializeAndDeleteHandlers(t *testing.T) {
	srv := NewServer(func() string { return "tok" })
	srv.maxSessions = 1
	srv.sessionTimeout = 100 * time.Millisecond

	// 1. 直接调用 handleStreamableInitialize 成功建会话
	initReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	initRec := httptest.NewRecorder()
	srv.handleStreamableInitialize(initRec, initReq, JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params:  json.RawMessage(`{"protocolVersion":"2025-11-25"}`),
	}, true, false)
	if initRec.Code != http.StatusOK {
		t.Fatalf("handleStreamableInitialize status=%d body=%s", initRec.Code, initRec.Body.String())
	}
	sid := initRec.Header().Get(headerMCPSessionID)
	if sid == "" || initRec.Header().Get(headerMCPProtocolVersion) != "2025-11-25" {
		t.Fatalf("unexpected headers: sid=%q ver=%q", sid, initRec.Header().Get(headerMCPProtocolVersion))
	}

	// 2. 达到 maxSessions 上限返回 503
	overRec := httptest.NewRecorder()
	srv.handleStreamableInitialize(overRec, initReq, JSONRPCRequest{JSONRPC: "2.0", ID: 2, Method: "initialize"}, true, false)
	if overRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when maxSessions reached, got %d", overRec.Code)
	}

	// 3. handleStreamablePost：非法 Accept 返回 406
	badAccept := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	badAccept.Header.Set("Content-Type", "application/json")
	badAccept.Header.Set("Accept", "image/png")
	badAcceptRec := httptest.NewRecorder()
	srv.handleStreamablePost(badAcceptRec, badAccept)
	if badAcceptRec.Code != http.StatusNotAcceptable {
		t.Fatalf("expected 406 for unacceptable Accept, got %d", badAcceptRec.Code)
	}

	// 4. handleStreamablePost：合法会话通知返回 202
	notifReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	notifReq.Header.Set("Content-Type", "application/json")
	notifReq.Header.Set("Accept", "application/json")
	notifReq.Header.Set(headerMCPSessionID, sid)
	notifRec := httptest.NewRecorder()
	srv.handleStreamablePost(notifRec, notifReq)
	if notifRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for notifications/initialized, got %d %s", notifRec.Code, notifRec.Body.String())
	}

	// 5. handleStreamablePost：合法会话 ping 返回 200
	pingReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":9,"method":"ping"}`))
	pingReq.Header.Set("Content-Type", "application/json")
	pingReq.Header.Set("Accept", "application/json")
	pingReq.Header.Set(headerMCPSessionID, sid)
	pingRec := httptest.NewRecorder()
	srv.handleStreamablePost(pingRec, pingReq)
	if pingRec.Code != http.StatusOK || !strings.Contains(pingRec.Body.String(), `"id":9`) {
		t.Fatalf("expected 200 for ping, got %d %s", pingRec.Code, pingRec.Body.String())
	}

	// 6. handleStreamableDelete：缺头 400、不存在 404、正常清理 204、过期会话清理 404
	delNoHdr := httptest.NewRecorder()
	srv.handleStreamableDelete(delNoHdr, httptest.NewRequest(http.MethodDelete, "/mcp", nil))
	if delNoHdr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing session header, got %d", delNoHdr.Code)
	}

	delMissReq := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
	delMissReq.Header.Set(headerMCPSessionID, "nonexistent")
	delMissRec := httptest.NewRecorder()
	srv.handleStreamableDelete(delMissRec, delMissReq)
	if delMissRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown session, got %d", delMissRec.Code)
	}

	delOKReq := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
	delOKReq.Header.Set(headerMCPSessionID, sid)
	delOKRec := httptest.NewRecorder()
	srv.handleStreamableDelete(delOKRec, delOKReq)
	if delOKRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for valid session delete, got %d", delOKRec.Code)
	}

	expired := newStreamableSession("expired-del", StreamableHTTPDefaultProtocolVersion)
	expired.lastActive.Store(time.Now().Add(-2 * time.Second).UnixNano())
	srv.mu.Lock()
	srv.streamableSessions[expired.id] = expired
	srv.mu.Unlock()
	delExpReq := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
	delExpReq.Header.Set(headerMCPSessionID, expired.id)
	delExpRec := httptest.NewRecorder()
	srv.handleStreamableDelete(delExpRec, delExpReq)
	if delExpRec.Code != http.StatusNotFound || !expired.isClosed() {
		t.Fatalf("expected 404 and closed session for expired delete, got %d closed=%v", delExpRec.Code, expired.isClosed())
	}
}
