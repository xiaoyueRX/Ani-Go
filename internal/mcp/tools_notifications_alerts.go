package mcp

import (
	"context"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

func sanitizeAlertView(v notify.AlertView) notify.AlertView {
	v.Title = sanitizeLogLine(v.Title)
	v.Message = sanitizeLogLine(v.Message)
	v.Metadata = redactChannelConfig(v.Metadata)
	return v
}

func (s *Server) registerNotificationAlertTools(deps NotificationDeps) {
	s.RegisterTool(Tool{
		Name:        "list_notification_alerts",
		Description: "查询站内告警记录列表（按最新倒序，自动脱敏元数据）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"limit":       {Type: "integer", Default: 50, Minimum: floatPtr(1), Maximum: floatPtr(200)},
				"offset":      {Type: "integer", Default: 0, Minimum: floatPtr(0)},
				"unread_only": {Type: "boolean", Default: false},
				"event_type":  {Type: "string"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 50, 1, 200, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, 1000000, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		unreadOnly, err := parseBoolArg(args, "unread_only", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		eventType, _, err := parseStringArg(args, "event_type")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		res, err := bus.ListAlerts(ctx, notify.AlertListQuery{
			Limit:      limit,
			Offset:     offset,
			UnreadOnly: unreadOnly,
			EventType:  strings.TrimSpace(eventType),
		})
		if err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		for i := range res.Alerts {
			res.Alerts[i] = sanitizeAlertView(res.Alerts[i])
		}
		return jsonResult(res)
	})

	s.RegisterTool(Tool{
		Name:        "get_unread_alert_count",
		Description: "获取未读站内告警数量",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		count, err := bus.UnreadCount(ctx)
		if err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		return jsonResult(map[string]any{"unread_count": count})
	})

	s.RegisterTool(Tool{
		Name:        "mark_alert_read",
		Description: "将指定单条站内告警标记为已读",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"id": {Type: "integer", Minimum: floatPtr(1)}},
			Required:   []string{"id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		id, err := parseRequiredPositiveUint(args, "id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		unread, err := bus.MarkAlertRead(ctx, id)
		if err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		return jsonResult(map[string]any{
			"id":           id,
			"is_read":      true,
			"unread_count": unread,
		})
	})

	s.RegisterTool(Tool{
		Name:        "mark_all_alerts_read",
		Description: "将全部未读站内告警标记为已读（必须显式传入 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"confirm": {Type: "boolean", Default: false, Description: "必须为 true"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		if err := requireConfirm(args, false, "批量将全部站内告警标记为已读"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		updated, err := bus.MarkAllAlertsRead(ctx)
		if err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		return jsonResult(map[string]any{
			"updated":      updated,
			"unread_count": 0,
		})
	})
}
