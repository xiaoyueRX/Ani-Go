package search

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type stubAIClientP60 struct {
	mu    sync.Mutex
	calls int
	fn    func(ctx context.Context, systemPrompt, userPrompt string) (string, error)
}

func (s *stubAIClientP60) Chat(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return s.fn(ctx, systemPrompt, userPrompt)
}

func (s *stubAIClientP60) CallCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func TestPhase60_ExpanderEnabledMatrix(t *testing.T) {
	var nilExp *Expander
	if nilExp.Enabled() {
		t.Fatal("nil Expander must report Enabled() == false")
	}

	client := &stubAIClientP60{fn: func(context.Context, string, string) (string, error) { return `{"queries":["A"]}`, nil }}
	if NewExpander(nil, true).Enabled() {
		t.Fatal("nil client must report Enabled() == false")
	}
	if NewExpander(client, false).Enabled() {
		t.Fatal("disabled Expander must report Enabled() == false")
	}
	if !NewExpander(client, true).Enabled() {
		t.Fatal("enabled Expander with non-nil client must report Enabled() == true")
	}
}

func TestPhase60_RecordFailureSuccessAndCircuitBreaker(t *testing.T) {
	client := &stubAIClientP60{fn: func(context.Context, string, string) (string, error) {
		return "", errors.New("upstream unavailable")
	}}
	exp := NewExpander(client, true)

	// Failures below threshold should not trip circuit
	for i := 0; i < circuitFailureLimit-1; i++ {
		exp.recordFailure()
		if exp.CircuitOpen() {
			t.Fatalf("circuit opened prematurely at failure %d", i+1)
		}
	}

	// recordSuccess resets failure counter before threshold
	exp.recordSuccess()
	exp.mu.Lock()
	if exp.failures != 0 || !exp.openUntil.IsZero() {
		exp.mu.Unlock()
		t.Fatalf("expected failures=0 and zero openUntil after recordSuccess, got failures=%d openUntil=%v", exp.failures, exp.openUntil)
	}
	exp.mu.Unlock()

	// Hitting exact threshold opens circuit and resets failures to 0
	for i := 0; i < circuitFailureLimit; i++ {
		exp.recordFailure()
	}
	if !exp.CircuitOpen() {
		t.Fatal("expected circuit to be open after circuitFailureLimit failures")
	}

	// While open, Expand must bypass AI client and return input verbatim
	got, err := exp.Expand(context.Background(), "葬送的芙莉莲")
	if err != nil {
		t.Fatalf("expected nil error when circuit is open, got %v", err)
	}
	if len(got) != 1 || got[0] != "葬送的芙莉莲" {
		t.Fatalf("unexpected queries while circuit open: %v", got)
	}
	if client.CallCount() != 0 {
		t.Fatalf("expected 0 AI calls while circuit open, got %d", client.CallCount())
	}

	// recordSuccess closes an open circuit immediately
	exp.recordSuccess()
	if exp.CircuitOpen() {
		t.Fatal("expected recordSuccess to close open circuit")
	}
}

func TestPhase60_ExpandEdgeCasesAndTimeoutParse(t *testing.T) {
	// Empty/whitespace input returns [""] without calling client
	client := &stubAIClientP60{fn: func(context.Context, string, string) (string, error) {
		return `{"queries":["Frieren"]}`, nil
	}}
	exp := NewExpander(client, true)
	got, err := exp.Expand(context.Background(), "   \t\n  ")
	if err != nil || len(got) != 1 || got[0] != "" {
		t.Fatalf("expected empty slice entry for blank input, got %v err=%v", got, err)
	}
	if client.CallCount() != 0 {
		t.Fatalf("blank input should not invoke AI client, got %d", client.CallCount())
	}

	// DeadlineExceeded wraps ErrAITimeout
	timeoutClient := &stubAIClientP60{fn: func(context.Context, string, string) (string, error) {
		return "", context.DeadlineExceeded
	}}
	timeoutExp := NewExpander(timeoutClient, true)
	got, err = timeoutExp.Expand(context.Background(), "Frieren")
	if !errors.Is(err, ErrAITimeout) || len(got) != 1 || got[0] != "Frieren" {
		t.Fatalf("expected ErrAITimeout fallback, got %v err=%v", got, err)
	}

	// Invalid/empty JSON wraps ErrAIParse
	badClient := &stubAIClientP60{fn: func(context.Context, string, string) (string, error) {
		return "not valid json", nil
	}}
	badExp := NewExpander(badClient, true)
	got, err = badExp.Expand(context.Background(), "Bocchi")
	if !errors.Is(err, ErrAIParse) || len(got) != 1 || got[0] != "Bocchi" {
		t.Fatalf("expected ErrAIParse fallback, got %v err=%v", got, err)
	}

	// Cancelled context before semaphore acquire returns context.Canceled
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err = exp.Expand(ctx, "Frieren")
	if !errors.Is(err, context.Canceled) || len(got) != 1 || got[0] != "Frieren" {
		t.Fatalf("expected context.Canceled on cancelled ctx, got %v err=%v", got, err)
	}

	// Valid expansion deduplicates input case-insensitively and preserves order
	okClient := &stubAIClientP60{fn: func(context.Context, string, string) (string, error) {
		return `{"queries":["frieren","葬送のフリーレン","FRIEREN","Sousou no Frieren"]}`, nil
	}}
	okExp := NewExpander(okClient, true)
	got, err = okExp.Expand(context.Background(), "Frieren")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"Frieren", "葬送のフリーレン", "Sousou no Frieren"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPhase60_DedupeStringsBoundaries(t *testing.T) {
	if got := dedupeStrings(nil); len(got) != 0 {
		t.Fatalf("expected empty slice for nil input, got %v", got)
	}
	if got := dedupeStrings([]string{}); len(got) != 0 {
		t.Fatalf("expected empty slice for empty input, got %v", got)
	}

	in := []string{"Steins;Gate", "steins;gate", "STEINS;GATE", "命运石之门", "命运石之门", "S;G"}
	got := dedupeStrings(in)
	want := []string{"Steins;Gate", "命运石之门", "S;G"}
	if len(got) != len(want) {
		t.Fatalf("expected %d unique items, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d: got %q, want %q", i, got[i], want[i])
		}
	}

	// Concurrent recordFailure/recordSuccess/CircuitOpen safety under -race
	exp := NewExpander(nil, false)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if (id+j)%3 == 0 {
					exp.recordSuccess()
				} else {
					exp.recordFailure()
				}
				_ = exp.CircuitOpen()
				time.Sleep(time.Microsecond)
			}
		}(i)
	}
	wg.Wait()
}
