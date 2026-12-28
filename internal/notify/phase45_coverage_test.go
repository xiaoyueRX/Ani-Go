package notify

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhase45_ChannelsHelpersAndDoJSONPost(t *testing.T) {
	if sanitizeError(nil, "sec") != nil {
		t.Fatalf("expected nil for nil error")
	}
	if err := validateHTTPURL("ftp://example.com", "url"); err == nil {
		t.Fatalf("expected scheme error for ftp")
	}
	if err := validateHTTPURL("https:///nohost", "url"); err == nil {
		t.Fatalf("expected host error")
	}
	if got := secretFieldsForChannel("unknown_type"); len(got) != 0 {
		t.Fatalf("expected empty secretFields for unknown, got %v", got)
	}
	for _, ct := range []string{ChannelWebhook, ChannelTelegram, ChannelWeCom, ChannelFeishu, ChannelBark, ChannelQQBot, "unknown"} {
		_ = optionalSecretFieldsForChannel(ct)
	}

	merged := MergeConfigSecrets(ChannelWebhook, map[string]any{"url": "https://a.example", "secret": "old-sec"}, map[string]any{"url": "https://b.example", "secret": "********"})
	if merged["secret"] != "old-sec" {
		t.Fatalf("expected masked secret preserved, got %v", merged["secret"])
	}
	if got := MergeConfigSecrets(ChannelWebhook, nil, nil); len(got) != 0 {
		t.Fatalf("expected empty map for nil inputs")
	}

	// doJSONPost with nil client: redirect > 5 fails, cross-host redirect strips sensitive headers
	redirectCount := 0
	var redirectSrv *httptest.Server
	redirectSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectCount++
		http.Redirect(w, r, redirectSrv.URL+"/loop", http.StatusFound)
	}))
	defer redirectSrv.Close()
	if _, _, err := doJSONPost(context.Background(), nil, redirectSrv.URL, []byte(`{}`), map[string]string{"Authorization": "Bearer secret-tok"}, "secret-tok"); err == nil {
		t.Fatalf("expected too many redirects error")
	}

	// Cross-host redirect strips Authorization & X-Ani-Go-Signature
	var capturedAuth, capturedSig string
	dstSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		capturedSig = r.Header.Get("X-Ani-Go-Signature")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer dstSrv.Close()
	srcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dstSrv.URL, http.StatusTemporaryRedirect)
	}))
	defer srcSrv.Close()
	status, _, err := doJSONPost(context.Background(), nil, srcSrv.URL, []byte(`{}`), map[string]string{
		"Authorization":      "Bearer secret-tok",
		"X-Ani-Go-Signature": "sha256=abc",
	})
	if err != nil || status != http.StatusOK {
		t.Fatalf("cross-host redirect failed: status=%d err=%v", status, err)
	}
	if capturedAuth != "" || capturedSig != "" {
		t.Fatalf("expected sensitive headers stripped on cross-host redirect, got auth=%q sig=%q", capturedAuth, capturedSig)
	}

	// Invalid URL in doJSONPost
	if _, _, err := doJSONPost(context.Background(), &http.Client{}, "://bad-url", []byte(`{}`), nil); err == nil {
		t.Fatalf("expected invalid URL error")
	}
}

func TestPhase45_ChannelPluginsErrorBranches(t *testing.T) {
	failClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial tcp boom secret-val")
	})}
	ev := Event{Type: "test.event", Severity: SeverityError, Title: "Title", Message: "Body"}

	// Webhook
	wh := &webhookPlugin{}
	if err := wh.Send(context.Background(), failClient, map[string]any{}, ev); err == nil {
		t.Fatalf("expected webhook validate error")
	}
	if err := wh.Send(context.Background(), failClient, map[string]any{"url": "http://example.invalid/hook", "secret": "secret-val"}, ev); err == nil || strings.Contains(err.Error(), "secret-val") {
		t.Fatalf("expected redacted webhook error, got %v", err)
	}

	// Telegram
	tg := &telegramPlugin{}
	if err := tg.Send(context.Background(), failClient, map[string]any{}, ev); err == nil {
		t.Fatalf("expected telegram validate error")
	}
	if err := tg.Send(context.Background(), failClient, map[string]any{"bot_token": "tok", "chat_id": "1", "api_base": "ftp://bad"}, ev); err == nil {
		t.Fatalf("expected telegram invalid api_base error")
	}
	if err := tg.Send(context.Background(), failClient, map[string]any{"bot_token": "tok", "chat_id": "1", "api_base": "http://example.invalid"}, ev); err == nil {
		t.Fatalf("expected telegram transport error")
	}
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bottok1/sendMessage":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
		case "/bottok2/sendMessage":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`bad gateway`))
		}
	}))
	defer tgSrv.Close()
	for _, tok := range []string{"tok1", "tok2", "tok3"} {
		if err := tg.Send(context.Background(), tgSrv.Client(), map[string]any{"bot_token": tok, "chat_id": "1", "api_base": tgSrv.URL}, ev); err == nil {
			t.Fatalf("expected telegram error for %s", tok)
		}
	}

	// WeCom
	wc := &wecomPlugin{}
	if err := wc.Send(context.Background(), failClient, map[string]any{}, ev); err == nil {
		t.Fatalf("expected wecom validate error")
	}
	if err := wc.Send(context.Background(), failClient, map[string]any{"webhook_url": "http://example.invalid/wc"}, ev); err == nil {
		t.Fatalf("expected wecom transport error")
	}
	wcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/500" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid webhook"}`))
	}))
	defer wcSrv.Close()
	for _, p := range []string{"/500", "/err"} {
		if err := wc.Send(context.Background(), wcSrv.Client(), map[string]any{"webhook_url": wcSrv.URL + p}, ev); err == nil {
			t.Fatalf("expected wecom error for %s", p)
		}
	}

	// Feishu
	fs := &feishuPlugin{}
	if err := fs.Send(context.Background(), failClient, map[string]any{}, ev); err == nil {
		t.Fatalf("expected feishu validate error")
	}
	if err := fs.Send(context.Background(), failClient, map[string]any{"webhook_url": "http://example.invalid/fs", "secret": "s1"}, ev); err == nil {
		t.Fatalf("expected feishu transport error")
	}
	fsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/code":
			_, _ = w.Write([]byte(`{"code":19021,"msg":"sign match fail"}`))
		case "/status":
			_, _ = w.Write([]byte(`{"StatusCode":19022,"StatusMessage":"bad req"}`))
		default:
			_, _ = w.Write([]byte(`{"code":0}`))
		}
	}))
	defer fsSrv.Close()
	for _, p := range []string{"/500", "/code", "/status"} {
		if err := fs.Send(context.Background(), fsSrv.Client(), map[string]any{"webhook_url": fsSrv.URL + p, "secret": "s1"}, ev); err == nil {
			t.Fatalf("expected feishu error for %s", p)
		}
	}

	// Bark
	bk := &barkPlugin{}
	if err := bk.Send(context.Background(), failClient, map[string]any{}, ev); err == nil {
		t.Fatalf("expected bark validate error")
	}
	if err := bk.Send(context.Background(), failClient, map[string]any{"push_url": "http://example.invalid/bk"}, ev); err == nil {
		t.Fatalf("expected bark transport error")
	}
	bkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/err":
			_, _ = w.Write([]byte(`{"code":400,"message":"bad device"}`))
		default:
			_, _ = w.Write([]byte(`{"code":200,"message":"success"}`))
		}
	}))
	defer bkSrv.Close()
	if err := bk.Send(context.Background(), bkSrv.Client(), map[string]any{
		"push_url":   bkSrv.URL + "/ok",
		"sound":      "bell",
		"icon":       "https://example.invalid/i.png",
		"device_key": "dk",
	}, Event{Type: "t", Severity: SeverityInfo, Title: "T"}); err != nil {
		t.Fatalf("expected bark ok, got %v", err)
	}
	for _, p := range []string{"/500", "/err"} {
		if err := bk.Send(context.Background(), bkSrv.Client(), map[string]any{"push_url": bkSrv.URL + p}, ev); err == nil {
			t.Fatalf("expected bark error for %s", p)
		}
	}
}

func TestPhase45_QQBotEdgeBranches(t *testing.T) {
	// decryptQQClientSecret error branches
	var key [32]byte
	_, _ = rand.Read(key[:])
	if _, err := decryptQQClientSecret("!!!not-base64!!!", key); err == nil {
		t.Fatalf("expected invalid base64 error")
	}
	if _, err := decryptQQClientSecret(base64.StdEncoding.EncodeToString([]byte("short")), key); err == nil {
		t.Fatalf("expected short payload error")
	}
	badPayload := make([]byte, 40)
	if _, err := decryptQQClientSecret(base64.StdEncoding.EncodeToString(badPayload), key); err == nil {
		t.Fatalf("expected decrypt failure")
	}
	// Encrypt empty whitespace secret -> should reject empty plaintext
	block, _ := aes.NewCipher(key[:])
	gcm, _ := cipher.NewGCM(block)
	iv := make([]byte, 12)
	ct := gcm.Seal(nil, iv, []byte("   "), nil)
	if _, err := decryptQQClientSecret(base64.StdEncoding.EncodeToString(append(iv, ct...)), key); err == nil {
		t.Fatalf("expected empty secret error")
	}

	// qqPortalPost & QQBindStart error branches via custom RoundTripper
	origPortal := qqPortalBaseURL
	origTokenURL := qqTokenURL
	t.Cleanup(func() {
		qqPortalBaseURL = origPortal
		qqTokenURL = origTokenURL
		qqTokenMu.Lock()
		qqTokenCache = nil
		qqTokenMu.Unlock()
	})

	portalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nonjson/lite/create_bind_task":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("not json"))
		case "/http500code/lite/create_bind_task":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":1001,"msg":"server err"}`))
		case "/http500plain/lite/create_bind_task":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{}`))
		case "/bizerr/lite/create_bind_task":
			_, _ = w.Write([]byte(`{"code":4001,"msg":"rate limited"}`))
		case "/notask/lite/create_bind_task":
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{"task_id":"tid-45"}}`))
		}
	}))
	defer portalSrv.Close()

	for _, prefix := range []string{"/nonjson", "/http500code", "/http500plain", "/bizerr", "/notask"} {
		qqPortalBaseURL = portalSrv.URL + prefix
		if _, err := QQBindStart(context.Background(), portalSrv.Client()); err == nil {
			t.Fatalf("expected QQBindStart error for %s", prefix)
		}
	}
	qqPortalBaseURL = portalSrv.URL + "/ok"
	if res, err := QQBindStart(context.Background(), portalSrv.Client()); err != nil || res.SessionID == "" {
		t.Fatalf("expected QQBindStart ok, got res=%v err=%v", res, err)
	}

	// getQQAccessToken branches
	tokSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nonjson":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("html"))
		case "/500code":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"bad secret"}`))
		case "/500plain":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{}`))
		case "/empty":
			_, _ = w.Write([]byte(`{"expires_in":"7200"}`))
		default:
			_, _ = w.Write([]byte(`{"access_token":"tok-short","expires_in":"20"}`))
		}
	}))
	defer tokSrv.Close()

	for _, p := range []string{"/nonjson", "/500code", "/500plain", "/empty"} {
		qqTokenMu.Lock()
		qqTokenCache = nil
		qqTokenMu.Unlock()
		qqTokenURL = tokSrv.URL + p
		if _, err := getQQAccessToken(context.Background(), tokSrv.Client(), "app1", "sec1"); err == nil {
			t.Fatalf("expected getQQAccessToken error for %s", p)
		}
	}
	qqTokenMu.Lock()
	qqTokenCache = nil
	qqTokenMu.Unlock()
	qqTokenURL = tokSrv.URL + "/ok"
	tok, err := getQQAccessToken(context.Background(), tokSrv.Client(), "app1", "sec1")
	if err != nil || tok != "tok-short" {
		t.Fatalf("expected tok-short, got %q err=%v", tok, err)
	}
	// Cached hit
	tok2, err := getQQAccessToken(context.Background(), &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, io.ErrUnexpectedEOF
	})}, "app1", "sec1")
	if err != nil || tok2 != "tok-short" {
		t.Fatalf("expected cached token, got %q err=%v", tok2, err)
	}
	_ = time.Now()
}
