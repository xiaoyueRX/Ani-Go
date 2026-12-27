package v2

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestEscapeMarkdownV2(t *testing.T) {
	n := NewTelegramNotifier("tok", "123")
	raw := "a_b*c[d](e)~f`g>h#i+j-k=l|m{n}o.p!q"
	got := n.escapeMarkdownV2(raw)
	want := `a\_b\*c\[d\]\(e\)\~f\` + "`" + `g\>h\#i\+j\-k\=l\|m\{n\}o\.p\!q`
	if got != want {
		t.Fatalf("escapeMarkdownV2 mismatch:\ngot:  %q\nwant: %q", got, want)
	}
	if n.escapeMarkdownV2("plain text 中文 123") != "plain text 中文 123" {
		t.Fatalf("plain text should remain unchanged")
	}
}

func TestCreateNotifiersFromConfig(t *testing.T) {
	if got := CreateNotifiersFromConfig(NotifierConfig{}); len(got) != 0 {
		t.Fatalf("expected 0 notifiers for empty config, got %d", len(got))
	}

	got := CreateNotifiersFromConfig(NotifierConfig{
		TelegramBotToken: "bot-tok",
		TelegramChatID:   "chat-1",
		DingTalkWebhook:  "https://example.com/ding",
		DingTalkSecret:   "sec",
		WeComWebhook:     "https://example.com/wecom",
		FeishuWebhook:    "https://example.com/feishu",
		OneBotHost:       "http://127.0.0.1:3000",
		OneBotUserID:     10001,
	})
	if len(got) != 5 {
		t.Fatalf("expected 5 notifiers, got %d", len(got))
	}

	// Missing chatID or missing userID/groupID should skip creating notifier
	partial := CreateNotifiersFromConfig(NotifierConfig{
		TelegramBotToken: "only-token",
		OneBotHost:       "http://127.0.0.1:3000",
	})
	if len(partial) != 0 {
		t.Fatalf("expected 0 notifiers for incomplete config, got %d", len(partial))
	}
}

func TestNotificationChannel(t *testing.T) {
	cases := map[string]string{
		"Telegram":    "telegram",
		"钉钉":          "dingtalk",
		"DingTalk":    "dingtalk",
		"企业微信":        "wecom",
		"WeCom":       "wecom",
		"飞书":          "feishu",
		"Feishu":      "feishu",
		"QQ(OneBot)":  "onebot",
		"Custom Hook": "custom hook",
		"  ":          "",
	}
	for in, want := range cases {
		if got := notificationChannel(in); got != want {
			t.Errorf("notificationChannel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPayloadHelpersAndFormatInt64(t *testing.T) {
	payload := map[string]any{
		"present": "value",
		"nilval":  nil,
		"int":     42,
		"int64":   int64(99),
		"float64": float64(3.14),
		"numstr":  " 12345 ",
		"badstr":  "abc",
	}
	if !hasPayloadKey(payload, "present") {
		t.Fatalf("expected present key")
	}
	if hasPayloadKey(payload, "missing") {
		t.Fatalf("missing key should return false")
	}
	if !hasPayloadKey(payload, "nilval") {
		t.Fatalf("existing nil key should return true")
	}
	if hasPayloadKey(nil, "present") {
		t.Fatalf("nil payload should return false")
	}

	for _, key := range []string{"int", "int64", "float64"} {
		if !isNumeric(payload[key]) {
			t.Errorf("expected isNumeric(%s)=true", key)
		}
	}
	for _, v := range []any{nil, "abc", "", " 12345 ", struct{}{}} {
		if isNumeric(v) {
			t.Errorf("expected isNumeric(%#v)=false", v)
		}
	}

	if got := formatInt64(int64(1234)); got != "1.2 KB" {
		t.Errorf("formatInt64(int64) = %q, want 1.2 KB", got)
	}
	if got := formatInt64(567); got != "567 B" {
		t.Errorf("formatInt64(int) = %q, want 567 B", got)
	}
	if got := formatInt64(float64(89)); got != "89 B" {
		t.Errorf("formatInt64(float64) = %q, want 89 B", got)
	}
	if got := formatInt64("42"); got != "0" {
		t.Errorf("formatInt64(string) = %q, want 0", got)
	}
}

func TestTemplateContextToMapAndIsEmptyValue(t *testing.T) {
	tc := TemplateContext{
		EventType: "download_completed",
		Title:     "葬送的芙莉莲",
		Episode:   12,
		Season:    1,
		Size:      "1.0 GB",
		RawSize:   1024,
	}
	m := tc.ToMap()
	if m["Title"] != "葬送的芙莉莲" {
		t.Fatalf("unexpected Title mapping: %#v", m)
	}
	if m["Episode"] != 12 || m["Season"] != 1 || m["RawSize"] != int64(1024) {
		t.Fatalf("unexpected Episode/Season/RawSize mapping: %#v", m)
	}
	if m["EventType"] != "download_completed" {
		t.Fatalf("unexpected EventType mapping: %#v", m)
	}

	empties := []any{nil, "", "   ", 0, int64(0), float64(0), false}
	for _, v := range empties {
		if !isEmptyValue(v) {
			t.Errorf("expected isEmptyValue(%#v)=true", v)
		}
	}
	nonEmpties := []any{"ok", 1, true, []int{1}, map[string]int{"a": 1}}
	for _, v := range nonEmpties {
		if isEmptyValue(v) {
			t.Errorf("expected isEmptyValue(%#v)=false", v)
		}
	}
}

func TestPrepareTemplateData(t *testing.T) {
	// Struct input gets converted to map with defaults
	tc := TemplateContext{Title: "Demo_Title", Episode: 3}
	got, ok := prepareTemplateData("download_completed", "telegram", tc).(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", prepareTemplateData("download_completed", "telegram", tc))
	}
	if got["Title"] != "Demo_Title" {
		t.Fatalf("missing Title in prepared data: %#v", got)
	}
	if got["EventType"] != "download_completed" || got["Channel"] != "telegram" || got["Timestamp"] == "" {
		t.Fatalf("expected EventType, Channel and Timestamp metadata, got %#v", got)
	}

	// Map input should preserve custom fields without mutating caller map
	orig := map[string]any{"custom": "hello"}
	res, ok := prepareTemplateData("test", "feishu", orig).(map[string]any)
	if !ok || res["custom"] != "hello" {
		t.Fatalf("expected custom key preserved: %#v", res)
	}
}

func TestTelegramNotifierSend(t *testing.T) {
	// Unconfigured error
	empty := NewTelegramNotifier("", "")
	if err := empty.Send(context.Background(), "t", "m"); err == nil {
		t.Fatalf("expected error for unconfigured telegram notifier")
	}

	// Success via httptest.Server + custom RoundTripper redirecting host
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	n := NewTelegramNotifier("test-token", "42")
	n.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.URL.Scheme = "http"
			clone.URL.Host = strings.TrimPrefix(srv.URL, "http://")
			return http.DefaultTransport.RoundTrip(clone)
		}),
	}

	if err := n.Send(context.Background(), "Hi_Title", "msg.1!"); err != nil {
		t.Fatalf("unexpected Send error: %v", err)
	}
	if gotBody["parse_mode"] != "MarkdownV2" || gotBody["chat_id"] != "42" {
		t.Fatalf("unexpected telegram payload: %#v", gotBody)
	}
	if !strings.Contains(gotBody["text"], `Hi\_Title`) || !strings.Contains(gotBody["text"], `msg\.1\!`) {
		t.Fatalf("expected escaped markdownV2 text, got %q", gotBody["text"])
	}

	// HTTP 500 error path
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()
	n.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.URL.Scheme = "http"
			clone.URL.Host = strings.TrimPrefix(errSrv.URL, "http://")
			return http.DefaultTransport.RoundTrip(clone)
		}),
	}
	if err := n.Send(context.Background(), "Hi", "msg"); err == nil {
		t.Fatalf("expected error on HTTP 500")
	}
}

func TestOneBotNotifierSend(t *testing.T) {
	// Missing targets
	unconfigured := NewOneBotNotifier("http://127.0.0.1:3000", "", 0, 0)
	if err := unconfigured.Send(context.Background(), "t", "m"); err == nil {
		t.Fatalf("expected error when both userID and groupID are 0")
	}

	var paths []string
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		authHeader = r.Header.Get("Authorization")
		if r.URL.Path == "/send_group_msg" && strings.Contains(r.URL.RawQuery, "fail") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","retcode":0}`))
	}))
	defer srv.Close()

	n := NewOneBotNotifier(srv.URL, "secret-tok", 1001, 2002)
	if err := n.Send(context.Background(), "Title", "Body"); err != nil {
		t.Fatalf("unexpected OneBot Send error: %v", err)
	}
	if authHeader != "Bearer secret-tok" {
		t.Fatalf("expected Bearer auth header, got %q", authHeader)
	}
	if len(paths) != 2 || paths[0] != "/send_private_msg" || paths[1] != "/send_group_msg" {
		t.Fatalf("unexpected endpoints called: %#v", paths)
	}

	// HTTP 500 partial failure
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/send_group_msg" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer failSrv.Close()
	nFail := NewOneBotNotifier(failSrv.URL, "", 1001, 2002)
	err := nFail.Send(context.Background(), "T", "B")
	if err == nil || !strings.Contains(err.Error(), "群聊失败") {
		t.Fatalf("expected group partial failure error, got %v", err)
	}
}
