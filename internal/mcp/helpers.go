package mcp

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func floatPtr(v float64) *float64 { return &v }

func jsonResult(v any) (*ToolCallResult, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ErrorResult(fmt.Sprintf("序列化结果失败: %v", err)), nil
	}
	return TextResult(string(data)), nil
}

func hasInvalidKeyChars(key string) bool {
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func parseStringArg(args map[string]interface{}, key string) (string, bool, error) {
	if args == nil {
		return "", false, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return "", false, nil
	}
	val, ok := raw.(string)
	if !ok {
		return "", true, fmt.Errorf("参数 %s 必须是字符串", key)
	}
	return val, true, nil
}

func parseBoolArg(args map[string]interface{}, key string, defaultVal bool) (bool, error) {
	if args == nil {
		return defaultVal, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return defaultVal, nil
	}
	val, ok := raw.(bool)
	if !ok {
		return false, fmt.Errorf("参数 %s 必须是布尔值", key)
	}
	return val, nil
}

func parseBoundedIntArg(args map[string]interface{}, key string, defaultVal, minVal, maxVal int, clampMax bool) (int, bool, error) {
	if args == nil {
		return defaultVal, false, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return defaultVal, false, nil
	}

	var intVal int
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) {
			return 0, true, fmt.Errorf("参数 %s 必须是有效整数", key)
		}
		if v < float64(math.MinInt) || v > float64(math.MaxInt) {
			return 0, true, fmt.Errorf("参数 %s 超出整数范围", key)
		}
		intVal = int(v)
	case int:
		intVal = v
	case int64:
		if v < int64(math.MinInt) || v > int64(math.MaxInt) {
			return 0, true, fmt.Errorf("参数 %s 超出整数范围", key)
		}
		intVal = int(v)
	default:
		return 0, true, fmt.Errorf("参数 %s 必须是整数", key)
	}

	if intVal < minVal {
		return 0, true, fmt.Errorf("参数 %s 不能小于 %d", key, minVal)
	}
	if intVal > maxVal {
		if clampMax {
			return maxVal, true, nil
		}
		return 0, true, fmt.Errorf("参数 %s 不能大于 %d", key, maxVal)
	}
	return intVal, true, nil
}

func parseOptionalFloat32Arg(args map[string]interface{}, key string) (float32, bool, error) {
	if args == nil {
		return 0, false, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return 0, false, nil
	}
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, true, fmt.Errorf("参数 %s 必须是有效数字", key)
		}
		return float32(v), true, nil
	case float32:
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return 0, true, fmt.Errorf("参数 %s 必须是有效数字", key)
		}
		return v, true, nil
	case int:
		return float32(v), true, nil
	case int64:
		return float32(v), true, nil
	default:
		return 0, true, fmt.Errorf("参数 %s 必须是数字", key)
	}
}

func parseRequiredPositiveUint(args map[string]interface{}, key string) (uint, error) {
	if args == nil {
		return 0, fmt.Errorf("缺少参数 %s", key)
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return 0, fmt.Errorf("缺少参数 %s", key)
	}
	return parsePositiveUintValue(raw, key)
}

func parsePositiveUintValue(raw interface{}, key string) (uint, error) {
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > float64(math.MaxUint32) || v != math.Trunc(v) {
			return 0, fmt.Errorf("参数 %s 无效", key)
		}
		return uint(v), nil
	case int:
		if v <= 0 {
			return 0, fmt.Errorf("参数 %s 无效", key)
		}
		return uint(v), nil
	case int64:
		if v <= 0 || v > math.MaxUint32 {
			return 0, fmt.Errorf("参数 %s 无效", key)
		}
		return uint(v), nil
	case uint:
		if v == 0 {
			return 0, fmt.Errorf("参数 %s 无效", key)
		}
		return v, nil
	default:
		return 0, fmt.Errorf("参数 %s 必须是正整数", key)
	}
}

// parseUintSliceArg 解析正整数数组参数并去重保序。
func parseUintSliceArg(args map[string]interface{}, key string, maxLen int) ([]uint, bool, error) {
	if args == nil {
		return nil, false, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil, false, nil
	}

	var vals []interface{}
	switch list := raw.(type) {
	case []interface{}:
		vals = list
	case []uint:
		vals = make([]interface{}, len(list))
		for i, v := range list {
			vals[i] = v
		}
	case []int:
		vals = make([]interface{}, len(list))
		for i, v := range list {
			vals[i] = v
		}
	default:
		return nil, true, fmt.Errorf("参数 %s 必须是正整数数组", key)
	}

	if maxLen > 0 && len(vals) > maxLen {
		return nil, true, fmt.Errorf("参数 %s 数量不能超过 %d", key, maxLen)
	}

	out := make([]uint, 0, len(vals))
	seen := make(map[uint]bool, len(vals))
	for _, item := range vals {
		id, err := parsePositiveUintValue(item, key)
		if err != nil {
			return nil, true, err
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, true, nil
}

// parseStringSliceArg 解析字符串数组参数（去除空白、跳过空项并去重保序）。
func parseStringSliceArg(args map[string]interface{}, key string, maxLen int) ([]string, bool, error) {
	if args == nil {
		return nil, false, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil, false, nil
	}

	var vals []interface{}
	switch list := raw.(type) {
	case []interface{}:
		vals = list
	case []string:
		vals = make([]interface{}, len(list))
		for i, v := range list {
			vals[i] = v
		}
	default:
		return nil, true, fmt.Errorf("参数 %s 必须是字符串数组", key)
	}

	if maxLen > 0 && len(vals) > maxLen {
		return nil, true, fmt.Errorf("参数 %s 数量不能超过 %d", key, maxLen)
	}

	out := make([]string, 0, len(vals))
	seen := make(map[string]bool, len(vals))
	for _, item := range vals {
		s, ok := item.(string)
		if !ok {
			return nil, true, fmt.Errorf("参数 %s 仅允许字符串元素", key)
		}
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, true, nil
}

// requireConfirm 破坏性操作二次确认守卫。
func requireConfirm(args map[string]interface{}, dryRun bool, actionDesc string) error {
	if dryRun {
		return nil
	}
	confirm, err := parseBoolArg(args, "confirm", false)
	if err != nil {
		return err
	}
	if !confirm {
		return fmt.Errorf("安全拦截：%s 属于破坏性操作，必须显式传入 confirm=true（建议先 dry_run=true 预览）", actionDesc)
	}
	return nil
}

// requireConfirmToken 使用恒定时间比较校验确认令牌。
func requireConfirmToken(args map[string]interface{}, expectedToken string) error {
	expectedToken = strings.TrimSpace(expectedToken)
	if expectedToken == "" {
		return errors.New("安全拦截：缺少服务端确认令牌")
	}
	got, hasToken, err := parseStringArg(args, "confirm_token")
	if err != nil {
		return err
	}
	got = strings.TrimSpace(got)
	if !hasToken || got == "" {
		return errors.New("安全拦截：请先执行 dry_run 预览并提供 confirm_token")
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(expectedToken)) != 1 {
		return errors.New("安全拦截：confirm_token 不匹配或已过期，请重新预览")
	}
	return nil
}

// sanitizePathComponent 严格校验单个文件名/路径段，防路径穿越。
func sanitizePathComponent(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "", errors.New("文件名无效或为空")
	}
	if strings.ContainsAny(trimmed, `/\`) || strings.ContainsRune(trimmed, 0) {
		return "", errors.New("文件名禁止包含路径分隔符或空字节")
	}
	if strings.Contains(trimmed, "..") {
		return "", errors.New("文件名禁止包含路径穿越片段 '..'")
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", errors.New("文件名禁止包含控制字符")
		}
	}
	return trimmed, nil
}

// lookupRSSIPs 允许单测替换 DNS 解析器，避免外网依赖。
var lookupRSSIPs = net.LookupIP

func isBlockedRSSIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func validateOptionalHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 2048 {
		return "", errors.New("URL 长度不能超过 2048 个字符")
	}
	u, err := url.ParseRequestURI(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("URL 格式无效，仅支持 http/https 协议的完整链接")
	}
	if u.User != nil {
		return "", errors.New("安全拦截：URL 禁止内嵌用户名或密码凭证")
	}
	return trimmed, nil
}

// validatePublicRSSURL 校验 RSS 链接为公网 HTTP(S) 地址，防止 SSRF 与 DNS 解析绕过。
func validatePublicRSSURL(raw string) error {
	trimmed, err := validateOptionalHTTPURL(raw)
	if err != nil {
		return err
	}
	if trimmed == "" {
		return errors.New("url 不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return errors.New("url 格式无效")
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || host == "metadata.google.internal" {
		return errors.New("安全拦截：禁止访问本地或内网地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedRSSIP(ip) {
			return errors.New("安全拦截：禁止访问私有、回环、链路本地或保留 IP 地址")
		}
		return nil
	}
	ips, err := lookupRSSIPs(host)
	if err != nil || len(ips) == 0 {
		return errors.New("安全拦截：无法解析目标主机地址")
	}
	for _, ip := range ips {
		if isBlockedRSSIP(ip) {
			return errors.New("安全拦截：目标域名解析到私有、回环、链路本地或保留 IP 地址")
		}
	}
	return nil
}

// validateFilterJSON 校验 filter_json 是否为合法 JSON，且其中正则字段均可正常编译。
func validateFilterJSON(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if !json.Valid([]byte(trimmed)) {
		return errors.New("过滤规则必须是有效的 JSON")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil
	}
	for k, v := range obj {
		lk := strings.ToLower(k)
		if !strings.Contains(lk, "regex") && !strings.Contains(lk, "pattern") {
			continue
		}
		tv := bytes.TrimSpace(v)
		if len(tv) == 0 || bytes.Equal(tv, []byte("null")) {
			continue
		}
		var single string
		if err := json.Unmarshal(tv, &single); err == nil {
			if single != "" {
				if _, err := regexp.Compile(single); err != nil {
					return fmt.Errorf("过滤规则正则字段 %s 无效: %v", k, err)
				}
			}
			continue
		}
		var list []string
		if err := json.Unmarshal(tv, &list); err == nil {
			for _, pat := range list {
				if pat != "" {
					if _, err := regexp.Compile(pat); err != nil {
						return fmt.Errorf("过滤规则正则字段 %s 无效: %v", k, err)
					}
				}
			}
		}
	}
	return nil
}

// subscriptionGroups 对齐 internal/api 的多字幕组规则：单选写 SubgroupName，多选置空并写入 AllowedSubgroups JSON。
func subscriptionGroups(preferred string, groups, allowed []string) (string, string) {
	if len(groups) == 1 {
		preferred = groups[0]
	} else if len(groups) > 1 {
		preferred = ""
	}
	if len(allowed) == 0 && len(groups) > 1 {
		allowed = groups
	}
	if len(allowed) == 0 {
		return preferred, "[]"
	}
	data, _ := json.Marshal(allowed)
	return preferred, string(data)
}

func getStallTimeout(ctx context.Context, sub ...database.Subscription) time.Duration {
	if len(sub) > 0 && sub[0].StallTimeoutHours > 0 {
		return time.Duration(sub[0].StallTimeoutHours) * time.Hour
	}
	if database.DB != nil {
		var setting database.Setting
		if err := database.DB.WithContext(ctx).Where("key = ?", "stall_timeout_hours").First(&setting).Error; err == nil {
			if hours, err := strconv.Atoi(strings.TrimSpace(setting.Value)); err == nil && hours > 0 {
				return time.Duration(hours) * time.Hour
			}
		}
	}
	return 24 * time.Hour
}

func isEpisodeStalled(ep database.Episode, timeout time.Duration) bool {
	switch ep.ManualStatus {
	case "failed", "completed", "skipped":
		return false
	}
	cutoff := time.Now().Add(-timeout)
	switch ep.Status {
	case "pending":
		return ep.CreatedAt.Before(cutoff)
	case "downloading":
		return ep.DownloadStartedAt != nil && ep.DownloadStartedAt.Before(cutoff)
	default:
		return false
	}
}

func batchStalledCounts(ctx context.Context, subIDs []uint, timeout time.Duration) map[uint]int {
	if database.DB == nil || len(subIDs) == 0 {
		return map[uint]int{}
	}
	cutoff := time.Now().Add(-timeout)
	type stalledResult struct {
		SubscriptionID uint
		Count          int64
	}
	var results []stalledResult
	database.DB.WithContext(ctx).Model(&database.Episode{}).
		Select("subscription_id, count(*) as count").
		Where("subscription_id IN ?", subIDs).
		Where(database.StalledEpisodePredicate).
		Where("(status = 'pending' AND created_at < ?) OR (status = 'downloading' AND download_started_at < ?)", cutoff, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM episodes AS done WHERE done.subscription_id = episodes.subscription_id AND done.deleted_at IS NULL AND done.season = episodes.season AND done.number = episodes.number AND done.number > 0 AND done.status IN ('organized', 'completed'))").
		Group("subscription_id").
		Find(&results)

	m := make(map[uint]int, len(results))
	for _, r := range results {
		m[r.SubscriptionID] = int(r.Count)
	}
	return m
}
