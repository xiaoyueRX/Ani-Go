package notifier

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	v2 "github.com/xiaoyueRX/Ani-Go/internal/notifier/v2"
)

// QQBotNotifier 将 notification_channels 中已启用的 qqbot 渠道适配为 v2.Notifier。
type QQBotNotifier struct {
	plugin     notify.ChannelPlugin
	cfg        map[string]any
	httpClient *http.Client
}

// NewQQBotNotifier 基于渠道配置构造 QQ 官方机器人通知器。
func NewQQBotNotifier(cfg map[string]any) *QQBotNotifier {
	return NewQQBotNotifierWithClient(cfg, nil)
}

// NewQQBotNotifierWithClient 允许注入自定义 HTTP 客户端（便于测试）。
func NewQQBotNotifierWithClient(cfg map[string]any, client *http.Client) *QQBotNotifier {
	copied := make(map[string]any, len(cfg))
	for k, v := range cfg {
		copied[k] = v
	}
	return &QQBotNotifier{
		plugin:     notify.BuiltinPlugins()[notify.ChannelQQBot],
		cfg:        copied,
		httpClient: client,
	}
}

// Name 返回规范化的通知渠道名称。
func (n *QQBotNotifier) Name() string {
	return notify.ChannelQQBot
}

// Send 通过内置 qqbot 插件向用户推送消息。
func (n *QQBotNotifier) Send(ctx context.Context, title, message string) error {
	if n == nil || n.plugin == nil {
		return fmt.Errorf("qqbot 通知插件未初始化")
	}
	ev := notify.Event{
		Type:       notify.EventSystemTest,
		Severity:   notify.SeverityInfo,
		Title:      title,
		Message:    message,
		OccurredAt: time.Now().UTC(),
	}
	return n.plugin.Send(ctx, n.httpClient, n.cfg, ev)
}

func loadEnabledQQBotNotifiers() []v2.Notifier {
	if database.DB == nil || !database.DB.Migrator().HasTable(&database.NotificationChannel{}) {
		return nil
	}
	var rows []database.NotificationChannel
	if err := database.DB.Where("type = ? AND enabled = ?", notify.ChannelQQBot, true).Order("id ASC").Find(&rows).Error; err != nil {
		return nil
	}
	plugin := notify.BuiltinPlugins()[notify.ChannelQQBot]
	if plugin == nil {
		return nil
	}
	var out []v2.Notifier
	for _, row := range rows {
		var cfg map[string]any
		if err := json.Unmarshal([]byte(row.ConfigJSON), &cfg); err != nil {
			continue
		}
		if err := plugin.Validate(cfg); err != nil {
			continue
		}
		out = append(out, NewQQBotNotifier(cfg))
	}
	return out
}
