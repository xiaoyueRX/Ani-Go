package ai

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type tempError struct {
	msg  string
	temp bool
}

func (e tempError) Error() string   { return e.msg }
func (e tempError) Temporary() bool { return e.temp }

func TestIsRetryable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"retryable interface true", tempError{msg: "custom", temp: true}, true},
		{"retryable interface false even with 503", tempError{msg: "503", temp: false}, false},
		{"timeout", errors.New("request timeout exceeded"), true},
		{"connection refused", errors.New("dial tcp: connection refused"), true},
		{"connection reset", errors.New("read: connection reset by peer"), true},
		{"no such host", errors.New("lookup example.invalid: no such host"), true},
		{"http 500", errors.New("upstream returned 500"), true},
		{"http 502", errors.New("bad gateway 502"), true},
		{"http 503", errors.New("service unavailable 503"), true},
		{"http 504", errors.New("gateway timeout 504"), true},
		{"http 400 non-retryable", errors.New("400 bad request"), false},
		{"auth failure non-retryable", errors.New("401 unauthorized"), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsRetryable(tc.err); got != tc.want {
				t.Fatalf("IsRetryable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestWithRetry(t *testing.T) {
	cfg := RetryConfig{
		MaxRetries: 2,
		Backoff:    []time.Duration{time.Millisecond, time.Millisecond},
	}

	t.Run("success first attempt", func(t *testing.T) {
		calls := 0
		got, err := WithRetry(context.Background(), cfg, func() (string, error) {
			calls++
			return "ok", nil
		})
		if err != nil || got != "ok" || calls != 1 {
			t.Fatalf("got=(%q,%v) calls=%d, want (ok,nil,1)", got, err, calls)
		}
	})

	t.Run("retries then succeeds", func(t *testing.T) {
		calls := 0
		got, err := WithRetry(context.Background(), cfg, func() (string, error) {
			calls++
			if calls < 3 {
				return "", errors.New("503 temporary")
			}
			return "recovered", nil
		})
		if err != nil || got != "recovered" || calls != 3 {
			t.Fatalf("got=(%q,%v) calls=%d, want (recovered,nil,3)", got, err, calls)
		}
	})

	t.Run("non-retryable stops immediately", func(t *testing.T) {
		calls := 0
		_, err := WithRetry(context.Background(), cfg, func() (string, error) {
			calls++
			return "", errors.New("400 invalid payload")
		})
		if err == nil || calls != 1 {
			t.Fatalf("err=%v calls=%d, want non-nil err with 1 call", err, calls)
		}
	})

	t.Run("exhausts retries and wraps last error", func(t *testing.T) {
		sentinel := tempError{msg: "still failing", temp: true}
		calls := 0
		_, err := WithRetry(context.Background(), cfg, func() (string, error) {
			calls++
			return "", sentinel
		})
		if calls != 3 {
			t.Fatalf("calls=%d, want 3", calls)
		}
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected wrapped sentinel error, got %v", err)
		}
	})

	t.Run("context canceled during backoff", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		slowCfg := RetryConfig{
			MaxRetries: 2,
			Backoff:    []time.Duration{5 * time.Second, 5 * time.Second},
		}
		go func() {
			time.Sleep(10 * time.Millisecond)
			cancel()
		}()
		_, err := WithRetry(ctx, slowCfg, func() (string, error) {
			return "", errors.New("timeout")
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v, want context.Canceled", err)
		}
	})
}

func TestWithFallback(t *testing.T) {
	t.Run("primary succeeds skips fallback", func(t *testing.T) {
		fallbackCalled := false
		got, err := WithFallback(
			context.Background(),
			func() (string, error) { return "primary-ok", nil },
			func() (string, error) { fallbackCalled = true; return "fallback-ok", nil },
			"p", "f",
		)
		if err != nil || got != "primary-ok" || fallbackCalled {
			t.Fatalf("got=(%q,%v) fallbackCalled=%v", got, err, fallbackCalled)
		}
	})

	t.Run("primary fails fallback succeeds", func(t *testing.T) {
		got, err := WithFallback(
			context.Background(),
			func() (string, error) { return "", errors.New("primary boom") },
			func() (string, error) { return "fallback-ok", nil },
			"p", "f",
		)
		if err != nil || got != "fallback-ok" {
			t.Fatalf("got=(%q,%v), want (fallback-ok,nil)", got, err)
		}
	})

	t.Run("both fail wraps fallback error", func(t *testing.T) {
		fbErr := errors.New("fallback boom")
		_, err := WithFallback(
			context.Background(),
			func() (string, error) { return "", errors.New("primary boom") },
			func() (string, error) { return "", fbErr },
			"p", "f",
		)
		if !errors.Is(err, fbErr) || !strings.Contains(err.Error(), "primary boom") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestCircuitBreaker(t *testing.T) {
	cb := NewCircuitBreaker(2)
	ctx := context.Background()

	// Single failure does not open circuit, success decrements failure count.
	if _, err := cb.Execute(ctx, func() (string, error) { return "", errors.New("fail-1") }); err == nil {
		t.Fatal("expected error")
	}
	if cb.open || cb.failures != 1 {
		t.Fatalf("state after 1 failure: open=%v failures=%d", cb.open, cb.failures)
	}
	if got, err := cb.Execute(ctx, func() (string, error) { return "ok", nil }); err != nil || got != "ok" {
		t.Fatalf("expected ok, got (%q,%v)", got, err)
	}
	if cb.failures != 0 {
		t.Fatalf("expected failures decremented to 0, got %d", cb.failures)
	}

	// Two consecutive failures open the circuit.
	_, _ = cb.Execute(ctx, func() (string, error) { return "", errors.New("f1") })
	_, _ = cb.Execute(ctx, func() (string, error) { return "", errors.New("f2") })
	if !cb.open {
		t.Fatal("expected circuit breaker to open")
	}

	// Rejects immediately while open.
	called := false
	_, err := cb.Execute(ctx, func() (string, error) { called = true; return "nope", nil })
	if err == nil || called {
		t.Fatalf("expected immediate rejection, err=%v called=%v", err, called)
	}

	// Simulate cooldown elapsed -> half-open probe succeeds -> closes and resets.
	cb.lastFailure = time.Now().Add(-31 * time.Second)
	got, err := cb.Execute(ctx, func() (string, error) { return "probe-ok", nil })
	if err != nil || got != "probe-ok" || cb.open || cb.halfOpen || cb.failures != 0 {
		t.Fatalf("half-open success state unexpected: got=%q err=%v open=%v halfOpen=%v failures=%d", got, err, cb.open, cb.halfOpen, cb.failures)
	}

	// Re-open, simulate cooldown, half-open probe fails -> re-opens immediately.
	_, _ = cb.Execute(ctx, func() (string, error) { return "", errors.New("f3") })
	_, _ = cb.Execute(ctx, func() (string, error) { return "", errors.New("f4") })
	cb.lastFailure = time.Now().Add(-31 * time.Second)
	_, err = cb.Execute(ctx, func() (string, error) { return "", errors.New("probe-fail") })
	if err == nil || !cb.open || cb.halfOpen {
		t.Fatalf("half-open failure should reopen: err=%v open=%v halfOpen=%v", err, cb.open, cb.halfOpen)
	}
}

func TestRetryHelpersConcurrent(t *testing.T) {
	cfg := RetryConfig{
		MaxRetries: 1,
		Backoff:    []time.Duration{time.Millisecond},
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if !IsRetryable(errors.New("502 bad gateway")) {
				errCh <- errors.New("expected 502 retryable")
				return
			}
			attempts := 0
			res, err := WithRetry(context.Background(), cfg, func() (string, error) {
				attempts++
				if attempts == 1 {
					return "", errors.New("timeout")
				}
				return "done", nil
			})
			if err != nil || res != "done" {
				errCh <- errors.New("WithRetry failed concurrently")
				return
			}
			cb := NewCircuitBreaker(2)
			if _, err := cb.Execute(context.Background(), func() (string, error) { return "ok", nil }); err != nil {
				errCh <- err
			}
			_ = id
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}
