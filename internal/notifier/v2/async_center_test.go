package v2

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type stubNotifier struct {
	name string
	fn   func(ctx context.Context, title, content string) error
}

func (s *stubNotifier) Name() string { return s.name }
func (s *stubNotifier) Send(ctx context.Context, title, content string) error {
	return s.fn(ctx, title, content)
}

type recordingDLQ struct {
	mu   sync.Mutex
	jobs []*NotificationJob
}

func (r *recordingDLQ) Store(job *NotificationJob) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *job
	r.jobs = append(r.jobs, &cp)
	return nil
}

func (r *recordingDLQ) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.jobs)
}

func TestAsyncCenterGracefulShutdownDrainsQueue(t *testing.T) {
	var delivered atomic.Int32
	ac := NewAsyncCenter(2, &recordingDLQ{})
	ac.RegisterNotifier(&stubNotifier{
		name: "chan-a",
		fn: func(ctx context.Context, title, content string) error {
			time.Sleep(15 * time.Millisecond)
			delivered.Add(1)
			return nil
		},
	})
	ac.Start(context.Background())

	const total = 10
	for i := 0; i < total; i++ {
		ac.Submit(&NotificationJob{ID: "job", Title: "t", Content: "c"})
	}
	ac.Stop()
	// Calling Stop twice and Submit after Stop must be safe (no panic)
	ac.Stop()
	ac.Submit(&NotificationJob{ID: "after-stop", Title: "t", Content: "c"})

	if delivered.Load() != total {
		t.Fatalf("expected all %d queued jobs drained before Stop returned, got %d", total, delivered.Load())
	}
}

func TestAsyncCenterMultipleChannelFailuresGoToDLQRaceFree(t *testing.T) {
	dlq := &recordingDLQ{}
	ac := NewAsyncCenter(2, dlq)
	for _, name := range []string{"chan-1", "chan-2", "chan-3"} {
		chName := name
		ac.RegisterNotifier(&stubNotifier{
			name: chName,
			fn: func(ctx context.Context, title, content string) error {
				return errors.New("boom-" + chName)
			},
		})
	}
	ac.Start(context.Background())
	ac.Submit(&NotificationJob{
		ID:         "dlq-1",
		Title:      "fail-all",
		Content:    "payload",
		RetryCount: 3,
		RetryLimit: 3,
	})
	ac.Stop()

	if dlq.count() != 3 {
		t.Fatalf("expected 3 DLQ entries (one per failing channel), got %d", dlq.count())
	}
}

func TestAsyncCenterTemplateErrorLogsAndFallsBack(t *testing.T) {
	var buf bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(orig) })

	var gotContent atomic.Value
	ac := NewAsyncCenter(1, &recordingDLQ{})
	if err := ac.RegisterTemplate("bad-exec", "{{call .MissingFunc}}"); err != nil {
		t.Fatalf("register template failed: %v", err)
	}
	ac.RegisterNotifier(&stubNotifier{
		name: "chan-tpl",
		fn: func(ctx context.Context, title, content string) error {
			gotContent.Store(content)
			return nil
		},
	})
	ac.Start(context.Background())
	ac.Submit(&NotificationJob{
		ID:         "tpl-1",
		Title:      "tpl",
		Content:    "fallback-content",
		TemplateID: "bad-exec",
		Params:     map[string]interface{}{},
	})
	ac.Stop()

	if got, _ := gotContent.Load().(string); got != "fallback-content" {
		t.Fatalf("expected fallback content on template exec error, got %q", got)
	}
	if !strings.Contains(buf.String(), "模板执行失败") {
		t.Fatalf("expected template error log, got: %q", buf.String())
	}
}

func TestComputeRetryBackoffUpperCap(t *testing.T) {
	maxAllowed := time.Duration(maxRetryBackoffSeconds+1) * time.Second
	for _, rc := range []int{0, 1, 5, 10, 50, 100} {
		d := computeRetryBackoff(rc)
		if d <= 0 || d > maxAllowed {
			t.Fatalf("computeRetryBackoff(%d) = %v, out of range (0, %v]", rc, d, maxAllowed)
		}
	}
}
