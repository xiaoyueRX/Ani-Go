package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

type apiRoundTripFunc func(*http.Request) (*http.Response, error)

func (f apiRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestHandlePreviewRSS(t *testing.T) {
	origLookup := lookupRSSIPs
	origClientFactory := rssPreviewClientFactory
	t.Cleanup(func() {
		lookupRSSIPs = origLookup
		rssPreviewClientFactory = origClientFactory
	})

	lookupRSSIPs = func(host string) ([]net.IP, error) {
		switch host {
		case "rss.public.test":
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		default:
			return nil, errors.New("unexpected dns lookup: " + host)
		}
	}

	s := newTestServer()

	t.Run("非法或空JSON返回400", func(t *testing.T) {
		for _, body := range []string{`{invalid`, `{}`, `{"url":"   "}`} {
			req := httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(body))
			w := httptest.NewRecorder()
			s.handlePreviewRSS(w, req)
			if w.Code != http.StatusBadRequest {
				t.Errorf("body=%q got %d, want 400", body, w.Code)
			}
		}
	})

	t.Run("SSRF拦截返回400", func(t *testing.T) {
		ssrfURLs := []string{
			"http://192.168.1.1/rss.xml",
			"http://127.0.0.1/rss.xml",
			"http://169.254.169.254/latest/meta-data/",
			"file:///etc/passwd",
			"ftp://rss.public.test/rss.xml",
		}
		for _, u := range ssrfURLs {
			payload, _ := json.Marshal(map[string]string{"url": u})
			req := httptest.NewRequest(http.MethodPost, "/api/rss/preview", bytes.NewReader(payload))
			w := httptest.NewRecorder()
			s.handlePreviewRSS(w, req)
			if w.Code != http.StatusBadRequest {
				t.Errorf("ssrf url=%q got %d, want 400 (body=%s)", u, w.Code, w.Body.String())
			}
		}
	})

	t.Run("302重定向到私网或回环返回502", func(t *testing.T) {
		rssPreviewClientFactory = func() *http.Client {
			return &http.Client{
				Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					h := make(http.Header)
					h.Set("Location", "http://127.0.0.1:8080/internal")
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     h,
						Body:       io.NopCloser(strings.NewReader("")),
						Request:    req,
					}, nil
				}),
			}
		}
		req := httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://rss.public.test/redir"}`))
		w := httptest.NewRecorder()
		s.handlePreviewRSS(w, req)
		if w.Code != http.StatusBadGateway {
			t.Fatalf("got %d, want 502 (body=%s)", w.Code, w.Body.String())
		}
	})

	t.Run("大于等于5次重定向循环返回502", func(t *testing.T) {
		hops := 0
		rssPreviewClientFactory = func() *http.Client {
			return &http.Client{
				Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					hops++
					h := make(http.Header)
					h.Set("Location", fmt.Sprintf("https://rss.public.test/loop/%d", hops))
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     h,
						Body:       io.NopCloser(strings.NewReader("")),
						Request:    req,
					}, nil
				}),
			}
		}
		req := httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://rss.public.test/loop/0"}`))
		w := httptest.NewRecorder()
		s.handlePreviewRSS(w, req)
		if w.Code != http.StatusBadGateway {
			t.Fatalf("got %d, want 502 (body=%s)", w.Code, w.Body.String())
		}
	})

	t.Run("上游非200返回502", func(t *testing.T) {
		rssPreviewClientFactory = func() *http.Client {
			return &http.Client{
				Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusServiceUnavailable,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader("unavailable")),
					}, nil
				}),
			}
		}
		req := httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://rss.public.test/503"}`))
		w := httptest.NewRecorder()
		s.handlePreviewRSS(w, req)
		if w.Code != http.StatusBadGateway {
			t.Fatalf("got %d, want 502", w.Code)
		}
	})

	t.Run("非法XML返回400", func(t *testing.T) {
		rssPreviewClientFactory = func() *http.Client {
			return &http.Client{
				Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader("<rss><channel><unclosed>")),
					}, nil
				}),
			}
		}
		req := httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://rss.public.test/badxml"}`))
		w := httptest.NewRecorder()
		s.handlePreviewRSS(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400 (body=%s)", w.Code, w.Body.String())
		}
	})

	t.Run("磁链三级提取验证", func(t *testing.T) {
		rssXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Test Feed</title>
    <item>
      <title>[SubA] 番剧甲 - 01 [1080P]</title>
      <torrent><magnetURI>magnet:?xt=urn:btih:1111111111111111111111111111111111111111</magnetURI></torrent>
      <enclosure url="magnet:?xt=urn:btih:ignored" length="1024"/>
    </item>
    <item>
      <title>[SubB] 番剧乙 - 02 [1080P]</title>
      <enclosure url="magnet:?xt=urn:btih:2222222222222222222222222222222222222222" length="2048"/>
      <description>desc magnet:?xt=urn:btih:ignored2</description>
    </item>
    <item>
      <title>[SubC] 番剧丙 - 03 [1080P]</title>
      <description><![CDATA[<a href="magnet:?xt=urn:btih:3333333333333333333333333333333333333333">Download</a>]]></description>
    </item>
  </channel>
</rss>`
		rssPreviewClientFactory = func() *http.Client {
			return &http.Client{
				Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(rssXML)),
					}, nil
				}),
			}
		}
		req := httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://rss.public.test/ok.xml"}`))
		w := httptest.NewRecorder()
		s.handlePreviewRSS(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("got %d, want 200 (body=%s)", w.Code, w.Body.String())
		}
		var out struct {
			Success bool             `json:"success"`
			Total   int              `json:"total"`
			Items   []rssPreviewItem `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if !out.Success || out.Total != 3 || len(out.Items) != 3 {
			t.Fatalf("unexpected result: %+v", out)
		}
		wantMagnets := []string{
			"magnet:?xt=urn:btih:1111111111111111111111111111111111111111",
			"magnet:?xt=urn:btih:2222222222222222222222222222222222222222",
			"magnet:?xt=urn:btih:3333333333333333333333333333333333333333",
		}
		for i, want := range wantMagnets {
			if out.Items[i].Magnet != want {
				t.Errorf("item[%d] magnet = %q, want %q", i, out.Items[i].Magnet, want)
			}
		}
	})
}

func TestHandleMigrateData(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	t.Run("非POST返回405", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/migrate", nil)
		w := httptest.NewRecorder()
		s.handleMigrateData(w, req)
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("got %d, want 405", w.Code)
		}
	})

	t.Run("插件未激活返回400", func(t *testing.T) {
		pm := plugin.NewManager(nil)
		sWithPM := &Server{pluginManager: pm}
		req := httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader(`{"source_path":"data/a.db"}`))
		w := httptest.NewRecorder()
		sWithPM.handleMigrateData(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400 (body=%s)", w.Code, w.Body.String())
		}
	})

	t.Run("JSON路径穿越与越界绝对路径返回403", func(t *testing.T) {
		for _, p := range []string{"../etc/passwd", "data/../../etc/passwd", "/etc/passwd"} {
			body, _ := json.Marshal(migrateRequest{SourcePath: p})
			req := httptest.NewRequest(http.MethodPost, "/api/migrate", bytes.NewReader(body))
			w := httptest.NewRecorder()
			s.handleMigrateData(w, req)
			if w.Code != http.StatusForbidden {
				t.Errorf("source_path=%q got %d, want 403 (body=%s)", p, w.Code, w.Body.String())
			}
		}
	})

	t.Run("空source_path返回400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader(`{"source_path":""}`))
		w := httptest.NewRecorder()
		s.handleMigrateData(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", w.Code)
		}
	})

	t.Run("Multipart非法扩展名返回400", func(t *testing.T) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile("file", "bad.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte("hello"))
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/migrate", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		s.handleMigrateData(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400 (body=%s)", w.Code, w.Body.String())
		}
	})

	t.Run("Multipart超50MiB返回413且清理临时文件", func(t *testing.T) {
		origWD, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		tmpDir := t.TempDir()
		if err := os.Chdir(tmpDir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(origWD) })

		// 构造 50 MiB + 1024 B 的流式 multipart body（仍在 MaxBytesReader 51 MiB 内，触发 handler.Size > 50<<20 -> 413）
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		contentType := mw.FormDataContentType()
		go func() {
			fw, err := mw.CreateFormFile("file", "oversize.db")
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
			chunk := bytes.Repeat([]byte{'a'}, 64*1024)
			remaining := (50 << 20) + 1024
			for remaining > 0 {
				n := len(chunk)
				if remaining < n {
					n = remaining
				}
				if _, err := fw.Write(chunk[:n]); err != nil {
					_ = pw.CloseWithError(err)
					return
				}
				remaining -= n
			}
			_ = mw.Close()
			_ = pw.Close()
		}()

		req := httptest.NewRequest(http.MethodPost, "/api/migrate", pr)
		req.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		s.handleMigrateData(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("got %d, want 413 (body=%s)", w.Code, w.Body.String())
		}
		matches, _ := filepath.Glob(filepath.Join(tmpDir, "data", "upload_migrate_*"))
		if len(matches) != 0 {
			t.Fatalf("期望临时文件已清理，残留: %v", matches)
		}
	})
}

func TestHandleBangumiAuthCallback(t *testing.T) {
	setupTestDB(t)
	if err := database.DB.AutoMigrate(&database.User{}); err != nil {
		t.Fatal(err)
	}
	user := database.User{Username: "admin", PasswordHash: "x", TokenVersion: 1}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	origClient := bangumiOAuthHTTPClient
	t.Cleanup(func() { bangumiOAuthHTTPClient = origClient })

	startValidFlow := func(t *testing.T, s *Server) (string, *http.Cookie) {
		t.Helper()
		rec := httptest.NewRecorder()
		state, err := s.bgmFlows.start(rec, &auth.Claims{Username: "admin", TokenVersion: 1}, "http://example.test"+bangumiCallbackPath)
		if err != nil {
			t.Fatal(err)
		}
		cookies := rec.Result().Cookies()
		if len(cookies) == 0 {
			t.Fatal("missing state cookie")
		}
		return state, cookies[0]
	}

	t.Run("缺code返回400", func(t *testing.T) {
		s := newTestServer()
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath, nil)
		w := httptest.NewRecorder()
		s.handleBangumiAuthCallback(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", w.Code)
		}
	})

	t.Run("consume失败返回400", func(t *testing.T) {
		s := newTestServer()
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath+"?code=abc&state=invalid", nil)
		w := httptest.NewRecorder()
		s.handleBangumiAuthCallback(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", w.Code)
		}
	})

	t.Run("缺CLIENT_ID或SECRET返回500", func(t *testing.T) {
		t.Setenv("BANGUMI_CLIENT_ID", "")
		t.Setenv("BANGUMI_CLIENT_SECRET", "")
		database.DB.Where("key IN ?", []string{"BANGUMI_CLIENT_ID", "BANGUMI_CLIENT_SECRET"}).Delete(&database.Setting{})

		s := newTestServer()
		state, ck := startValidFlow(t, s)
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath+"?code=abc&state="+state, nil)
		req.AddCookie(ck)
		w := httptest.NewRecorder()
		s.handleBangumiAuthCallback(w, req)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d, want 500", w.Code)
		}
	})

	t.Run("token交换非200返回400", func(t *testing.T) {
		t.Setenv("BANGUMI_CLIENT_ID", "cid")
		t.Setenv("BANGUMI_CLIENT_SECRET", "csec")
		bangumiOAuthHTTPClient = func() *http.Client {
			return &http.Client{Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(`{"error":"bad"}`)), Header: make(http.Header)}, nil
			})}
		}
		s := newTestServer()
		state, ck := startValidFlow(t, s)
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath+"?code=abc&state="+state, nil)
		req.AddCookie(ck)
		w := httptest.NewRecorder()
		s.handleBangumiAuthCallback(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", w.Code)
		}
	})

	t.Run("空access_token返回502", func(t *testing.T) {
		t.Setenv("BANGUMI_CLIENT_ID", "cid")
		t.Setenv("BANGUMI_CLIENT_SECRET", "csec")
		bangumiOAuthHTTPClient = func() *http.Client {
			return &http.Client{Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"access_token":""}`)), Header: make(http.Header)}, nil
			})}
		}
		s := newTestServer()
		state, ck := startValidFlow(t, s)
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath+"?code=abc&state="+state, nil)
		req.AddCookie(ck)
		w := httptest.NewRecorder()
		s.handleBangumiAuthCallback(w, req)
		if w.Code != http.StatusBadGateway {
			t.Fatalf("got %d, want 502", w.Code)
		}
	})

	t.Run("v0_me失败返回502", func(t *testing.T) {
		t.Setenv("BANGUMI_CLIENT_ID", "cid")
		t.Setenv("BANGUMI_CLIENT_SECRET", "csec")
		bangumiOAuthHTTPClient = func() *http.Client {
			return &http.Client{Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.Contains(req.URL.Path, "access_token") {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"access_token":"tok123"}`)), Header: make(http.Header)}, nil
				}
				return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("err")), Header: make(http.Header)}, nil
			})}
		}
		s := newTestServer()
		state, ck := startValidFlow(t, s)
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath+"?code=abc&state="+state, nil)
		req.AddCookie(ck)
		w := httptest.NewRecorder()
		s.handleBangumiAuthCallback(w, req)
		if w.Code != http.StatusBadGateway {
			t.Fatalf("got %d, want 502", w.Code)
		}
	})

	t.Run("成功落库并302重定向", func(t *testing.T) {
		t.Setenv("BANGUMI_CLIENT_ID", "cid")
		t.Setenv("BANGUMI_CLIENT_SECRET", "csec")
		bangumiOAuthHTTPClient = func() *http.Client {
			return &http.Client{Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.Contains(req.URL.Path, "access_token") {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"access_token":"tok_ok_999"}`)), Header: make(http.Header)}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"username":"bgm_user","id":42}`)), Header: make(http.Header)}, nil
			})}
		}
		s := newTestServer()
		state, ck := startValidFlow(t, s)
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath+"?code=abc&state="+state, nil)
		req.AddCookie(ck)
		w := httptest.NewRecorder()
		s.handleBangumiAuthCallback(w, req)
		if w.Code != http.StatusFound {
			t.Fatalf("got %d, want 302 (body=%s)", w.Code, w.Body.String())
		}
		if loc := w.Header().Get("Location"); loc != "/settings?tab=bangumi&status=success" {
			t.Fatalf("Location=%q, want /settings?tab=bangumi&status=success", loc)
		}
		var setting database.Setting
		if err := database.DB.Where("key = ?", "BGMTV_USER_TOKEN").First(&setting).Error; err != nil || setting.Value != "tok_ok_999" {
			t.Fatalf("BGMTV_USER_TOKEN 未落库: %+v err=%v", setting, err)
		}
		var userSetting database.Setting
		if err := database.DB.Where("key = ?", "BGMTV_USERNAME").First(&userSetting).Error; err != nil || userSetting.Value != "bgm_user" {
			t.Fatalf("BGMTV_USERNAME 未落库: %+v err=%v", userSetting, err)
		}
	})
}

type nonFlusherWriter struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (w *nonFlusherWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}
func (w *nonFlusherWriter) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *nonFlusherWriter) WriteHeader(code int)        { w.code = code }

type failingFlusherWriter struct {
	header     http.Header
	writeCalls int
	failAt     int
}

func (w *failingFlusherWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}
func (w *failingFlusherWriter) Write(p []byte) (int, error) {
	w.writeCalls++
	if w.writeCalls >= w.failAt {
		return 0, errors.New("broken pipe")
	}
	return len(p), nil
}
func (w *failingFlusherWriter) WriteHeader(int) {}
func (w *failingFlusherWriter) Flush()          {}

type trackingEventBus struct {
	mu          sync.Mutex
	nextID      core.SubscriptionID
	subs        map[string]map[core.SubscriptionID]core.EventHandler
	subscribed  int
	unsubEvents int
}

func newTrackingEventBus() *trackingEventBus {
	return &trackingEventBus{subs: make(map[string]map[core.SubscriptionID]core.EventHandler)}
}

func (b *trackingEventBus) Publish(ev core.Event) {
	b.mu.Lock()
	var handlers []core.EventHandler
	for _, h := range b.subs[ev.Type] {
		handlers = append(handlers, h)
	}
	b.mu.Unlock()
	for _, h := range handlers {
		h(ev)
	}
}

func (b *trackingEventBus) Subscribe(eventType string, handler core.EventHandler) core.SubscriptionID {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	id := b.nextID
	if b.subs[eventType] == nil {
		b.subs[eventType] = make(map[core.SubscriptionID]core.EventHandler)
	}
	b.subs[eventType][id] = handler
	b.subscribed++
	return id
}

func (b *trackingEventBus) Unsubscribe(eventType string, id core.SubscriptionID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.subs[eventType]; m != nil {
		if _, ok := m[id]; ok {
			delete(m, id)
			b.unsubEvents++
		}
	}
}

func (b *trackingEventBus) counts() (int, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.subscribed, b.unsubEvents
}

func TestHandleEventStream(t *testing.T) {
	setupTestDB(t)
	if err := database.DB.AutoMigrate(&database.User{}); err != nil {
		t.Fatal(err)
	}
	user := database.User{Username: "sseadmin", PasswordHash: "x", TokenVersion: 2}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	validTok, err := auth.GenerateToken("sseadmin", 2)
	if err != nil {
		t.Fatal(err)
	}
	staleTok, err := auth.GenerateToken("sseadmin", 1)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("缺JWT_无效JWT_token_version不匹配均返回401", func(t *testing.T) {
		s := &Server{eventBus: newTrackingEventBus()}
		cases := []string{
			"/api/events",
			"/api/events?token=not-a-valid-jwt",
			"/api/events?token=" + staleTok,
		}
		for _, target := range cases {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			w := httptest.NewRecorder()
			s.handleEventStream(w, req)
			if w.Code != http.StatusUnauthorized {
				t.Errorf("target=%q got %d, want 401", target, w.Code)
			}
		}
	})

	t.Run("非http.Flusher返回500", func(t *testing.T) {
		s := &Server{eventBus: newTrackingEventBus()}
		req := httptest.NewRequest(http.MethodGet, "/api/events?token="+validTok, nil)
		w := &nonFlusherWriter{}
		s.handleEventStream(w, req)
		if w.code != http.StatusInternalServerError {
			t.Fatalf("got %d, want 500", w.code)
		}
	})

	t.Run("写帧失败立即退出并完成8类事件Unsubscribe", func(t *testing.T) {
		bus := newTrackingEventBus()
		s := &Server{eventBus: bus}
		req := httptest.NewRequest(http.MethodGet, "/api/events?token="+validTok, nil)
		w := &failingFlusherWriter{failAt: 1}
		s.handleEventStream(w, req)
		subCnt, unsubCnt := bus.counts()
		if subCnt != 8 || unsubCnt != 8 {
			t.Fatalf("期望订阅/退订均为 8，实际 sub=%d unsub=%d", subCnt, unsubCnt)
		}
	})

	t.Run("客户端断连立即退出且连续发布超过32条事件非阻塞不死锁", func(t *testing.T) {
		bus := newTrackingEventBus()
		s := &Server{eventBus: bus}

		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/api/events?token="+validTok, nil).WithContext(ctx)
		w := httptest.NewRecorder()

		done := make(chan struct{})
		go func() {
			defer close(done)
			s.handleEventStream(w, req)
		}()

		// 等待 8 类事件完成订阅
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			subCnt, _ := bus.counts()
			if subCnt == 8 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if subCnt, _ := bus.counts(); subCnt != 8 {
			t.Fatalf("期望 8 类事件已订阅，实际 %d", subCnt)
		}

		// 连续发布 64 条事件（>32 缓冲上限），验证非阻塞不死锁
		pubDone := make(chan struct{})
		go func() {
			defer close(pubDone)
			for i := 0; i < 64; i++ {
				bus.Publish(core.Event{
					Type:    core.EventDownloadStarted,
					Time:    time.Now(),
					Payload: map[string]any{"idx": i},
				})
			}
		}()
		select {
		case <-pubDone:
		case <-time.After(2 * time.Second):
			t.Fatal("连续发布 64 条 SSE 事件发生阻塞/死锁")
		}

		// 取消 ctx 模拟客户端断连
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("客户端断连后 handleEventStream 未及时退出")
		}

		subCnt, unsubCnt := bus.counts()
		if subCnt != 8 || unsubCnt != 8 {
			t.Fatalf("期望退订 8 类事件，实际 sub=%d unsub=%d", subCnt, unsubCnt)
		}
	})
}
