package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type stubBackend struct {
	available bool
	chatFn    func(ctx context.Context, model, systemPrompt, userPrompt string) (string, error)
}

func (s *stubBackend) isAvailable() bool { return s.available }

func (s *stubBackend) chat(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	return s.chatFn(ctx, "", systemPrompt, userPrompt)
}

func (s *stubBackend) chatWithModel(ctx context.Context, model, systemPrompt, userPrompt string) (string, error) {
	return s.chatFn(ctx, model, systemPrompt, userPrompt)
}

func TestPhase32_DetectProtocolAndConstructors(t *testing.T) {
	cases := []struct {
		endpoint string
		want     Protocol
	}{
		{"https://generativelanguage.googleapis.com/v1beta", ProtocolGoogle},
		{"https://api.anthropic.com/v1/messages", ProtocolAnthropic},
		{"http://localhost:11434/api/chat", ProtocolOllama},
		{"http://ollama.local/v1", ProtocolOllama},
		{"https://api.deepseek.com/v1", ProtocolOpenAI},
		{"", ProtocolOpenAI},
	}
	for _, tc := range cases {
		if got := detectProtocol(tc.endpoint); got != tc.want {
			t.Errorf("detectProtocol(%q) = %q, want %q", tc.endpoint, got, tc.want)
		}
	}

	// NewClient with empty model falls back to gpt-4o-mini
	cOpenAI := NewClient("https://api.example.com/v1", "sk-test", "")
	if cOpenAI.model != "gpt-4o-mini" {
		t.Fatalf("empty model fallback = %q, want gpt-4o-mini", cOpenAI.model)
	}
	if !cOpenAI.IsAvailable(context.Background()) {
		t.Fatal("expected OpenAI client to be available")
	}

	// Google, Anthropic, Ollama constructors + backupModel branch + IsAvailable
	cGoogle := NewClientWithBackup("https://generativelanguage.googleapis.com", "gk-test", "gemini-2.5-flash", "gemini-2.0-flash", ProtocolAuto)
	if !cGoogle.IsAvailable(context.Background()) {
		t.Fatal("expected Google client with apiKey to be available")
	}
	cGoogleNoKey := NewClientWithProtocol("", "", "gemini-2.5-flash", ProtocolGoogle)
	if cGoogleNoKey.IsAvailable(context.Background()) {
		t.Fatal("expected Google client without apiKey to be unavailable")
	}

	cAnthropic := NewClientWithBackup("https://api.anthropic.com", "ak-test", "claude-3-5-sonnet", "claude-3-haiku", ProtocolAuto)
	if !cAnthropic.IsAvailable(context.Background()) {
		t.Fatal("expected Anthropic client with apiKey to be available")
	}
	cAnthropicNoKey := NewClientWithProtocol("", "", "claude-3-5-sonnet", ProtocolAnthropic)
	if cAnthropicNoKey.IsAvailable(context.Background()) {
		t.Fatal("expected Anthropic client without apiKey to be unavailable")
	}

	cOllama := NewClient("", "", "qwen2.5:7b")
	_ = cOllama
	cOllamaAuto := NewClient("http://127.0.0.1:11434", "", "qwen2.5:7b")
	if !cOllamaAuto.IsAvailable(context.Background()) {
		t.Fatal("expected Ollama client to be available")
	}
	cOllamaDefault := NewClientWithProtocol("", "", "qwen2.5:7b", ProtocolOllama)
	if !cOllamaDefault.IsAvailable(context.Background()) {
		t.Fatal("expected Ollama client with empty endpoint fallback to be available")
	}

	cNil := &Client{}
	if cNil.IsAvailable(context.Background()) {
		t.Fatal("expected nil backend client to be unavailable")
	}
}

func TestPhase32_ChatFailoverAndRetries(t *testing.T) {
	t.Run("nil backend returns error", func(t *testing.T) {
		c := &Client{}
		if _, err := c.Chat(context.Background(), "sys", "usr"); err == nil {
			t.Fatal("expected error for nil backend")
		}
	})

	t.Run("retry succeeds on second attempt", func(t *testing.T) {
		calls := 0
		c := &Client{
			model: "primary",
			backend: &stubBackend{
				available: true,
				chatFn: func(_ context.Context, model, _, _ string) (string, error) {
					calls++
					if calls == 1 {
						return "", errors.New("transient error")
					}
					return "ok:" + model, nil
				},
			},
		}
		got, err := c.Chat(context.Background(), "sys", "usr")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "ok:primary" || calls != 2 {
			t.Fatalf("got=%q calls=%d, want ok:primary / 2", got, calls)
		}
	})

	t.Run("context canceled during retry backoff", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		c := &Client{
			model: "primary",
			backend: &stubBackend{
				available: true,
				chatFn: func(_ context.Context, _, _, _ string) (string, error) {
					calls++
					cancel()
					return "", errors.New("fail first")
				},
			},
		}
		_, err := c.Chat(ctx, "sys", "usr")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if calls != 1 {
			t.Fatalf("expected 1 call before cancel, got %d", calls)
		}
	})

	t.Run("primary fails all retries and switches to backup successfully", func(t *testing.T) {
		var models []string
		c := &Client{
			model:       "primary",
			backupModel: "backup",
			backend: &stubBackend{
				available: true,
				chatFn: func(_ context.Context, model, _, _ string) (string, error) {
					models = append(models, model)
					if model == "primary" {
						return "", errors.New("primary down")
					}
					return "backup-ok", nil
				},
			},
		}
		got, err := c.Chat(context.Background(), "sys", "usr")
		if err != nil {
			t.Fatalf("expected backup success, got %v", err)
		}
		if got != "backup-ok" || len(models) != 4 || models[3] != "backup" {
			t.Fatalf("unexpected failover sequence: got=%q models=%v", got, models)
		}
	})

	t.Run("both primary and backup fail returns combined error", func(t *testing.T) {
		c := &Client{
			model:       "primary",
			backupModel: "backup",
			backend: &stubBackend{
				available: true,
				chatFn: func(_ context.Context, model, _, _ string) (string, error) {
					return "", errors.New(model + " failed")
				},
			},
		}
		_, err := c.Chat(context.Background(), "sys", "usr")
		if err == nil || !strings.Contains(err.Error(), "主模型与备用模型均失败") {
			t.Fatalf("expected combined failure error, got %v", err)
		}
	})

	t.Run("primary fails without backup returns last error", func(t *testing.T) {
		c := &Client{
			model: "primary",
			backend: &stubBackend{
				available: true,
				chatFn: func(_ context.Context, _, _, _ string) (string, error) {
					return "", errors.New("only primary")
				},
			},
		}
		_, err := c.Chat(context.Background(), "sys", "usr")
		if err == nil || !strings.Contains(err.Error(), "only primary") {
			t.Fatalf("expected primary error, got %v", err)
		}
	})
}

func TestPhase32_ClassifySuggestMergeDisambiguate(t *testing.T) {
	t.Run("Classify valid markdown JSON and errors", func(t *testing.T) {
		c := &Client{
			model: "m",
			backend: &stubBackend{
				available: true,
				chatFn: func(_ context.Context, _, _, _ string) (string, error) {
					return "```json\n{\"type\":\"Movie\",\"confidence\":0.95,\"reason\":\"剧场版\"}\n```", nil
				},
			},
		}
		res, err := c.Classify(context.Background(), "某剧场版", "时长110分钟")
		if err != nil || res.Type != TypeMovie || res.Confidence != 0.95 {
			t.Fatalf("unexpected classify result: res=%+v err=%v", res, err)
		}

		cBad := &Client{
			backend: &stubBackend{chatFn: func(_ context.Context, _, _, _ string) (string, error) { return "not-json", nil }},
		}
		if _, err := cBad.Classify(context.Background(), "t", "d"); err == nil {
			t.Fatal("expected parse error for invalid classify JSON")
		}

		cErr := &Client{
			backend: &stubBackend{chatFn: func(_ context.Context, _, _, _ string) (string, error) { return "", errors.New("boom") }},
		}
		if _, err := cErr.Classify(context.Background(), "t", "d"); err == nil {
			t.Fatal("expected backend error for Classify")
		}
	})

	t.Run("SuggestMerge valid, null slice fallback, and errors", func(t *testing.T) {
		c := &Client{
			backend: &stubBackend{
				chatFn: func(_ context.Context, _, _, _ string) (string, error) {
					return `[{"group_name":"芙莉莲","anime_ids":["S1","S2"],"reason":"同系列"}]`, nil
				},
			},
		}
		got, err := c.SuggestMerge(context.Background(), []string{"S1", "S2"})
		if err != nil || len(got) != 1 || got[0].GroupName != "芙莉莲" {
			t.Fatalf("unexpected SuggestMerge result: got=%+v err=%v", got, err)
		}

		// Direct parseMergeResult null / invalid checks
		if res, err := parseMergeResult("[]"); err != nil || len(res) != 0 {
			t.Fatalf("expected empty slice for [], got %v err=%v", res, err)
		}
		if _, err := parseMergeResult("invalid"); err == nil {
			t.Fatal("expected error for invalid merge JSON")
		}

		cErr := &Client{
			backend: &stubBackend{chatFn: func(_ context.Context, _, _, _ string) (string, error) { return "", errors.New("net") }},
		}
		if _, err := cErr.SuggestMerge(context.Background(), []string{"A"}); err == nil {
			t.Fatal("expected backend error for SuggestMerge")
		}
	})

	t.Run("DisambiguateTitle with pubDate, fenced JSON, invalid JSON, and cleanup", func(t *testing.T) {
		origQM := defaultQuotaManager
		defaultQuotaManager = NewQuotaManager(10)
		t.Cleanup(func() { defaultQuotaManager = origQM })

		var capturedPrompt string
		c := &Client{
			model: "m",
			backend: &stubBackend{
				available: true,
				chatFn: func(_ context.Context, _, _, userPrompt string) (string, error) {
					capturedPrompt = userPrompt
					return "```json\n{\"season\":2,\"episode\":12.5,\"subgroup\":\"LoliHouse\",\"resolution\":\"1080p\",\"confidence\":0.92,\"explanation\":\"ok\"}\n```", nil
				},
			},
		}
		pub := time.Date(2026, 12, 28, 10, 30, 0, 0, time.UTC)
		dr, err := c.DisambiguateTitle(context.Background(), "[LoliHouse] Demo - 12.5 [1080p]", "Demo", pub)
		if err != nil {
			t.Fatalf("DisambiguateTitle failed: %v", err)
		}
		if dr.Season != 2 || dr.Episode != 12.5 || dr.Subgroup != "LoliHouse" {
			t.Fatalf("unexpected DisambiguateResult: %+v", dr)
		}
		if !strings.Contains(capturedPrompt, "2026-12-28 10:30:00") {
			t.Fatalf("expected pubDate in userPrompt, got: %s", capturedPrompt)
		}

		cInvalid := &Client{
			model:   "m",
			backend: &stubBackend{available: true, chatFn: func(_ context.Context, _, _, _ string) (string, error) { return "{bad", nil }},
		}
		if _, err := cInvalid.DisambiguateTitle(context.Background(), "raw", "anime", time.Time{}); err == nil {
			t.Fatal("expected parse error for invalid DisambiguateTitle JSON")
		}

		cFail := &Client{model: "m"} // nil backend triggers Chat error
		if _, err := cFail.DisambiguateTitle(context.Background(), "raw", "anime", time.Time{}); err == nil {
			t.Fatal("expected Chat error for nil backend")
		}
	})
}

func TestPhase32_QuotaManagerAndMin(t *testing.T) {
	qm := NewQuotaManager(0)
	if qm.GetDailyLimit() != 30 {
		t.Fatalf("NewQuotaManager(0) dailyLimit = %d, want 30", qm.GetDailyLimit())
	}
	qm.SetDailyLimit(5)
	if qm.GetDailyLimit() != 5 {
		t.Fatalf("SetDailyLimit(5) failed, got %d", qm.GetDailyLimit())
	}
	if cnt, ok := qm.CheckAndIncrement(); !ok || cnt != 1 {
		t.Fatalf("expected (1, true), got (%d, %v)", cnt, ok)
	}

	// Simulate cross-day reset
	qm.mu.Lock()
	qm.currentDate = "2000-01-01"
	qm.mu.Unlock()
	if got := qm.GetCurrentCount(); got != 0 {
		t.Fatalf("expected count reset to 0 after date change, got %d", got)
	}

	if min(3, 5) != 3 || min(9, 2) != 2 {
		t.Fatal("min() returned unexpected result")
	}
}
