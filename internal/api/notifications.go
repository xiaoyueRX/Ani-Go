package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/notifier"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

func (s *Server) notifyBus() *notify.Bus {
	s.notifyBusMu.Lock()
	defer s.notifyBusMu.Unlock()
	if s.eventNotify == nil && database.DB != nil {
		s.eventNotify = notify.NewBus(database.DB)
	}
	return s.eventNotify
}

// SetEventNotifyBus 注入统一事件总线实例（用于启动装配或单元测试 Mock）
func (s *Server) SetEventNotifyBus(bus *notify.Bus) {
	s.notifyBusMu.Lock()
	s.eventNotify = bus
	s.notifyBusMu.Unlock()
}

func parsePathUintID(r *http.Request, param string) (uint, error) {
	raw := strings.TrimSpace(r.PathValue(param))
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, errors.New("无效的 ID")
	}
	return uint(id), nil
}

func writeNotifyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, notify.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "目标记录不存在"})
	case errors.Is(err, notify.ErrValidation):
		msg := strings.TrimPrefix(err.Error(), notify.ErrValidation.Error()+": ")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: msg})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
	}
}

// handleListNotificationChannels 列出全部热切换通知渠道及事件元数据
// GET /api/notifications/channels
func (s *Server) handleListNotificationChannels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	channels, err := bus.ListChannels(r.Context())
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"channels":         channels,
		"event_types":      notify.AllEventTypes(),
		"channel_types":    notify.AllChannelTypes(),
		"cooldown_seconds": bus.GetCooldownSeconds(r.Context()),
	})
}

// handleCreateNotificationChannel 创建新的通知渠道
// POST /api/notifications/channels
func (s *Server) handleCreateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	var req notify.ChannelCreateInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	ch, err := bus.CreateChannel(r.Context(), req)
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	if s.notifyMgr != nil {
		s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
	}
	writeJSON(w, http.StatusCreated, ch)
}

// handleUpdateNotificationChannel 更新或热切换单个通知渠道
// PUT / PATCH /api/notifications/channels/{id}
func (s *Server) handleUpdateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := parsePathUintID(r, "id")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	var req notify.ChannelUpdateInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	ch, err := bus.UpdateChannel(r.Context(), id, req)
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	if s.notifyMgr != nil {
		s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
	}
	writeJSON(w, http.StatusOK, ch)
}

// handleDeleteNotificationChannel 删除通知渠道
// DELETE /api/notifications/channels/{id}
func (s *Server) handleDeleteNotificationChannel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := parsePathUintID(r, "id")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if err := bus.DeleteChannel(r.Context(), id); err != nil {
		writeNotifyError(w, err)
		return
	}
	if s.notifyMgr != nil {
		s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

// handleTestNotificationChannel 向指定渠道发送测试事件 (system.test)
// POST /api/notifications/channels/{id}/test
func (s *Server) handleTestNotificationChannel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := parsePathUintID(r, "id")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	var body struct {
		Title   string `json:"title"`
		Message string `json:"message"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
			return
		}
	}
	res, err := bus.TestChannel(r.Context(), id, body.Title, body.Message)
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleGetNotificationConfig 读取事件总线热配置（故障冷却去重窗口与元信息）
// GET /api/notifications/config
func (s *Server) handleGetNotificationConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cooldown_seconds": bus.GetCooldownSeconds(r.Context()),
		"max_alerts":       notify.MaxAlertRetention,
		"event_types":      notify.AllEventTypes(),
		"channel_types":    notify.AllChannelTypes(),
	})
}

// handleUpdateNotificationConfig 热更新故障冷却去重窗口（秒）
// PUT /api/notifications/config
func (s *Server) handleUpdateNotificationConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	var req struct {
		CooldownSeconds *int `json:"cooldown_seconds"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || req.CooldownSeconds == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请提供有效的 cooldown_seconds 整数"})
		return
	}
	if err := bus.SetCooldownSeconds(r.Context(), *req.CooldownSeconds); err != nil {
		writeNotifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cooldown_seconds": bus.GetCooldownSeconds(r.Context()),
		"max_alerts":       notify.MaxAlertRetention,
	})
}

// handleListNotificationAlerts 查询站内告警记录列表
// GET /api/notifications/alerts?limit=50&offset=0&unread_only=false&event_type=...
func (s *Server) handleListNotificationAlerts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	q := notify.AlertListQuery{
		Limit:      50,
		Offset:     0,
		UnreadOnly: r.URL.Query().Get("unread_only") == "true",
		EventType:  strings.TrimSpace(r.URL.Query().Get("event_type")),
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "limit 必须为正整数"})
			return
		}
		q.Limit = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "offset 必须为非负整数"})
			return
		}
		q.Offset = v
	}

	result, err := bus.ListAlerts(r.Context(), q)
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleGetUnreadAlertCount 返回未读站内告警数量
// GET /api/notifications/alerts/unread-count
func (s *Server) handleGetUnreadAlertCount(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	count, err := bus.UnreadCount(r.Context())
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"unread_count": count})
}

// handleMarkAlertRead 将单条告警标记为已读
// POST /api/notifications/alerts/{id}/read
func (s *Server) handleMarkAlertRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := parsePathUintID(r, "id")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	unread, err := bus.MarkAlertRead(r.Context(), id)
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           id,
		"is_read":      true,
		"unread_count": unread,
	})
}

// handleMarkAllAlertsRead 将所有未读告警标记为已读
// POST /api/notifications/alerts/read-all
func (s *Server) handleMarkAllAlertsRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bus := s.notifyBus()
	if bus == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	updated, err := bus.MarkAllAlertsRead(r.Context())
	if err != nil {
		writeNotifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"updated":      updated,
		"unread_count": 0,
	})
}


// handleQQBindStart 发起 QQ 官方机器人扫码一键绑定，返回会话 ID 与二维码图像
// POST /api/notifications/qq/bind/start
func (s *Server) handleQQBindStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	res, err := notify.QQBindStart(r.Context(), nil)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleQQBindPoll 轮询 QQ 官方机器人扫码绑定状态
// POST /api/notifications/qq/bind/poll
func (s *Server) handleQQBindPoll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	res, err := notify.QQBindPoll(r.Context(), nil, req.SessionID)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}
