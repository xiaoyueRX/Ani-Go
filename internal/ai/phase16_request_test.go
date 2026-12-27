package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type rewriteHostTransport struct {
	target *httptest.Server
	base   http.RoundTripper
}

func (rt *rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = "http"
	clone.URL.Host = strings.TrimPrefix(rt.target.URL, "http://")
	return rt.base.RoundTrip(clone)
}

func TestRequest_OpenAIBackendHeadersErrorsAndEmpty(t *testing.T) {
	var auth, apiKey string
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		apiKey = r.Header.Get("api-key")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	b := newOpenAIBackend(srv.URL, "sk-test-123", "gpt-4o-mini")
	b.httpClient = srv.Client()

	status = http.StatusOK
	body = `{"choices":[{"message":{"role":"assistant","content":"hello world"}}]}`
	got, err := b.chat(context.Background(), "sys", "usr")
	if err != nil || got != "hello world" {
		t.Fatalf("unexpected result: (%q, %v)", got, err)
	}
	if auth != "Bearer sk-test-123" || apiKey != "sk-test-123" {
		t.Fatalf("unexpected headers: auth=%q api-key=%q", auth, apiKey)
	}

	status = http.StatusTooManyRequests
	body = `{"error":"rate limited"}`
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected 429 error, got %v", err)
	}

	status = http.StatusOK
	body = `{"choices":[]}`
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil {
		t.Fatal("expected error on empty choices")
	}

	// Timeout branch
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()
	bSlow := newOpenAIBackend(slowSrv.URL, "sk-test", "gpt-4o-mini")
	bSlow.httpClient = slowSrv.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := bSlow.chat(ctx, "sys", "usr"); err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestRequest_GoogleBackendHeadersErrorsAndEmpty(t *testing.T) {
	var seenPath, seenKey, seenCT string
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenKey = r.URL.Query().Get("key")
		seenCT = r.Header.Get("Content-Type")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	b := newGoogleBackend("g-key-1", "")
	b.httpClient = &http.Client{Transport: &rewriteHostTransport{target: srv, base: http.DefaultTransport}}

	status = http.StatusOK
	body = `{"candidates":[{"content":{"parts":[{"text":"gemini ok"}]}}]}`
	got, err := b.chat(context.Background(), "sys", "usr")
	if err != nil || got != "gemini ok" {
		t.Fatalf("unexpected google result: (%q, %v)", got, err)
	}
	if !strings.Contains(seenPath, "gemini-2.0-flash:generateContent") || seenKey != "g-key-1" || seenCT != "application/json" {
		t.Fatalf("unexpected google request: path=%q key=%q ct=%q", seenPath, seenKey, seenCT)
	}

	status = http.StatusInternalServerError
	body = "boom"
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected 500 error, got %v", err)
	}

	status = http.StatusOK
	body = `{"candidates":[]}`
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil {
		t.Fatal("expected error on empty candidates")
	}

	status = http.StatusOK
	body = `{"candidates":[{"content":{"parts":[]}}]}`
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil {
		t.Fatal("expected error on empty parts")
	}
}

func TestRequest_OllamaBackendHeadersAndErrors(t *testing.T) {
	var seenPath, seenCT string
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenCT = r.Header.Get("Content-Type")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	b := newOllamaBackend(srv.URL+"/", "llama3")
	b.httpClient = srv.Client()

	status = http.StatusOK
	body = `{"message":{"role":"assistant","content":"ollama ok"}}`
	got, err := b.chat(context.Background(), "sys", "usr")
	if err != nil || got != "ollama ok" {
		t.Fatalf("unexpected ollama result: (%q, %v)", got, err)
	}
	if seenPath != "/api/chat" || seenCT != "application/json" {
		t.Fatalf("unexpected ollama request: path=%q ct=%q", seenPath, seenCT)
	}

	status = http.StatusBadGateway
	body = "gateway down"
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected 502 error, got %v", err)
	}

	status = http.StatusOK
	body = `{invalid json`
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil {
		t.Fatal("expected decode error on invalid JSON")
	}
}

func TestRequest_AnthropicBackendHeadersErrorsAndEmpty(t *testing.T) {
	var xKey, auth, ver string
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		xKey = r.Header.Get("x-api-key")
		auth = r.Header.Get("Authorization")
		ver = r.Header.Get("anthropic-version")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	b := newAnthropicBackend("ant-key-9", "")
	b.httpClient = &http.Client{Transport: &rewriteHostTransport{target: srv, base: http.DefaultTransport}}

	status = http.StatusOK
	body = `{"content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"claude ok"}]}`
	got, err := b.chat(context.Background(), "sys", "usr")
	if err != nil || got != "claude ok" {
		t.Fatalf("unexpected anthropic result: (%q, %v)", got, err)
	}
	if xKey != "ant-key-9" || auth != "Bearer ant-key-9" || ver != "2023-06-01" {
		t.Fatalf("unexpected anthropic headers: xKey=%q auth=%q ver=%q", xKey, auth, ver)
	}

	status = http.StatusUnauthorized
	body = "unauthorized"
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}

	status = http.StatusOK
	body = `{"content":[{"type":"thinking","thinking":"only thinking"}]}`
	if _, err := b.chat(context.Background(), "sys", "usr"); err == nil {
		t.Fatal("expected error when anthropic returns no text blocks")
	}
}
