package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

const (
	// StreamableHTTPDefaultProtocolVersion Streamable HTTP 默认协商的 MCP 协议版本
	StreamableHTTPDefaultProtocolVersion = "2025-06-18"
	// LegacySSEProtocolVersion 旧版 HTTP+SSE 传输层固定使用的协议版本
	LegacySSEProtocolVersion = "2024-11-05"

	headerMCPSessionID       = "Mcp-Session-Id"
	headerMCPProtocolVersion = "MCP-Protocol-Version"
	streamSubscriberBufSize  = 32
)

// supportedStreamableProtocolVersions 按新到旧列出当前服务端支持的 MCP 协议版本
var supportedStreamableProtocolVersions = map[string]bool{
	"2025-11-25": true,
	"2025-06-18": true,
	"2025-03-26": true,
	"2024-11-05": true,
}

type streamableSession struct {
	id              string
	protocolVersion string
	initialized     atomic.Bool
	lastActive      atomic.Int64
	done            chan struct{}
	closeOnce       sync.Once

	subMu       sync.Mutex
	subscribers map[chan string]struct{}
}

func newStreamableSession(id, protocolVersion string) *streamableSession {
	sess := &streamableSession{
		id:              id,
		protocolVersion: protocolVersion,
		done:            make(chan struct{}),
		subscribers:     make(map[chan string]struct{}),
	}
	sess.touch()
	return sess
}

func (sess *streamableSession) touch() {
	sess.lastActive.Store(time.Now().UnixNano())
}

func (sess *streamableSession) lastActiveTime() time.Time {
	return time.Unix(0, sess.lastActive.Load())
}

func (sess *streamableSession) close() {
	sess.closeOnce.Do(func() {
		close(sess.done)
		sess.subMu.Lock()
		for ch := range sess.subscribers {
			delete(sess.subscribers, ch)
			close(ch)
		}
		sess.subMu.Unlock()
	})
}

func (sess *streamableSession) isClosed() bool {
	select {
	case <-sess.done:
		return true
	default:
		return false
	}
}

func (sess *streamableSession) subscribe() (chan string, func()) {
	ch := make(chan string, streamSubscriberBufSize)
	sess.subMu.Lock()
	if sess.isClosed() {
		sess.subMu.Unlock()
		close(ch)
		return ch, func() {}
	}
	sess.subscribers[ch] = struct{}{}
	sess.subMu.Unlock()

	unsub := func() {
		sess.subMu.Lock()
		if _, ok := sess.subscribers[ch]; ok {
			delete(sess.subscribers, ch)
			close(ch)
		}
		sess.subMu.Unlock()
	}
	return ch, unsub
}

func (sess *streamableSession) publish(payload string) {
	sess.subMu.Lock()
	defer sess.subMu.Unlock()
	if sess.isClosed() {
		return
	}
	for ch := range sess.subscribers {
		select {
		case ch <- payload:
		default:
			log.Printf("⚠️ [MCP] Streamable 会话 %s 通知队列已满，丢弃通知", sess.id)
		}
	}
}

// SetAllowedOrigins 配置 Streamable HTTP /mcp 允许的跨源 Origin 白名单
func (s *Server) SetAllowedOrigins(origins []string) {
	normalized := make(map[string]bool, len(origins))
	for _, raw := range origins {
		if norm, ok := normalizeOrigin(raw); ok {
			normalized[norm] = true
		}
	}
	s.mu.Lock()
	s.allowedOrigins = normalized
	s.mu.Unlock()
}

// StreamableSessionCount 返回当前活跃的 Streamable HTTP 会话数
func (s *Server) StreamableSessionCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.streamableSessions)
}

func (s *Server) evictStaleStreamableSessionsLocked(now time.Time) int {
	if s.sessionTimeout <= 0 {
		return 0
	}
	evicted := 0
	for id, sess := range s.streamableSessions {
		if now.Sub(sess.lastActiveTime()) > s.sessionTimeout {
			sess.close()
			delete(s.streamableSessions, id)
			evicted++
		}
	}
	return evicted
}

func (s *Server) closeStreamableSessionsLocked() {
	for id, sess := range s.streamableSessions {
		sess.close()
		delete(s.streamableSessions, id)
	}
}

func (s *Server) lookupActiveStreamableSession(sessionID string) (*streamableSession, bool) {
	s.mu.RLock()
	sess, exists := s.streamableSessions[sessionID]
	s.mu.RUnlock()
	if !exists {
		return nil, false
	}

	if s.sessionTimeout > 0 && time.Since(sess.lastActiveTime()) > s.sessionTimeout {
		s.mu.Lock()
		if current, ok := s.streamableSessions[sessionID]; ok && current == sess && time.Since(current.lastActiveTime()) > s.sessionTimeout {
			current.close()
			delete(s.streamableSessions, sessionID)
		}
		s.mu.Unlock()
		return nil, false
	}

	if sess.isClosed() {
		return nil, false
	}
	return sess, true
}

// BroadcastStreamableNotification 向所有活跃 Streamable HTTP 会话异步广播 JSON-RPC 通知
func (s *Server) BroadcastStreamableNotification(method string, params interface{}) {
	msg := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  method,
	}
	if params != nil {
		msg["params"] = params
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	payload := string(data)

	s.mu.RLock()
	sessions := make([]*streamableSession, 0, len(s.streamableSessions))
	for _, sess := range s.streamableSessions {
		sessions = append(sessions, sess)
	}
	s.mu.RUnlock()

	for _, sess := range sessions {
		if !sess.isClosed() {
			sess.publish(payload)
		}
	}
}

// VerifyOrigin 校验请求 Origin 头，防止跨站 DNS Rebinding 攻击。
// 非浏览器客户端通常不携带 Origin 头，此时放行并依赖 Bearer Token 鉴权。
func (s *Server) VerifyOrigin(r *http.Request) bool {
	if r == nil {
		return false
	}
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		return true
	}
	normOrigin, ok := normalizeOrigin(rawOrigin)
	if !ok {
		return false
	}

	// 1. 显式白名单匹配
	s.mu.RLock()
	allowed := s.allowedOrigins[normOrigin]
	s.mu.RUnlock()
	if allowed {
		return true
	}

	// 2. 严格同源校验（scheme + host[:port]）
	reqOrigin, ok := requestOrigin(r)
	if !ok {
		return false
	}
	return normOrigin == reqOrigin
}

func normalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "null") {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.Host == "" || u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	host := canonicalHostPort(scheme, u.Host)
	if host == "" {
		return "", false
	}
	return scheme + "://" + host, true
}

func requestOrigin(r *http.Request) (string, bool) {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return "", false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if fwdProto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); fwdProto != "" {
		first := strings.ToLower(strings.TrimSpace(strings.SplitN(fwdProto, ",", 2)[0]))
		if first == "http" || first == "https" {
			scheme = first
		}
	}
	canon := canonicalHostPort(scheme, host)
	if canon == "" {
		return "", false
	}
	return scheme + "://" + canon, true
}

func canonicalHostPort(scheme, hostport string) string {
	host := hostport
	port := ""
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		host = h
		port = p
	} else if strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(hostport, "["), "]")
	} else if strings.Count(hostport, ":") > 1 {
		// 裸 IPv6 地址
		host = hostport
	} else if strings.Contains(hostport, ":") {
		return ""
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return ""
	}
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

// HandleStreamableHTTP 处理标准 MCP Streamable HTTP /mcp 端点（POST / GET / DELETE）
func (s *Server) HandleStreamableHTTP(w http.ResponseWriter, r *http.Request) {
	// 1. 同源 / Origin 白名单校验（防 DNS Rebinding）
	if !s.VerifyOrigin(r) {
		writeMCPJSONError(w, http.StatusForbidden, "Forbidden: Origin 不被允许")
		return
	}

	// 2. HTTP 方法分发
	switch r.Method {
	case http.MethodPost, http.MethodGet, http.MethodDelete:
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeMCPJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// 3. Bearer Token 强鉴权
	if !s.VerifyAuth(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="ani-go-mcp"`)
		writeMCPJSONError(w, http.StatusUnauthorized, "Unauthorized: 无效的 MCP Token")
		return
	}

	// 4. 校验可选 MCP-Protocol-Version 请求头
	if protoHeader := strings.TrimSpace(r.Header.Get(headerMCPProtocolVersion)); protoHeader != "" {
		if !supportedStreamableProtocolVersions[protoHeader] {
			writeMCPJSONError(w, http.StatusBadRequest, fmt.Sprintf("Unsupported %s: %s", headerMCPProtocolVersion, protoHeader))
			return
		}
	}

	switch r.Method {
	case http.MethodPost:
		s.handleStreamablePost(w, r)
	case http.MethodGet:
		s.handleStreamableGet(w, r)
	case http.MethodDelete:
		s.handleStreamableDelete(w, r)
	}
}

func (s *Server) handleStreamablePost(w http.ResponseWriter, r *http.Request) {
	// 若客户端显式指定 Content-Type，要求为 application/json
	if ct := strings.TrimSpace(r.Header.Get("Content-Type")); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || !strings.EqualFold(mediaType, "application/json") {
			writeMCPJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return
		}
	}

	accept := r.Header.Get("Accept")
	wantsJSON, wantsSSE, acceptOK := negotiateStreamableAccept(accept)
	if !acceptOK {
		writeMCPJSONError(w, http.StatusNotAcceptable, "Not Acceptable: Accept must include application/json or text/event-stream")
		return
	}

	maxBody := s.maxBodyBytes
	if maxBody <= 0 {
		maxBody = defaultMaxBodyBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeMCPJSONError(w, http.StatusRequestEntityTooLarge, "Request body too large")
			return
		}
		writeMCPJSONError(w, http.StatusBadRequest, "Failed to read request body")
		return
	}

	req, rpcErr := parseStreamableJSONRPC(body)
	if rpcErr != nil {
		writeJSONRPCResponse(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      nil,
			Error:   rpcErr,
		})
		return
	}

	method := strings.TrimSpace(req.Method)
	if req.JSONRPC != "2.0" {
		writeJSONRPCResponse(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &JSONRPCError{Code: -32600, Message: "Invalid Request: jsonrpc must be \"2.0\""},
		})
		return
	}
	if method == "" {
		writeJSONRPCResponse(w, http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &JSONRPCError{Code: -32600, Message: "Invalid Request: method is required"},
		})
		return
	}
	if method == "initialize" {
		s.handleStreamableInitialize(w, r, req, wantsJSON, wantsSSE)
		return
	}

	// 非 initialize 请求必须携带有效 Mcp-Session-Id
	sessionID := strings.TrimSpace(r.Header.Get(headerMCPSessionID))
	if sessionID == "" {
		writeMCPJSONError(w, http.StatusBadRequest, fmt.Sprintf("Missing %s header", headerMCPSessionID))
		return
	}

	sess, exists := s.lookupActiveStreamableSession(sessionID)
	if !exists {
		writeMCPJSONError(w, http.StatusNotFound, "Session not found or expired")
		return
	}
	sess.touch()
	w.Header().Set(headerMCPSessionID, sess.id)
	w.Header().Set(headerMCPProtocolVersion, sess.protocolVersion)

	// 通知消息返回 202 Accepted（无响应体）
	if req.JSONRPC == "2.0" && (method == "notifications/initialized" || strings.HasPrefix(method, "notifications/")) {
		if method == "notifications/initialized" {
			sess.initialized.Store(true)
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// 若会话关闭或客户端断开，及时取消本次工具执行
	callCtx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	doneWatch := make(chan struct{})
	go func() {
		select {
		case <-sess.done:
			cancel()
		case <-callCtx.Done():
		case <-doneWatch:
		}
	}()
	defer close(doneWatch)

	resp, shouldRespond := s.dispatchJSONRPC(callCtx, req, sess.protocolVersion)
	if !shouldRespond || resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	s.writeStreamableResult(w, resp, wantsJSON, wantsSSE)
}

func (s *Server) handleStreamableInitialize(w http.ResponseWriter, r *http.Request, req JSONRPCRequest, wantsJSON, wantsSSE bool) {
	protocolVersion := negotiateProtocolVersion(req.Params)

	sessionID, err := generateSessionID()
	if err != nil {
		writeMCPJSONError(w, http.StatusInternalServerError, "Failed to allocate session")
		return
	}

	sess := newStreamableSession(sessionID, protocolVersion)

	s.mu.Lock()
	s.evictStaleStreamableSessionsLocked(time.Now())
	if s.maxSessions > 0 && len(s.streamableSessions) >= s.maxSessions {
		s.mu.Unlock()
		writeMCPJSONError(w, http.StatusServiceUnavailable, "Too many active MCP sessions")
		return
	}
	s.streamableSessions[sessionID] = sess
	s.mu.Unlock()

	resp, _ := s.dispatchJSONRPC(r.Context(), req, protocolVersion)
	w.Header().Set(headerMCPSessionID, sessionID)
	w.Header().Set(headerMCPProtocolVersion, protocolVersion)
	log.Printf("🔌 [MCP] 新 Streamable HTTP 会话建立: %s (protocol=%s)", sessionID, protocolVersion)

	s.writeStreamableResult(w, resp, wantsJSON, wantsSSE)
}

func (s *Server) handleStreamableGet(w http.ResponseWriter, r *http.Request) {
	accept := strings.ToLower(r.Header.Get("Accept"))
	if !strings.Contains(accept, "text/event-stream") {
		writeMCPJSONError(w, http.StatusNotAcceptable, "Not Acceptable: GET /mcp requires Accept: text/event-stream")
		return
	}

	sessionID := strings.TrimSpace(r.Header.Get(headerMCPSessionID))
	if sessionID == "" {
		writeMCPJSONError(w, http.StatusBadRequest, fmt.Sprintf("Missing %s header", headerMCPSessionID))
		return
	}

	sess, exists := s.lookupActiveStreamableSession(sessionID)
	if !exists {
		writeMCPJSONError(w, http.StatusNotFound, "Session not found or expired")
		return
	}

	if _, ok := w.(http.Flusher); !ok {
		writeMCPJSONError(w, http.StatusInternalServerError, "Streaming unsupported")
		return
	}

	sess.touch()
	subChan, unsub := sess.subscribe()
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set(headerMCPSessionID, sess.id)
	w.Header().Set(headerMCPProtocolVersion, sess.protocolVersion)

	// 立即刷新首帧注释，让客户端尽快收到 200 响应头并进入流式监听
	if err := httpx.WriteSSEFrame(w, ": connected\n\n"); err != nil {
		return
	}
	log.Printf("🔌 [MCP] Streamable HTTP 通知流已连接: %s", sessionID)

	hbInterval := s.heartbeatInterval
	if hbInterval <= 0 {
		hbInterval = defaultHeartbeatInterval
	}
	ticker := time.NewTicker(hbInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-sess.done:
			return
		case <-ticker.C:
			if s.sessionTimeout > 0 && time.Since(sess.lastActiveTime()) > s.sessionTimeout {
				s.mu.Lock()
				if cur, ok := s.streamableSessions[sessionID]; ok && cur == sess {
					delete(s.streamableSessions, sessionID)
				}
				s.mu.Unlock()
				sess.close()
				log.Printf("🔌 [MCP] Streamable HTTP 会话空闲超时回收: %s", sessionID)
				return
			}
			if err := httpx.WriteSSEFrame(w, ": ping\n\n"); err != nil {
				return
			}
		case msg, ok := <-subChan:
			if !ok {
				return
			}
			sess.touch()
			if err := httpx.WriteSSEFrame(w, fmt.Sprintf("event: message\ndata: %s\n\n", msg)); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleStreamableDelete(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.Header.Get(headerMCPSessionID))
	if sessionID == "" {
		writeMCPJSONError(w, http.StatusBadRequest, fmt.Sprintf("Missing %s header", headerMCPSessionID))
		return
	}

	s.mu.Lock()
	sess, exists := s.streamableSessions[sessionID]
	if !exists {
		s.mu.Unlock()
		writeMCPJSONError(w, http.StatusNotFound, "Session not found or expired")
		return
	}
	delete(s.streamableSessions, sessionID)
	s.mu.Unlock()

	if s.sessionTimeout > 0 && time.Since(sess.lastActiveTime()) > s.sessionTimeout {
		sess.close()
		writeMCPJSONError(w, http.StatusNotFound, "Session not found or expired")
		return
	}

	sess.close()
	log.Printf("🔌 [MCP] Streamable HTTP 会话已清理: %s", sessionID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeStreamableResult(w http.ResponseWriter, resp *JSONRPCResponse, wantsJSON, wantsSSE bool) {
	if wantsSSE && !wantsJSON {
		if _, ok := w.(http.Flusher); !ok {
			writeMCPJSONError(w, http.StatusInternalServerError, "Streaming unsupported")
			return
		}
		data, err := json.Marshal(resp)
		if err != nil {
			writeMCPJSONError(w, http.StatusInternalServerError, "Failed to encode response")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		_ = httpx.WriteSSEFrame(w, fmt.Sprintf("event: message\ndata: %s\n\n", data))
		return
	}
	writeJSONRPCResponse(w, http.StatusOK, *resp)
}

func negotiateProtocolVersion(rawParams json.RawMessage) string {
	trimmed := bytes.TrimSpace(rawParams)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return StreamableHTTPDefaultProtocolVersion
	}
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(trimmed, &params); err != nil {
		return StreamableHTTPDefaultProtocolVersion
	}
	ver := strings.TrimSpace(params.ProtocolVersion)
	if supportedStreamableProtocolVersions[ver] {
		return ver
	}
	return StreamableHTTPDefaultProtocolVersion
}

func negotiateStreamableAccept(acceptHeader string) (wantsJSON bool, wantsSSE bool, ok bool) {
	trimmed := strings.TrimSpace(acceptHeader)
	if trimmed == "" {
		return true, false, true
	}
	parts := strings.Split(trimmed, ",")
	for _, part := range parts {
		segs := strings.Split(part, ";")
		token := strings.ToLower(strings.TrimSpace(segs[0]))
		if token == "" {
			continue
		}
		excluded := false
		for _, param := range segs[1:] {
			kv := strings.SplitN(param, "=", 2)
			if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64); err == nil && q == 0 {
					excluded = true
					break
				}
			}
		}
		if excluded {
			continue
		}
		switch token {
		case "*/*", "application/*":
			wantsJSON = true
		case "application/json":
			wantsJSON = true
		case "text/event-stream":
			wantsSSE = true
		case "text/*":
			wantsSSE = true
		}
	}
	if !wantsJSON && !wantsSSE {
		return false, false, false
	}
	return wantsJSON, wantsSSE, true
}

func parseStreamableJSONRPC(body []byte) (JSONRPCRequest, *JSONRPCError) {
	var req JSONRPCRequest
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return req, &JSONRPCError{Code: -32700, Message: "Parse error: empty request body"}
	}
	if trimmed[0] != '{' {
		var probe interface{}
		if err := json.Unmarshal(trimmed, &probe); err != nil {
			return req, &JSONRPCError{Code: -32700, Message: "Parse error: invalid JSON"}
		}
		return req, &JSONRPCError{Code: -32600, Message: "Invalid Request: expected a single JSON-RPC object"}
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(&req); err != nil {
		return req, &JSONRPCError{Code: -32700, Message: fmt.Sprintf("Parse error: %v", err)}
	}
	var extra interface{}
	if err := dec.Decode(&extra); err != io.EOF {
		return req, &JSONRPCError{Code: -32600, Message: "Invalid Request: unexpected trailing data"}
	}
	return req, nil
}

func writeJSONRPCResponse(w http.ResponseWriter, status int, resp JSONRPCResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func writeMCPJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
