package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 受支持的 5 种开源通用渠道类型
const (
	ChannelWebhook  = "webhook"
	ChannelTelegram = "telegram"
	ChannelWeCom    = "wecom"
	ChannelFeishu   = "feishu"
	ChannelBark     = "bark"
)

// SecretPlaceholder API 返回中对敏感字段使用的脱敏占位符
const SecretPlaceholder = "********"

const (
	defaultTelegramAPIBase = "https://api.telegram.org"
	defaultBarkGroup       = "Ani-Go"
	maxResponseBodyBytes   = 4096
)

// ChannelTypeInfo 描述一个受支持通知渠道的元信息
type ChannelTypeInfo struct {
	Type    string `json:"type"`
	LabelZH string `json:"label_zh"`
	LabelEN string `json:"label_en"`
}

var standardChannelTypes = []ChannelTypeInfo{
	{Type: ChannelWebhook, LabelZH: "通用 Webhook", LabelEN: "Generic Webhook"},
	{Type: ChannelTelegram, LabelZH: "Telegram Bot", LabelEN: "Telegram Bot"},
	{Type: ChannelWeCom, LabelZH: "企业微信群机器人", LabelEN: "WeCom Group Bot"},
	{Type: ChannelFeishu, LabelZH: "飞书群机器人", LabelEN: "Feishu Group Bot"},
	{Type: ChannelBark, LabelZH: "Bark 推送", LabelEN: "Bark Push"},
	{Type: ChannelQQBot, LabelZH: "QQ 机器人（扫码绑定）", LabelEN: "QQ Bot (QR Bind)"},
}

// AllChannelTypes 返回全部受支持的渠道元数据副本
func AllChannelTypes() []ChannelTypeInfo {
	out := make([]ChannelTypeInfo, len(standardChannelTypes))
	copy(out, standardChannelTypes)
	return out
}

// IsValidChannelType 校验渠道类型是否受支持
func IsValidChannelType(channelType string) bool {
	switch strings.ToLower(strings.TrimSpace(channelType)) {
	case ChannelWebhook, ChannelTelegram, ChannelWeCom, ChannelFeishu, ChannelBark, ChannelQQBot:
		return true
	default:
		return false
	}
}

// ChannelPlugin 定义通知渠道插件协议
type ChannelPlugin interface {
	Type() string
	Validate(cfg map[string]any) error
	Send(ctx context.Context, client *http.Client, cfg map[string]any, ev Event) error
}

// BuiltinPlugins 返回内置的 5 种开源通用通知渠道插件
func BuiltinPlugins() map[string]ChannelPlugin {
	plugins := []ChannelPlugin{
		&webhookPlugin{},
		&telegramPlugin{},
		&wecomPlugin{},
		&feishuPlugin{},
		&barkPlugin{},
		&qqbotPlugin{},
	}
	m := make(map[string]ChannelPlugin, len(plugins))
	for _, p := range plugins {
		m[p.Type()] = p
	}
	return m
}

func configString(cfg map[string]any, key string) string {
	if cfg == nil {
		return ""
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return strings.TrimSpace(s)
	case float64:
		return strings.TrimSpace(strconv.FormatFloat(s, 'f', -1, 64))
	case int:
		return strconv.Itoa(s)
	case int64:
		return strconv.FormatInt(s, 10)
	case json.Number:
		return strings.TrimSpace(s.String())
	default:
		return strings.TrimSpace(fmt.Sprint(s))
	}
}

func configHeaders(cfg map[string]any) map[string]string {
	out := make(map[string]string)
	if cfg == nil {
		return out
	}
	raw, ok := cfg["headers"]
	if !ok || raw == nil {
		return out
	}
	switch m := raw.(type) {
	case map[string]string:
		for k, v := range m {
			k = strings.TrimSpace(k)
			if k != "" {
				out[k] = strings.TrimSpace(v)
			}
		}
	case map[string]any:
		for k, v := range m {
			k = strings.TrimSpace(k)
			if k != "" && v != nil {
				out[k] = strings.TrimSpace(fmt.Sprint(v))
			}
		}
	}
	return out
}

func validateHTTPURL(raw, fieldName string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("%s 不能为空", fieldName)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%s 格式无效", fieldName)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s 必须为有效的 http 或 https 地址", fieldName)
	}
	host := strings.ToLower(u.Hostname())
	if host == "metadata.google.internal" {
		return fmt.Errorf("%s 禁止指向云元数据地址", fieldName)
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()) {
		return fmt.Errorf("%s 禁止指向链路本地/云元数据地址", fieldName)
	}
	return nil
}

func endpointOriginHint(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func isSensitiveHeaderKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, token := range []string{"AUTH", "TOKEN", "SECRET", "KEY", "COOKIE", "PASS"} {
		if strings.Contains(upper, token) {
			return true
		}
	}
	return false
}

func secretFieldsForChannel(channelType string) []string {
	switch strings.ToLower(strings.TrimSpace(channelType)) {
	case ChannelWebhook:
		return []string{"secret"}
	case ChannelTelegram:
		return []string{"bot_token"}
	case ChannelWeCom:
		return []string{"webhook_url"}
	case ChannelFeishu:
		return []string{"webhook_url", "secret"}
	case ChannelBark:
		return []string{"push_url", "device_key"}
	case ChannelQQBot:
		return []string{"app_secret"}
	default:
		return nil
	}
}

func optionalSecretFieldsForChannel(channelType string) map[string]bool {
	switch strings.ToLower(strings.TrimSpace(channelType)) {
	case ChannelWebhook, ChannelFeishu:
		return map[string]bool{"secret": true}
	case ChannelBark:
		return map[string]bool{"device_key": true}
	default:
		return nil
	}
}

// MaskConfig 对渠道配置执行脱敏，避免 API 响应明文回显密钥与含令牌的 Webhook 地址。
func MaskConfig(channelType string, cfg map[string]any) (map[string]any, []string, string) {
	masked := make(map[string]any, len(cfg))
	configured := make([]string, 0)
	secretSet := make(map[string]bool)
	for _, f := range secretFieldsForChannel(channelType) {
		secretSet[f] = true
	}

	var hint string
	switch strings.ToLower(strings.TrimSpace(channelType)) {
	case ChannelWebhook:
		hint = endpointOriginHint(configString(cfg, "url"))
	case ChannelTelegram:
		base := configString(cfg, "api_base")
		if base == "" {
			base = defaultTelegramAPIBase
		}
		hint = endpointOriginHint(base)
	case ChannelWeCom, ChannelFeishu:
		hint = endpointOriginHint(configString(cfg, "webhook_url"))
	case ChannelBark:
		hint = endpointOriginHint(configString(cfg, "push_url"))
	case ChannelQQBot:
		if appID := configString(cfg, "app_id"); appID != "" {
			hint = "QQBot AppID " + appID
		}
	}

	for k, v := range cfg {
		if strings.HasPrefix(k, "clear_") {
			continue
		}
		if secretSet[k] {
			if configString(cfg, k) != "" {
				masked[k] = SecretPlaceholder
				configured = append(configured, k)
			} else {
				masked[k] = ""
			}
			continue
		}
		if k == "headers" {
			headers := configHeaders(cfg)
			maskedHeaders := make(map[string]string, len(headers))
			for hk, hv := range headers {
				if isSensitiveHeaderKey(hk) && hv != "" {
					maskedHeaders[hk] = SecretPlaceholder
					configured = append(configured, "headers."+hk)
				} else {
					maskedHeaders[hk] = hv
				}
			}
			masked[k] = maskedHeaders
			continue
		}
		masked[k] = v
	}

	sort.Strings(configured)
	return masked, configured, hint
}

// MergeConfigSecrets 合并热更新时的配置，对留空或占位符的敏感字段自动保留库中已保存值。
func MergeConfigSecrets(channelType string, existing, incoming map[string]any) map[string]any {
	if incoming == nil {
		out := make(map[string]any, len(existing))
		for k, v := range existing {
			out[k] = v
		}
		return out
	}

	merged := make(map[string]any, len(incoming))
	for k, v := range incoming {
		if strings.HasPrefix(k, "clear_") {
			continue
		}
		merged[k] = v
	}

	optionalSecrets := optionalSecretFieldsForChannel(channelType)
	for _, field := range secretFieldsForChannel(channelType) {
		if clearVal, ok := incoming["clear_"+field].(bool); ok && clearVal && optionalSecrets[field] {
			delete(merged, field)
			continue
		}
		newVal := configString(incoming, field)
		if newVal == "" || newVal == SecretPlaceholder {
			if oldVal := configString(existing, field); oldVal != "" {
				merged[field] = oldVal
			}
		}
	}

	if channelType == ChannelWebhook {
		if _, hasHeaders := incoming["headers"]; hasHeaders {
			oldHeaders := configHeaders(existing)
			newHeaders := configHeaders(incoming)
			resolved := make(map[string]string, len(newHeaders))
			for k, v := range newHeaders {
				if v == SecretPlaceholder {
					if oldV, ok := oldHeaders[k]; ok {
						resolved[k] = oldV
						continue
					}
				}
				resolved[k] = v
			}
			merged["headers"] = resolved
		} else if existing != nil {
			if oldH, ok := existing["headers"]; ok {
				merged["headers"] = oldH
			}
		}
	}

	return merged
}

func sanitizeError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, sec := range secrets {
		sec = strings.TrimSpace(sec)
		if sec != "" {
			msg = strings.ReplaceAll(msg, sec, "[REDACTED]")
		}
	}
	return errors.New(msg)
}

func formatPlainMessage(ev Event) string {
	var b strings.Builder
	b.WriteString("[Ani-Go] ")
	b.WriteString(strings.TrimSpace(ev.Title))
	if msg := strings.TrimSpace(ev.Message); msg != "" {
		b.WriteString("\n")
		b.WriteString(msg)
	}
	b.WriteString("\n事件: ")
	b.WriteString(ev.Type)
	if ev.Severity != "" {
		b.WriteString(" | 级别: ")
		b.WriteString(ev.Severity)
	}
	if !ev.OccurredAt.IsZero() {
		b.WriteString(" | 时间: ")
		b.WriteString(ev.OccurredAt.Format(time.RFC3339))
	}
	return b.String()
}

func doJSONPost(ctx context.Context, client *http.Client, targetURL string, body []byte, headers map[string]string, secrets ...string) (int, []byte, error) {
	if client == nil {
		client = &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("重定向次数过多")
				}
				if err := validateHTTPURL(req.URL.String(), "redirect"); err != nil {
					return err
				}
				if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
					req.Header.Del("X-Ani-Go-Signature")
					for k := range req.Header {
						if isSensitiveHeaderKey(k) {
							req.Header.Del(k)
						}
					}
				}
				return nil
			},
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, sanitizeError(err, secrets...)
	}
	for k, v := range headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "Ani-Go-Notify/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, sanitizeError(err, secrets...)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		redacted := string(respBody)
		for _, sec := range secrets {
			sec = strings.TrimSpace(sec)
			if sec != "" {
				redacted = strings.ReplaceAll(redacted, sec, "[REDACTED]")
			}
		}
		respBody = []byte(redacted)
	}
	return resp.StatusCode, respBody, nil
}

// ============================================================
// 1. 通用 JSON Webhook（支持自定义 Header 与 HMAC-SHA256 Secret 签名）
// ============================================================

type webhookPlugin struct{}

func (p *webhookPlugin) Type() string { return ChannelWebhook }

func (p *webhookPlugin) Validate(cfg map[string]any) error {
	return validateHTTPURL(configString(cfg, "url"), "url")
}

// ComputeWebhookSignature 计算通用 Webhook 的 HMAC-SHA256 签名（sha256=<hex>）
func ComputeWebhookSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func (p *webhookPlugin) Send(ctx context.Context, client *http.Client, cfg map[string]any, ev Event) error {
	targetURL := configString(cfg, "url")
	if err := p.Validate(cfg); err != nil {
		return err
	}
	secret := configString(cfg, "secret")
	occurred := ev.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now().UTC()
	}

	payload := map[string]any{
		"event":       ev.Type,
		"severity":    ev.Severity,
		"title":       ev.Title,
		"message":     ev.Message,
		"occurred_at": occurred.UTC().Format(time.RFC3339),
		"source":      "ani-go",
	}
	if len(ev.Metadata) > 0 {
		payload["metadata"] = ev.Metadata
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	headers := configHeaders(cfg)
	headers["Content-Type"] = "application/json"
	headers["X-Ani-Go-Event"] = ev.Type
	headers["X-Ani-Go-Timestamp"] = strconv.FormatInt(occurred.Unix(), 10)
	if secret != "" {
		headers["X-Ani-Go-Signature"] = ComputeWebhookSignature(secret, rawBody)
	}

	status, respBody, err := doJSONPost(ctx, client, targetURL, rawBody, headers, secret, targetURL)
	if err != nil {
		return fmt.Errorf("webhook 推送失败: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("webhook 返回 HTTP %d: %s", status, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// ============================================================
// 2. Telegram Bot（Bot Token + Chat ID，支持自定义 API Base）
// ============================================================

type telegramPlugin struct{}

func (p *telegramPlugin) Type() string { return ChannelTelegram }

func (p *telegramPlugin) Validate(cfg map[string]any) error {
	if configString(cfg, "bot_token") == "" {
		return errors.New("bot_token 不能为空")
	}
	if configString(cfg, "chat_id") == "" {
		return errors.New("chat_id 不能为空")
	}
	if base := configString(cfg, "api_base"); base != "" {
		if err := validateHTTPURL(base, "api_base"); err != nil {
			return err
		}
	}
	return nil
}

func (p *telegramPlugin) Send(ctx context.Context, client *http.Client, cfg map[string]any, ev Event) error {
	if err := p.Validate(cfg); err != nil {
		return err
	}
	token := configString(cfg, "bot_token")
	chatID := configString(cfg, "chat_id")
	apiBase := configString(cfg, "api_base")
	if apiBase == "" {
		apiBase = defaultTelegramAPIBase
	}
	endpoint := strings.TrimRight(apiBase, "/") + "/bot" + token + "/sendMessage"

	rawBody, err := json.Marshal(map[string]any{
		"chat_id":                  chatID,
		"text":                     formatPlainMessage(ev),
		"disable_web_page_preview": true,
	})
	if err != nil {
		return err
	}

	status, respBody, err := doJSONPost(ctx, client, endpoint, rawBody, nil, token)
	if err != nil {
		return fmt.Errorf("telegram 推送失败: %w", err)
	}

	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil {
		if !parsed.OK {
			if parsed.Description != "" {
				return fmt.Errorf("telegram 接口拒绝: %s", parsed.Description)
			}
			return fmt.Errorf("telegram 返回 HTTP %d 且 ok=false", status)
		}
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("telegram 返回 HTTP %d", status)
	}
	return nil
}

// ============================================================
// 3. 企业微信群机器人 Webhook
// ============================================================

type wecomPlugin struct{}

func (p *wecomPlugin) Type() string { return ChannelWeCom }

func (p *wecomPlugin) Validate(cfg map[string]any) error {
	return validateHTTPURL(configString(cfg, "webhook_url"), "webhook_url")
}

func (p *wecomPlugin) Send(ctx context.Context, client *http.Client, cfg map[string]any, ev Event) error {
	if err := p.Validate(cfg); err != nil {
		return err
	}
	webhookURL := configString(cfg, "webhook_url")
	markdown := fmt.Sprintf("### [Ani-Go] %s\n> 事件：`%s`\n> 级别：`%s`\n\n%s",
		strings.TrimSpace(ev.Title),
		ev.Type,
		ev.Severity,
		strings.TrimSpace(ev.Message),
	)
	rawBody, err := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"content": markdown,
		},
	})
	if err != nil {
		return err
	}

	status, respBody, err := doJSONPost(ctx, client, webhookURL, rawBody, nil, webhookURL)
	if err != nil {
		return fmt.Errorf("wecom 推送失败: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("wecom 返回 HTTP %d", status)
	}
	var parsed struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.ErrCode != 0 {
		return fmt.Errorf("wecom 接口错误 (%d): %s", parsed.ErrCode, parsed.ErrMsg)
	}
	return nil
}

// ============================================================
// 4. 飞书群机器人 Webhook（支持可选自定义机器人签名校验）
// ============================================================

type feishuPlugin struct{}

func (p *feishuPlugin) Type() string { return ChannelFeishu }

func (p *feishuPlugin) Validate(cfg map[string]any) error {
	return validateHTTPURL(configString(cfg, "webhook_url"), "webhook_url")
}

// ComputeFeishuSignature 按飞书自定义机器人 v2 规范计算签名
func ComputeFeishuSignature(secret string, timestamp int64) string {
	stringToSign := fmt.Sprintf("%d\n%s", timestamp, secret)
	mac := hmac.New(sha256.New, []byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (p *feishuPlugin) Send(ctx context.Context, client *http.Client, cfg map[string]any, ev Event) error {
	if err := p.Validate(cfg); err != nil {
		return err
	}
	webhookURL := configString(cfg, "webhook_url")
	secret := configString(cfg, "secret")
	occurred := ev.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now().UTC()
	}

	payload := map[string]any{
		"msg_type": "text",
		"content": map[string]string{
			"text": formatPlainMessage(ev),
		},
	}
	if secret != "" {
		ts := occurred.Unix()
		payload["timestamp"] = strconv.FormatInt(ts, 10)
		payload["sign"] = ComputeFeishuSignature(secret, ts)
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	status, respBody, err := doJSONPost(ctx, client, webhookURL, rawBody, nil, webhookURL, secret)
	if err != nil {
		return fmt.Errorf("feishu 推送失败: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("feishu 返回 HTTP %d", status)
	}
	var parsed struct {
		Code          int    `json:"code"`
		Msg           string `json:"msg"`
		StatusCode    int    `json:"StatusCode"`
		StatusMessage string `json:"StatusMessage"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil {
		if parsed.Code != 0 {
			return fmt.Errorf("feishu 接口错误 (%d): %s", parsed.Code, parsed.Msg)
		}
		if parsed.StatusCode != 0 {
			return fmt.Errorf("feishu 接口错误 (%d): %s", parsed.StatusCode, parsed.StatusMessage)
		}
	}
	return nil
}

// ============================================================
// 5. Bark Push URL
// ============================================================

type barkPlugin struct{}

func (p *barkPlugin) Type() string { return ChannelBark }

func (p *barkPlugin) Validate(cfg map[string]any) error {
	return validateHTTPURL(configString(cfg, "push_url"), "push_url")
}

func (p *barkPlugin) Send(ctx context.Context, client *http.Client, cfg map[string]any, ev Event) error {
	if err := p.Validate(cfg); err != nil {
		return err
	}
	pushURL := configString(cfg, "push_url")
	group := configString(cfg, "group")
	if group == "" {
		group = defaultBarkGroup
	}
	level := configString(cfg, "level")
	if level == "" {
		if ev.Severity == SeverityError {
			level = "timeSensitive"
		} else {
			level = "active"
		}
	}

	bodyText := strings.TrimSpace(ev.Message)
	if bodyText == "" {
		bodyText = ev.Type
	} else {
		bodyText = fmt.Sprintf("%s\n[%s]", bodyText, ev.Type)
	}

	payload := map[string]any{
		"title": "[Ani-Go] " + strings.TrimSpace(ev.Title),
		"body":  bodyText,
		"group": group,
		"level": level,
	}
	if sound := configString(cfg, "sound"); sound != "" {
		payload["sound"] = sound
	}
	if icon := configString(cfg, "icon"); icon != "" {
		payload["icon"] = icon
	}
	if deviceKey := configString(cfg, "device_key"); deviceKey != "" {
		payload["device_key"] = deviceKey
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	secrets := []string{pushURL}
	if dk := configString(cfg, "device_key"); dk != "" {
		secrets = append(secrets, dk)
	}
	status, respBody, err := doJSONPost(ctx, client, pushURL, rawBody, nil, secrets...)
	if err != nil {
		return fmt.Errorf("bark 推送失败: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("bark 返回 HTTP %d", status)
	}
	var parsed struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.Code != 0 && parsed.Code != 200 {
		return fmt.Errorf("bark 接口错误 (%d): %s", parsed.Code, parsed.Message)
	}
	return nil
}
