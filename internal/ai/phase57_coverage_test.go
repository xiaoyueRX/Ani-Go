package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPhase57OpenAIDoPostOffline(t *testing.T) {
	t.Run("success with dual auth headers and reasoning trace", func(t *testing.T) {
		var gotAuth, gotAPIKey, gotCT string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotAPIKey = r.Header.Get("api-key")
			gotCT = r.Header.Get("Content-Type")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"role":              "assistant",
							"content":           "```json\n{\"ok\":true}\n```",
							"reasoning_content": "step by step analysis",
						},
					},
				},
			})
		}))
		defer srv.Close()

		b := newOpenAIBackend(srv.URL, "sk-test-token", "deepseek-reasoner")
		got, err := b.doPost(context.Background(), openAIRequest{
			Model:    "deepseek-reasoner",
			Messages: []chatMessage{{Role: "user", Content: "ping"}},
		})
		if err != nil {
			t.Fatalf("doPost unexpected error: %v", err)
		}
		if gotAuth != "Bearer sk-test-token" || gotAPIKey != "sk-test-token" || gotCT != "application/json" {
			t.Fatalf("unexpected headers: auth=%q api-key=%q ct=%q", gotAuth, gotAPIKey, gotCT)
		}
		if !strings.Contains(got, `"ok":true`) {
			t.Fatalf("unexpected cleaned content: %q", got)
		}
	})

	t.Run("no auth headers when apiKey empty", func(t *testing.T) {
		var hasAuth bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hasAuth = r.Header.Get("Authorization") != "" || r.Header.Get("api-key") != ""
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": "ok"}}},
			})
		}))
		defer srv.Close()

		b := newOpenAIBackend(srv.URL, "", "gpt-4o-mini")
		got, err := b.doPost(context.Background(), openAIRequest{Model: "gpt-4o-mini"})
		if err != nil || got != "ok" || hasAuth {
			t.Fatalf("got=%q err=%v hasAuth=%v", got, err, hasAuth)
		}
	})

	t.Run("non-200 status returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		}))
		defer srv.Close()

		b := newOpenAIBackend(srv.URL, "k", "gpt-4o")
		_, err := b.doPost(context.Background(), openAIRequest{Model: "gpt-4o"})
		if err == nil || !strings.Contains(err.Error(), "429") {
			t.Fatalf("expected 429 error, got %v", err)
		}
	})

	t.Run("invalid json body returns decode error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("{not-json"))
		}))
		defer srv.Close()

		b := newOpenAIBackend(srv.URL, "k", "gpt-4o")
		_, err := b.doPost(context.Background(), openAIRequest{Model: "gpt-4o"})
		if err == nil || !strings.Contains(err.Error(), "解析失败") {
			t.Fatalf("expected decode error, got %v", err)
		}
	})

	t.Run("empty choices returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[]}`))
		}))
		defer srv.Close()

		b := newOpenAIBackend(srv.URL, "k", "gpt-4o")
		_, err := b.doPost(context.Background(), openAIRequest{Model: "gpt-4o"})
		if err == nil || !strings.Contains(err.Error(), "未返回任何内容") {
			t.Fatalf("expected empty choices error, got %v", err)
		}
	})

	t.Run("canceled context returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(50 * time.Millisecond)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"late"}}]}`))
		}))
		defer srv.Close()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		b := newOpenAIBackend(srv.URL, "k", "gpt-4o")
		if _, err := b.doPost(ctx, openAIRequest{Model: "gpt-4o"}); err == nil {
			t.Fatalf("expected context canceled error")
		}
	})
}

func TestPhase57ClientParseHelpers(t *testing.T) {
	t.Run("parseClassifyResult valid and wrapped", func(t *testing.T) {
		res, err := parseClassifyResult(`{"type":"TV","confidence":0.95,"reason":"episodic series"}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Type != TypeTV || res.Confidence != 0.95 || res.Reason != "episodic series" {
			t.Fatalf("unexpected classify result: %+v", res)
		}

		wrapped := "```json\n{\"type\":\"Movie\",\"confidence\":0.9,\"reason\":\"theatrical\"}\n```"
		res2, err := parseClassifyResult(wrapped)
		if err != nil || res2.Type != TypeMovie || res2.Confidence != 0.9 {
			t.Fatalf("wrapped parse failed: %+v err=%v", res2, err)
		}

		if _, err := parseClassifyResult("not json at all"); err == nil {
			t.Fatalf("expected error for invalid classify payload")
		}
	})

	t.Run("parseDisambiguateResult valid and invalid", func(t *testing.T) {
		res, err := parseDisambiguateResult(`{"season":2,"episode":12.5,"subgroup":"LoliHouse","resolution":"1080p","confidence":0.88,"explanation":"matched s2"}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Season != 2 || res.Episode != 12.5 || res.Subgroup != "LoliHouse" || res.Resolution != "1080p" {
			t.Fatalf("unexpected disambiguate result: %+v", res)
		}

		if _, err := parseDisambiguateResult("{broken"); err == nil {
			t.Fatalf("expected error for broken disambiguate JSON")
		}
	})

	t.Run("parseMergeResult valid and invalid", func(t *testing.T) {
		items, err := parseMergeResult(`[{"group_name":"Show A","anime_ids":["1","2"],"reason":"same title"}]`)
		if err != nil || len(items) != 1 || items[0].GroupName != "Show A" {
			t.Fatalf("unexpected merge result: %+v err=%v", items, err)
		}
		if _, err := parseMergeResult("invalid"); err == nil {
			t.Fatalf("expected error for invalid merge JSON")
		}
	})
}

func TestPhase57CatalogInferSpecAndBuiltins(t *testing.T) {
	cat := NewCatalog()
	cat.registerBuiltinModels()

	builtins := []struct {
		id       string
		provider ProviderType
		proto    Protocol
		thinking bool
		effort   bool
		maxTok   int
	}{
		{"deepseek-chat", ProviderDeepSeek, ProtocolOpenAI, false, false, 4096},
		{"deepseek-reasoner", ProviderDeepSeek, ProtocolOpenAI, true, false, 8192},
		{"gpt-4o", ProviderOpenAI, ProtocolOpenAI, false, false, 4096},
		{"gpt-4o-mini", ProviderOpenAI, ProtocolOpenAI, false, false, 2048},
		{"o1", ProviderOpenAI, ProtocolOpenAI, true, true, 8192},
		{"o3-mini", ProviderOpenAI, ProtocolOpenAI, true, true, 8192},
		{"claude-3-5-sonnet-20241022", ProviderAnthropic, ProtocolAnthropic, false, false, 4096},
		{"claude-3-7-sonnet-20250219", ProviderAnthropic, ProtocolAnthropic, true, false, 8192},
		{"gemini-2.0-flash", ProviderGemini, ProtocolGoogle, false, false, 4096},
		{"gemini-2.5-flash", ProviderGemini, ProtocolGoogle, true, false, 8192},
	}

	for _, tc := range builtins {
		spec := cat.Lookup(tc.id)
		if spec.Provider != tc.provider || spec.Protocol != tc.proto ||
			spec.Capabilities.SupportsThinking != tc.thinking ||
			spec.Capabilities.SupportsReasoningEffort != tc.effort ||
			spec.Capabilities.DefaultMaxTokens != tc.maxTok {
			t.Fatalf("builtin %s mismatch: %+v", tc.id, spec)
		}
	}

	inferred := []struct {
		id       string
		provider ProviderType
		proto    Protocol
		thinking bool
		effort   bool
		maxTok   int
	}{
		{"deepseek-r1-distill-70b", ProviderDeepSeek, ProtocolOpenAI, true, false, 8192},
		{"deepseek-v3-custom", ProviderDeepSeek, ProtocolOpenAI, false, false, 4096},
		{"claude-3.7-custom", ProviderAnthropic, ProtocolAnthropic, true, false, 8192},
		{"claude-opus-custom", ProviderAnthropic, ProtocolAnthropic, false, false, 4096},
		{"gemini-2-5-pro-exp", ProviderGemini, ProtocolGoogle, true, false, 8192},
		{"gemini-1.5-flash-custom", ProviderGemini, ProtocolGoogle, false, false, 4096},
		{"o1-pro-preview", ProviderOpenAI, ProtocolOpenAI, true, true, 8192},
		{"o3-high-custom", ProviderOpenAI, ProtocolOpenAI, true, true, 8192},
		{"unknown-local-model", ProviderOpenAI, ProtocolOpenAI, false, false, 2048},
	}

	for _, tc := range inferred {
		spec := cat.inferSpec(tc.id)
		if spec.Provider != tc.provider || spec.Protocol != tc.proto ||
			spec.Capabilities.SupportsThinking != tc.thinking ||
			spec.Capabilities.SupportsReasoningEffort != tc.effort ||
			spec.Capabilities.DefaultMaxTokens != tc.maxTok {
			t.Fatalf("inferSpec(%s) mismatch: %+v", tc.id, spec)
		}
	}

	// Case-insensitive lookup with surrounding whitespace
	if got := cat.Lookup("  DEEPSEEK-CHAT "); got.ID != "deepseek-chat" {
		t.Fatalf("expected trimmed lowercase lookup, got %+v", got)
	}
}

func TestPhase57QuotaCheckDateReset(t *testing.T) {
	qm := NewQuotaManager(0)
	if qm.GetDailyLimit() != 30 {
		t.Fatalf("expected default limit 30 for non-positive arg, got %d", qm.GetDailyLimit())
	}
	qm.SetDailyLimit(0)
	if qm.GetDailyLimit() != 30 {
		t.Fatalf("SetDailyLimit(0) should keep previous limit, got %d", qm.GetDailyLimit())
	}
	qm.SetDailyLimit(2)

	if n, ok := qm.CheckAndIncrement(); !ok || n != 1 {
		t.Fatalf("expected 1,true got %d,%v", n, ok)
	}
	if n, ok := qm.CheckAndIncrement(); !ok || n != 2 {
		t.Fatalf("expected 2,true got %d,%v", n, ok)
	}
	if n, ok := qm.CheckAndIncrement(); ok || n != 2 {
		t.Fatalf("expected 2,false when exhausted, got %d,%v", n, ok)
	}

	// Simulate date rollover to previous day
	qm.mu.Lock()
	qm.currentDate = "2000-01-01"
	qm.mu.Unlock()

	if cnt := qm.GetCurrentCount(); cnt != 0 {
		t.Fatalf("expected GetCurrentCount to reset count to 0 after date change, got %d", cnt)
	}
	if n, ok := qm.CheckAndIncrement(); !ok || n != 1 {
		t.Fatalf("expected increment after rollover to return 1,true got %d,%v", n, ok)
	}
}

func TestPhase57RetryCircuitBreakerAndContainsAny(t *testing.T) {
	cb := NewCircuitBreaker(2)

	cb.recordFailure()
	if cb.open || cb.failures != 1 {
		t.Fatalf("after 1 failure expected closed/failures=1, got open=%v failures=%d", cb.open, cb.failures)
	}
	cb.recordSuccess()
	if cb.failures != 0 {
		t.Fatalf("expected recordSuccess to decrement failure count to 0, got %d", cb.failures)
	}

	// Two failures open the breaker
	cb.recordFailure()
	cb.recordFailure()
	if !cb.open || cb.halfOpen {
		t.Fatalf("expected open=true halfOpen=false after maxFailures, got open=%v halfOpen=%v", cb.open, cb.halfOpen)
	}
	if _, err := cb.Execute(context.Background(), func() (string, error) { return "ok", nil }); err == nil {
		t.Fatalf("expected breaker open rejection error")
	}

	// Simulate cooldown expired -> half-open probe succeeds and resets breaker
	cb.lastFailure = time.Now().Add(-31 * time.Second)
	got, err := cb.Execute(context.Background(), func() (string, error) { return "recovered", nil })
	if err != nil || got != "recovered" || cb.open || cb.halfOpen || cb.failures != 0 {
		t.Fatalf("half-open recovery failed: got=%q err=%v open=%v halfOpen=%v failures=%d", got, err, cb.open, cb.halfOpen, cb.failures)
	}

	// Verify containsAny / contains / findSubstring edge cases
	if !containsAny("upstream 503 unavailable", []string{"timeout", "503"}) {
		t.Fatalf("expected containsAny to match 503")
	}
	if containsAny("bad request 400", []string{"", "502", "504"}) {
		t.Fatalf("expected containsAny to ignore empty substr and return false")
	}
	if containsAny("short", []string{"much longer substring"}) {
		t.Fatalf("expected false when substr longer than string")
	}
	if !containsAny("exact", []string{"exact"}) {
		t.Fatalf("expected true for exact match")
	}
	if IsRetryable(nil) {
		t.Fatalf("nil error must not be retryable")
	}
	if !IsRetryable(errors.New("connection refused")) {
		t.Fatalf("connection refused should be retryable")
	}
	if IsRetryable(errors.New("invalid api key 401")) {
		t.Fatalf("401 should not be retryable")
	}
}
