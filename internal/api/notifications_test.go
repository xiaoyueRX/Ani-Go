package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

func setupAuthedNotificationHandler(t *testing.T, s *Server) (http.Handler, string) {
	t.Helper()
	if err := auth.InitSecret(); err != nil {
		t.Fatalf("init jwt secret: %v", err)
	}
	user := database.User{
		Username:     "notify-admin",
		PasswordHash: "unused-hash",
		TokenVersion: 1,
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create test user: %v", err)
	}
	token, err := auth.GenerateToken(user.Username, user.TokenVersion)
	if err != nil {
		t.Fatalf("generate jwt token: %v", err)
	}
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	return auth.AuthMiddleware(mux), token
}

func doAuthedJSON(handler http.Handler, token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestNotificationsAPIRequiresAuthMiddleware(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()
	handler, _ := setupAuthedNotificationHandler(t, s)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/notifications/channels"},
		{http.MethodPost, "/api/notifications/channels"},
		{http.MethodPut, "/api/notifications/channels/1"},
		{http.MethodDelete, "/api/notifications/channels/1"},
		{http.MethodPost, "/api/notifications/channels/1/test"},
		{http.MethodGet, "/api/notifications/config"},
		{http.MethodPut, "/api/notifications/config"},
		{http.MethodGet, "/api/notifications/alerts"},
		{http.MethodGet, "/api/notifications/alerts/unread-count"},
		{http.MethodPost, "/api/notifications/alerts/1/read"},
		{http.MethodPost, "/api/notifications/alerts/read-all"},
	}

	for _, tc := range cases {
		w := doAuthedJSON(handler, "", tc.method, tc.path, `{}`)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without token expected 401, got %d (%s)", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestNotificationChannelsCRUDHotToggleAndTestPush(t *testing.T) {
	setupTestDB(t)

	var (
		gotEvent string
		gotSig   string
		gotBody  []byte
		failNext bool
	)
	mockWebhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEvent = r.Header.Get("X-Ani-Go-Event")
		gotSig = r.Header.Get("X-Ani-Go-Signature")
		gotBody, _ = io.ReadAll(r.Body)
		if failNext {
			http.Error(w, "downstream error", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mockWebhook.Close()

	s := newTestServer()
	s.SetEventNotifyBus(notify.NewBus(database.DB, notify.WithHTTPClient(mockWebhook.Client())))
	handler, token := setupAuthedNotificationHandler(t, s)

	// 1. 初始列表应返回空渠道 + 7 类事件 + 5 类渠道 + 默认 1800s 冷却
	w := doAuthedJSON(handler, token, http.MethodGet, "/api/notifications/channels", "")
	if w.Code != http.StatusOK {
		t.Fatalf("list channels expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Channels        []notify.ChannelView     `json:"channels"`
		EventTypes      []notify.EventTypeInfo   `json:"event_types"`
		ChannelTypes    []notify.ChannelTypeInfo `json:"channel_types"`
		CooldownSeconds int                      `json:"cooldown_seconds"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResp.Channels) != 0 || len(listResp.EventTypes) != 7 || len(listResp.ChannelTypes) != 6 || listResp.CooldownSeconds != 1800 {
		t.Fatalf("unexpected initial metadata: channels=%d events=%d types=%d cooldown=%d",
			len(listResp.Channels), len(listResp.EventTypes), len(listResp.ChannelTypes), listResp.CooldownSeconds)
	}

	// 2. 非法参数返回 400
	badCreate := doAuthedJSON(handler, token, http.MethodPost, "/api/notifications/channels",
		`{"name":"Bad","type":"webhook","config":{"url":"not-a-url"},"events":["media.imported"]}`)
	if badCreate.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid url, got %d", badCreate.Code)
	}

	// 3. 创建 Webhook 渠道（含 Secret），验证返回中 Secret 已脱敏
	secret := "my-api-hmac-secret"
	createBody := fmt.Sprintf(`{
		"name": "Generic Webhook",
		"type": "webhook",
		"enabled": true,
		"config": {"url": %q, "secret": %q, "headers": {"X-App": "ani-go"}},
		"events": ["media.imported", "fault.bgm_token_401"]
	}`, mockWebhook.URL+"/events", secret)
	wCreate := doAuthedJSON(handler, token, http.MethodPost, "/api/notifications/channels", createBody)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("create channel expected 201, got %d: %s", wCreate.Code, wCreate.Body.String())
	}
	if strings.Contains(wCreate.Body.String(), secret) {
		t.Fatalf("secret leaked in create response: %s", wCreate.Body.String())
	}
	var created notify.ChannelView
	if err := json.Unmarshal(wCreate.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created channel: %v", err)
	}
	if created.ID == 0 || !created.Enabled || created.Config["secret"] != notify.SecretPlaceholder {
		t.Fatalf("unexpected created view: %+v", created)
	}

	// 4. 热切换禁用渠道（仅传 enabled: false），且保留既有密钥
	wToggle := doAuthedJSON(handler, token, http.MethodPut, fmt.Sprintf("/api/notifications/channels/%d", created.ID), `{"enabled":false}`)
	if wToggle.Code != http.StatusOK {
		t.Fatalf("toggle channel expected 200, got %d: %s", wToggle.Code, wToggle.Body.String())
	}
	var toggled notify.ChannelView
	_ = json.Unmarshal(wToggle.Body.Bytes(), &toggled)
	if toggled.Enabled || toggled.Config["secret"] != notify.SecretPlaceholder {
		t.Fatalf("expected disabled with preserved secret, got %+v", toggled)
	}

	// 5. 发送测试推送（POST /api/notifications/channels/:id/test），校验保留的 HMAC 签名正确生效
	wTest := doAuthedJSON(handler, token, http.MethodPost, fmt.Sprintf("/api/notifications/channels/%d/test", created.ID), "")
	if wTest.Code != http.StatusOK {
		t.Fatalf("test channel expected 200, got %d: %s", wTest.Code, wTest.Body.String())
	}
	var testRes notify.TestChannelResult
	if err := json.Unmarshal(wTest.Body.Bytes(), &testRes); err != nil {
		t.Fatalf("decode test result: %v", err)
	}
	if !testRes.Success || testRes.EventType != notify.EventSystemTest {
		t.Fatalf("expected test success, got %+v", testRes)
	}
	if gotEvent != notify.EventSystemTest {
		t.Fatalf("mock did not receive system.test event: %q", gotEvent)
	}
	if wantSig := notify.ComputeWebhookSignature(secret, gotBody); gotSig != wantSig {
		t.Fatalf("preserved secret signature mismatch: got %q want %q", gotSig, wantSig)
	}

	// 6. 上游失败时测试接口返回 200 + success=false + error
	failNext = true
	wTestFail := doAuthedJSON(handler, token, http.MethodPost, fmt.Sprintf("/api/notifications/channels/%d/test", created.ID), `{}`)
	if wTestFail.Code != http.StatusOK {
		t.Fatalf("expected 200 on test push delivery failure, got %d", wTestFail.Code)
	}
	var failRes notify.TestChannelResult
	_ = json.Unmarshal(wTestFail.Body.Bytes(), &failRes)
	if failRes.Success || failRes.Error == "" {
		t.Fatalf("expected failed test result with error, got %+v", failRes)
	}

	// 7. 热更新故障冷却窗口配置
	wCfgPut := doAuthedJSON(handler, token, http.MethodPut, "/api/notifications/config", `{"cooldown_seconds":300}`)
	if wCfgPut.Code != http.StatusOK {
		t.Fatalf("update config expected 200, got %d: %s", wCfgPut.Code, wCfgPut.Body.String())
	}
	wCfgGet := doAuthedJSON(handler, token, http.MethodGet, "/api/notifications/config", "")
	if !strings.Contains(wCfgGet.Body.String(), `"cooldown_seconds":300`) {
		t.Fatalf("expected cooldown_seconds 300, got %s", wCfgGet.Body.String())
	}
	if wBadCfg := doAuthedJSON(handler, token, http.MethodPut, "/api/notifications/config", `{"cooldown_seconds":-5}`); wBadCfg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative cooldown, got %d", wBadCfg.Code)
	}

	// 8. 删除渠道及重复删除 404
	wDel := doAuthedJSON(handler, token, http.MethodDelete, fmt.Sprintf("/api/notifications/channels/%d", created.ID), "")
	if wDel.Code != http.StatusOK {
		t.Fatalf("delete channel expected 200, got %d", wDel.Code)
	}
	wDelAgain := doAuthedJSON(handler, token, http.MethodDelete, fmt.Sprintf("/api/notifications/channels/%d", created.ID), "")
	if wDelAgain.Code != http.StatusNotFound {
		t.Fatalf("second delete expected 404, got %d", wDelAgain.Code)
	}
}

func TestNotificationAlertsListUnreadAndMarkRead(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()
	bus := notify.NewBus(database.DB)
	s.SetEventNotifyBus(bus)
	handler, token := setupAuthedNotificationHandler(t, s)

	ctx := context.Background()
	r1 := bus.Emit(ctx, notify.Event{
		Type:    notify.EventMediaImported,
		Title:   "新番入库：电锯人",
		Message: "第 01 集整理完成",
	})
	r2 := bus.Emit(ctx, notify.Event{
		Type:    notify.EventFaultBGMToken401,
		Title:   "BGM Token 失效",
		Message: "接口返回 401",
	})
	r3 := bus.Emit(ctx, notify.Event{
		Type:    notify.EventFaultQueueStalled,
		Title:   "下载队列死种",
		Message: "2 个任务长期无速度",
	})
	if r1.AlertID == 0 || r2.AlertID == 0 || r3.AlertID == 0 {
		t.Fatalf("failed to emit seed alerts: %+v %+v %+v", r1, r2, r3)
	}

	// 查询未读计数
	wCount := doAuthedJSON(handler, token, http.MethodGet, "/api/notifications/alerts/unread-count", "")
	if wCount.Code != http.StatusOK || !strings.Contains(wCount.Body.String(), `"unread_count":3`) {
		t.Fatalf("unexpected unread count response: %d %s", wCount.Code, wCount.Body.String())
	}

	// 按 event_type 过滤
	wFiltered := doAuthedJSON(handler, token, http.MethodGet, "/api/notifications/alerts?event_type=fault.bgm_token_401", "")
	if wFiltered.Code != http.StatusOK {
		t.Fatalf("filtered list expected 200, got %d", wFiltered.Code)
	}
	var filtered notify.AlertListResult
	_ = json.Unmarshal(wFiltered.Body.Bytes(), &filtered)
	if filtered.Total != 1 || len(filtered.Alerts) != 1 || filtered.Alerts[0].ID != r2.AlertID {
		t.Fatalf("unexpected filtered alerts: %+v", filtered)
	}

	// 标记单条已读
	wReadOne := doAuthedJSON(handler, token, http.MethodPost, fmt.Sprintf("/api/notifications/alerts/%d/read", r2.AlertID), "")
	if wReadOne.Code != http.StatusOK || !strings.Contains(wReadOne.Body.String(), `"unread_count":2`) {
		t.Fatalf("mark single read failed: %d %s", wReadOne.Code, wReadOne.Body.String())
	}
	if wMissing := doAuthedJSON(handler, token, http.MethodPost, "/api/notifications/alerts/99999/read", ""); wMissing.Code != http.StatusNotFound {
		t.Fatalf("mark missing alert expected 404, got %d", wMissing.Code)
	}

	// 仅查未读列表
	wUnread := doAuthedJSON(handler, token, http.MethodGet, "/api/notifications/alerts?unread_only=true", "")
	var unreadRes notify.AlertListResult
	_ = json.Unmarshal(wUnread.Body.Bytes(), &unreadRes)
	if unreadRes.Total != 2 || unreadRes.UnreadCount != 2 {
		t.Fatalf("unexpected unread list: %+v", unreadRes)
	}

	// 全部标记已读
	wReadAll := doAuthedJSON(handler, token, http.MethodPost, "/api/notifications/alerts/read-all", "")
	if wReadAll.Code != http.StatusOK || !strings.Contains(wReadAll.Body.String(), `"updated":2`) || !strings.Contains(wReadAll.Body.String(), `"unread_count":0`) {
		t.Fatalf("mark all read failed: %d %s", wReadAll.Code, wReadAll.Body.String())
	}

	wCountFinal := doAuthedJSON(handler, token, http.MethodGet, "/api/notifications/alerts/unread-count", "")
	if !strings.Contains(wCountFinal.Body.String(), `"unread_count":0`) {
		t.Fatalf("expected final unread count 0, got %s", wCountFinal.Body.String())
	}
}

func TestTestExtendedNotifierFallsBackToEnvAndNilDB(t *testing.T) {
	var hits atomic.Int32
	mockDiscord := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer mockDiscord.Close()

	t.Setenv("DISCORD_WEBHOOK", mockDiscord.URL)
	s := newTestServer()

	// 1. DB 中无记录时回退到环境变量
	setupTestDB(t)
	if err := s.testExtendedNotifier(context.Background(), "discord", "env-test", "db-empty"); err != nil {
		t.Fatalf("expected env fallback with empty DB to succeed, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 webhook call for empty DB fallback, got %d", hits.Load())
	}

	// 2. DB 句柄为 nil 时不 panic 且回退到环境变量
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	if err := s.testExtendedNotifier(context.Background(), "discord", "nil-db-test", "env-fallback"); err != nil {
		t.Fatalf("expected env fallback with nil DB to succeed, got %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 webhook calls total after nil DB fallback, got %d", hits.Load())
	}
}
