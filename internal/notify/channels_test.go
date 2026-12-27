package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWebhookPluginPayloadHeadersAndSignature(t *testing.T) {
	var (
		gotMethod string
		gotHeader http.Header
		gotBody   []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotHeader = r.Header.Clone()
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	plugin := &webhookPlugin{}
	secret := "top-secret-hmac-key"
	cfg := map[string]any{
		"url":    srv.URL + "/hook",
		"secret": secret,
		"headers": map[string]string{
			"X-Custom-Source": "ani-go-test",
			"Authorization":   "Bearer custom-token",
		},
	}
	occurred := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	ev := Event{
		Type:       EventMediaImported,
		Severity:   SeverityInfo,
		Title:      "新番入库：葬送的芙莉莲",
		Message:    "第 01 集已整理完成",
		Metadata:   map[string]any{"episode": 1},
		OccurredAt: occurred,
	}

	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err != nil {
		t.Fatalf("webhook send failed: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %s", gotMethod)
	}
	if gotHeader.Get("X-Custom-Source") != "ani-go-test" {
		t.Fatalf("missing custom header: %q", gotHeader.Get("X-Custom-Source"))
	}
	if gotHeader.Get("Authorization") != "Bearer custom-token" {
		t.Fatalf("missing Authorization header")
	}
	if gotHeader.Get("X-Ani-Go-Event") != EventMediaImported {
		t.Fatalf("unexpected event header: %q", gotHeader.Get("X-Ani-Go-Event"))
	}
	if gotHeader.Get("X-Ani-Go-Timestamp") != strconv.FormatInt(occurred.Unix(), 10) {
		t.Fatalf("unexpected timestamp header: %q", gotHeader.Get("X-Ani-Go-Timestamp"))
	}
	wantSig := ComputeWebhookSignature(secret, gotBody)
	if gotHeader.Get("X-Ani-Go-Signature") != wantSig {
		t.Fatalf("signature mismatch: got %q want %q", gotHeader.Get("X-Ani-Go-Signature"), wantSig)
	}

	var decoded map[string]any
	if err := json.Unmarshal(gotBody, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if decoded["event"] != EventMediaImported || decoded["source"] != "ani-go" || decoded["title"] != ev.Title {
		t.Fatalf("unexpected payload: %+v", decoded)
	}
}

func TestTelegramPluginPayloadAndErrorRedaction(t *testing.T) {
	var (
		gotPath string
		gotBody map[string]any
		failAPI bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		if failAPI {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"description":"Bad Request: chat not found"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}))
	defer srv.Close()

	plugin := &telegramPlugin{}
	token := "123456:SENSITIVE-BOT-TOKEN"
	cfg := map[string]any{
		"bot_token": token,
		"chat_id":   "-100999888",
		"api_base":  srv.URL,
	}
	ev := Event{
		Type:       EventFaultBGMToken401,
		Severity:   SeverityError,
		Title:      "BGM Token 失效",
		Message:    "接口返回 401，请重新授权",
		OccurredAt: time.Date(2026, 12, 27, 10, 5, 0, 0, time.UTC),
	}

	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err != nil {
		t.Fatalf("telegram send failed: %v", err)
	}
	if gotPath != "/bot"+token+"/sendMessage" {
		t.Fatalf("unexpected telegram path: %s", gotPath)
	}
	if gotBody["chat_id"] != "-100999888" {
		t.Fatalf("unexpected chat_id: %v", gotBody["chat_id"])
	}
	text, _ := gotBody["text"].(string)
	if !strings.Contains(text, ev.Title) || !strings.Contains(text, EventFaultBGMToken401) {
		t.Fatalf("unexpected telegram text: %q", text)
	}

	failAPI = true
	err := plugin.Send(context.Background(), srv.Client(), cfg, ev)
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("expected api rejection error, got %v", err)
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("bot token leaked in error: %v", err)
	}

	// 验证网络错误同样不泄露 bot_token
	closedURL := srv.URL
	srv.Close()
	netErr := plugin.Send(context.Background(), &http.Client{Timeout: time.Second}, map[string]any{
		"bot_token": token,
		"chat_id":   "1",
		"api_base":  closedURL,
	}, ev)
	if netErr == nil {
		t.Fatal("expected network error")
	}
	if strings.Contains(netErr.Error(), token) {
		t.Fatalf("bot token leaked in network error: %v", netErr)
	}
}

func TestWeComPluginPayloadAndErrCode(t *testing.T) {
	var (
		gotBody map[string]any
		errCode int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode": errCode,
			"errmsg":  "invalid webhook key",
		})
	}))
	defer srv.Close()

	plugin := &wecomPlugin{}
	cfg := map[string]any{"webhook_url": srv.URL + "/cgi-bin/webhook/send?key=mock-key"}
	ev := Event{
		Type:       EventMediaWashed,
		Severity:   SeverityInfo,
		Title:      "自动洗版替换",
		Message:    "已升级至 1080p WebRip",
		OccurredAt: time.Now().UTC(),
	}

	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err != nil {
		t.Fatalf("wecom send failed: %v", err)
	}
	if gotBody["msgtype"] != "markdown" {
		t.Fatalf("expected markdown msgtype, got %v", gotBody["msgtype"])
	}
	md, _ := gotBody["markdown"].(map[string]any)
	content, _ := md["content"].(string)
	if !strings.Contains(content, EventMediaWashed) || !strings.Contains(content, ev.Message) {
		t.Fatalf("unexpected wecom markdown: %q", content)
	}

	errCode = 93000
	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("expected errcode failure, got %v", err)
	}
}

func TestFeishuPluginPayloadAndSignature(t *testing.T) {
	var (
		gotBody map[string]any
		resp    = map[string]any{"code": 0, "msg": "success"}
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	plugin := &feishuPlugin{}
	secret := "feishu-sign-secret"
	occurred := time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)
	cfg := map[string]any{
		"webhook_url": srv.URL + "/open-apis/bot/v2/hook/mock",
		"secret":      secret,
	}
	ev := Event{
		Type:       EventRelayTransferred,
		Severity:   SeverityInfo,
		Title:      "慢种中转回传完成",
		Message:    "已通过中转节点回传 1.4GB",
		OccurredAt: occurred,
	}

	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err != nil {
		t.Fatalf("feishu send failed: %v", err)
	}
	if gotBody["msg_type"] != "text" {
		t.Fatalf("unexpected msg_type: %v", gotBody["msg_type"])
	}
	if gotBody["timestamp"] != strconv.FormatInt(occurred.Unix(), 10) {
		t.Fatalf("unexpected timestamp: %v", gotBody["timestamp"])
	}
	wantSign := ComputeFeishuSignature(secret, occurred.Unix())
	if gotBody["sign"] != wantSign {
		t.Fatalf("feishu sign mismatch: got %v want %s", gotBody["sign"], wantSign)
	}

	resp = map[string]any{"code": 19021, "msg": "sign match fail"}
	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("expected feishu error, got %v", err)
	}
}

func TestBarkPluginPayloadAndSeverityLevel(t *testing.T) {
	var (
		gotBody map[string]any
		code    = 200
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": "failed"})
	}))
	defer srv.Close()

	plugin := &barkPlugin{}
	cfg := map[string]any{
		"push_url": srv.URL + "/mock-device-key",
		"group":    "AnimeOps",
		"sound":    "alarm",
	}
	ev := Event{
		Type:       EventFaultQueueStalled,
		Severity:   SeverityError,
		Title:      "下载队列死种告警",
		Message:    "3 个任务超过 2 小时无速度",
		OccurredAt: time.Now().UTC(),
	}

	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err != nil {
		t.Fatalf("bark send failed: %v", err)
	}
	if gotBody["group"] != "AnimeOps" || gotBody["sound"] != "alarm" || gotBody["level"] != "timeSensitive" {
		t.Fatalf("unexpected bark payload: %+v", gotBody)
	}
	bodyText, _ := gotBody["body"].(string)
	if !strings.Contains(bodyText, ev.Message) || !strings.Contains(bodyText, EventFaultQueueStalled) {
		t.Fatalf("unexpected bark body: %q", bodyText)
	}

	code = 400
	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected bark error, got %v", err)
	}
}

func TestMaskAndMergeConfigSecrets(t *testing.T) {
	existing := map[string]any{
		"url":    "https://example.com/hook",
		"secret": "old-hmac-secret",
		"headers": map[string]string{
			"Authorization": "Bearer real-token",
			"X-Env":         "prod",
		},
	}

	masked, secrets, hint := MaskConfig(ChannelWebhook, existing)
	if masked["secret"] != SecretPlaceholder {
		t.Fatalf("expected secret masked, got %v", masked["secret"])
	}
	if hint != "https://example.com" {
		t.Fatalf("unexpected hint: %q", hint)
	}
	if len(secrets) != 2 {
		t.Fatalf("expected 2 configured secrets, got %v", secrets)
	}
	mh := masked["headers"].(map[string]string)
	if mh["Authorization"] != SecretPlaceholder || mh["X-Env"] != "prod" {
		t.Fatalf("unexpected masked headers: %+v", mh)
	}

	// 保持占位符提交时应保留原密钥
	merged := MergeConfigSecrets(ChannelWebhook, existing, map[string]any{
		"url":    "https://example.com/hook-v2",
		"secret": SecretPlaceholder,
		"headers": map[string]any{
			"Authorization": SecretPlaceholder,
			"X-Env":         "staging",
		},
	})
	if merged["secret"] != "old-hmac-secret" {
		t.Fatalf("expected secret preserved, got %v", merged["secret"])
	}
	resolvedH := merged["headers"].(map[string]string)
	if resolvedH["Authorization"] != "Bearer real-token" || resolvedH["X-Env"] != "staging" {
		t.Fatalf("unexpected merged headers: %+v", resolvedH)
	}

	// 显式清空可选 secret
	cleared := MergeConfigSecrets(ChannelWebhook, existing, map[string]any{
		"url":          "https://example.com/hook-v2",
		"clear_secret": true,
	})
	if _, exists := cleared["secret"]; exists {
		t.Fatalf("expected secret cleared, got %+v", cleared)
	}
}
