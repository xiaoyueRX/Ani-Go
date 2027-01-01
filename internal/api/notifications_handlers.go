package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/notifier"
	v2 "github.com/xiaoyueRX/Ani-Go/internal/notifier/v2"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

// ============================================================
// 通知测试
// ============================================================

type testNotifyRequest struct {
	Channel string `json:"channel"` // 空=所有已配置渠道
	Title   string `json:"title"`
	Message string `json:"message"`
}

// handleTestNotify 发送测试通知
// POST /api/notify/test
func (s *Server) handleTestNotify(w http.ResponseWriter, r *http.Request) {
	var req testNotifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	if req.Title == "" {
		req.Title = "Ani-Go 测试通知"
	}
	if req.Message == "" {
		req.Message = "这是一条来自 Ani-Go 的测试消息，如果您收到说明通知配置正常。"
	}

	ctx := r.Context()
	var err error
	testExtended := func(ctx context.Context) error {
		// 仅在命中扩展渠道分支时校验扩展通知插件状态，避免停用插件时误阻断内置渠道测试
		if s.pluginManager != nil && !s.pluginManager.IsPluginActive("extended-notifiers") {
			return errors.New("消息通知推送插件当前未运行，请在插件管理中检查状态")
		}
		return s.testExtendedNotifier(ctx, req.Channel, req.Title, req.Message)
	}
	switch {
	case s.notifyMgr != nil:
		err = s.notifyMgr.SendTestWithFallback(ctx, req.Channel, req.Title, req.Message, testExtended)
	case req.Channel != "":
		err = testExtended(ctx)
	default:
		err = errors.New("通知中心未初始化，无法测试已配置渠道")
	}

	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"success": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "测试通知已发送",
	})
}

// testExtendedNotifier 测试扩展通知插件通道 (Bark, ServerChan, Discord, Slack, Gotify, Ntfy, Pushover, Email)
func (s *Server) testExtendedNotifier(ctx context.Context, channel, title, message string) error {
	getSetting := func(key string) string {
		if database.DB != nil {
			var st database.Setting
			if err := database.DB.Where("key = ?", key).First(&st).Error; err == nil {
				if v := strings.TrimSpace(st.Value); v != "" {
					return v
				}
			}
		}
		return strings.TrimSpace(os.Getenv(key))
	}

	var target core.Notifier
	switch strings.ToLower(channel) {
	case "bark":
		key := getSetting("BARK_DEVICE_KEY")
		if key == "" {
			return fmt.Errorf("Bark 设备密钥 (BARK_DEVICE_KEY) 未配置")
		}
		target = notifier.NewPushNotifier(notifier.PushBark, getSetting("BARK_SERVER_URL"), key, "")
	case "serverchan":
		key := getSetting("SERVERCHAN_KEY")
		if key == "" {
			return fmt.Errorf("Server酱 SCKEY (SERVERCHAN_KEY) 未配置")
		}
		target = notifier.NewPushNotifier(notifier.PushServerChan, "", key, "")
	case "discord":
		webhook := getSetting("DISCORD_WEBHOOK")
		if webhook == "" {
			return fmt.Errorf("Discord Webhook 未配置")
		}
		target = notifier.NewDiscordNotifier(webhook)
	case "slack":
		webhook := getSetting("SLACK_WEBHOOK")
		if webhook == "" {
			return fmt.Errorf("Slack Webhook 未配置")
		}
		target = notifier.NewSlackNotifier(webhook)
	case "gotify":
		url := getSetting("GOTIFY_URL")
		token := getSetting("GOTIFY_TOKEN")
		if url == "" || token == "" {
			return fmt.Errorf("Gotify URL 或 Token 未配置")
		}
		target = notifier.NewPushNotifier(notifier.PushGotify, url, token, "")
	case "ntfy":
		topic := getSetting("NTFY_TOPIC")
		if topic == "" {
			return fmt.Errorf("Ntfy Topic 未配置")
		}
		target = notifier.NewPushNotifier(notifier.PushNtfy, getSetting("NTFY_URL"), topic, "")
	case "pushover":
		token := getSetting("PUSHOVER_TOKEN")
		user := getSetting("PUSHOVER_USER")
		if token == "" || user == "" {
			return fmt.Errorf("Pushover Token 或 User 未配置")
		}
		target = notifier.NewPushNotifier(notifier.PushPushover, "", token, user)
	case "email", "smtp":
		host := getSetting("EMAIL_SMTP_HOST")
		port := getSetting("EMAIL_SMTP_PORT")
		user := getSetting("EMAIL_SMTP_USER")
		pass := getSetting("EMAIL_SMTP_PASS")
		from := getSetting("EMAIL_SMTP_FROM")
		if from == "" {
			from = user
		}
		toStr := getSetting("EMAIL_SMTP_TO")
		if host == "" || user == "" || toStr == "" {
			return fmt.Errorf("SMTP 服务器、用户名或收件人邮箱未配置")
		}
		var toList []string
		for _, item := range strings.Split(toStr, ",") {
			trimmed := strings.TrimSpace(item)
			if trimmed != "" {
				toList = append(toList, trimmed)
			}
		}
		target = notifier.NewEmailNotifier(host, port, user, pass, from, toList)
	case "matrix":
		hs := getSetting("MATRIX_HOMESERVER")
		token := getSetting("MATRIX_TOKEN")
		room := getSetting("MATRIX_ROOM_ID")
		if hs == "" || token == "" || room == "" {
			return fmt.Errorf("Matrix 服务器、Token 或 Room ID 未配置")
		}
		target = notifier.NewMatrixNotifier(hs, token, room)
	case "line":
		token := getSetting("LINE_CHANNEL_TOKEN")
		user := getSetting("LINE_USER_ID")
		if token == "" || user == "" {
			return fmt.Errorf("LINE Channel Token 或 User ID 未配置")
		}
		target = notifier.NewLINENotifier(token, user)
	case "whatsapp":
		phone := getSetting("WHATSAPP_PHONE_ID")
		token := getSetting("WHATSAPP_TOKEN")
		to := getSetting("WHATSAPP_TO")
		if phone == "" || token == "" || to == "" {
			return fmt.Errorf("WhatsApp Phone ID, Token 或 接收者号码未配置")
		}
		target = notifier.NewWhatsAppNotifier(phone, token, to)
	case "signal":
		url := getSetting("SIGNAL_API_URL")
		sender := getSetting("SIGNAL_SENDER")
		recipients := getSetting("SIGNAL_RECIPIENTS")
		if url == "" || sender == "" || recipients == "" {
			return fmt.Errorf("Signal API URL, Sender 或 接收者未配置")
		}
		var rList []string
		for _, r := range strings.Split(recipients, ",") {
			if trimmed := strings.TrimSpace(r); trimmed != "" {
				rList = append(rList, trimmed)
			}
		}
		target = notifier.NewSignalNotifierWithParams(url, sender, rList)
	case "wechat", "weixin", "mp_wechat":
		appID := getSetting("WECHAT_APP_ID")
		appSecret := getSetting("WECHAT_APP_SECRET")
		userID := getSetting("WECHAT_USER_ID")
		templateID := getSetting("WECHAT_TEMPLATE_ID")
		if appID == "" || appSecret == "" || userID == "" {
			return fmt.Errorf("微信公众号 AppID、AppSecret 或 OpenID/UserID 未配置")
		}
		target = notifier.NewWeChatNotifierWithParams(appID, appSecret, userID, templateID)
	default:
		return fmt.Errorf("%w: %s", v2.ErrNotifierNotFound, channel)
	}

	return target.Send(ctx, title, message)
}

// ============================================================
// 通知履历与投递监控 API
// ============================================================

// handleListNotificationLogs 查询通知投递流水
// GET /api/notifications/logs
func (s *Server) handleListNotificationLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	filter := v2.NotificationLogFilter{
		Channel:   q.Get("channel"),
		Status:    q.Get("status"),
		EventType: q.Get("eventType"),
		Page:      page,
		PageSize:  pageSize,
	}

	total, logs, err := v2.GetNotificationLogs(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("查询通知日志失败: %v", err)})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
		"logs":     logs,
	})
}

// handleClearNotificationLogs 清空通知日志
// DELETE /api/notifications/logs
func (s *Server) handleClearNotificationLogs(w http.ResponseWriter, r *http.Request) {
	days := 0
	if values, present := r.URL.Query()["days"]; present {
		value, err := strconv.ParseUint(values[0], 10, 31)
		if err != nil || len(values) != 1 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "days 必须是单个非负整数"})
			return
		}
		days = int(value)
	}
	if err := v2.ClearNotificationLogs(days); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("清空通知日志失败: %v", err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "通知记录清理完成",
	})
}

// handleGetNotificationStats 查询通知汇总与渠道分布
// GET /api/notifications/stats
func (s *Server) handleGetNotificationStats(w http.ResponseWriter, r *http.Request) {
	stats, err := v2.GetNotificationStats()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("获取通知统计失败: %v", err)})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// ============================================================
// 通知模板系统 (Notification Templates)
// ============================================================

func (s *Server) getTemplateManager() *v2.TemplateManager {
	if s.notifyMgr != nil {
		return s.notifyMgr.GetTemplateManager()
	}
	return v2.NewTemplateManagerWithDB(database.DB)
}

var currentEventDefaultTemplates = map[string]string{
	notify.EventMediaImported:     "🎉 新番入库：{{.AnimeTitle | default .Title}}\n🎞️ 剧集：第 {{.Episode | default 0}} 集\n📍 路径：{{.NewPath | default .SavePath}}",
	notify.EventMediaWashed:       "🔄 自动洗版替换：{{.AnimeTitle | default .Title}}\n🎞️ 剧集：第 {{.Episode | default 0}} 集\n📍 新路径：{{.NewPath | default .SavePath}}",
	notify.EventRelayTransferred:  "🚚 慢种中转回传：{{.Title | default .AnimeTitle}}\n💾 大小：{{.Size | default \"未知\"}}",
	notify.EventFaultBGMToken401:  "🚨 Bangumi Token 失效 (401)：{{.Title | default \"鉴权失败\"}}\n{{.Content | default \"请在设置页重新授权或更新 BGM UserToken\"}}",
	notify.EventFaultNotInQB:      "⚠️ 推送种子不在 qB：{{.Name | default .Title}}\n{{.Content | default .Error}}",
	notify.EventFaultQueueStalled: "⚠️ 队列堵塞 / 死种：{{.Name | default .Title}}\n{{.Content | default .Error}}",
	notify.EventSystemTest:        "🔔 Ani-Go 测试通知：{{.Title | default \"测试事件\"}}\n{{.Content | default \"如果您收到此消息，说明通知配置正常。\"}}",
}

// handleListNotificationTemplates 获取全部通知模板配置（扁平 JSON，默认事件集合与 /api/notifications/channels 对齐）
// GET /api/notifications/templates
func (s *Server) handleListNotificationTemplates(w http.ResponseWriter, r *http.Request) {
	tm := s.getTemplateManager()
	catalog := tm.ListTemplates()
	eventTypes := notify.AllEventTypes()
	defaults := make(map[string]string, len(eventTypes))
	items := make([]v2.TemplateInfo, 0, len(eventTypes)+len(catalog.Items))
	for _, info := range eventTypes {
		tmpl := currentEventDefaultTemplates[info.Type]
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
	writeJSON(w, http.StatusOK, map[string]any{
		"defaults":        defaults,
		"custom":          catalog.Custom,
		"items":           items,
		"event_types":     eventTypes,
		"legacy_defaults": catalog.Defaults,
	})
}

type updateTemplateRequest struct {
	EventType string `json:"event_type"`
	Channel   string `json:"channel"`
	Template  string `json:"template"`
}

// handleUpdateNotificationTemplate 更新指定事件/渠道的通知模板
// PUT /api/notifications/templates
func (s *Server) handleUpdateNotificationTemplate(w http.ResponseWriter, r *http.Request) {
	var req updateTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的请求体: " + err.Error()})
		return
	}

	req.EventType = strings.TrimSpace(req.EventType)
	req.Channel = strings.TrimSpace(req.Channel)
	if req.EventType == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "event_type 不能为空"})
		return
	}

	tm := s.getTemplateManager()
	if err := tm.SetTemplate(req.EventType, req.Channel, req.Template); err != nil {
		if errors.Is(err, v2.ErrInvalidTemplate) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		} else {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存通知模板失败"})
		}
		return
	}

	if s.notifyMgr != nil {
		_ = s.notifyMgr.ReloadTemplates()
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code":    0,
		"message": "模板已成功更新并生效",
	})
}

type previewTemplateRequest struct {
	EventType  string         `json:"event_type"`
	Channel    string         `json:"channel"`
	Template   string         `json:"template"`
	SampleData map[string]any `json:"sample_data"`
}

// handlePreviewNotificationTemplate 预览模板渲染效果
// POST /api/notifications/templates/preview
func (s *Server) handlePreviewNotificationTemplate(w http.ResponseWriter, r *http.Request) {
	var req previewTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的请求体: " + err.Error()})
		return
	}

	req.EventType = strings.TrimSpace(req.EventType)
	if req.EventType == "" {
		req.EventType = core.EventDownloadCompleted
	}

	tm := s.getTemplateManager()
	rendered, err := tm.PreviewTemplate(req.EventType, req.Channel, req.Template, req.SampleData)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "模板渲染失败: " + err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 0,
		"data": map[string]string{
			"rendered": rendered,
		},
	})
}

type resetTemplateRequest struct {
	EventType string `json:"event_type"`
	Channel   string `json:"channel"`
}

// handleResetNotificationTemplate 移除指定事件与渠道的覆盖模板。
func (s *Server) handleResetNotificationTemplate(w http.ResponseWriter, r *http.Request) {
	var req resetTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "需要包含 event_type 的通知模板请求"})
		return
	}
	req.EventType = strings.TrimSpace(req.EventType)
	req.Channel = strings.TrimSpace(req.Channel)
	if req.EventType == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "event_type 不能为空"})
		return
	}

	tm := s.getTemplateManager()
	if err := tm.DeleteTemplate(req.EventType, req.Channel); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "重置模板失败: " + err.Error()})
		return
	}

	if s.notifyMgr != nil {
		_ = s.notifyMgr.ReloadTemplates()
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code":    0,
		"message": "通知模板已成功重置为内置默认值",
	})
}
