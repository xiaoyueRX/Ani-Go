package notify

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func encryptTestQQSecret(t *testing.T, plaintext string, key []byte) string {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("new gcm: %v", err)
	}
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		t.Fatalf("rand iv: %v", err)
	}
	sealed := gcm.Seal(nil, iv, []byte(plaintext), nil)
	combined := append(iv, sealed...)
	return base64.StdEncoding.EncodeToString(combined)
}

func TestQQBindStartAndPollFlow(t *testing.T) {
	var savedKey []byte
	var pollStep atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/lite/create_bind_task":
			var body struct {
				Key string `json:"key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode create_bind_task: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			rawKey, err := base64.StdEncoding.DecodeString(body.Key)
			if err != nil || len(rawKey) != 32 {
				t.Errorf("expected 32-byte key, got len=%d err=%v", len(rawKey), err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			savedKey = rawKey
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"task_id": "task_demo_123"},
			})
		case "/lite/poll_bind_result":
			step := pollStep.Add(1)
			if step == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"status": 1},
				})
				return
			}
			enc := encryptTestQQSecret(t, "secret_xyz_999", savedKey)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"status":             2,
					"bot_appid":          "1903981441",
					"bot_encrypt_secret": enc,
					"user_openid":        "OPENID_DEMO_ABC",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origPortal := qqPortalBaseURL
	qqPortalBaseURL = srv.URL
	defer func() { qqPortalBaseURL = origPortal }()

	startRes, err := QQBindStart(context.Background(), srv.Client())
	if err != nil {
		t.Fatalf("QQBindStart failed: %v", err)
	}
	if startRes.SessionID == "" || !strings.Contains(startRes.QRURL, "task_demo_123") || !strings.HasPrefix(startRes.QRImage, "data:image/png;base64,") {
		t.Fatalf("unexpected startRes: %+v", startRes)
	}

	poll1, err := QQBindPoll(context.Background(), srv.Client(), startRes.SessionID)
	if err != nil || poll1.State != "scanned" {
		t.Fatalf("expected scanned, got poll1=%+v err=%v", poll1, err)
	}

	poll2, err := QQBindPoll(context.Background(), srv.Client(), startRes.SessionID)
	if err != nil || poll2.State != "bound" {
		t.Fatalf("expected bound, got poll2=%+v err=%v", poll2, err)
	}
	if poll2.AppID != "1903981441" || poll2.AppSecret != "secret_xyz_999" || poll2.UserOpenID != "OPENID_DEMO_ABC" {
		t.Fatalf("unexpected decrypted credentials: %+v", poll2)
	}

	poll3, err := QQBindPoll(context.Background(), srv.Client(), startRes.SessionID)
	if err != nil || poll3.State != "error" {
		t.Fatalf("expected error after consumed session, got %+v err=%v", poll3, err)
	}
}

func TestQQBotPluginSendAndMask(t *testing.T) {
	var tokenHits atomic.Int32
	var sendHits atomic.Int32
	var failNotFriend atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/app/getAppAccessToken":
			tokenHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok_test_abc",
				"expires_in":   "7200",
			})
		case "/v2/users/OPENID_123/messages":
			sendHits.Add(1)
			if r.Header.Get("Authorization") != "QQBot tok_test_abc" || r.Header.Get("X-Union-Appid") != "1903981441" {
				t.Errorf("unexpected headers: auth=%q appid=%q", r.Header.Get("Authorization"), r.Header.Get("X-Union-Appid"))
			}
			if failNotFriend.Load() {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":    40054004,
					"message": "not friend",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "msg_001",
				"timestamp": "2026-12-27T21:40:00+08:00",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origToken := qqTokenURL
	origAPI := qqAPIBaseURL
	qqTokenURL = srv.URL + "/app/getAppAccessToken"
	qqAPIBaseURL = srv.URL
	qqTokenMu.Lock()
	qqTokenCache = nil
	qqTokenMu.Unlock()
	defer func() {
		qqTokenURL = origToken
		qqAPIBaseURL = origAPI
		qqTokenMu.Lock()
		qqTokenCache = nil
		qqTokenMu.Unlock()
	}()

	cfg := map[string]any{
		"app_id":      "1903981441",
		"app_secret":  "sec_123",
		"user_openid": "OPENID_123",
	}

	masked, secrets, hint := MaskConfig(ChannelQQBot, cfg)
	if masked["app_secret"] != SecretPlaceholder || len(secrets) != 1 || secrets[0] != "app_secret" || hint != "QQBot AppID 1903981441" {
		t.Fatalf("unexpected mask result: masked=%+v secrets=%+v hint=%q", masked, secrets, hint)
	}

	plugin := &qqbotPlugin{}
	ev := Event{
		Type:     EventMediaImported,
		Severity: SeverityInfo,
		Title:    "新番入库",
		Message:  "葬送的芙莉莲 第 1 集已完成入库",
	}
	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err != nil {
		t.Fatalf("first qqbot send failed: %v", err)
	}
	if err := plugin.Send(context.Background(), srv.Client(), cfg, ev); err != nil {
		t.Fatalf("second qqbot send failed: %v", err)
	}
	if tokenHits.Load() != 1 || sendHits.Load() != 2 {
		t.Fatalf("expected 1 cached token hit and 2 send hits, got token=%d send=%d", tokenHits.Load(), sendHits.Load())
	}

	failNotFriend.Store(true)
	err := plugin.Send(context.Background(), srv.Client(), cfg, ev)
	if err == nil || !strings.Contains(err.Error(), "40054004") || !strings.Contains(err.Error(), "添加该机器人为好友") {
		t.Fatalf("expected friendly 40054004 error, got: %v", err)
	}
}
