package notifier

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func openNotifierMemDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}); err != nil {
		t.Fatalf("automigrate setting: %v", err)
	}
	return db
}

func TestDiscordAndSlackNotifiers(t *testing.T) {
	var gotBody map[string]any
	statusCode := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(statusCode)
	}))
	defer srv.Close()

	// Discord 200 & 500
	dn := NewDiscordNotifier(srv.URL)
	if dn.Name() != "Discord" {
		t.Fatalf("expected Discord name, got %q", dn.Name())
	}
	if err := dn.Send(context.Background(), "New Episode", "EP 01 ready"); err != nil {
		t.Fatalf("Discord Send 200 failed: %v", err)
	}
	if _, ok := gotBody["embeds"]; !ok {
		t.Fatalf("expected Discord embeds payload, got %+v", gotBody)
	}
	statusCode = http.StatusInternalServerError
	if err := dn.Send(context.Background(), "New Episode", "EP 01"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected Discord 500 error, got %v", err)
	}

	// Slack 200 & 400
	gotBody = nil
	statusCode = http.StatusOK
	sn := NewSlackNotifier(srv.URL)
	if sn.Name() != "Slack" {
		t.Fatalf("expected Slack name, got %q", sn.Name())
	}
	if err := sn.Send(context.Background(), "Alert", "Body text"); err != nil {
		t.Fatalf("Slack Send 200 failed: %v", err)
	}
	if _, ok := gotBody["blocks"]; !ok {
		t.Fatalf("expected Slack blocks payload, got %+v", gotBody)
	}
	statusCode = http.StatusBadRequest
	if err := sn.Send(context.Background(), "Alert", "Body text"); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected Slack 400 error, got %v", err)
	}
}

func TestTelegramLineWhatsAppMatrixNotifiers(t *testing.T) {
	// Telegram via intercepted httpClient
	tg := NewTelegramNotifier("bot-token-1", "chat-42")
	if tg.Name() != "Telegram" {
		t.Fatalf("expected Telegram, got %q", tg.Name())
	}
	var tgURL string
	var tgBody map[string]string
	tgStatus := http.StatusOK
	tg.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		tgURL = r.URL.String()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &tgBody)
		return &http.Response{StatusCode: tgStatus, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
	})}
	if err := tg.Send(context.Background(), "Title", "Msg"); err != nil {
		t.Fatalf("Telegram Send 200 failed: %v", err)
	}
	if !strings.Contains(tgURL, "/botbot-token-1/sendMessage") || tgBody["chat_id"] != "chat-42" {
		t.Fatalf("unexpected Telegram request: url=%q body=%+v", tgURL, tgBody)
	}
	tgStatus = http.StatusUnauthorized
	if err := tg.Send(context.Background(), "Title", "Msg"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected Telegram 401 error, got %v", err)
	}

	// LINE via intercepted httpClient
	ln := NewLINENotifier("line-secret", "U12345")
	if ln.Name() != "LINE" {
		t.Fatalf("expected LINE, got %q", ln.Name())
	}
	var lineAuth string
	var lineBody map[string]any
	lineStatus := http.StatusOK
	ln.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		lineAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &lineBody)
		return &http.Response{StatusCode: lineStatus, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
	})}
	if err := ln.Send(context.Background(), "T", "M"); err != nil {
		t.Fatalf("LINE Send 200 failed: %v", err)
	}
	if lineAuth != "Bearer line-secret" || lineBody["to"] != "U12345" {
		t.Fatalf("unexpected LINE auth/payload: auth=%q body=%+v", lineAuth, lineBody)
	}
	lineStatus = http.StatusForbidden
	if err := ln.Send(context.Background(), "T", "M"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected LINE 403 error, got %v", err)
	}

	// WhatsApp via intercepted httpClient
	wa := NewWhatsAppNotifier("998877", "wa-token", "+819012345678")
	if wa.Name() != "WhatsApp" {
		t.Fatalf("expected WhatsApp, got %q", wa.Name())
	}
	var waAuth, waURL string
	var waBody map[string]any
	waStatus := http.StatusOK
	wa.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		waAuth = r.Header.Get("Authorization")
		waURL = r.URL.String()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &waBody)
		return &http.Response{StatusCode: waStatus, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
	})}
	if err := wa.Send(context.Background(), "WT", "WM"); err != nil {
		t.Fatalf("WhatsApp Send 200 failed: %v", err)
	}
	if waAuth != "Bearer wa-token" || !strings.Contains(waURL, "/998877/messages") || waBody["messaging_product"] != "whatsapp" {
		t.Fatalf("unexpected WhatsApp request: auth=%q url=%q body=%+v", waAuth, waURL, waBody)
	}
	waStatus = http.StatusTooManyRequests
	if err := wa.Send(context.Background(), "WT", "WM"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected WhatsApp 429 error, got %v", err)
	}

	// Matrix via httptest server
	var mxMethod, mxAuth, mxPath string
	var mxBody map[string]string
	mxStatus := http.StatusOK
	mxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mxMethod = r.Method
		mxAuth = r.Header.Get("Authorization")
		mxPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &mxBody)
		w.WriteHeader(mxStatus)
	}))
	defer mxSrv.Close()

	mx := NewMatrixNotifier(mxSrv.URL, "mx-tok", "!room:example.org")
	if mx.Name() != "Matrix" {
		t.Fatalf("expected Matrix, got %q", mx.Name())
	}
	if err := mx.Send(context.Background(), "MT", "MM"); err != nil {
		t.Fatalf("Matrix Send 200 failed: %v", err)
	}
	if mxMethod != http.MethodPut || mxAuth != "Bearer mx-tok" || !strings.Contains(mxPath, "/_matrix/client/v3/rooms/!room:example.org/send/m.room.message/") || mxBody["msgtype"] != "m.text" {
		t.Fatalf("unexpected Matrix request: method=%q auth=%q path=%q body=%+v", mxMethod, mxAuth, mxPath, mxBody)
	}
	mxStatus = http.StatusBadGateway
	if err := mx.Send(context.Background(), "MT", "MM"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected Matrix 502 error, got %v", err)
	}
}

func TestWebhookNotifier_AllTypesAndErrors(t *testing.T) {
	var lastBody map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		_ = json.Unmarshal(raw, &lastBody)
		w.WriteHeader(status)
	}))
	defer srv.Close()

	types := []WebhookType{WebhookDiscord, WebhookWecom, WebhookFeishu, WebhookDingTalk, WebhookGeneric}
	for _, wt := range types {
		wn := NewWebhookNotifier(srv.URL, wt)
		if wn.Name() != string(wt) {
			t.Fatalf("expected webhook name %q, got %q", wt, wn.Name())
		}
		if err := wn.Send(context.Background(), "Title", "Message"); err != nil {
			t.Fatalf("Webhook(%s) Send 200 failed: %v", wt, err)
		}
		if len(lastBody) == 0 {
			t.Fatalf("Webhook(%s) sent empty JSON payload", wt)
		}
	}

	status = http.StatusServiceUnavailable
	wn := NewWebhookNotifier(srv.URL, WebhookGeneric)
	if err := wn.Send(context.Background(), "Title", "Message"); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected Webhook 503 error, got %v", err)
	}
}

func TestBuildAllNotifiers_EnvConstructors_TemplateAndEmail(t *testing.T) {
	// 1. Empty config -> 0 notifiers
	if list := BuildAllNotifiers(func(string) string { return "" }); len(list) != 0 {
		t.Fatalf("expected 0 notifiers for empty config, got %d", len(list))
	}

	// 2. Partial/invalid configs skipped (e.g., OneBot missing UID/GID, Email blank recipient list)
	invalidCfg := map[string]string{
		"ONEBOT_HOST":     "http://127.0.0.1:5700",
		"EMAIL_SMTP_HOST": "smtp.example.test",
		"EMAIL_SMTP_USER": "bot@example.test",
		"EMAIL_SMTP_TO":   " , , ",
		"SIGNAL_API_URL":  "http://127.0.0.1:8080",
		"SIGNAL_SENDER":   "+1000000",
		"SIGNAL_RECIPIENTS": " , ",
	}
	if list := BuildAllNotifiers(func(k string) string { return invalidCfg[k] }); len(list) != 0 {
		t.Fatalf("expected invalid configs skipped, got %d", len(list))
	}

	// 3. Full 18-channel configuration
	fullCfg := map[string]string{
		"TELEGRAM_BOT_TOKEN": "t", "TELEGRAM_CHAT_ID": "1",
		"DINGTALK_WEBHOOK":   "https://oapi.dingtalk.com/robot/send?access_token=x",
		"WECOM_WEBHOOK":      "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x",
		"FEISHU_WEBHOOK":     "https://open.feishu.cn/open-apis/bot/v2/hook/x",
		"ONEBOT_HOST":        "http://127.0.0.1:5700", "ONEBOT_USER_ID": "12345",
		"BARK_DEVICE_KEY":    "bark-key",
		"SERVERCHAN_KEY":     "sc-key",
		"DISCORD_WEBHOOK":    "https://discord.com/api/webhooks/1/x",
		"SLACK_WEBHOOK":      "https://hooks.slack.com/services/T/B/X",
		"GOTIFY_URL":         "https://gotify.example.test", "GOTIFY_TOKEN": "gtok",
		"NTFY_TOPIC":         "anigo-topic",
		"PUSHOVER_TOKEN":     "ptok", "PUSHOVER_USER": "puser",
		"EMAIL_SMTP_HOST":    "smtp.example.test", "EMAIL_SMTP_USER": "u@example.test", "EMAIL_SMTP_TO": "a@example.test, b@example.test",
		"MATRIX_HOMESERVER":  "https://matrix.example.test", "MATRIX_TOKEN": "mtok", "MATRIX_ROOM_ID": "!r:example.test",
		"LINE_CHANNEL_TOKEN": "ltok", "LINE_USER_ID": "U1",
		"WHATSAPP_PHONE_ID":  "123", "WHATSAPP_TOKEN": "wtok", "WHATSAPP_TO": "+12345",
		"SIGNAL_API_URL":     "http://127.0.0.1:8080", "SIGNAL_SENDER": "+1000", "SIGNAL_RECIPIENTS": "+2000,+3000",
		"WECHAT_APP_ID":      "wx1", "WECHAT_APP_SECRET": "sec", "WECHAT_USER_ID": "ouid",
	}
	list := BuildAllNotifiers(func(k string) string { return fullCfg[k] })
	if len(list) != 18 {
		t.Fatalf("expected 18 notifiers, got %d", len(list))
	}

	// 4. BuildAllNotifiersFromSettingsAndEnv + NewTemplateManagerWithDB
	db := openNotifierMemDB(t)
	prevDB := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = prevDB })
	db.Create(&database.Setting{Key: "SLACK_WEBHOOK", Value: "https://hooks.slack.com/services/A/B/C"})
	t.Setenv("DISCORD_WEBHOOK", "https://discord.com/api/webhooks/2/y")
	envList := BuildAllNotifiersFromSettingsAndEnv()
	if len(envList) < 2 {
		t.Fatalf("expected >=2 notifiers from env+db, got %d", len(envList))
	}

	tm := NewTemplateManagerWithDB(db)
	if tm == nil {
		t.Fatal("expected non-nil TemplateManager from NewTemplateManagerWithDB")
	}

	// 5. Env constructors for Signal & WeChat + Name() helpers
	t.Setenv("SIGNAL_API_URL", "http://127.0.0.1:8080/")
	t.Setenv("SIGNAL_SENDER", "+15550001")
	t.Setenv("SIGNAL_RECIPIENTS", "+15550002, +15550003")
	sig := NewSignalNotifier()
	if sig.Name() != "Signal" || len(sig.Recipients) != 2 {
		t.Fatalf("unexpected Signal notifier: %+v", sig)
	}

	t.Setenv("WECHAT_APP_ID", "app-1")
	t.Setenv("WECHAT_APP_SECRET", "sec-1")
	t.Setenv("WECHAT_USER_ID", "user-1")
	t.Setenv("WECHAT_TEMPLATE_ID", "tmpl-1")
	wc := NewWeChatNotifier()
	if wc.Name() != "WeChat" || wc.apiBaseURL() != defaultWeChatBaseURL || wc.client() == nil {
		t.Fatalf("unexpected WeChat notifier: %+v", wc)
	}

	// OneBot & Push Name()
	if NewOneBotNotifier("http://127.0.0.1:5700", "", 1, 0).Name() != "QQ(OneBot)" {
		t.Fatal("unexpected OneBot Name")
	}
	if NewPushNotifier(PushBark, "https://api.day.app/push", "k", "").Name() != "bark" {
		t.Fatal("unexpected Push Name")
	}

	// 6. Email branch: default port 587, Name(), and STARTTLS missing on local fake SMTP
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 fake.local ESMTP\r\n"))
		buf := make([]byte, 512)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte("250-fake.local\r\n250 PIPELINING\r\n"))
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	enDefault := NewEmailNotifier(host, "", "u", "p", "u@test", []string{"to@test"})
	if enDefault.Name() != "Email" || enDefault.smtpPort != "587" {
		t.Fatalf("unexpected default email notifier: %+v", enDefault)
	}
	// Test sendOnConnection rejecting port 587 without STARTTLS
	en587 := NewEmailNotifier(host, "587", "u", "p", "u@test", []string{"to@test"})
	rawConn, err := net.Dial("tcp", net.JoinHostPort(host, port))
	if err != nil {
		t.Fatalf("dial local smtp: %v", err)
	}
	defer rawConn.Close()
	if err := en587.sendOnConnection(rawConn, "body", "title"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected STARTTLS error on port 587, got %v", err)
	}
}
