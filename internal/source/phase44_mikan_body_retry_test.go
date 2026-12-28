package source

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type failingBodyReadCloser struct {
	err error
}

func (f failingBodyReadCloser) Read([]byte) (int, error) { return 0, f.err }
func (f failingBodyReadCloser) Close() error             { return nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhase44_FetchDetailBody_RetriesOnceOnTransientEOF(t *testing.T) {
	var calls atomic.Int32
	m := NewMikanSource("mikan.invalid", "", nil)
	m.mirrorClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			n := calls.Add(1)
			if n == 1 {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       failingBodyReadCloser{err: io.ErrUnexpectedEOF},
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("<html><body>ok</body></html>")),
				Request:    r,
			}, nil
		}),
	}

	items, err := m.FetchHistory(context.Background(), "12345", core.Filter{})
	if err != nil {
		t.Fatalf("expected FetchHistory to succeed after retry, got %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected 0 items for minimal html, got %d", len(items))
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected 2 attempts (1 transient retry), got %d", got)
	}
}
