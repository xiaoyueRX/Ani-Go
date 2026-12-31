package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	v2 "github.com/xiaoyueRX/Ani-Go/internal/notifier/v2"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

type lockingTestDownloader struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (d *lockingTestDownloader) Name() string                                        { return "mock" }
func (d *lockingTestDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }
func (d *lockingTestDownloader) List(context.Context) ([]core.DownloadTask, error)  { return nil, nil }
func (d *lockingTestDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (d *lockingTestDownloader) Delete(context.Context, string, bool) error {
	d.calls.Add(1)
	if d.started != nil {
		close(d.started)
	}
	if d.release != nil {
		<-d.release
	}
	return nil
}
func (d *lockingTestDownloader) Pause(context.Context, string) error  { return nil }
func (d *lockingTestDownloader) Resume(context.Context, string) error { return nil }
func (d *lockingTestDownloader) IsAvailable(context.Context) bool     { return true }
func (d *lockingTestDownloader) GetTorrentHashByURL(context.Context, string) (string, error) {
	return "", nil
}

func TestHandleDeleteDownload_SerializesWithDeleteMu(t *testing.T) {
	dl := &lockingTestDownloader{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	srv := &Server{downloader: dl}

	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest(http.MethodDelete, "/api/downloads/abc123?delete_files=true", nil)
		req.SetPathValue("hash", "abc123")
		w := httptest.NewRecorder()
		srv.handleDeleteDownload(w, req)
		done <- w.Code
	}()

	select {
	case <-dl.started:
	case <-time.After(2 * time.Second):
		t.Fatal("delete handler did not invoke downloader.Delete")
	}

	if srv.deleteMu.TryLock() {
		srv.deleteMu.Unlock()
		t.Fatal("expected handleDeleteDownload to hold s.deleteMu while deleting")
	}
	close(dl.release)

	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("delete handler did not finish")
	}
}

type builtinTelegramStub struct{ count atomic.Int32 }

func (n *builtinTelegramStub) Name() string { return "Telegram" }
func (n *builtinTelegramStub) Send(context.Context, string, string) error {
	n.count.Add(1)
	return nil
}

func TestHandleTestNotify_BuiltInAllowedWhenExtendedPluginDisabled(t *testing.T) {
	setupTestDB(t)
	if err := database.DB.Save(&database.Setting{Key: "BARK_DEVICE_KEY", Value: "bark-key"}).Error; err != nil {
		t.Fatal(err)
	}

	pm := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(pm.StopAll)
	// Do NOT enable extended-notifiers; verify it is inactive
	if pm.IsPluginActive("extended-notifiers") {
		t.Fatal("expected extended-notifiers plugin to be inactive")
	}

	tg := &builtinTelegramStub{}
	mgr := v2.NewNotifyManager([]v2.Notifier{tg}, nil)
	mgr.Start()
	defer mgr.Stop()

	srv := &Server{notifyMgr: mgr, pluginManager: pm}

	// 1. Built-in channel (Telegram) must succeed even with extended-notifiers disabled
	w1 := httptest.NewRecorder()
	srv.handleTestNotify(w1, httptest.NewRequest(http.MethodPost, "/api/notify/test", strings.NewReader(`{"channel":"telegram"}`)))
	var resp1 struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(w1.Body.Bytes(), &resp1); err != nil || !resp1.Success {
		t.Fatalf("expected built-in telegram test to succeed, got %+v err=%v", resp1, err)
	}
	if tg.count.Load() != 1 {
		t.Fatalf("expected 1 telegram send, got %d", tg.count.Load())
	}

	// 2. Extended channel (Bark) must fail with plugin inactive error
	w2 := httptest.NewRecorder()
	srv.handleTestNotify(w2, httptest.NewRequest(http.MethodPost, "/api/notify/test", strings.NewReader(`{"channel":"bark"}`)))
	var resp2 struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &resp2); err != nil || resp2.Success || !strings.Contains(resp2.Error, "插件当前未运行") {
		t.Fatalf("expected extended bark test to be blocked when plugin inactive, got %+v err=%v", resp2, err)
	}
}

func TestHandleUpdateSettings_EmptyTokenPreservesMemoryAndReloadsMirrors(t *testing.T) {
	setupTestDB(t)
	var bgmCalls atomic.Int32
	var lastAuth atomic.Value
	lastAuth.Store("")
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bgmCalls.Add(1)
		lastAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":1,"username":"tester","nickname":"测试"}`))
	}))
	defer bgmSrv.Close()

	provider := metadata.NewBGMTVProvider("", []string{bgmSrv.URL})
	srv := &Server{md: provider}

	// 1. Seed a real token
	w := webRequest(srv, http.MethodPut, "/api/settings", `{"settings":{"BGMTV_USER_TOKEN":"tok-keep-me","BGMTV_MIRROR_DOMAINS":"`+bgmSrv.URL+`"}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("seed token failed: %d %s", w.Code, w.Body.String())
	}
	callsAfterSeed := bgmCalls.Load()

	// 2. Submit masked empty string "" + updated mirror domain
	newMirror := "https://mirror.example.invalid"
	w = webRequest(srv, http.MethodPut, "/api/settings", `{"settings":{"BGMTV_USER_TOKEN":"","BGMTV_DOMAIN":"`+newMirror+`"}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("update with empty token failed: %d %s", w.Code, w.Body.String())
	}

	// DB must still retain the token
	var st database.Setting
	if err := database.DB.Where("key = ?", "BGMTV_USER_TOKEN").First(&st).Error; err != nil || st.Value != "tok-keep-me" {
		t.Fatalf("expected DB token preserved, got %q err=%v", st.Value, err)
	}
	// In-memory provider must still retain the token
	if !provider.HasUserToken() {
		t.Fatalf("expected in-memory token preserved")
	}
	// Should not trigger extra CheckBGMToken call for empty masked token
	if bgmCalls.Load() != callsAfterSeed {
		t.Fatalf("expected no CheckBGMToken call for empty masked token, before=%d after=%d", callsAfterSeed, bgmCalls.Load())
	}
	// Mirror domains should be hot-reloaded on s.md
	mirrors := provider.MirrorDomains()
	if len(mirrors) == 0 || mirrors[0] != newMirror {
		t.Fatalf("expected mirror domains hot-reloaded to include %q first, got %v", newMirror, mirrors)
	}
	// Restore mirror to test server and verify exact Bearer token header
	provider.SetMirrorDomains([]string{bgmSrv.URL})
	lastAuth.Store("")
	if _, _, err := provider.ValidateToken(context.Background()); err != nil {
		t.Fatalf("ValidateToken failed: %v", err)
	}
	if got, _ := lastAuth.Load().(string); got != "Bearer tok-keep-me" {
		t.Fatalf("expected in-memory Bearer token preserved, got %q", got)
	}
}
