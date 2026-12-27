// Package notify 提供开源通用、支持全热切换的统一事件通知总线与站内告警中心。
package notify

import (
	"strings"
	"time"
)

// 标准业务与静默故障事件类型
const (
	EventMediaImported     = "media.imported"      // 新番入库
	EventMediaWashed       = "media.washed"        // 自动洗版替换
	EventRelayTransferred  = "relay.transferred"   // 慢种中转回传
	EventFaultBGMToken401  = "fault.bgm_token_401" // BGM Token 失效
	EventFaultNotInQB      = "fault.not_in_qb"     // 推送种子不在 qB
	EventFaultQueueStalled = "fault.queue_stalled" // 队列堵塞/死种
	EventSystemTest        = "system.test"         // 测试事件
)

// 告警严重级别
const (
	SeverityInfo    = "info"
	SeverityWarning = "warning"
	SeverityError   = "error"
)

// CoreEventAlertCreated 发布到 core.EventBus 供 SSE 实时刷新未读红点
const CoreEventAlertCreated = "alert.created"

// EventTypeInfo 描述一个标准事件类型的元信息
type EventTypeInfo struct {
	Type            string `json:"type"`
	Category        string `json:"category"` // media | relay | fault | system
	DefaultSeverity string `json:"default_severity"`
	LabelZH         string `json:"label_zh"`
	LabelEN         string `json:"label_en"`
}

var standardEvents = []EventTypeInfo{
	{
		Type:            EventMediaImported,
		Category:        "media",
		DefaultSeverity: SeverityInfo,
		LabelZH:         "新番入库",
		LabelEN:         "Media Imported",
	},
	{
		Type:            EventMediaWashed,
		Category:        "media",
		DefaultSeverity: SeverityInfo,
		LabelZH:         "自动洗版替换",
		LabelEN:         "Auto Wash Replaced",
	},
	{
		Type:            EventRelayTransferred,
		Category:        "relay",
		DefaultSeverity: SeverityInfo,
		LabelZH:         "慢种中转回传",
		LabelEN:         "Relay Transferred",
	},
	{
		Type:            EventFaultBGMToken401,
		Category:        "fault",
		DefaultSeverity: SeverityError,
		LabelZH:         "BGM Token 失效 (401)",
		LabelEN:         "BGM Token Invalid (401)",
	},
	{
		Type:            EventFaultNotInQB,
		Category:        "fault",
		DefaultSeverity: SeverityWarning,
		LabelZH:         "推送种子不在 qB",
		LabelEN:         "Torrent Missing in qB",
	},
	{
		Type:            EventFaultQueueStalled,
		Category:        "fault",
		DefaultSeverity: SeverityWarning,
		LabelZH:         "队列堵塞 / 死种",
		LabelEN:         "Queue Stalled / Dead Torrent",
	},
	{
		Type:            EventSystemTest,
		Category:        "system",
		DefaultSeverity: SeverityInfo,
		LabelZH:         "测试事件",
		LabelEN:         "Test Event",
	},
}

var standardEventMap = func() map[string]EventTypeInfo {
	m := make(map[string]EventTypeInfo, len(standardEvents))
	for _, info := range standardEvents {
		m[info.Type] = info
	}
	return m
}()

// AllEventTypes 返回所有受支持的标准事件元数据副本
func AllEventTypes() []EventTypeInfo {
	out := make([]EventTypeInfo, len(standardEvents))
	copy(out, standardEvents)
	return out
}

// AllEventTypeNames 返回所有标准事件类型字符串
func AllEventTypeNames() []string {
	out := make([]string, len(standardEvents))
	for i, info := range standardEvents {
		out[i] = info.Type
	}
	return out
}

// IsValidEventType 校验事件类型是否为受支持的标准事件
func IsValidEventType(eventType string) bool {
	_, ok := standardEventMap[strings.TrimSpace(eventType)]
	return ok
}

// IsFaultEvent 判断事件是否属于静默故障告警（启用冷却去重窗口）
func IsFaultEvent(eventType string) bool {
	t := strings.TrimSpace(eventType)
	if info, ok := standardEventMap[t]; ok {
		return info.Category == "fault"
	}
	return strings.HasPrefix(t, "fault.")
}

// DefaultSeverityFor 返回事件类型的默认告警级别
func DefaultSeverityFor(eventType string) string {
	if info, ok := standardEventMap[strings.TrimSpace(eventType)]; ok {
		return info.DefaultSeverity
	}
	if IsFaultEvent(eventType) {
		return SeverityWarning
	}
	return SeverityInfo
}

// EventLabelZH 返回事件类型的中文标签
func EventLabelZH(eventType string) string {
	if info, ok := standardEventMap[strings.TrimSpace(eventType)]; ok {
		return info.LabelZH
	}
	return strings.TrimSpace(eventType)
}

// Event 统一事件模型
type Event struct {
	Type       string         `json:"type"`
	Severity   string         `json:"severity,omitempty"`
	Title      string         `json:"title"`
	Message    string         `json:"message"`
	DedupeKey  string         `json:"dedupe_key,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	OccurredAt time.Time      `json:"occurred_at"`
}

func normalizeSeverity(severity, eventType string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case SeverityInfo, SeverityWarning, SeverityError:
		return strings.ToLower(strings.TrimSpace(severity))
	default:
		return DefaultSeverityFor(eventType)
	}
}
