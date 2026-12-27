package notify

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	ChannelQQBot = "qqbot"

	qqBindTTL          = 5 * time.Minute
	qqTextChunkLimit   = 3800
	qqUserAgent        = "Ani-Go QQ Official Bot"
	qqPortalHTTPMaxLen = 2 << 20 // 2 MiB
)

// 包内可替换的端点变量，便于单元测试使用 httptest.Server Mock
var (
	qqPortalBaseURL = "https://q.qq.com"
	qqAPIBaseURL    = "https://api.sgroup.qq.com"
	qqTokenURL      = "https://bots.qq.com/app/getAppAccessToken"
)

type qqBindSession struct {
	taskID    string
	aesKey    [32]byte
	createdAt time.Time
}

type qqTokenCacheEntry struct {
	appID     string
	appSecret string
	token     string
	expiresAt time.Time
}

var (
	qqBindMu       sync.Mutex
	qqBindSessions = make(map[string]qqBindSession)

	qqTokenMu    sync.Mutex
	qqTokenCache *qqTokenCacheEntry

	qqMsgSeq atomic.Uint64
)

// QQBindStartResult 发起 QQ 扫码绑定返回给前端的会话信息与二维码图片
type QQBindStartResult struct {
	SessionID string `json:"session_id"`
	QRURL     string `json:"qr_url"`
	QRImage   string `json:"qr_image"`
}

// QQBindPollResult 轮询 QQ 扫码绑定的状态及绑定成功后的凭据
type QQBindPollResult struct {
	State      string `json:"state"` // waiting | scanned | bound | expired | error
	Message    string `json:"message,omitempty"`
	AppID      string `json:"app_id,omitempty"`
	AppSecret  string `json:"app_secret,omitempty"`
	UserOpenID string `json:"user_openid,omitempty"`
}

func qqBusinessCode(raw map[string]any) (int64, bool) {
	for _, key := range []string{"code", "retcode", "errcode", "errno"} {
		v, ok := raw[key]
		if !ok || v == nil {
			continue
		}
		switch n := v.(type) {
		case float64:
			return int64(n), true
		case int64:
			return n, true
		case int:
			return int64(n), true
		case json.Number:
			if parsed, err := n.Int64(); err == nil {
				return parsed, true
			}
		case string:
			if parsed, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
				return parsed, true
			}
		}
	}
	return 0, false
}

func qqBusinessMessage(raw map[string]any) string {
	for _, key := range []string{"message", "msg", "errmsg", "error_description"} {
		if v, ok := raw[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return "未知错误"
}

func qqPortalPost(ctx context.Context, client *http.Client, path string, payload any) (map[string]any, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(qqPortalBaseURL, "/")+path, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", qqUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 QQ 绑定服务失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, qqPortalHTTPMaxLen))
	if err != nil {
		return nil, fmt.Errorf("读取 QQ 绑定响应失败: %w", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("QQ 绑定服务返回 HTTP %d（非 JSON 响应）", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if code, ok := qqBusinessCode(parsed); ok {
			return nil, fmt.Errorf("QQ 绑定服务请求失败（错误码 %d）：%s", code, qqBusinessMessage(parsed))
		}
		return nil, fmt.Errorf("QQ 绑定服务返回 HTTP %d", resp.StatusCode)
	}
	return parsed, nil
}

// decryptQQClientSecret 解密扫码绑定返回的客户端密钥：Base64(IV 12B || Ciphertext || GCM Tag 16B)
func decryptQQClientSecret(encrypted string, key [32]byte) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encrypted))
	if err != nil {
		return "", fmt.Errorf("QQ 登录返回的客户端密钥格式无效")
	}
	if len(raw) <= 12+16 {
		return "", fmt.Errorf("QQ 登录返回的客户端密钥长度无效")
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", fmt.Errorf("初始化 AES 解密器失败")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("初始化 GCM 解密器失败")
	}
	plaintext, err := gcm.Open(nil, raw[:12], raw[12:], nil)
	if err != nil {
		return "", fmt.Errorf("QQ 登录返回的客户端密钥无法解密")
	}
	secret := strings.TrimSpace(string(plaintext))
	if secret == "" {
		return "", fmt.Errorf("QQ 登录返回的客户端密钥为空")
	}
	return secret, nil
}

// QQBindStart 发起 QQ 官方机器人一键扫码绑定任务
func QQBindStart(ctx context.Context, client *http.Client) (*QQBindStartResult, error) {
	var aesKey [32]byte
	if _, err := rand.Read(aesKey[:]); err != nil {
		return nil, fmt.Errorf("无法生成绑定密钥: %w", err)
	}
	parsed, err := qqPortalPost(ctx, client, "/lite/create_bind_task", map[string]string{
		"key": base64.StdEncoding.EncodeToString(aesKey[:]),
	})
	if err != nil {
		return nil, err
	}
	if code, ok := qqBusinessCode(parsed); ok && code != 0 {
		return nil, fmt.Errorf("QQ 二维码创建失败（错误码 %d）：%s", code, qqBusinessMessage(parsed))
	}
	dataMap, _ := parsed["data"].(map[string]any)
	taskID := strings.TrimSpace(configString(dataMap, "task_id"))
	if taskID == "" {
		return nil, fmt.Errorf("QQ 二维码响应缺少 task_id")
	}

	var idBytes [16]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return nil, fmt.Errorf("无法生成绑定会话 ID: %w", err)
	}
	sessionID := hex.EncodeToString(idBytes[:])
	qrURL := fmt.Sprintf("https://q.qq.com/qqbot/openclaw/connect.html?task_id=%s&_wv=2", url.QueryEscape(taskID))

	pngBytes, err := qrcode.Encode(qrURL, qrcode.Medium, 240)
	if err != nil {
		return nil, fmt.Errorf("生成二维码图像失败: %w", err)
	}
	qrImage := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	qqBindMu.Lock()
	clear(qqBindSessions)
	qqBindSessions[sessionID] = qqBindSession{
		taskID:    taskID,
		aesKey:    aesKey,
		createdAt: time.Now(),
	}
	qqBindMu.Unlock()

	return &QQBindStartResult{
		SessionID: sessionID,
		QRURL:     qrURL,
		QRImage:   qrImage,
	}, nil
}

func removeQQBindSession(sessionID string) {
	qqBindMu.Lock()
	delete(qqBindSessions, sessionID)
	qqBindMu.Unlock()
}

// QQBindPoll 轮询 QQ 扫码绑定状态，绑定成功后一次性解密并返回 AppID / AppSecret / UserOpenID
func QQBindPoll(ctx context.Context, client *http.Client, sessionID string) (*QQBindPollResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return &QQBindPollResult{
			State:   "error",
			Message: "缺少绑定会话 ID，请重新生成二维码",
		}, nil
	}

	qqBindMu.Lock()
	sess, exists := qqBindSessions[sessionID]
	if !exists {
		qqBindMu.Unlock()
		return &QQBindPollResult{
			State:   "error",
			Message: "二维码登录会话不存在，请重新生成",
		}, nil
	}
	if time.Since(sess.createdAt) > qqBindTTL {
		delete(qqBindSessions, sessionID)
		qqBindMu.Unlock()
		return &QQBindPollResult{
			State:   "expired",
			Message: "二维码已过期，请重新生成",
		}, nil
	}
	qqBindMu.Unlock()

	parsed, err := qqPortalPost(ctx, client, "/lite/poll_bind_result", map[string]string{
		"task_id": sess.taskID,
	})
	if err != nil {
		// 临时网络抖动保持 waiting，让前端继续下一轮轮询
		return &QQBindPollResult{
			State:   "waiting",
			Message: err.Error(),
		}, nil
	}
	if code, ok := qqBusinessCode(parsed); ok && code != 0 {
		return &QQBindPollResult{
			State:   "error",
			Message: fmt.Sprintf("查询 QQ 登录状态失败（错误码 %d）：%s", code, qqBusinessMessage(parsed)),
		}, nil
	}

	dataMap, _ := parsed["data"].(map[string]any)
	statusVal := int64(0)
	if v, ok := dataMap["status"]; ok && v != nil {
		switch s := v.(type) {
		case float64:
			statusVal = int64(s)
		case int64:
			statusVal = s
		case string:
			if parsedStatus, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
				statusVal = parsedStatus
			}
		}
	}

	switch statusVal {
	case 2:
		appID := configString(dataMap, "bot_appid")
		encryptedSecret := configString(dataMap, "bot_encrypt_secret")
		userOpenID := configString(dataMap, "user_openid")
		removeQQBindSession(sessionID)
		if appID == "" || encryptedSecret == "" || userOpenID == "" {
			return &QQBindPollResult{
				State:   "error",
				Message: "登录确认响应缺少 QQ 机器人凭据，请重新扫码",
			}, nil
		}
		appSecret, decErr := decryptQQClientSecret(encryptedSecret, sess.aesKey)
		if decErr != nil {
			return &QQBindPollResult{
				State:   "error",
				Message: decErr.Error(),
			}, nil
		}
		return &QQBindPollResult{
			State:      "bound",
			AppID:      appID,
			AppSecret:  appSecret,
			UserOpenID: userOpenID,
		}, nil
	case 1:
		return &QQBindPollResult{State: "scanned"}, nil
	case 3:
		removeQQBindSession(sessionID)
		return &QQBindPollResult{
			State:   "expired",
			Message: "二维码已过期，请重新生成",
		}, nil
	default:
		return &QQBindPollResult{State: "waiting"}, nil
	}
}

func getQQAccessToken(ctx context.Context, client *http.Client, appID, appSecret string) (string, error) {
	now := time.Now()
	qqTokenMu.Lock()
	if qqTokenCache != nil &&
		qqTokenCache.appID == appID &&
		qqTokenCache.appSecret == appSecret &&
		now.Before(qqTokenCache.expiresAt) {
		tok := qqTokenCache.token
		qqTokenMu.Unlock()
		return tok, nil
	}
	qqTokenMu.Unlock()

	rawBody, err := json.Marshal(map[string]string{
		"appId":        appID,
		"clientSecret": appSecret,
	})
	if err != nil {
		return "", err
	}
	status, respBody, err := doJSONPost(ctx, client, qqTokenURL, rawBody, map[string]string{
		"User-Agent": qqUserAgent,
	}, qqTokenURL)
	if err != nil {
		return "", fmt.Errorf("获取 QQ AccessToken 失败: %w", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("QQ 令牌接口返回 HTTP %d（响应无法解析）", status)
	}
	if status < 200 || status >= 300 {
		if code, ok := qqBusinessCode(parsed); ok {
			return "", fmt.Errorf("获取 QQ 令牌失败（错误码 %d）：%s", code, qqBusinessMessage(parsed))
		}
		return "", fmt.Errorf("获取 QQ 令牌失败（HTTP %d）", status)
	}
	token := configString(parsed, "access_token")
	if token == "" {
		return "", fmt.Errorf("获取 QQ 令牌失败：响应缺少 access_token")
	}
	expiresIn := int64(7200)
	if rawExp := configString(parsed, "expires_in"); rawExp != "" {
		if n, err := strconv.ParseInt(rawExp, 10, 64); err == nil && n > 0 {
			expiresIn = n
		}
	}
	ttl := time.Duration(expiresIn)*time.Second - 60*time.Second
	if ttl < 30*time.Second {
		ttl = 30 * time.Second
	}

	qqTokenMu.Lock()
	qqTokenCache = &qqTokenCacheEntry{
		appID:     appID,
		appSecret: appSecret,
		token:     token,
		expiresAt: time.Now().Add(ttl),
	}
	qqTokenMu.Unlock()
	return token, nil
}

func invalidateQQAccessToken(appID, token string) {
	qqTokenMu.Lock()
	if qqTokenCache != nil && qqTokenCache.appID == appID && qqTokenCache.token == token {
		qqTokenCache = nil
	}
	qqTokenMu.Unlock()
}

func chunkQQText(text string, limit int) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return []string{""}
	}
	if len(runes) <= limit {
		return []string{string(runes)}
	}
	var chunks []string
	for len(runes) > 0 {
		end := limit
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[:end]))
		runes = runes[end:]
	}
	return chunks
}

type qqbotPlugin struct{}

func (p *qqbotPlugin) Type() string { return ChannelQQBot }

func (p *qqbotPlugin) Validate(cfg map[string]any) error {
	if configString(cfg, "app_id") == "" {
		return fmt.Errorf("app_id 不能为空，请先使用 QQ 扫码绑定或手动填写")
	}
	if configString(cfg, "app_secret") == "" {
		return fmt.Errorf("app_secret 不能为空，请先使用 QQ 扫码绑定或手动填写")
	}
	if configString(cfg, "user_openid") == "" {
		return fmt.Errorf("user_openid 不能为空，请先使用 QQ 扫码绑定或手动填写")
	}
	return nil
}

func (p *qqbotPlugin) Send(ctx context.Context, client *http.Client, cfg map[string]any, ev Event) error {
	if err := p.Validate(cfg); err != nil {
		return err
	}
	appID := configString(cfg, "app_id")
	appSecret := configString(cfg, "app_secret")
	userOpenID := configString(cfg, "user_openid")

	token, err := getQQAccessToken(ctx, client, appID, appSecret)
	if err != nil {
		return err
	}

	text := formatPlainMessage(ev)
	chunks := chunkQQText(text, qqTextChunkLimit-16)
	endpoint := fmt.Sprintf("%s/v2/users/%s/messages", strings.TrimRight(qqAPIBaseURL, "/"), url.PathEscape(userOpenID))

	for idx, chunk := range chunks {
		content := chunk
		if len(chunks) > 1 {
			content = fmt.Sprintf("[%d/%d]\n%s", idx+1, len(chunks), chunk)
		}
		seq := int(qqMsgSeq.Add(1)%65535) + 1
		payload := map[string]any{
			"content":  content,
			"msg_type": 0,
			"msg_seq":  seq,
		}
		rawBody, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		headers := map[string]string{
			"Authorization": "QQBot " + token,
			"X-Union-Appid": appID,
			"User-Agent":    qqUserAgent,
		}
		status, respBody, err := doJSONPost(ctx, client, endpoint, rawBody, headers, endpoint)
		if err != nil {
			return fmt.Errorf("QQ 推送失败: %w", err)
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			invalidateQQAccessToken(appID, token)
		}

		var parsed map[string]any
		_ = json.Unmarshal(respBody, &parsed)
		code, hasCode := qqBusinessCode(parsed)
		if hasCode && (code == 11244 || code == 11243 || code == 10001) {
			invalidateQQAccessToken(appID, token)
		}
		if status < 200 || status >= 300 || (hasCode && code != 0) {
			if hasCode && code == 40054004 {
				return fmt.Errorf("QQ 推送被拒 (40054004)：请先在手机 QQ 中添加该机器人为好友后再测试推送")
			}
			if hasCode && code != 0 {
				return fmt.Errorf("QQ 推送接口错误 (%d): %s", code, qqBusinessMessage(parsed))
			}
			return fmt.Errorf("QQ 推送返回 HTTP %d", status)
		}
		if configString(parsed, "id") == "" {
			return fmt.Errorf("QQ 推送响应未确认（缺少消息 ID）")
		}
	}
	return nil
}
