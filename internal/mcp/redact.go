package mcp

import (
	"regexp"
	"strings"
)

var logRedactionRules = []struct {
	re   *regexp.Regexp
	repl string
}{
	// Bearer / Basic authorization tokens (must run before generic authorization KV rule)
	{regexp.MustCompile(`(?i)\b((?:Bearer|Basic)\s+)([A-Za-z0-9._~+/=-]{4,})`), `${1}[REDACTED]`},
	// URL embedded userinfo (scheme://user:pass@host or scheme://user@host)
	{regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)([^/\s"'?#]+@)`), `${1}[REDACTED]@`},
	// Query / key-value credentials
	{regexp.MustCompile(`(?i)\b(authorization|x-api-key|x_api_key|access_token|refresh_token|bot_token|client_secret|webhook_secret|api_key|apikey|token|secret|password|passwd|cookie|set-cookie|session|session_id|smtp_pass|smtp_password)(\s*[=:]\s*)(?:(?:Bearer|Basic)\s+)?([^\s&'",;\]}]+)`), `${1}${2}[REDACTED]`},
	{regexp.MustCompile(`(?i)([?&]key=)([^&\s"'\]}]+)`), `${1}[REDACTED]`},
	// Common webhook / bot credential path segments
	{regexp.MustCompile(`(https?://api\.telegram\.org/bot)([^/\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://(?:discord\.com|discordapp\.com)/api/webhooks/\d+/)([^\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://hooks\.slack\.com/services/)([^\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://open\.feishu\.cn/open-apis/bot/v2/hook/)([^\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://api\.day\.app/)([^/\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://sctapi\.ftqq\.com/)([^/\s"'?.]+)(\.send)`), `${1}[REDACTED]${3}`},
}

var protectedExactKeys = map[string]bool{
	"JWT_SECRET":           true,
	"TOKEN_SECRET":         true,
	"MCP_TOKEN":            true,
	"SESSION_SECRET":       true,
	"AUTH_SECRET":          true,
	"AUTHORIZATION":        true,
	"AUTH":                 true,
	"SESSION":              true,
	"CERT":                 true,
	"RELAY":                true,
	"PLUGIN_STATUS":        true,
	"CUSTOM_PLUGINS":       true,
	"PASSWORD_HASH":        true,
	"SERVERCHAN_KEY":       true,
	"BARK_KEY":             true,
	"BARK_DEVICE_KEY":      true,
	"PUSHDEER_KEY":         true,
	"BGMTV_USER_TOKEN":     true,
	"TMDB_API_KEY":         true,
	"MIKAN_DOMAIN":         true,
	"BGMTV_DOMAIN":         true,
	"MIKAN_MIRROR_DOMAINS": true,
	"BGMTV_MIRROR_DOMAINS": true,
	"TMDB_DOMAIN":          true,
	"TMDB_MIRROR_DOMAINS":  true,
	"ANIMETOSHO_DOMAIN":    true,
	"NYAA_DOMAIN":          true,
	"ACGRIP_DOMAIN":        true,
	"TV_BASE_PATH":         true,
	"MOVIE_BASE_PATH":      true,
	"OVA_BASE_PATH":        true,
	"DOWNLOAD_PATH":        true,
	"BACKUP_PATH":          true,
	"LOG_PATH":             true,
	"DB_PATH":              true,
	"DATA_DIR":             true,
	"ALLOWED_ORIGINS":      true,
	"HTTP_PROXY":           true,
	"HTTPS_PROXY":          true,
	"ALL_PROXY":            true,
	"NO_PROXY":             true,
}

var sensitiveKeyFragments = []string{
	"SECRET",
	"PASS",
	"PWD",
	"TOKEN",
	"COOKIE",
	"WEBHOOK",
	"SMTP",
	"CLOUD115",
	"API_KEY",
	"APIKEY",
	"PRIVATE_KEY",
	"ACCESS_KEY",
	"DEVICE_KEY",
	"SIGNING_KEY",
	"ENCRYPTION_KEY",
	"AUTH_KEY",
	"CREDENTIAL",
	"AUTHORIZATION",
	"AUTH",
	"SESSION",
	"CERT",
	"RELAY_",
	"BASE_PATH",
}

// allowedSafeConfigKeys 定义允许通过 update_system_config 修改的非敏感白名单配置键。
// 镜像域名请使用 select_mirror；认证、密钥、路径、中转与域名覆盖键一律禁止。
var allowedSafeConfigKeys = map[string]bool{
	"RSS_INTERVAL":         true,
	"STALL_TIMEOUT_HOURS":  true,
	"DISK_MIN_FREE_GB":     true,
	"USE_HARDLINK":         true,
	"TV_TEMPLATE":          true,
	"MOVIE_TEMPLATE":       true,
	"OTHER_TEMPLATE":       true,
	"TMDB_LANGUAGE":        true,
	"UI_THEME_PACK":        true,
	"BGMTV_USERNAME":       true,
	"USER_AVATAR_URL":      true,
	"AUTO_CLEANUP_ENABLED": true,
	"CLEANUP_INTERVAL":     true,
	"SCAN_INTERVAL":        true,
}

// isAllowedConfigKey 判断配置键是否在 update_system_config 安全白名单内且非受保护键。
func isAllowedConfigKey(key string) bool {
	canon := strings.ToUpper(strings.TrimSpace(key))
	canon = strings.ReplaceAll(canon, "-", "_")
	if canon == "" || isProtectedConfigKey(canon) {
		return false
	}
	return allowedSafeConfigKeys[canon]
}

// isProtectedConfigKey 判断配置键是否属于敏感凭证或受保护的内部系统状态
func isProtectedConfigKey(key string) bool {
	canon := strings.ToUpper(strings.TrimSpace(key))
	canon = strings.ReplaceAll(canon, "-", "_")
	if canon == "" {
		return true
	}
	if protectedExactKeys[canon] {
		return true
	}
	for _, frag := range sensitiveKeyFragments {
		if strings.Contains(canon, frag) {
			return true
		}
	}
	return false
}

// sanitizeLogLine 对单行日志/响应文本执行凭据脱敏
func sanitizeLogLine(line string) string {
	for _, rule := range logRedactionRules {
		line = rule.re.ReplaceAllString(line, rule.repl)
	}
	return line
}

// sanitizeLogLines 批量脱敏日志行
func sanitizeLogLines(lines []string) []string {
	if len(lines) == 0 {
		return lines
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = sanitizeLogLine(line)
	}
	return out
}

func isSensitiveChannelKey(key string) bool {
	canon := strings.ToUpper(strings.TrimSpace(key))
	canon = strings.ReplaceAll(canon, "-", "_")
	if canon == "" {
		return false
	}
	switch canon {
	case "KEY", "API_KEY", "APIKEY", "BOT_TOKEN", "TOKEN", "ACCESS_TOKEN",
		"SECRET", "WEBHOOK_SECRET", "PASSWORD", "PASSWD", "PWD", "COOKIE",
		"DEVICE_KEY", "SERVERCHAN_KEY", "BARK_KEY", "PUSHDEER_KEY",
		"SMTP_PASS", "SMTP_PASSWORD", "SMTP_USER", "AUTHORIZATION", "AUTH":
		return true
	}
	return isProtectedConfigKey(canon)
}

// redactChannelConfig 深拷贝并脱敏通知渠道配置对象中的敏感凭证字段与 URL 段
func redactChannelConfig(cfg map[string]any) map[string]any {
	if cfg == nil {
		return nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		if isSensitiveChannelKey(k) {
			out[k] = "[REDACTED]"
			continue
		}
		out[k] = redactValue(v)
	}
	return out
}

func redactValue(v any) any {
	switch val := v.(type) {
	case string:
		return sanitizeLogLine(val)
	case map[string]any:
		return redactChannelConfig(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = redactValue(item)
		}
		return out
	default:
		return v
	}
}

// containsSensitiveKey 递归检测 map 中是否包含任意敏感凭证键名
func containsSensitiveKey(m map[string]any) (string, bool) {
	for k, v := range m {
		if isSensitiveChannelKey(k) {
			return k, true
		}
		switch val := v.(type) {
		case map[string]any:
			if found, ok := containsSensitiveKey(val); ok {
				return found, true
			}
		case []any:
			for _, item := range val {
				if nested, ok := item.(map[string]any); ok {
					if found, ok := containsSensitiveKey(nested); ok {
						return found, true
					}
				}
			}
		}
	}
	return "", false
}
