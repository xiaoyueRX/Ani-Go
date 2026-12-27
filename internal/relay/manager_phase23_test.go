package relay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestManagerGetConfigViewAndStopAllAndTick(t *testing.T) {
	// 1) DB unavailable -> GetConfigView returns ErrDatabaseUnavailable and default redacted view
	prevDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = prevDB })

	noDBMgr := NewManager(nil, nil, nil)
	view, err := noDBMgr.GetConfigView()
	if !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}
	if view.Enabled {
		t.Fatalf("expected default disabled view, got %+v", view)
	}

	// 2) Configured DB -> GetConfigView redacts secrets
	setupRelayTestDB(t)
	mgr := NewManager(database.DB, &mockLocalDownloader{}, nil, WithRemoteQBFactory(func(cfg Config) (RemoteQB, error) {
		return nil, errors.New("unused")
	}))
	pass := "super-secret-pass"
	txPass := "tx-secret-pass"
	enabled := false
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:       &enabled,
		RemoteQBURL:   ptrStr("http://127.0.0.1:18080"),
		RemoteQBPass:  &pass,
		TransferPass:  &txPass,
	}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	gotView, err := mgr.GetConfigView()
	if err != nil {
		t.Fatalf("GetConfigView failed: %v", err)
	}
	if !gotView.RemoteQBPassConfigured || !gotView.TransferPassConfigured {
		t.Fatalf("expected password-configured flags true, got %+v", gotView)
	}

	// 3) Tick while disabled returns immediately without error
	mgr.Tick(context.Background())

	// 4) StopAll cancels all registered in-flight tasks
	var cancelled atomic.Int32
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	mgr.taskMu.Lock()
	mgr.runningTasks[1] = cancel1
	mgr.runningTasks[2] = cancel2
	mgr.taskMu.Unlock()

	mgr.StopAll()
	if ctx1.Err() != nil {
		cancelled.Add(1)
	}
	if ctx2.Err() != nil {
		cancelled.Add(1)
	}
	if cancelled.Load() != 2 {
		t.Fatalf("expected 2 cancelled tasks, got %d", cancelled.Load())
	}

	// 5) Tick while enabled triggers AdvanceTasks + ScanOnce cleanly
	enabled = true
	qbURL := "http://127.0.0.1:18080"
	mode := TransferModeHTTPPull
	baseURL := "http://127.0.0.1:18081"
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:         &enabled,
		RemoteQBURL:     &qbURL,
		TransferMode:    &mode,
		TransferBaseURL: &baseURL,
	}); err != nil {
		t.Fatalf("enable config failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	mgr.Tick(ctx)
}

func ptrStr(s string) *string { return &s }

func TestHTTPPullAndWebDAVTestConnectionBranches(t *testing.T) {
	// HTTP Pull: 200 OK on HEAD
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srvOK.Close()

	httpAdapter, err := NewHTTPPullAdapter(Config{TransferBaseURL: srvOK.URL, TransferUser: "u", TransferPass: "p"})
	if err != nil {
		t.Fatalf("NewHTTPPullAdapter: %v", err)
	}
	if err := httpAdapter.TestConnection(context.Background()); err != nil {
		t.Fatalf("expected HEAD 200 OK, got %v", err)
	}

	// HTTP Pull: 405 on HEAD -> fallback GET Range 206
	srvFallbackOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Method == http.MethodGet && r.Header.Get("Range") == "bytes=0-0" {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("x"))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srvFallbackOK.Close()

	httpFallback, _ := NewHTTPPullAdapter(Config{TransferBaseURL: srvFallbackOK.URL})
	if err := httpFallback.TestConnection(context.Background()); err != nil {
		t.Fatalf("expected HEAD 405 -> GET 206 OK, got %v", err)
	}

	// HTTP Pull: 405 on HEAD -> fallback GET 500
	srvFallbackFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srvFallbackFail.Close()

	httpFallbackFail, _ := NewHTTPPullAdapter(Config{TransferBaseURL: srvFallbackFail.URL})
	if err := httpFallbackFail.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error for GET 500 fallback")
	}

	// HTTP Pull: 503 on HEAD
	srv503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv503.Close()

	http503, _ := NewHTTPPullAdapter(Config{TransferBaseURL: srv503.URL})
	if err := http503.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error for HEAD 503")
	}

	// WebDAV: PROPFIND 207
	davOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMultiStatus)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer davOK.Close()

	davAdapter, err := NewWebDAVAdapter(Config{TransferBaseURL: davOK.URL, TransferUser: "u", TransferPass: "p"})
	if err != nil {
		t.Fatalf("NewWebDAVAdapter: %v", err)
	}
	if err := davAdapter.TestConnection(context.Background()); err != nil {
		t.Fatalf("expected PROPFIND 207 OK, got %v", err)
	}

	// WebDAV: PROPFIND 405 -> OPTIONS 200
	davOptOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer davOptOK.Close()

	davOptAdapter, _ := NewWebDAVAdapter(Config{TransferBaseURL: davOptOK.URL})
	if err := davOptAdapter.TestConnection(context.Background()); err != nil {
		t.Fatalf("expected PROPFIND 405 -> OPTIONS 200 OK, got %v", err)
	}

	// WebDAV: PROPFIND 405 -> OPTIONS 403
	davOptFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer davOptFail.Close()

	davOptFailAdapter, _ := NewWebDAVAdapter(Config{TransferBaseURL: davOptFail.URL})
	if err := davOptFailAdapter.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error for OPTIONS 403")
	}

	// WebDAV: PROPFIND 500
	dav500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer dav500.Close()

	dav500Adapter, _ := NewWebDAVAdapter(Config{TransferBaseURL: dav500.URL})
	if err := dav500Adapter.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error for PROPFIND 500")
	}

	// Unreachable servers
	closedURL := srvOK.URL
	srvOK.Close()
	if err := httpAdapter.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error for unreachable HTTP server")
	}
	davClosed, _ := NewWebDAVAdapter(Config{TransferBaseURL: closedURL})
	if err := davClosed.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error for unreachable WebDAV server")
	}
}
