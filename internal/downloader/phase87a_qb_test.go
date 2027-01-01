package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

type phase87aCloseIdleTransport struct {
	roundTrip  func(*http.Request) (*http.Response, error)
	closeCalls atomic.Int32
}

func (t *phase87aCloseIdleTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.roundTrip(r)
}

func (t *phase87aCloseIdleTransport) CloseIdleConnections() {
	t.closeCalls.Add(1)
}

func TestPhase87A_SingleListFailureRecordsOnceAndAvoidsAmplifiedCooldown(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	var infoAttempts atomic.Int32

	tr := &phase87aCloseIdleTransport{
		roundTrip: func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/v2/auth/login" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(http.NoBody),
					Request:    r,
				}, nil
			}
			if r.URL.Path == "/api/v2/torrents/info" {
				infoAttempts.Add(1)
				return nil, fmt.Errorf("read tcp: %w", io.EOF)
			}
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     make(http.Header),
				Body:       io.NopCloser(http.NoBody),
				Request:    r,
			}, nil
		},
	}

	qb := NewQBittorrent("http://127.0.0.1:18089", "user", "pass", "anime")
	qb.httpClient.Transport = tr
	qb.listRetryBackoff = 5 * time.Millisecond
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 20 * time.Second
	qb.listNowFunc = func() time.Time { return now }

	// 1st List() fails both attempts -> should retry once, call CloseIdleConnections once,
	// record only 1 consecutive failure, and NOT enter cooldown yet.
	_, err := qb.List(context.Background())
	if err == nil {
		t.Fatal("expected error on 1st List() EOF failure")
	}
	if errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("1st List() failure must not immediately trip cooldown (threshold=2), got: %v", err)
	}
	if got := infoAttempts.Load(); got != 2 {
		t.Fatalf("expected 2 attempts during 1st List(), got %d", got)
	}
	if got := tr.closeCalls.Load(); got < 1 {
		t.Fatalf("expected CloseIdleConnections() called before retry on EOF, got %d", got)
	}

	qb.listMu.Lock()
	consec := qb.listConsecTimeouts
	until := qb.listCooldownUntil
	qb.listMu.Unlock()
	if consec != 1 {
		t.Fatalf("expected listConsecTimeouts=1 after 1st List(), got %d", consec)
	}
	if !until.IsZero() {
		t.Fatalf("expected no cooldown after 1st List(), got until=%v", until)
	}

	// 2nd consecutive List() failure -> reaches threshold=2 and enters cooldown.
	_, err = qb.List(context.Background())
	if !errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("expected 2nd List() failure to trip ErrQBListCooldown, got: %v", err)
	}
	if got := infoAttempts.Load(); got != 4 {
		t.Fatalf("expected 4 total attempts across 2 List() calls, got %d", got)
	}
}

func TestPhase87A_EOFTransientConsistencyAndDefaultBackoff(t *testing.T) {
	if defaultQBListRetryBackoff != 2*time.Second {
		t.Fatalf("expected defaultQBListRetryBackoff=2s, got %v", defaultQBListRetryBackoff)
	}

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"io.EOF", io.EOF, true},
		{"wrapped io.EOF", fmt.Errorf("post failed: %w", io.EOF), true},
		{"io.ErrUnexpectedEOF", io.ErrUnexpectedEOF, true},
		{"lowercase eof text", errors.New("http2: server sent GOAWAY / unexpected eof"), true},
		{"connection reset", errors.New("read tcp: connection reset by peer"), true},
		{"connection refused", errors.New("dial tcp: connect: connection refused"), true},
		{"non-transient 400", errors.New("bad request 400"), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotTransient := isQBTransientFailureError(tc.err)
			gotList := isTransientQBListError(tc.err)
			if gotTransient != tc.want {
				t.Fatalf("isQBTransientFailureError(%v) = %v, want %v", tc.err, gotTransient, tc.want)
			}
			if gotList != tc.want {
				t.Fatalf("isTransientQBListError(%v) = %v, want %v", tc.err, gotList, tc.want)
			}
		})
	}
}
