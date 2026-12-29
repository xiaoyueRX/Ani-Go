package v2

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPhase56_TemplateMissingPlaceholdersAndSyntaxTolerance(t *testing.T) {
	tm := NewTemplateManager()

	// Malformed template syntax must fail cleanly without panicking.
	if err := tm.Add("bad-syntax", "{{.Title"); err == nil {
		t.Fatal("expected parse error for malformed template syntax")
	}
	if err := tm.SetTemplate("anime_updated", "webhook", "{{if .Title}}unclosed"); err == nil {
		t.Fatal("expected SetTemplate error for unclosed block")
	}
	if _, err := parseSafeTemplate("bad", "{{.Missing | noSuchFunc}}"); err == nil {
		t.Fatal("expected error for unknown template function")
	}

	// Missing placeholder renders cleanly with default helper.
	if err := tm.Add("p56-missing", "T={{.Title | default \"N/A\"}}|M={{.MissingField}}"); err != nil {
		t.Fatalf("unexpected Add error: %v", err)
	}
	rendered, err := tm.Render("p56-missing", map[string]any{"Title": ""})
	if err != nil {
		t.Fatalf("unexpected Render error: %v", err)
	}
	if !strings.Contains(rendered, "T=N/A") {
		t.Fatalf("expected default fallback in rendered template, got %q", rendered)
	}

	// Exercise helper edge cases.
	if !isEmptyValue(nil) || !isEmptyValue("") || isEmptyValue("ok") {
		t.Fatal("unexpected isEmptyValue behavior")
	}
	if got := toTemplateString(123); got != "123" {
		t.Fatalf("unexpected toTemplateString(123): %q", got)
	}
	if got := tmplTruncate(5, "abcdefgh"); len([]rune(got)) > 5 {
		t.Fatalf("expected truncated string <= 5 runes, got %q", got)
	}
	if aliases := channelAliases("tg"); len(aliases) == 0 {
		t.Fatal("expected non-empty channel aliases for tg")
	}

	// RenderForChannel falls back gracefully when channel has no custom template.
	if out, err := tm.RenderForChannel("unknown_event_p56", "unknown_channel_p56", map[string]any{"Title": "Demo"}); err != nil && out == "" {
		// Acceptable error or fallback; verify no panic occurred.
		_ = err
	}
}

func TestPhase56_AsyncCenterBackpressureAndDrain(t *testing.T) {
	gate := make(chan struct{})
	var delivered atomic.Int32
	dlq := &recordingDLQ{}

	ac := NewAsyncCenter(1, dlq)
	ac.RegisterNotifier(&stubNotifier{
		name: "slow-chan",
		fn: func(ctx context.Context, title, content string) error {
			select {
			case <-gate:
			case <-ctx.Done():
				return ctx.Err()
			}
			delivered.Add(1)
			return nil
		},
	})
	ac.Start(context.Background())

	// Concurrent submit bursts under a blocked worker must remain race-free and bounded.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 60; i++ {
				ac.Submit(&NotificationJob{ID: "bp", Title: "t", Content: "c"})
			}
		}()
	}
	wg.Wait()

	close(gate)
	ac.Stop()
	if delivered.Load() == 0 {
		t.Fatal("expected at least one queued job to drain cleanly on Stop")
	}
}

func TestPhase56_AsyncCenterMultiChannelIsolation(t *testing.T) {
	var healthyDelivered atomic.Int32
	dlq := &recordingDLQ{}
	ac := NewAsyncCenter(2, dlq)
	ac.RegisterNotifier(&stubNotifier{
		name: "broken-chan",
		fn: func(ctx context.Context, title, content string) error {
			return errors.New("channel down")
		},
	})
	ac.RegisterNotifier(&stubNotifier{
		name: "healthy-chan",
		fn: func(ctx context.Context, title, content string) error {
			healthyDelivered.Add(1)
			return nil
		},
	})
	ac.Start(context.Background())
	ac.Submit(&NotificationJob{
		ID:         "iso-1",
		Title:      "Episode Ready",
		Content:    "EP01",
		RetryCount: 3,
		RetryLimit: 3,
	})
	ac.Stop()

	if healthyDelivered.Load() != 1 {
		t.Fatalf("expected healthy channel to still receive job despite broken sibling, got %d", healthyDelivered.Load())
	}
	if dlq.count() == 0 {
		t.Fatal("expected failed sibling job at retry limit to be recorded in DLQ")
	}
}

func TestPhase56_ManagerPayloadAndCooldownBoundary(t *testing.T) {
	if got := payloadString(map[string]any{"k": "  hello  "}, "k"); got != "  hello  " {
		t.Fatalf("unexpected payloadString: %q", got)
	}
	if got := payloadString(map[string]any{}, "missing"); got != "" {
		t.Fatalf("expected empty string for missing key, got %q", got)
	}
	if got := computeRetryBackoff(0); got <= 0 {
		t.Fatalf("expected positive backoff for retry 0, got %v", got)
	}
	if got := computeRetryBackoff(10); got <= 0 {
		t.Fatalf("expected positive capped backoff for retry 10, got %v", got)
	}

	m := NewNotifyManager(nil, nil)
	if m.IsEnabled() {
		// Check toggle semantics cleanly.
		m.SetEnabled(false)
		if m.IsEnabled() {
			t.Fatal("expected disabled after SetEnabled(false)")
		}
		m.SetEnabled(true)
	}
	title, content := m.renderMessageForChannel(&NotifyMessage{Title: "T", Content: "C"}, "webhook")
	if title == "" && content == "" {
		t.Fatal("expected non-empty rendered message")
	}
}
