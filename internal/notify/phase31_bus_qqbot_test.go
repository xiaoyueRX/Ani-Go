package notify

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openPhase31NotifyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := EnsureSchema(db); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	return db
}

func encryptQQSecretForTest(t *testing.T, key [32]byte, plaintext string) string {
	t.Helper()
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("cipher.NewGCM: %v", err)
	}
	iv := []byte("123456789012")
	ct := gcm.Seal(nil, iv, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(append(iv, ct...))
}

func TestPhase31_ChannelCRUDAndTestChannel(t *testing.T) {
	ctx := context.Background()
	db := openPhase31NotifyDB(t)

	var failWebhook bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failWebhook {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	bus := NewBus(db, WithHTTPClient(srv.Client()))

	// Validation errors on CreateChannel
	if _, err := bus.CreateChannel(ctx, ChannelCreateInput{Name: " ", Type: ChannelWebhook}); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty name should fail validation: %v", err)
	}
	if _, err := bus.CreateChannel(ctx, ChannelCreateInput{Name: "bad", Type: "unknown"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown type should fail validation: %v", err)
	}
	if _, err := bus.CreateChannel(ctx, ChannelCreateInput{
		Name:   "bad-cfg",
		Type:   ChannelWebhook,
		Config: map[string]any{"url": "ftp://invalid"},
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid config should fail validation: %v", err)
	}
	if _, err := bus.CreateChannel(ctx, ChannelCreateInput{
		Name:   "bad-ev",
		Type:   ChannelWebhook,
		Config: map[string]any{"url": srv.URL},
		Events: []string{"not.an.event"},
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid event should fail validation: %v", err)
	}

	// Create valid channel
	enabled := true
	created, err := bus.CreateChannel(ctx, ChannelCreateInput{
		Name:    "Primary Hook",
		Type:    ChannelWebhook,
		Enabled: &enabled,
		Config:  map[string]any{"url": srv.URL, "secret": "s3cr3t"},
		Events:  []string{EventMediaImported, EventMediaImported, " "},
	})
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}
	if created.ID == 0 || len(created.Events) != 1 || created.Events[0] != EventMediaImported {
		t.Fatalf("unexpected created channel: %+v", created)
	}

	// ListChannels & GetChannel
	list, err := bus.ListChannels(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListChannels = %v, %v", list, err)
	}
	got, err := bus.GetChannel(ctx, created.ID)
	if err != nil || got.Name != "Primary Hook" {
		t.Fatalf("GetChannel = %+v, %v", got, err)
	}
	if _, err := bus.GetChannel(ctx, 99999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetChannel missing = %v, want ErrNotFound", err)
	}

	// TestChannel success and failure
	res, err := bus.TestChannel(ctx, created.ID, "", "")
	if err != nil || !res.Success {
		t.Fatalf("TestChannel success failed: %+v, %v", res, err)
	}
	failWebhook = true
	resFail, err := bus.TestChannel(ctx, created.ID, "Custom", "Body")
	if err != nil || resFail.Success || resFail.Error == "" {
		t.Fatalf("TestChannel failure expected error result: %+v, %v", resFail, err)
	}
	if _, err := bus.TestChannel(ctx, 99999, "", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("TestChannel missing = %v, want ErrNotFound", err)
	}

	// UpdateChannel: validation errors + rename + type change
	emptyName := "  "
	if _, err := bus.UpdateChannel(ctx, created.ID, ChannelUpdateInput{Name: &emptyName}); !errors.Is(err, ErrValidation) {
		t.Fatalf("UpdateChannel empty name = %v", err)
	}
	badType := "nope"
	if _, err := bus.UpdateChannel(ctx, created.ID, ChannelUpdateInput{Type: &badType}); !errors.Is(err, ErrValidation) {
		t.Fatalf("UpdateChannel bad type = %v", err)
	}
	newName := "WeCom Hook"
	newType := ChannelWeCom
	disabled := false
	newEvents := []string{EventFaultBGMToken401}
	updated, err := bus.UpdateChannel(ctx, created.ID, ChannelUpdateInput{
		Name:    &newName,
		Type:    &newType,
		Enabled: &disabled,
		Config:  map[string]any{"webhook_url": srv.URL},
		Events:  &newEvents,
	})
	if err != nil || updated.Name != newName || updated.Type != ChannelWeCom || updated.Enabled {
		t.Fatalf("UpdateChannel failed: %+v, %v", updated, err)
	}
	if _, err := bus.UpdateChannel(ctx, 99999, ChannelUpdateInput{Name: &newName}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateChannel missing = %v", err)
	}

	// DeleteChannel
	if err := bus.DeleteChannel(ctx, created.ID); err != nil {
		t.Fatalf("DeleteChannel failed: %v", err)
	}
	if err := bus.DeleteChannel(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteChannel second time = %v, want ErrNotFound", err)
	}
}

func TestPhase31_ResetCooldownsAndAlertsLifecycle(t *testing.T) {
	ctx := context.Background()
	db := openPhase31NotifyDB(t)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	bus := NewBus(db, WithClock(func() time.Time { return now }))

	ev := Event{
		Type:      EventFaultQueueStalled,
		Title:     "Stalled",
		Message:   "Queue stalled",
		DedupeKey: "stalled-1",
	}
	r1 := bus.Emit(ctx, ev)
	r2 := bus.Emit(ctx, ev)
	if r1.Suppressed || !r2.Suppressed {
		t.Fatalf("expected second fault emit suppressed: r1=%+v r2=%+v", r1, r2)
	}

	bus.ResetCooldowns()
	r3 := bus.Emit(ctx, ev)
	if r3.Suppressed {
		t.Fatalf("expected emit after ResetCooldowns not suppressed: %+v", r3)
	}

	// Also emit a media event for filtering
	bus.Emit(ctx, Event{Type: EventMediaImported, Title: "Imported", Message: "EP01"})

	all, err := bus.ListAlerts(ctx, AlertListQuery{Limit: -1, Offset: -5})
	if err != nil || all.Total < 2 || all.UnreadCount != all.Total || len(all.Alerts) != int(all.Total) {
		t.Fatalf("ListAlerts all = %+v, %v", all, err)
	}
	initTotal := all.Total

	filtered, err := bus.ListAlerts(ctx, AlertListQuery{Limit: 999, UnreadOnly: true, EventType: EventMediaImported})
	if err != nil || filtered.Total != 1 || len(filtered.Alerts) != 1 {
		t.Fatalf("ListAlerts filtered = %+v, %v", filtered, err)
	}

	// MarkAlertRead (normal, idempotent, missing)
	unread, err := bus.MarkAlertRead(ctx, filtered.Alerts[0].ID)
	if err != nil || unread != initTotal-1 {
		t.Fatalf("MarkAlertRead = %d, %v", unread, err)
	}
	unread2, err := bus.MarkAlertRead(ctx, filtered.Alerts[0].ID)
	if err != nil || unread2 != initTotal-1 {
		t.Fatalf("MarkAlertRead idempotent = %d, %v", unread2, err)
	}
	if _, err := bus.MarkAlertRead(ctx, 99999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkAlertRead missing = %v, want ErrNotFound", err)
	}

	// MarkAllAlertsRead
	n, err := bus.MarkAllAlertsRead(ctx)
	if err != nil || n != initTotal-1 {
		t.Fatalf("MarkAllAlertsRead = %d, %v", n, err)
	}
	finalUnread, err := bus.UnreadCount(ctx)
	if err != nil || finalUnread != 0 {
		t.Fatalf("UnreadCount = %d, %v", finalUnread, err)
	}
}

func TestPhase31_MetaInfoAndTypeHelpers(t *testing.T) {
	if len(AllEventTypes()) < 7 || len(AllEventTypeNames()) != len(AllEventTypes()) {
		t.Fatalf("unexpected event metadata counts")
	}
	if len(AllChannelTypes()) < 6 {
		t.Fatalf("unexpected channel metadata count")
	}
	for _, tc := range []struct {
		ev      string
		valid   bool
		fault   bool
		sev     string
		labelZH string
	}{
		{EventMediaImported, true, false, SeverityInfo, "新番入库"},
		{EventFaultBGMToken401, true, true, SeverityError, "BGM Token 失效 (401)"},
		{"fault.custom", false, true, SeverityWarning, "fault.custom"},
		{"custom.other", false, false, SeverityInfo, "custom.other"},
	} {
		if got := IsValidEventType(tc.ev); got != tc.valid {
			t.Errorf("IsValidEventType(%q)=%v want %v", tc.ev, got, tc.valid)
		}
		if got := IsFaultEvent(tc.ev); got != tc.fault {
			t.Errorf("IsFaultEvent(%q)=%v want %v", tc.ev, got, tc.fault)
		}
		if got := DefaultSeverityFor(tc.ev); got != tc.sev {
			t.Errorf("DefaultSeverityFor(%q)=%q want %q", tc.ev, got, tc.sev)
		}
		if got := EventLabelZH(tc.ev); got != tc.labelZH {
			t.Errorf("EventLabelZH(%q)=%q want %q", tc.ev, got, tc.labelZH)
		}
	}
	if normalizeSeverity("ERROR", EventMediaImported) != SeverityError || normalizeSeverity("bogus", EventFaultBGMToken401) != SeverityError {
		t.Errorf("normalizeSeverity mismatch")
	}
	if !IsValidChannelType("QQBOT") || IsValidChannelType("carrier_pigeon") {
		t.Errorf("IsValidChannelType mismatch")
	}

	// toString / toInt / toBool
	if toString(nil) != "" || toString("a") != "a" || toString(float32(1.5)) != "1.5" ||
		toString(float64(2.5)) != "2.5" || toString(7) != "7" || toString(int64(9)) != "9" || toString(true) != "true" {
		t.Errorf("toString mismatch")
	}
	if toInt(3) != 3 || toInt(int64(4)) != 4 || toInt(float64(5)) != 5 || toInt(float32(6)) != 6 || toInt("42") != 42 || toInt("bad") != 0 {
		t.Errorf("toInt mismatch")
	}
	if !toBool(true) || !toBool("TRUE") || toBool("false") || toBool(123) {
		t.Errorf("toBool mismatch")
	}
}

func TestPhase31_QQBotHelpersPortalAndBindPoll(t *testing.T) {
	// chunkQQText
	if c := chunkQQText("   ", 10); len(c) != 1 || c[0] != "" {
		t.Fatalf("chunkQQText blank = %v", c)
	}
	if c := chunkQQText("你好世界", 10); len(c) != 1 || c[0] != "你好世界" {
		t.Fatalf("chunkQQText short = %v", c)
	}
	if c := chunkQQText("一二三四五六七", 3); len(c) != 3 || c[0] != "一二三" || c[2] != "七" {
		t.Fatalf("chunkQQText split = %v", c)
	}

	// qqBusinessCode & qqBusinessMessage
	for _, tc := range []struct {
		m    map[string]any
		code int64
		ok   bool
	}{
		{map[string]any{"code": float64(100)}, 100, true},
		{map[string]any{"retcode": int64(200)}, 200, true},
		{map[string]any{"errcode": 300}, 300, true},
		{map[string]any{"errno": json.Number("400")}, 400, true},
		{map[string]any{"code": "500"}, 500, true},
		{map[string]any{"code": nil}, 0, false},
	} {
		got, ok := qqBusinessCode(tc.m)
		if got != tc.code || ok != tc.ok {
			t.Errorf("qqBusinessCode(%v) = (%d,%v), want (%d,%v)", tc.m, got, ok, tc.code, tc.ok)
		}
	}
	if qqBusinessMessage(map[string]any{"errmsg": "bad"}) != "bad" || qqBusinessMessage(map[string]any{}) != "未知错误" {
		t.Errorf("qqBusinessMessage mismatch")
	}

	// qqPortalPost & QQBindPoll with httptest
	origPortal := qqPortalBaseURL
	defer func() {
		qqPortalBaseURL = origPortal
		qqBindMu.Lock()
		clear(qqBindSessions)
		qqBindMu.Unlock()
	}()

	var handler func(http.ResponseWriter, *http.Request)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, r)
	}))
	defer srv.Close()
	qqPortalBaseURL = srv.URL
	ctx := context.Background()

	// qqPortalPost error branches
	handler = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("not-json"))
	}
	if _, err := qqPortalPost(ctx, srv.Client(), "/test", map[string]string{}); err == nil || !strings.Contains(err.Error(), "非 JSON") {
		t.Fatalf("expected non-JSON error, got %v", err)
	}
	handler = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":4001,"msg":"bad param"}`))
	}
	if _, err := qqPortalPost(ctx, srv.Client(), "/test", map[string]string{}); err == nil || !strings.Contains(err.Error(), "4001") {
		t.Fatalf("expected business code error, got %v", err)
	}
	handler = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{}`))
	}
	if _, err := qqPortalPost(ctx, srv.Client(), "/test", map[string]string{}); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}

	// QQBindPoll session missing / empty / expired
	if res, _ := QQBindPoll(ctx, srv.Client(), ""); res.State != "error" {
		t.Fatalf("empty session should error: %+v", res)
	}
	if res, _ := QQBindPoll(ctx, srv.Client(), "missing"); res.State != "error" {
		t.Fatalf("missing session should error: %+v", res)
	}

	var key [32]byte
	for i := range key {
		key[i] = byte(i + 1)
	}
	qqBindMu.Lock()
	qqBindSessions["expired"] = qqBindSession{taskID: "t-exp", aesKey: key, createdAt: time.Now().Add(-qqBindTTL - time.Minute)}
	qqBindSessions["active"] = qqBindSession{taskID: "t-act", aesKey: key, createdAt: time.Now()}
	qqBindMu.Unlock()

	if res, _ := QQBindPoll(ctx, srv.Client(), "expired"); res.State != "expired" {
		t.Fatalf("expired session should return expired: %+v", res)
	}

	// status=1 scanned, status=0 waiting, business code != 0 error, status=3 expired
	handler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"status":1}}`))
	}
	if res, _ := QQBindPoll(ctx, srv.Client(), "active"); res.State != "scanned" {
		t.Fatalf("expected scanned: %+v", res)
	}
	handler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"status":"0"}}`))
	}
	if res, _ := QQBindPoll(ctx, srv.Client(), "active"); res.State != "waiting" {
		t.Fatalf("expected waiting: %+v", res)
	}
	handler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":5001,"msg":"server busy"}`))
	}
	if res, _ := QQBindPoll(ctx, srv.Client(), "active"); res.State != "error" {
		t.Fatalf("expected error on biz code: %+v", res)
	}
	handler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"status":3}}`))
	}
	if res, _ := QQBindPoll(ctx, srv.Client(), "active"); res.State != "expired" {
		t.Fatalf("expected expired on status=3: %+v", res)
	}

	// status=2 bound with AES-GCM encrypted secret
	qqBindMu.Lock()
	qqBindSessions["bind-ok"] = qqBindSession{taskID: "t-ok", aesKey: key, createdAt: time.Now()}
	qqBindMu.Unlock()
	encSecret := encryptQQSecretForTest(t, key, "my-qq-secret")
	handler = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"status":             2,
				"bot_appid":          "102030",
				"bot_encrypt_secret": encSecret,
				"user_openid":        "openid-xyz",
			},
		})
	}
	if res, _ := QQBindPoll(ctx, srv.Client(), "bind-ok"); res.State != "bound" || res.AppSecret != "my-qq-secret" || res.AppID != "102030" {
		t.Fatalf("expected bound: %+v", res)
	}

	// doJSONPost with custom header & secret redaction
	var gotHeader string
	handler = func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Test")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"created":true}`))
	}
	status, body, err := doJSONPost(ctx, srv.Client(), srv.URL+"/post", []byte(`{"a":1}`), map[string]string{"X-Test": "ok"})
	if err != nil || status != http.StatusCreated || gotHeader != "ok" || !strings.Contains(string(body), "created") {
		t.Fatalf("doJSONPost = (%d, %q, %v)", status, string(body), err)
	}
	if _, _, err := doJSONPost(ctx, srv.Client(), "http://127.0.0.1:1/secret-token-xyz", []byte(`{}`), nil, "secret-token-xyz"); err == nil || strings.Contains(err.Error(), "secret-token-xyz") {
		t.Fatalf("doJSONPost should redact secret on transport error, got %v", err)
	}
}

func TestPhase31_QQBotSendAndTokenBranches(t *testing.T) {
	origTokenURL := qqTokenURL
	origAPIURL := qqAPIBaseURL
	defer func() {
		qqTokenURL = origTokenURL
		qqAPIBaseURL = origAPIURL
		qqTokenMu.Lock()
		qqTokenCache = nil
		qqTokenMu.Unlock()
	}()

	var tokenHandler, apiHandler func(http.ResponseWriter, *http.Request)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/token") {
			tokenHandler(w, r)
			return
		}
		apiHandler(w, r)
	}))
	defer srv.Close()
	qqTokenURL = srv.URL + "/token"
	qqAPIBaseURL = srv.URL
	ctx := context.Background()

	p := &qqbotPlugin{}
	if p.Type() != ChannelQQBot {
		t.Fatalf("unexpected type: %s", p.Type())
	}
	// Validate errors
	if err := p.Validate(map[string]any{}); err == nil {
		t.Fatal("missing app_id should fail")
	}
	if err := p.Validate(map[string]any{"app_id": "1"}); err == nil {
		t.Fatal("missing app_secret should fail")
	}
	if err := p.Validate(map[string]any{"app_id": "1", "app_secret": "s"}); err == nil {
		t.Fatal("missing user_openid should fail")
	}

	// Token failure branches
	qqTokenMu.Lock()
	qqTokenCache = nil
	qqTokenMu.Unlock()
	tokenHandler = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":1001,"msg":"bad secret"}`))
	}
	if _, err := getQQAccessToken(ctx, srv.Client(), "app1", "sec1"); err == nil {
		t.Fatal("expected token error")
	}
	tokenHandler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"expires_in":"120"}`))
	}
	if _, err := getQQAccessToken(ctx, srv.Client(), "app1", "sec1"); err == nil {
		t.Fatal("expected missing access_token error")
	}

	// Token success + cache hit
	tokenHandler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tok-1","expires_in":"7200"}`))
	}
	cfg := map[string]any{"app_id": "app1", "app_secret": "sec1", "user_openid": "uid1"}
	ev := Event{Type: EventMediaImported, Severity: SeverityInfo, Title: "Test", Message: strings.Repeat("A", 4000)}

	// Send 40054004 friend error
	apiHandler = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":40054004,"message":"not friend"}`))
	}
	if err := p.Send(ctx, srv.Client(), cfg, ev); err == nil || !strings.Contains(err.Error(), "40054004") {
		t.Fatalf("expected 40054004 error, got %v", err)
	}

	// Send missing id error
	apiHandler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0}`))
	}
	if err := p.Send(ctx, srv.Client(), cfg, ev); err == nil || !strings.Contains(err.Error(), "缺少消息 ID") {
		t.Fatalf("expected missing id error, got %v", err)
	}

	// Send success (multi-chunk)
	apiHandler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"msg-123"}`))
	}
	if err := p.Send(ctx, srv.Client(), cfg, ev); err != nil {
		t.Fatalf("expected multi-chunk Send success, got %v", err)
	}
}

func TestPhase31_NilDBAndChannelHelpers(t *testing.T) {
	ctx := context.Background()
	if err := EnsureSchema(nil); err == nil {
		t.Fatal("EnsureSchema(nil) should fail")
	}

	// Nil-DB Bus error branches (database.DB is nil in isolated notify tests)
	nilBus := NewBus(nil)
	if _, err := nilBus.ListChannels(ctx); err == nil {
		t.Error("ListChannels nil db should fail")
	}
	if _, err := nilBus.GetChannel(ctx, 1); err == nil {
		t.Error("GetChannel nil db should fail")
	}
	if _, err := nilBus.CreateChannel(ctx, ChannelCreateInput{Name: "a", Type: ChannelWebhook}); err == nil {
		t.Error("CreateChannel nil db should fail")
	}
	if _, err := nilBus.UpdateChannel(ctx, 1, ChannelUpdateInput{}); err == nil {
		t.Error("UpdateChannel nil db should fail")
	}
	if err := nilBus.DeleteChannel(ctx, 1); err == nil {
		t.Error("DeleteChannel nil db should fail")
	}
	if _, err := nilBus.TestChannel(ctx, 1, "", ""); err == nil {
		t.Error("TestChannel nil db should fail")
	}
	if _, err := nilBus.ListAlerts(ctx, AlertListQuery{}); err == nil {
		t.Error("ListAlerts nil db should fail")
	}
	if _, err := nilBus.UnreadCount(ctx); err == nil {
		t.Error("UnreadCount nil db should fail")
	}
	if _, err := nilBus.MarkAlertRead(ctx, 1); err == nil {
		t.Error("MarkAlertRead nil db should fail")
	}
	if _, err := nilBus.MarkAllAlertsRead(ctx); err == nil {
		t.Error("MarkAllAlertsRead nil db should fail")
	}
	if err := nilBus.SetCooldownSeconds(ctx, 60); err == nil {
		t.Error("SetCooldownSeconds nil db should fail")
	}

	// configString all types
	cfg := map[string]any{
		"s":  " hi ",
		"f":  float64(3.5),
		"i":  42,
		"i6": int64(99),
		"jn": json.Number("77"),
		"b":  true,
		"n":  nil,
	}
	if configString(nil, "s") != "" || configString(cfg, "missing") != "" || configString(cfg, "n") != "" ||
		configString(cfg, "s") != "hi" || configString(cfg, "f") != "3.5" || configString(cfg, "i") != "42" ||
		configString(cfg, "i6") != "99" || configString(cfg, "jn") != "77" || configString(cfg, "b") != "true" {
		t.Errorf("configString mismatch")
	}

	// MaskConfig across all channel types
	for _, tc := range []struct {
		typ string
		cfg map[string]any
	}{
		{ChannelWebhook, map[string]any{"url": "https://example.com/hook", "secret": "s1"}},
		{ChannelTelegram, map[string]any{"bot_token": "tok", "chat_id": "123", "api_base": "https://api.telegram.org"}},
		{ChannelWeCom, map[string]any{"webhook_url": "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc"}},
		{ChannelFeishu, map[string]any{"webhook_url": "https://open.feishu.cn/open-apis/bot/v2/hook/xyz", "secret": "fsec"}},
		{ChannelBark, map[string]any{"server_url": "https://api.day.app", "device_key": "devkey"}},
		{ChannelQQBot, map[string]any{"app_id": "1", "app_secret": "s", "user_openid": "u"}},
	} {
		masked, secrets, _ := MaskConfig(tc.typ, tc.cfg)
		if masked == nil || len(secrets) == 0 {
			t.Errorf("MaskConfig(%s) expected masked secrets", tc.typ)
		}
	}

	// telegramPlugin.Validate error branches
	tp := &telegramPlugin{}
	if err := tp.Validate(map[string]any{}); err == nil {
		t.Error("telegram missing token should fail")
	}
	if err := tp.Validate(map[string]any{"bot_token": "t"}); err == nil {
		t.Error("telegram missing chat_id should fail")
	}
	if err := tp.Validate(map[string]any{"bot_token": "t", "chat_id": "1", "api_base": "ftp://bad"}); err == nil {
		t.Error("telegram bad api_base should fail")
	}

	// decryptQQClientSecret error branches
	var key [32]byte
	if _, err := decryptQQClientSecret("!!!not-base64!!!", key); err == nil {
		t.Error("invalid base64 should fail")
	}
	if _, err := decryptQQClientSecret(base64.StdEncoding.EncodeToString([]byte("short")), key); err == nil {
		t.Error("short payload should fail")
	}
	if _, err := decryptQQClientSecret(base64.StdEncoding.EncodeToString(make([]byte, 40)), key); err == nil {
		t.Error("bad gcm tag should fail")
	}
}
