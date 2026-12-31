package downloader

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPhase52_QBSessionRebuildThrottleAndStageLogging(t *testing.T) {
	var loginCalls atomic.Int32
	var failLogin atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			if failLogin.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			loginCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("v5.0.0"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	qb := NewQBittorrent(srv.URL, "admin", "secret", "anigo")
	qb.loginNowFunc = func() time.Time { return now }
	qb.sessionRebuildWindow = 10 * time.Minute

	// 1. 首次登录正常输出
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("first login failed: %v", err)
	}
	if !strings.Contains(buf.String(), "原因: 首次登录") {
		t.Fatalf("expected first login log, got: %s", buf.String())
	}

	// 2. 窗口内第 1 次 Session 失效重建：应打印并携带 stage/status
	buf.Reset()
	qb.invalidateLogin(qb.sessionGen, "/api/v2/torrents/info", http.StatusForbidden)
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("rebuild 1 failed: %v", err)
	}
	out1 := buf.String()
	if !strings.Contains(out1, "Session 失效重建") || !strings.Contains(out1, "stage=/api/v2/torrents/info status=403") {
		t.Fatalf("expected rebuild 1 log with stage/status, got: %s", out1)
	}

	// 3. 10 分钟窗口内第 2、3 次重建：应被节流折叠，不重复刷屏
	buf.Reset()
	now = now.Add(2 * time.Minute)
	qb.invalidateLogin(qb.sessionGen, "add", http.StatusUnauthorized)
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("rebuild 2 failed: %v", err)
	}
	now = now.Add(3 * time.Minute)
	qb.invalidateLogin(qb.sessionGen, "/api/v2/sync/maindata", http.StatusForbidden)
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("rebuild 3 failed: %v", err)
	}
	if strings.Contains(buf.String(), "Session 失效重建") {
		t.Fatalf("expected rebuild 2/3 to be throttled within 10m window, got: %s", buf.String())
	}
	if qb.sessionRebuildSuppressed != 2 {
		t.Fatalf("expected 2 suppressed rebuilds, got %d", qb.sessionRebuildSuppressed)
	}

	// 4. 超过 10 分钟窗口后再次重建：应打印摘要计数（此前窗口折叠 2 次）
	buf.Reset()
	now = now.Add(6 * time.Minute) // total 11m from window start
	qb.invalidateLogin(qb.sessionGen, "add", http.StatusForbidden)
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("rebuild 4 failed: %v", err)
	}
	out4 := buf.String()
	if !strings.Contains(out4, "此前窗口折叠 2 次") || !strings.Contains(out4, "stage=add status=403") {
		t.Fatalf("expected window summary log with suppressed count=2, got: %s", out4)
	}
	if qb.sessionRebuildSuppressed != 0 {
		t.Fatalf("expected suppressed counter reset, got %d", qb.sessionRebuildSuppressed)
	}

	// 5. 窗口内先折叠 1 次，随后故障恢复：恢复日志必须保留并带出此前折叠次数
	buf.Reset()
	now = now.Add(1 * time.Minute)
	qb.invalidateLogin(qb.sessionGen, "", 0) // empty stage -> stage=unknown
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("rebuild 5 failed: %v", err)
	}
	if qb.sessionRebuildSuppressed != 1 {
		t.Fatalf("expected 1 suppressed rebuild, got %d", qb.sessionRebuildSuppressed)
	}
	// 模拟 stale session 传入不失效
	qb.invalidateLogin(qb.sessionGen+99, "stale", 401)
	if !qb.loggedIn {
		t.Fatal("stale session generation should not invalidate current login")
	}
	// 模拟登录失败后恢复
	qb.loginMu.Lock()
	qb.loggedIn = false
	qb.loginConsecFails = 1
	qb.loginMu.Unlock()
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("recovery login failed: %v", err)
	}
	outRec := buf.String()
	if !strings.Contains(outRec, "原因: 故障恢复") || !strings.Contains(outRec, "此前窗口折叠 1 次 Session 重建") {
		t.Fatalf("expected recovery log flushing suppressed count, got: %s", outRec)
	}
}

func TestPhase79A_QBList403DoesNotTriggerListCooldown(t *testing.T) {
	var loginCalls atomic.Int32
	var listCalls atomic.Int32
	var always403 atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			loginCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			n := listCalls.Add(1)
			if always403.Load() || n == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "anigo")
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 30 * time.Second

	// 1. Transient 403 -> rebuild session and succeed; no list cooldown.
	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected transient 403 to recover via relogin, got: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("expected empty list, got %d", len(tasks))
	}
	if qb.ListCooldownRemaining() > 0 {
		t.Fatalf("expected zero list cooldown after transient 403")
	}

	// 2. Persistent 403 across multiple polls -> returns stage=auth error, never triggers list cooldown.
	always403.Store(true)
	for i := 0; i < 3; i++ {
		qb.invalidateListCache()
		_, err := qb.List(context.Background())
		if err == nil || !strings.Contains(err.Error(), "stage=auth") {
			t.Fatalf("poll %d: expected stage=auth error on persistent 403, got: %v", i+1, err)
		}
		if qb.ListCooldownRemaining() > 0 {
			t.Fatalf("poll %d: persistent 403 must not trip list cooldown", i+1)
		}
	}
}
