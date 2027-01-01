package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func buildMultipartMigrateReq(t *testing.T, filename string, content []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("write form content: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/migrate", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestHandleMigrateData_InvalidFilesReturn400(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	// 1. 损坏 JSON
	rec := httptest.NewRecorder()
	s.handleMigrateData(rec, buildMultipartMigrateReq(t, "ani.v2.json", []byte(`{"not":"an-array"`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("corrupt json: got %d (%s), want 400", rec.Code, rec.Body.String())
	}

	// 2. 损坏 ZIP（带 PK 魔数但内容截断）
	rec = httptest.NewRecorder()
	s.handleMigrateData(rec, buildMultipartMigrateReq(t, "backup.zip", []byte("PK\x03\x04corrupted-zip-data")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("corrupt zip: got %d (%s), want 400", rec.Code, rec.Body.String())
	}

	// 3. 不支持的 SQLite 结构（缺少 anime/episode 表）
	dbPath := filepath.Join(t.TempDir(), "wrong.db")
	wrongDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open temp sqlite: %v", err)
	}
	if err := wrongDB.Exec("CREATE TABLE dummy (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatalf("create dummy table: %v", err)
	}
	sqlDB, _ := wrongDB.DB()
	sqlDB.Close()
	rawSQLite, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read sqlite: %v", err)
	}
	rec = httptest.NewRecorder()
	s.handleMigrateData(rec, buildMultipartMigrateReq(t, "wrong.db", rawSQLite))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported sqlite: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestHandleGetLogs_RedactsCredentials(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "ani-go.log")
	rawLines := []string{
		"INFO normal line without secrets",
		"WARN request failed url=https://oapi.dingtalk.com/robot/send?access_token=dingsecret123&foo=bar",
		"WARN wecom https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=wecomkey999",
		"INFO auth header Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.supersecret.sig",
		"WARN query apikey=ak_12345 api_key=ak_67890 token=tok_abc secret=sec_xyz password=myPass123",
		"WARN tg https://api.telegram.org/bot123456:AAFakeBotToken/sendMessage",
		"WARN discord https://discord.com/api/webhooks/111222333/SecretDiscordHookToken",
		"WARN slack https://hooks.slack.com/services/T000/B000/SecretSlackTok",
		"WARN feishu https://open.feishu.cn/open-apis/bot/v2/hook/feishu-secret-uuid",
		"WARN bark https://api.day.app/MyBarkSecretKey/title",
		"WARN sct https://sctapi.ftqq.com/SCT12345SecretKey.send",
	}
	if err := os.WriteFile(logFile, []byte(strings.Join(rawLines, "\n")+"\n"), 0600); err != nil {
		t.Fatalf("write log: %v", err)
	}

	s := &Server{logPath: logFile}
	rec := httptest.NewRecorder()
	s.handleGetLogs(rec, httptest.NewRequest(http.MethodGet, "/api/logs?lines=50", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Lines []string `json:"lines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	joined := strings.Join(resp.Lines, "\n")
	leaked := []string{
		"dingsecret123",
		"wecomkey999",
		"eyJhbGciOiJIUzI1NiJ9.supersecret.sig",
		"ak_12345",
		"ak_67890",
		"tok_abc",
		"sec_xyz",
		"myPass123",
		"123456:AAFakeBotToken",
		"SecretDiscordHookToken",
		"T000/B000/SecretSlackTok",
		"feishu-secret-uuid",
		"MyBarkSecretKey",
		"SCT12345SecretKey",
	}
	for _, secret := range leaked {
		if strings.Contains(joined, secret) {
			t.Errorf("log output leaked secret %q in:\n%s", secret, joined)
		}
	}
	if !strings.Contains(joined, "INFO normal line without secrets") {
		t.Errorf("normal log line should be preserved, got:\n%s", joined)
	}
}

func TestHandleGetSettings_SensitiveConfiguredPresence(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	rows := []database.Setting{
		{Key: "DINGTALK_WEBHOOK", Value: "https://oapi.dingtalk.com/robot/send?access_token=abc"},
		{Key: "WECOM_WEBHOOK", Value: "   "},
		{Key: "BARK_DEVICE_KEY", Value: "bark-key-123"},
		{Key: "QB_HOST", Value: "http://127.0.0.1:8081"},
	}
	for _, r := range rows {
		if err := database.DB.Save(&r).Error; err != nil {
			t.Fatalf("save %s: %v", r.Key, err)
		}
	}

	rec := httptest.NewRecorder()
	s.handleGetSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if val, ok := got["DINGTALK_WEBHOOK"]; !ok || val != "" {
		t.Errorf("DINGTALK_WEBHOOK should be present and masked empty, got ok=%v val=%q", ok, val)
	}
	if val, ok := got["BARK_DEVICE_KEY"]; !ok || val != "" {
		t.Errorf("BARK_DEVICE_KEY should be present and masked empty, got ok=%v val=%q", ok, val)
	}
	if _, ok := got["WECOM_WEBHOOK"]; ok {
		t.Errorf("empty/whitespace WECOM_WEBHOOK should be omitted from GET /api/settings")
	}
	if got["QB_HOST"] != "http://127.0.0.1:8081" {
		t.Errorf("QB_HOST mismatch: %q", got["QB_HOST"])
	}
}

func TestHandleLogin_MaxBytesAndRateLimit(t *testing.T) {
	setupTestDB(t)
	resetLoginRateLimiter()
	t.Cleanup(resetLoginRateLimiter)

	// 1. Oversized body -> 413
	huge := `{"username":"admin","password":"` + strings.Repeat("a", loginMaxBodyBytes+1024) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(huge))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()
	handleLogin(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized login body: got %d (%s), want 413", rec.Code, rec.Body.String())
	}

	// 2. Sliding-window rate limit -> 429 after loginRateLimitMax attempts from same IP
	resetLoginRateLimiter()
	for i := 0; i < loginRateLimitMax; i++ {
		r := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"nobody","password":"bad"}`))
		r.RemoteAddr = "198.51.100.20:54321"
		w := httptest.NewRecorder()
		handleLogin(w, r)
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("attempt %d hit 429 too early", i+1)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"nobody","password":"bad"}`))
	r.RemoteAddr = "198.51.100.20:54321"
	w := httptest.NewRecorder()
	handleLogin(w, r)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on attempt %d, got %d (%s)", loginRateLimitMax+1, w.Code, w.Body.String())
	}
}
