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

func TestPhase28_QBLoginObservabilityReasons(t *testing.T) {
	var apiHits atomic.Int32
	var forceUnauthorized atomic.Bool
	var slowLogin atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			if slowLogin.Load() {
				time.Sleep(150 * time.Millisecond)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			hit := apiHits.Add(1)
			if forceUnauthorized.Load() && hit == 2 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("v5.0.4"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	origOut := log.Writer()
	origFlags := log.Flags()
	log.SetOutput(&logBuf)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(origOut)
		log.SetFlags(origFlags)
	}()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "anime")
	qb.loginAttemptTimeout = 50 * time.Millisecond
	qb.loginFailThreshold = 3

	// 1. 首次登录
	ver, err := qb.GetAppVersion(context.Background())
	if err != nil || ver != "v5.0.4" {
		t.Fatalf("first GetAppVersion failed: ver=%q err=%v", ver, err)
	}
	if !strings.Contains(logBuf.String(), "✅ qBittorrent 登录成功 (原因: 首次登录") {
		t.Fatalf("expected 首次登录 log, got: %s", logBuf.String())
	}

	// 2. Session 失效重建 (403 触发自动重登)
	logBuf.Reset()
	forceUnauthorized.Store(true)
	ver, err = qb.GetAppVersion(context.Background())
	if err != nil || ver != "v5.0.4" {
		t.Fatalf("second GetAppVersion after 403 failed: ver=%q err=%v", ver, err)
	}
	if !strings.Contains(logBuf.String(), "✅ qBittorrent 登录成功 (原因: Session 失效重建") {
		t.Fatalf("expected Session 失效重建 log, got: %s", logBuf.String())
	}

	// 3. 故障恢复（超时失败 1 次后恢复，保留 stage=login 契约）
	logBuf.Reset()
	qb.loginMu.Lock()
	qb.loggedIn = false
	qb.lastLoginInvalidated = false
	qb.loginMu.Unlock()

	slowLogin.Store(true)
	if err := qb.login(context.Background()); err == nil || !strings.Contains(err.Error(), "stage=login") {
		t.Fatalf("expected stage=login timeout error, got: %v", err)
	}
	slowLogin.Store(false)
	if err := qb.login(context.Background()); err != nil {
		t.Fatalf("recovery login failed: %v", err)
	}
	if !strings.Contains(logBuf.String(), "✅ qBittorrent 登录成功 (原因: 故障恢复") {
		t.Fatalf("expected 故障恢复 log, got: %s", logBuf.String())
	}
}
