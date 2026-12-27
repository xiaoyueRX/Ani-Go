package downloader

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestQBittorrentLoginScenarios(t *testing.T) {
	t.Run("200 OK and 204 NoContent succeed", func(t *testing.T) {
		for _, code := range []int{http.StatusOK, http.StatusNoContent} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v2/auth/login" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if err := r.ParseForm(); err != nil {
					t.Errorf("parse form: %v", err)
				}
				if r.FormValue("username") != "admin" || r.FormValue("password") != "secret" {
					t.Errorf("unexpected credentials: %v", r.Form)
				}
				w.WriteHeader(code)
				if code == http.StatusOK {
					_, _ = w.Write([]byte("Ok."))
				}
			}))
			qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
			if err := qb.login(context.Background()); err != nil {
				t.Fatalf("status %d: expected login success, got %v", code, err)
			}
			if !qb.loggedIn || qb.sessionGen != 1 {
				t.Fatalf("status %d: expected loggedIn=true sessionGen=1, got loggedIn=%v gen=%d", code, qb.loggedIn, qb.sessionGen)
			}
			srv.Close()
		}
	})

	t.Run("Fails body rejects credentials", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Fails."))
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "wrong", "Ani-Go")
		err := qb.login(context.Background())
		if err == nil || !strings.Contains(err.Error(), "拒绝了登录凭据") {
			t.Fatalf("expected credential rejection error, got %v", err)
		}
		if qb.loggedIn {
			t.Fatal("expected loggedIn=false on Fails.")
		}
	})

	t.Run("HTTP 500 fails login", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		err := qb.login(context.Background())
		if err == nil || !strings.Contains(err.Error(), "状态码 500") {
			t.Fatalf("expected HTTP 500 error, got %v", err)
		}
	})
}

func TestQBittorrentEnsureLoginConcurrentDedupe(t *testing.T) {
	var loginHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			loginHits.Add(1)
			time.Sleep(30 * time.Millisecond)
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "concurrent-sid"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- qb.ensureLogin(context.Background())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("ensureLogin failed: %v", err)
		}
	}
	if got := loginHits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 login call across %d goroutines, got %d", workers, got)
	}
	if qb.sessionGen != 1 {
		t.Fatalf("expected sessionGen=1, got %d", qb.sessionGen)
	}
}

func TestQBittorrentDoWithSessionReLoginOn403(t *testing.T) {
	var loginHits atomic.Int32
	var infoHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			n := loginHits.Add(1)
			val := "sid-1"
			if n >= 2 {
				val = "sid-2"
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: val, Path: "/"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			n := infoHits.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("Forbidden"))
				return
			}
			cookie, err := r.Cookie("SID")
			if err != nil || cookie.Value != "sid-2" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("v5.0.3"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	ver, err := qb.GetAppVersion(context.Background())
	if err != nil {
		t.Fatalf("GetAppVersion after 403 re-login failed: %v", err)
	}
	if ver != "v5.0.3" {
		t.Fatalf("expected version v5.0.3, got %q", ver)
	}
	if loginHits.Load() != 2 || infoHits.Load() != 2 {
		t.Fatalf("expected 2 logins and 2 version requests, got logins=%d info=%d", loginHits.Load(), infoHits.Load())
	}
	if qb.sessionGen != 2 {
		t.Fatalf("expected sessionGen=2 after re-login, got %d", qb.sessionGen)
	}
}

func TestQBittorrentAddWithRetry(t *testing.T) {
	t.Run("403 re-login retry succeeds", func(t *testing.T) {
		var loginHits atomic.Int32
		var addHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/auth/login":
				loginHits.Add(1)
				_, _ = w.Write([]byte("Ok."))
			case "/api/v2/torrents/add":
				if addHits.Add(1) == 1 {
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte("Forbidden"))
					return
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("Ok."))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		err := qb.addWithRetry(context.Background(), core.TorrentItem{
			Title:       "Demo EP01",
			MagnetURL:   "magnet:?xt=urn:btih:1234567890",
			TrackingTag: "anigo-id-42",
			GroupName:   "LoliHouse",
			Resolution:  "1080p",
		}, "/downloads/demo", 0)
		if err != nil {
			t.Fatalf("expected addWithRetry to succeed after 403 re-login, got %v", err)
		}
		if loginHits.Load() != 2 || addHits.Load() != 2 {
			t.Fatalf("expected 2 logins and 2 add calls, got logins=%d adds=%d", loginHits.Load(), addHits.Load())
		}
	})

	t.Run("409 conflict is idempotent success", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/auth/login" {
				_, _ = w.Write([]byte("Ok."))
				return
			}
			w.WriteHeader(http.StatusConflict)
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		if err := qb.addWithRetry(context.Background(), core.TorrentItem{Title: "Dup", URL: "https://example.test/1.torrent"}, "", 0); err != nil {
			t.Fatalf("expected 409 to be treated as success, got %v", err)
		}
	})

	t.Run("exceeding retry limit returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/auth/login" {
				_, _ = w.Write([]byte("Ok."))
				return
			}
			w.WriteHeader(http.StatusForbidden)
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		err := qb.addWithRetry(context.Background(), core.TorrentItem{Title: "Always403", URL: "https://example.test/2.torrent"}, "", 0)
		if err == nil || !strings.Contains(err.Error(), "重试次数超限") {
			t.Fatalf("expected retry limit error, got %v", err)
		}
	})
}

func TestQBittorrentPauseAndResumeV5AndV4Compat(t *testing.T) {
	t.Run("v5 endpoints succeed directly", func(t *testing.T) {
		var paths []string
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/auth/login" {
				_, _ = w.Write([]byte("Ok."))
				return
			}
			mu.Lock()
			paths = append(paths, r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		if err := qb.Pause(context.Background(), "hash-v5"); err != nil {
			t.Fatalf("Pause v5 failed: %v", err)
		}
		if err := qb.Resume(context.Background(), "hash-v5"); err != nil {
			t.Fatalf("Resume v5 failed: %v", err)
		}
		if len(paths) != 2 || paths[0] != "/api/v2/torrents/stop" || paths[1] != "/api/v2/torrents/start" {
			t.Fatalf("unexpected v5 paths: %v", paths)
		}
	})

	t.Run("v4 fallback on 404", func(t *testing.T) {
		var paths []string
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/auth/login" {
				_, _ = w.Write([]byte("Ok."))
				return
			}
			mu.Lock()
			paths = append(paths, r.URL.Path)
			mu.Unlock()
			switch r.URL.Path {
			case "/api/v2/torrents/stop", "/api/v2/torrents/start":
				w.WriteHeader(http.StatusNotFound)
			case "/api/v2/torrents/pause", "/api/v2/torrents/resume":
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		}))
		defer srv.Close()

		qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
		if err := qb.Pause(context.Background(), "hash-v4"); err != nil {
			t.Fatalf("Pause v4 fallback failed: %v", err)
		}
		if err := qb.Resume(context.Background(), "hash-v4"); err != nil {
			t.Fatalf("Resume v4 fallback failed: %v", err)
		}
		expected := []string{
			"/api/v2/torrents/stop",
			"/api/v2/torrents/pause",
			"/api/v2/torrents/start",
			"/api/v2/torrents/resume",
		}
		if strings.Join(paths, ",") != strings.Join(expected, ",") {
			t.Fatalf("unexpected fallback paths: got %v want %v", paths, expected)
		}
	})

	t.Run("empty hash rejected", func(t *testing.T) {
		qb := NewQBittorrent("http://127.0.0.1:1", "admin", "secret", "Ani-Go")
		if err := qb.Pause(context.Background(), "   "); err == nil {
			t.Fatal("expected error for empty hash on Pause")
		}
		if err := qb.Resume(context.Background(), ""); err == nil {
			t.Fatal("expected error for empty hash on Resume")
		}
	})
}

func TestParseQBittorrentList(t *testing.T) {
	payload := `[
		{
			"hash": "h1",
			"name": "Anime EP01",
			"tags": "ani-go, anigo-id-99, 1080p",
			"category": " Ani-Go ",
			"force_start": true,
			"num_seeds": 12,
			"num_leechs": 3,
			"added_on": 1700000000,
			"last_activity": 1700000500,
			"eta": 120,
			"save_path": "/downloads",
			"content_path": "/downloads/Anime EP01.mkv",
			"state": "downloading",
			"progress": 0.75,
			"dlspeed": 1024000,
			"upspeed": 512000,
			"size": 1000,
			"completed": 750,
			"uploaded": 200,
			"ratio": 0.2,
			"seeding_time": 60
		}
	]`
	tasks, err := parseQBittorrentList(strings.NewReader(payload))
	if err != nil {
		t.Fatalf("parseQBittorrentList failed: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(tasks))
	}
	got := tasks[0]
	if got.Hash != "h1" || got.TrackingTag != "anigo-id-99" || got.Category != "Ani-Go" {
		t.Fatalf("unexpected parsed metadata: %+v", got)
	}
	if got.RemainingBytes == nil || *got.RemainingBytes != 250 {
		t.Fatalf("expected fallback remaining bytes 250, got %v", got.RemainingBytes)
	}
	if got.AddedAt == nil || got.LastActivityAt == nil {
		t.Fatalf("expected timestamps parsed, got added=%v last=%v", got.AddedAt, got.LastActivityAt)
	}

	// Empty EOF body returns empty slice without error
	emptyTasks, err := parseQBittorrentList(strings.NewReader(""))
	if err != nil || len(emptyTasks) != 0 {
		t.Fatalf("expected empty slice on EOF, got len=%d err=%v", len(emptyTasks), err)
	}

	// Invalid JSON returns error
	if _, err := parseQBittorrentList(strings.NewReader("{bad json")); err == nil {
		t.Fatal("expected JSON decode error")
	}
}

func TestQBittorrentListPerAttemptTimeoutAndBackoff(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			if attempts.Add(1) == 1 {
				// Exceed single-attempt timeout cap (80ms) while parent ctx is still alive
				select {
				case <-time.After(400 * time.Millisecond):
				case <-r.Context().Done():
				}
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"hash":"ok2","name":"Recovered","state":"downloading","progress":0.4}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "secret", "Ani-Go")
	qb.listAttemptTimeout = 80 * time.Millisecond
	// Keep default backoff (750ms, within 500ms-1s) to verify actual backoff bounds
	start := time.Now()
	tasks, err := qb.List(context.Background())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("expected List to recover on 2nd attempt after 1st attempt timeout, got %v", err)
	}
	if len(tasks) != 1 || tasks[0].Hash != "ok2" {
		t.Fatalf("unexpected tasks: %+v", tasks)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}
	if elapsed < 500*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("expected backoff in [500ms, 1s] (+80ms attempt), got total elapsed %v", elapsed)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestQBittorrentListRetriesConnectionRefused(t *testing.T) {
	if !isTransientQBListError(errString("dial tcp 127.0.0.1:8080: connect: connection refused")) {
		t.Fatal("expected connection refused to be classified as transient")
	}

	var infoCalls atomic.Int32
	qb := NewQBittorrent("http://qb.local", "admin", "secret", "Ani-Go")
	qb.listRetryBackoff = 10 * time.Millisecond
	qb.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/v2/auth/login" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("Ok.")),
					Header:     make(http.Header),
				}, nil
			}
			if infoCalls.Add(1) == 1 {
				return nil, errString("dial tcp 127.0.0.1:8080: connect: connection refused")
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`[{"hash":"refused-recovered","name":"OK","state":"downloading","progress":0.9}]`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected List to retry connection refused and succeed, got %v", err)
	}
	if len(tasks) != 1 || tasks[0].Hash != "refused-recovered" || infoCalls.Load() != 2 {
		t.Fatalf("unexpected retry outcome: tasks=%+v calls=%d", tasks, infoCalls.Load())
	}
}
