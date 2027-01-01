package downloader

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQBListCooldownTriggersAndRecovers(t *testing.T) {
	var slowMode atomic.Bool
	slowMode.Store(true)
	var infoCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			infoCalls.Add(1)
			if slowMode.Load() {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(300 * time.Millisecond):
				}
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[{"hash":"abc123","name":"Test Anime","size":1000,"progress":0.5,"state":"downloading","save_path":"/downloads"}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	qb := NewQBittorrent(srv.URL, "user", "pass", "anime")
	qb.listAttemptTimeout = 60 * time.Millisecond
	qb.listRetryBackoff = 10 * time.Millisecond
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 20 * time.Second
	qb.listNowFunc = func() time.Time { return now }

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	// 第一次 List：2 次尝试均超时，整次 List 仅记 1 次超时，未达到阈值 2，尚不触发冷却熔断
	_, err := qb.List(context.Background())
	if err == nil {
		t.Fatal("expected timeout error on first List")
	}
	if errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("single List() failure must not immediately trip threshold=2 cooldown, got: %v", err)
	}
	if got := infoCalls.Load(); got != 2 {
		t.Fatalf("expected 2 info attempts on first List, got %d", got)
	}

	// 第二次 List：再次 2 次尝试均超时，连续超时计数达到阈值 2，触发冷却熔断
	_, err = qb.List(context.Background())
	if err == nil {
		t.Fatal("expected timeout error on second List")
	}
	if !errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("expected second consecutive List failure to trip ErrQBListCooldown, got: %v", err)
	}
	if got := infoCalls.Load(); got != 4 {
		t.Fatalf("expected 4 total info attempts across 2 List calls before cooldown, got %d", got)
	}

	// 冷却窗口内连续调用 2 次：均应快速失败且不触达 HTTP 服务端
	now = now.Add(5 * time.Second)
	for i := 0; i < 2; i++ {
		_, cdErr := qb.List(context.Background())
		if !errors.Is(cdErr, ErrQBListCooldown) {
			t.Fatalf("call %d: expected ErrQBListCooldown, got %v", i+1, cdErr)
		}
	}
	if got := infoCalls.Load(); got != 4 {
		t.Fatalf("expected no HTTP calls during cooldown, got %d", got)
	}

	// 推进时钟越过冷却窗口并恢复服务端正常响应
	now = now.Add(20 * time.Second)
	slowMode.Store(false)

	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected List to recover after cooldown, got %v", err)
	}
	if len(tasks) != 1 || tasks[0].Hash != "abc123" {
		t.Fatalf("unexpected recovered tasks: %+v", tasks)
	}
	if !strings.Contains(logBuf.String(), "期间共跳过 2 次列表请求") {
		t.Fatalf("expected recovery skip count log, got: %s", logBuf.String())
	}

	qb.listMu.Lock()
	consec := qb.listConsecTimeouts
	qb.listMu.Unlock()
	if consec != 0 {
		t.Fatalf("expected listConsecTimeouts reset to 0 after success, got %d", consec)
	}
}

func TestQBListCooldownNonTimeoutDoesNotTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "user", "pass", "anime")
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 20 * time.Second

	for i := 0; i < 3; i++ {
		_, err := qb.List(context.Background())
		if err == nil {
			t.Fatalf("call %d: expected 500 error", i+1)
		}
		if errors.Is(err, ErrQBListCooldown) {
			t.Fatalf("call %d: non-timeout HTTP 500 must not trigger ErrQBListCooldown", i+1)
		}
	}
}

func TestQBListCooldownResetsOnSuccess(t *testing.T) {
	var callNum atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			n := callNum.Add(1)
			if n == 1 {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(250 * time.Millisecond):
				}
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "user", "pass", "anime")
	qb.listAttemptTimeout = 50 * time.Millisecond
	qb.listRetryBackoff = 10 * time.Millisecond
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 20 * time.Second

	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected second attempt to succeed with 204, got %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("expected empty tasks for 204, got %d", len(tasks))
	}
	qb.listMu.Lock()
	consec := qb.listConsecTimeouts
	until := qb.listCooldownUntil
	qb.listMu.Unlock()
	if consec != 0 || !until.IsZero() {
		t.Fatalf("expected timeout counter & cooldown cleared on success, got consec=%d until=%v", consec, until)
	}
}
