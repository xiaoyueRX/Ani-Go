package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	v2 "github.com/xiaoyueRX/Ani-Go/internal/notifier/v2"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

// NotificationDeps 模块 F（通知渠道、模板、日志统计与站内告警中心）依赖注入。
type NotificationDeps struct {
	NotifyBus            *notify.Bus
	NotifyMgr            *v2.NotifyManager
	ReloadNotifiers      func()
	TestExtendedNotifier func(ctx context.Context, channel, title, message string) error
}

func (d NotificationDeps) resolveBus() *notify.Bus {
	if d.NotifyBus != nil {
		return d.NotifyBus
	}
	if database.DB != nil {
		return notify.NewBus(database.DB)
	}
	return nil
}

func (d NotificationDeps) resolveTemplateManager() *v2.TemplateManager {
	if d.NotifyMgr != nil {
		return d.NotifyMgr.GetTemplateManager()
	}
	return v2.NewTemplateManagerWithDB(database.DB)
}

func sanitizeChannelView(v notify.ChannelView) notify.ChannelView {
	v.Config = redactChannelConfig(v.Config)
	v.EndpointHint = sanitizeLogLine(v.EndpointHint)
	return v
}

func sanitizeChannelViews(views []notify.ChannelView) []notify.ChannelView {
	out := make([]notify.ChannelView, len(views))
	for i, v := range views {
		out[i] = sanitizeChannelView(v)
	}
	return out
}

func mapNotifyErr(err error) string {
	switch {
	case errors.Is(err, notify.ErrNotFound):
		return "目标记录不存在"
	case errors.Is(err, notify.ErrValidation):
		return sanitizeLogLine(strings.TrimPrefix(err.Error(), notify.ErrValidation.Error()+": "))
	default:
		return sanitizeLogLine(err.Error())
	}
}

func containsEmbeddedSecret(v any) bool {
	switch val := v.(type) {
	case string:
		return sanitizeLogLine(val) != val
	case map[string]any:
		for _, item := range val {
			if containsEmbeddedSecret(item) {
				return true
			}
		}
	case []any:
		for _, item := range val {
			if containsEmbeddedSecret(item) {
				return true
			}
		}
	}
	return false
}

func checkNotificationConfigNoSecrets(cfg map[string]any, toolName string) error {
	if len(cfg) == 0 {
		return nil
	}
	if key, found := containsSensitiveKey(cfg); found {
		return fmt.Errorf("安全拦截：%s 拒绝写入或覆盖敏感凭证字段 %q（请前往 Web UI 填写凭证）", toolName, key)
	}
	for k, v := range cfg {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "app_secret" || lk == "client_secret" || lk == "signing_secret" || lk == "webhook_url" || lk == "push_url" || lk == "headers" {
			return fmt.Errorf("安全拦截：%s 拒绝写入或覆盖凭证字段 %q（请前往 Web UI 填写凭证）", toolName, k)
		}
		if containsEmbeddedSecret(v) {
			return fmt.Errorf("安全拦截：%s 检测到字段 %q 内含敏感凭据，请前往 Web UI 配置", toolName, k)
		}
	}
	return nil
}

func parseOptionalMapArg(args map[string]interface{}, key string) (map[string]any, bool, error) {
	if args == nil {
		return nil, false, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil, false, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, true, fmt.Errorf("参数 %s 必须是对象", key)
	}
	return m, true, nil
}

var mcpDefaultEventTemplates = map[string]string{
	notify.EventMediaImported:     "🎉 新番入库：{{.AnimeTitle | default .Title}}\n🎞️ 剧集：第 {{.Episode | default 0}} 集\n📍 路径：{{.NewPath | default .SavePath}}",
	notify.EventMediaWashed:       "🔄 自动洗版替换：{{.AnimeTitle | default .Title}}\n🎞️ 剧集：第 {{.Episode | default 0}} 集\n📍 新路径：{{.NewPath | default .SavePath}}",
	notify.EventRelayTransferred:  "🚚 慢种中转回传：{{.Title | default .AnimeTitle}}\n💾 大小：{{.Size | default \"未知\"}}",
	notify.EventFaultBGMToken401:  "🚨 Bangumi Token 失效 (401)：{{.Title | default \"鉴权失败\"}}\n{{.Content | default \"请在设置页重新授权或更新 BGM UserToken\"}}",
	notify.EventFaultNotInQB:      "⚠️ 推送种子不在 qB：{{.Name | default .Title}}\n{{.Content | default .Error}}",
	notify.EventFaultQueueStalled: "⚠️ 队列堵塞 / 死种：{{.Name | default .Title}}\n{{.Content | default .Error}}",
	notify.EventSystemTest:        "🔔 Ani-Go 测试通知：{{.Title | default \"测试事件\"}}\n{{.Content | default \"如果您收到此消息，说明通知配置正常。\"}}",
}

// RegisterNotificationTools 注册模块 F 全部 18 个通知渠道/模板/日志/统计与站内告警中心工具。
func (s *Server) RegisterNotificationTools(deps NotificationDeps) {
	s.registerNotificationChannelTools(deps)
	s.registerNotificationTemplateTools(deps)
	s.registerNotificationLogTools()
	s.registerNotificationAlertTools(deps)
}

func (s *Server) registerNotificationChannelTools(deps NotificationDeps) {
	channelTypeNames := func() []string {
		types := notify.AllChannelTypes()
		out := make([]string, 0, len(types))
		for _, t := range types {
			out = append(out, t.Type)
		}
		return out
	}()

	s.RegisterTool(Tool{
		Name:        "list_notification_channels",
		Description: "列出全部通知渠道（强制脱敏所有 key/secret/token/webhook_secret 字段）及事件元数据",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		channels, err := bus.ListChannels(ctx)
		if err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		return jsonResult(map[string]any{
			"channels":         sanitizeChannelViews(channels),
			"event_types":      notify.AllEventTypes(),
			"channel_types":    notify.AllChannelTypes(),
			"cooldown_seconds": bus.GetCooldownSeconds(ctx),
		})
	})

	s.RegisterTool(Tool{
		Name:        "create_notification_channel",
		Description: "创建通知渠道（拒绝通过 MCP 写入明文密钥/Token/Webhook 凭证，凭证请前往 Web UI 填写）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"name":    {Type: "string", Description: "渠道名称"},
				"type":    {Type: "string", Enum: channelTypeNames, Description: "渠道类型"},
				"enabled": {Type: "boolean", Default: true, Description: "是否启用"},
				"events":  {Type: "array", Items: &Property{Type: "string"}, Description: "订阅事件列表"},
				"config":  {Type: "object", Description: "非敏感配置对象（拒收明文密钥）"},
			},
			Required: []string{"name", "type"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		name, _, err := parseStringArg(args, "name")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		chType, _, err := parseStringArg(args, "type")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		enabled, err := parseOptionalBoolPtrArg(args, "enabled")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		events, _, err := parseStringSliceArg(args, "events", 64)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		cfg, _, err := parseOptionalMapArg(args, "config")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := checkNotificationConfigNoSecrets(cfg, "create_notification_channel"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		ch, err := bus.CreateChannel(ctx, notify.ChannelCreateInput{
			Name:    strings.TrimSpace(name),
			Type:    strings.TrimSpace(chType),
			Enabled: enabled,
			Events:  events,
			Config:  cfg,
		})
		if err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		if deps.ReloadNotifiers != nil {
			deps.ReloadNotifiers()
		}
		return jsonResult(sanitizeChannelView(*ch))
	})

	s.RegisterTool(Tool{
		Name:        "update_notification_channel",
		Description: "更新或热切换通知渠道非敏感配置/开关/订阅事件（拒绝明文覆盖凭证字段）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"id":      {Type: "integer", Minimum: floatPtr(1), Description: "渠道 ID"},
				"name":    {Type: "string"},
				"type":    {Type: "string", Enum: channelTypeNames},
				"enabled": {Type: "boolean"},
				"events":  {Type: "array", Items: &Property{Type: "string"}},
				"config":  {Type: "object", Description: "仅允许非敏感配置字段（拒收明文密钥）"},
			},
			Required: []string{"id"},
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
		var input notify.ChannelUpdateInput
		if input.Name, err = parseOptionalStringPtrArg(args, "name"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if input.Type, err = parseOptionalStringPtrArg(args, "type"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if input.Enabled, err = parseOptionalBoolPtrArg(args, "enabled"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if events, hasEvents, eErr := parseStringSliceArg(args, "events", 64); eErr != nil {
			return ErrorResult(eErr.Error()), nil
		} else if hasEvents {
			input.Events = &events
		}
		cfg, hasCfg, err := parseOptionalMapArg(args, "config")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if hasCfg {
			if err := checkNotificationConfigNoSecrets(cfg, "update_notification_channel"); err != nil {
				return ErrorResult(err.Error()), nil
			}
			input.Config = cfg
		}
		ch, err := bus.UpdateChannel(ctx, id, input)
		if err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		if deps.ReloadNotifiers != nil {
			deps.ReloadNotifiers()
		}
		return jsonResult(sanitizeChannelView(*ch))
	})

	s.RegisterTool(Tool{
		Name:        "delete_notification_channel",
		Description: "删除指定通知渠道（破坏性操作，必须显式传入 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"id":      {Type: "integer", Minimum: floatPtr(1)},
				"confirm": {Type: "boolean", Default: false, Description: "必须为 true"},
			},
			Required: []string{"id"},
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
		if err := requireConfirm(args, false, "删除通知渠道"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := bus.DeleteChannel(ctx, id); err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		if deps.ReloadNotifiers != nil {
			deps.ReloadNotifiers()
		}
		return jsonResult(map[string]any{"deleted": true, "id": id})
	})

	s.RegisterTool(Tool{
		Name:        "test_notification_channel",
		Description: "测试发送通知（传 channel_id 测事件总线渠道，或传 channel 测通知管理器/扩展渠道）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"channel_id": {Type: "integer", Minimum: floatPtr(1), Description: "事件总线渠道 ID"},
				"channel":    {Type: "string", Description: "扩展/内置渠道名（留空且无 channel_id 时测试全部已配置渠道）"},
				"title":      {Type: "string"},
				"message":    {Type: "string"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		title, _, err := parseStringArg(args, "title")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		message, _, err := parseStringArg(args, "message")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if rawID, exists := args["channel_id"]; exists && rawID != nil {
			chID, err := parsePositiveUintValue(rawID, "channel_id")
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			bus := deps.resolveBus()
			if bus == nil {
				return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
			}
			callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			res, err := bus.TestChannel(callCtx, chID, title, message)
			if err != nil {
				return ErrorResult(mapNotifyErr(err)), nil
			}
			res.Error = sanitizeLogLine(res.Error)
			return jsonResult(res)
		}

		channel, _, err := parseStringArg(args, "channel")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if strings.TrimSpace(title) == "" {
			title = "Ani-Go 测试通知"
		}
		if strings.TrimSpace(message) == "" {
			message = "这是一条来自 Ani-Go MCP 的测试消息。"
		}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var sendErr error
		switch {
		case deps.NotifyMgr != nil:
			sendErr = deps.NotifyMgr.SendTestWithFallback(callCtx, strings.TrimSpace(channel), title, message, func(c context.Context) error {
				if deps.TestExtendedNotifier == nil {
					return errors.New("扩展通知渠道测试器未配置")
				}
				return deps.TestExtendedNotifier(c, strings.TrimSpace(channel), title, message)
			})
		case strings.TrimSpace(channel) != "" && deps.TestExtendedNotifier != nil:
			sendErr = deps.TestExtendedNotifier(callCtx, strings.TrimSpace(channel), title, message)
		default:
			sendErr = errors.New("通知管理器未初始化，无法测试通知渠道")
		}
		if sendErr != nil {
			return jsonResult(map[string]any{"success": false, "error": sanitizeLogLine(sendErr.Error())})
		}
		return jsonResult(map[string]any{"success": true, "message": "测试通知已发送"})
	})

	s.RegisterTool(Tool{
		Name:        "get_notification_config",
		Description: "读取通知事件总线冷却去重配置与支持元数据",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		return jsonResult(map[string]any{
			"cooldown_seconds": bus.GetCooldownSeconds(ctx),
			"max_alerts":       notify.MaxAlertRetention,
			"event_types":      notify.AllEventTypes(),
			"channel_types":    notify.AllChannelTypes(),
		})
	})

	s.RegisterTool(Tool{
		Name:        "update_notification_config",
		Description: "热更新故障通知冷却去重窗口（秒）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"cooldown_seconds": {Type: "integer", Minimum: floatPtr(0), Description: "冷却秒数 (>=0)"},
			},
			Required: []string{"cooldown_seconds"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		bus := deps.resolveBus()
		if bus == nil {
			return ErrorResult("通知总线未就绪（数据库未初始化）"), nil
		}
		sec, present, err := parseBoundedIntArg(args, "cooldown_seconds", 0, 0, 86400*30, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if !present {
			return ErrorResult("缺少参数 cooldown_seconds"), nil
		}
		if err := bus.SetCooldownSeconds(ctx, sec); err != nil {
			return ErrorResult(mapNotifyErr(err)), nil
		}
		return jsonResult(map[string]any{
			"cooldown_seconds": bus.GetCooldownSeconds(ctx),
			"max_alerts":       notify.MaxAlertRetention,
		})
	})
}

func (s *Server) registerNotificationTemplateTools(deps NotificationDeps) {
	s.RegisterTool(Tool{
		Name:        "list_notification_templates",
		Description: "列出全部通知模板（默认模板 + 自定义覆盖）",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		tm := deps.resolveTemplateManager()
		catalog := tm.ListTemplates()
		eventTypes := notify.AllEventTypes()
		defaults := make(map[string]string, len(eventTypes))
		items := make([]v2.TemplateInfo, 0, len(eventTypes)+len(catalog.Items))
		for _, info := range eventTypes {
			tmpl := mcpDefaultEventTemplates[info.Type]
			if tmpl == "" {
				tmpl = "{{.Title}}\n{{.Content}}"
			}
			defaults[info.Type] = tmpl
			items = append(items, v2.TemplateInfo{
				EventType: info.Type,
				Channel:   "default",
				Template:  tmpl,
				IsCustom:  false,
			})
		}
		for _, it := range catalog.Items {
			if it.IsCustom {
				items = append(items, it)
			}
		}
		return jsonResult(map[string]any{
			"defaults":        defaults,
			"custom":          catalog.Custom,
			"items":           items,
			"event_types":     eventTypes,
			"legacy_defaults": catalog.Defaults,
		})
	})

	s.RegisterTool(Tool{
		Name:        "update_notification_template",
		Description: "更新指定事件/渠道的自定义通知模板并热重载",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"event_type": {Type: "string", Description: "事件类型"},
				"channel":    {Type: "string", Description: "可选渠道名（留空为 default）"},
				"template":   {Type: "string", Description: "Go text/template 模板文本"},
			},
			Required: []string{"event_type", "template"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		eventType, _, err := parseStringArg(args, "event_type")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		channel, _, err := parseStringArg(args, "channel")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		tmpl, _, err := parseStringArg(args, "template")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		eventType = strings.TrimSpace(eventType)
		if eventType == "" {
			return ErrorResult("event_type 不能为空"), nil
		}
		tm := deps.resolveTemplateManager()
		if err := tm.SetTemplate(eventType, strings.TrimSpace(channel), tmpl); err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		if deps.NotifyMgr != nil {
			_ = deps.NotifyMgr.ReloadTemplates()
		}
		return jsonResult(map[string]any{"updated": true, "event_type": eventType, "channel": strings.TrimSpace(channel)})
	})

	s.RegisterTool(Tool{
		Name:        "preview_notification_template",
		Description: "在线预览通知模板渲染效果（无副作用）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"event_type":  {Type: "string"},
				"channel":     {Type: "string"},
				"template":    {Type: "string"},
				"sample_data": {Type: "object"},
			},
			Required: []string{"template"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		eventType, _, err := parseStringArg(args, "event_type")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		channel, _, err := parseStringArg(args, "channel")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		tmpl, _, err := parseStringArg(args, "template")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		sampleData, _, err := parseOptionalMapArg(args, "sample_data")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if strings.TrimSpace(eventType) == "" {
			eventType = "download.completed"
		}
		tm := deps.resolveTemplateManager()
		rendered, err := tm.PreviewTemplate(strings.TrimSpace(eventType), strings.TrimSpace(channel), tmpl, sampleData)
		if err != nil {
			return ErrorResult(fmt.Sprintf("模板渲染失败: %s", sanitizeLogLine(err.Error()))), nil
		}
		return jsonResult(map[string]any{"rendered": sanitizeLogLine(rendered)})
	})

	s.RegisterTool(Tool{
		Name:        "reset_notification_template",
		Description: "重置指定事件/渠道的自定义通知模板为默认值（破坏性操作，必须传 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"event_type": {Type: "string"},
				"channel":    {Type: "string"},
				"confirm":    {Type: "boolean", Default: false, Description: "必须为 true"},
			},
			Required: []string{"event_type"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		eventType, _, err := parseStringArg(args, "event_type")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		channel, _, err := parseStringArg(args, "channel")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		eventType = strings.TrimSpace(eventType)
		if eventType == "" {
			return ErrorResult("event_type 不能为空"), nil
		}
		if err := requireConfirm(args, false, "重置通知模板"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		tm := deps.resolveTemplateManager()
		if err := tm.DeleteTemplate(eventType, strings.TrimSpace(channel)); err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		if deps.NotifyMgr != nil {
			_ = deps.NotifyMgr.ReloadTemplates()
		}
		return jsonResult(map[string]any{"reset": true, "event_type": eventType, "channel": strings.TrimSpace(channel)})
	})
}

func (s *Server) registerNotificationLogTools() {
	s.RegisterTool(Tool{
		Name:        "list_notification_logs",
		Description: "分页查询通知投递日志（自动脱敏敏感凭证）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"channel":    {Type: "string"},
				"status":     {Type: "string"},
				"event_type": {Type: "string"},
				"page":       {Type: "integer", Default: 1, Minimum: floatPtr(1)},
				"page_size":  {Type: "integer", Default: 20, Minimum: floatPtr(1), Maximum: floatPtr(100)},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		channel, _, err := parseStringArg(args, "channel")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		status, _, err := parseStringArg(args, "status")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		eventType, _, err := parseStringArg(args, "event_type")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		page, _, err := parseBoundedIntArg(args, "page", 1, 1, 100000, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		pageSize, _, err := parseBoundedIntArg(args, "page_size", 20, 1, 100, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		total, logs, err := v2.GetNotificationLogs(v2.NotificationLogFilter{
			Channel:   strings.TrimSpace(channel),
			Status:    strings.TrimSpace(status),
			EventType: strings.TrimSpace(eventType),
			Page:      page,
			PageSize:  pageSize,
		})
		if err != nil {
			return ErrorResult(fmt.Sprintf("查询通知日志失败: %s", sanitizeLogLine(err.Error()))), nil
		}
		for i := range logs {
			logs[i].Title = sanitizeLogLine(logs[i].Title)
			logs[i].Content = sanitizeLogLine(logs[i].Content)
			logs[i].ErrorMsg = sanitizeLogLine(logs[i].ErrorMsg)
		}
		return jsonResult(map[string]any{
			"total":     total,
			"page":      page,
			"page_size": pageSize,
			"logs":      logs,
		})
	})

	s.RegisterTool(Tool{
		Name:        "get_notification_stats",
		Description: "查询通知投递汇总与各渠道分布统计",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		stats, err := v2.GetNotificationStats()
		if err != nil {
			return ErrorResult(fmt.Sprintf("获取通知统计失败: %s", sanitizeLogLine(err.Error()))), nil
		}
		return jsonResult(stats)
	})

	s.RegisterTool(Tool{
		Name:        "clear_notification_logs",
		Description: "清理历史通知日志（默认 dry_run=true 预览估算；实删需 dry_run=false && confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"days":    {Type: "integer", Default: 30, Minimum: floatPtr(0), Description: "清理 N 天前的日志（0=全部）"},
				"dry_run": {Type: "boolean", Default: true, Description: "默认 true 仅估算待清理条数"},
				"confirm": {Type: "boolean", Default: false, Description: "实删时必须为 true"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		days, _, err := parseBoundedIntArg(args, "days", 30, 0, 36500, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "清空通知投递日志"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		var count int64
		q := database.DB.WithContext(ctx).Model(&database.NotificationLog{})
		if days > 0 {
			cutoff := time.Now().AddDate(0, 0, -days)
			q = q.Where("created_at < ?", cutoff)
		}
		q.Count(&count)
		if dryRun {
			return jsonResult(map[string]any{
				"dry_run":         true,
				"days":            days,
				"would_delete":    count,
				"cleared":         false,
				"message":         "dry-run 预览完成，未删除日志；实删请传 dry_run=false 且 confirm=true",
			})
		}
		if err := v2.ClearNotificationLogs(days); err != nil {
			return ErrorResult(fmt.Sprintf("清空通知日志失败: %s", sanitizeLogLine(err.Error()))), nil
		}
		return jsonResult(map[string]any{
			"dry_run": false,
			"days":    days,
			"deleted": count,
			"cleared": true,
		})
	})
}
