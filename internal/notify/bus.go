package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// DefaultFaultCooldownSeconds 同类静默故障默认冷却去重窗口（秒）
	DefaultFaultCooldownSeconds = 1800
	// MaxCooldownSeconds 最大允许设置的冷却窗口（7 天）
	MaxCooldownSeconds = 7 * 86400
	// MaxAlertRetention 站内告警表最大保留条数
	MaxAlertRetention = 200
	// SettingKeyFaultCooldown 冷却窗口热配置在 settings 表中的键名
	SettingKeyFaultCooldown = "NOTIFY_FAULT_COOLDOWN_SECONDS"

	defaultDeliveryTimeout = 10 * time.Second
)

var (
	// ErrNotFound 目标渠道或告警不存在
	ErrNotFound = errors.New("not found")
	// ErrValidation 参数校验失败
	ErrValidation = errors.New("validation error")
)

type coreSub struct {
	eventType string
	id        core.SubscriptionID
}

// Bus 统一事件总线：负责故障冷却去重、站内告警持久化、多渠道热切换路由与推送。
type Bus struct {
	db         *gorm.DB
	httpClient *http.Client
	plugins    map[string]ChannelPlugin
	now        func() time.Time

	mu        sync.Mutex
	cooldowns map[string]time.Time
	coreBus   core.EventBus
	coreSubs  []coreSub
}

// Option 配置 Bus 实例的可选项
type Option func(*Bus)

// WithHTTPClient 注入自定义 HTTP 客户端（便于测试使用 httptest.Server）
func WithHTTPClient(client *http.Client) Option {
	return func(b *Bus) {
		if client != nil {
			b.httpClient = client
		}
	}
}

// WithClock 注入自定义时钟（便于确定性测试冷却窗口）
func WithClock(now func() time.Time) Option {
	return func(b *Bus) {
		if now != nil {
			b.now = now
		}
	}
}

// WithPlugin 注册或覆盖一个渠道插件
func WithPlugin(p ChannelPlugin) Option {
	return func(b *Bus) {
		if p != nil && strings.TrimSpace(p.Type()) != "" {
			b.plugins[strings.ToLower(strings.TrimSpace(p.Type()))] = p
		}
	}
}

// WithCoreBus 绑定底层 core.EventBus（用于自动桥接业务事件并广播 alert.created）
func WithCoreBus(coreBus core.EventBus) Option {
	return func(b *Bus) {
		if coreBus != nil {
			b.AttachCoreBus(coreBus)
		}
	}
}

// NewBus 创建统一事件总线实例
func NewBus(db *gorm.DB, opts ...Option) *Bus {
	b := &Bus{
		db:         db,
		httpClient: &http.Client{Timeout: defaultDeliveryTimeout},
		plugins:    BuiltinPlugins(),
		now:        time.Now,
		cooldowns:  make(map[string]time.Time),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}
	return b
}

// EnsureSchema 确保通知渠道、告警记录与设置表结构存在
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("database is nil")
	}
	return db.AutoMigrate(
		&database.Setting{},
		&database.NotificationChannel{},
		&database.NotificationAlert{},
		&database.NotificationLog{},
	)
}

func (b *Bus) dbOrDefault() *gorm.DB {
	if b != nil && b.db != nil {
		return b.db
	}
	return database.DB
}

func (b *Bus) recordDeliveryLog(ctx context.Context, channelType, eventType, title, content string, sendErr error) {
	db := b.dbOrDefault()
	if db == nil {
		return
	}
	if !db.Migrator().HasTable(&database.NotificationLog{}) {
		return
	}
	status := "success"
	errMsg := ""
	if sendErr != nil {
		status = "failed"
		errMsg = sendErr.Error()
	}
	entry := database.NotificationLog{
		EventType: strings.TrimSpace(eventType),
		Channel:   strings.ToLower(strings.TrimSpace(channelType)),
		Title:     strings.TrimSpace(title),
		Content:   content,
		Status:    status,
		ErrorMsg:  errMsg,
	}
	if err := db.WithContext(ctx).Create(&entry).Error; err != nil {
		log.Printf("⚠️  [NotifyBus] 写入通知日志失败 [%s/%s]: %v", channelType, eventType, err)
	}
}

// GetCooldownSeconds 热读取当前同类故障冷却去重窗口（秒），未配置时返回 1800。
func (b *Bus) GetCooldownSeconds(ctx context.Context) int {
	db := b.dbOrDefault()
	if db == nil {
		return DefaultFaultCooldownSeconds
	}
	var settings []database.Setting
	err := db.WithContext(ctx).Where("key = ?", SettingKeyFaultCooldown).Limit(1).Find(&settings).Error
	if err != nil || len(settings) == 0 {
		return DefaultFaultCooldownSeconds
	}
	raw := strings.TrimSpace(settings[0].Value)
	if raw == "" {
		return DefaultFaultCooldownSeconds
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return DefaultFaultCooldownSeconds
	}
	if v > MaxCooldownSeconds {
		return MaxCooldownSeconds
	}
	return v
}

// SetCooldownSeconds 热更新同类故障冷却去重窗口（秒，0 表示关闭去重）。
func (b *Bus) SetCooldownSeconds(ctx context.Context, seconds int) error {
	if seconds < 0 || seconds > MaxCooldownSeconds {
		return fmt.Errorf("%w: cooldown_seconds 必须介于 0 到 %d 之间", ErrValidation, MaxCooldownSeconds)
	}
	db := b.dbOrDefault()
	if db == nil {
		return errors.New("数据库未就绪")
	}
	setting := database.Setting{
		Key:   SettingKeyFaultCooldown,
		Value: strconv.Itoa(seconds),
	}
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&setting).Error
}

// ResetCooldowns 清空内存中的冷却状态（用于测试或手动复位）
func (b *Bus) ResetCooldowns() {
	b.mu.Lock()
	clear(b.cooldowns)
	b.mu.Unlock()
}

// DeliveryResult 记录单次事件向单个渠道投递的结果
type DeliveryResult struct {
	ChannelID   uint   `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	ChannelType string `json:"channel_type"`
	Success     bool   `json:"success"`
	Error       string `json:"error,omitempty"`
	LatencyMS   int64  `json:"latency_ms"`
}

// EmitResult 返回一次事件发布的完整结果
type EmitResult struct {
	Event      Event            `json:"event"`
	Suppressed bool             `json:"suppressed"`
	AlertID    uint             `json:"alert_id,omitempty"`
	Deliveries []DeliveryResult `json:"deliveries,omitempty"`
	StoreError string           `json:"store_error,omitempty"`
}

func cooldownKeyFor(ev Event) string {
	key := strings.TrimSpace(ev.Type)
	if dk := strings.TrimSpace(ev.DedupeKey); dk != "" {
		return key + ":" + dk
	}
	return key
}

// shouldSuppressFault 检查静默故障是否处于冷却去重窗口内；未命中则登记本次时间戳。
func (b *Bus) shouldSuppressFault(ev Event, now time.Time, cooldownSec int) bool {
	if !IsFaultEvent(ev.Type) || cooldownSec <= 0 {
		return false
	}
	window := time.Duration(cooldownSec) * time.Second
	key := cooldownKeyFor(ev)

	b.mu.Lock()
	defer b.mu.Unlock()

	if last, ok := b.cooldowns[key]; ok {
		if now.Sub(last) < window {
			return true
		}
	}
	// 顺带惰性清理过期条目，保持低内存占用
	if len(b.cooldowns) > 128 {
		for k, ts := range b.cooldowns {
			if now.Sub(ts) >= window {
				delete(b.cooldowns, k)
			}
		}
	}
	b.cooldowns[key] = now
	return false
}

// Emit 发布一条标准事件：执行故障去重、写入站内告警（保留最近 200 条）并路由至全部匹配的启用渠道。
func (b *Bus) Emit(ctx context.Context, ev Event) EmitResult {
	if ctx == nil {
		ctx = context.Background()
	}
	now := b.now().UTC()
	ev.Type = strings.TrimSpace(ev.Type)
	ev.Severity = normalizeSeverity(ev.Severity, ev.Type)
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = now
	}
	if strings.TrimSpace(ev.Title) == "" {
		ev.Title = EventLabelZH(ev.Type)
	}

	res := EmitResult{Event: ev}
	cooldownSec := b.GetCooldownSeconds(ctx)
	if b.shouldSuppressFault(ev, now, cooldownSec) {
		res.Suppressed = true
		return res
	}

	db := b.dbOrDefault()
	var unreadCount int64
	if db != nil {
		alertID, err := b.persistAlert(ctx, db, ev)
		if err != nil {
			res.StoreError = err.Error()
		} else {
			res.AlertID = alertID
			unreadCount, _ = b.UnreadCount(ctx)
		}
	}

	channels, err := b.loadEnabledChannelsForEvent(ctx, ev.Type)
	if err != nil {
		log.Printf("⚠️ 加载事件通知渠道失败 (%s): %v", ev.Type, err)
	} else if len(channels) > 0 {
		res.Deliveries = b.dispatchChannels(ctx, channels, ev)
	}

	b.mu.Lock()
	cb := b.coreBus
	b.mu.Unlock()
	if cb != nil && res.AlertID > 0 {
		cb.Publish(core.Event{
			Type: CoreEventAlertCreated,
			Time: now,
			Payload: map[string]any{
				"alert_id":     res.AlertID,
				"event_type":   ev.Type,
				"severity":     ev.Severity,
				"title":        ev.Title,
				"unread_count": unreadCount,
			},
		})
	}

	return res
}

func (b *Bus) persistAlert(ctx context.Context, db *gorm.DB, ev Event) (uint, error) {
	metaJSON := ""
	if len(ev.Metadata) > 0 {
		if raw, err := json.Marshal(ev.Metadata); err == nil {
			metaJSON = string(raw)
		}
	}
	alert := database.NotificationAlert{
		EventType:    ev.Type,
		Severity:     ev.Severity,
		Title:        strings.TrimSpace(ev.Title),
		Message:      strings.TrimSpace(ev.Message),
		MetadataJSON: metaJSON,
		DedupeKey:    strings.TrimSpace(ev.DedupeKey),
		IsRead:       false,
		CreatedAt:    ev.OccurredAt,
	}

	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 静默故障告警（fault.*）若已存在同类型未读记录，则原地刷新时间与正文，避免定时巡检重复刷屏。
		if strings.HasPrefix(alert.EventType, "fault.") {
			var existing database.NotificationAlert
			q := tx.Where("event_type = ? AND is_read = ?", alert.EventType, false)
			if alert.DedupeKey != "" {
				q = q.Where("dedupe_key = ?", alert.DedupeKey)
			}
			findRes := q.Order("id DESC").Limit(1).Find(&existing)
			if findRes.Error != nil {
				return findRes.Error
			}
			if findRes.RowsAffected > 0 && existing.ID > 0 {
				alert.ID = existing.ID
				return tx.Model(&existing).Updates(map[string]any{
					"severity":      alert.Severity,
					"title":         alert.Title,
					"message":       alert.Message,
					"metadata_json": alert.MetadataJSON,
					"created_at":    alert.CreatedAt,
				}).Error
			}
		}
		if err := tx.Select("*").Create(&alert).Error; err != nil {
			return err
		}
		return tx.Exec(
			"DELETE FROM notification_alerts WHERE id NOT IN (SELECT id FROM notification_alerts ORDER BY id DESC LIMIT ?)",
			MaxAlertRetention,
		).Error
	})
	if err != nil {
		return 0, err
	}
	return alert.ID, nil
}

type loadedChannel struct {
	model  database.NotificationChannel
	cfg    map[string]any
	events []string
}

func decodeChannel(row database.NotificationChannel) (loadedChannel, error) {
	cfg := make(map[string]any)
	if strings.TrimSpace(row.ConfigJSON) != "" {
		if err := json.Unmarshal([]byte(row.ConfigJSON), &cfg); err != nil {
			return loadedChannel{}, err
		}
	}
	var events []string
	if strings.TrimSpace(row.EventsJSON) != "" {
		if err := json.Unmarshal([]byte(row.EventsJSON), &events); err != nil {
			return loadedChannel{}, err
		}
	}
	return loadedChannel{model: row, cfg: cfg, events: events}, nil
}

func containsEvent(events []string, target string) bool {
	for _, ev := range events {
		if ev == target || ev == "*" {
			return true
		}
	}
	return false
}

func (b *Bus) loadEnabledChannelsForEvent(ctx context.Context, eventType string) ([]loadedChannel, error) {
	db := b.dbOrDefault()
	if db == nil {
		return nil, nil
	}
	var rows []database.NotificationChannel
	if err := db.WithContext(ctx).Where("enabled = ?", true).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	matched := make([]loadedChannel, 0, len(rows))
	for _, row := range rows {
		ch, err := decodeChannel(row)
		if err != nil {
			continue
		}
		if containsEvent(ch.events, eventType) {
			matched = append(matched, ch)
		}
	}
	return matched, nil
}

func (b *Bus) dispatchChannels(ctx context.Context, channels []loadedChannel, ev Event) []DeliveryResult {
	results := make([]DeliveryResult, len(channels))
	var wg sync.WaitGroup
	for i, ch := range channels {
		wg.Add(1)
		go func(idx int, item loadedChannel) {
			defer wg.Done()
			start := time.Now()
			res := DeliveryResult{
				ChannelID:   item.model.ID,
				ChannelName: item.model.Name,
				ChannelType: item.model.Type,
			}
			plugin, ok := b.plugins[strings.ToLower(strings.TrimSpace(item.model.Type))]
			if !ok {
				res.Error = fmt.Sprintf("不支持的渠道类型: %s", item.model.Type)
				res.LatencyMS = time.Since(start).Milliseconds()
				results[idx] = res
				return
			}
			sendCtx, cancel := context.WithTimeout(ctx, defaultDeliveryTimeout)
			err := plugin.Send(sendCtx, b.httpClient, item.cfg, ev)
			cancel()
			b.recordDeliveryLog(ctx, item.model.Type, ev.Type, ev.Title, ev.Message, err)
			res.LatencyMS = time.Since(start).Milliseconds()
			if err != nil {
				res.Error = err.Error()
			} else {
				res.Success = true
			}
			results[idx] = res
		}(i, ch)
	}
	wg.Wait()
	return results
}

// ============================================================
// 渠道管理 CRUD 与单渠道测试推送
// ============================================================

// ChannelView 对外暴露的脱敏渠道视图
type ChannelView struct {
	ID                uint           `json:"id"`
	Name              string         `json:"name"`
	Type              string         `json:"type"`
	Enabled           bool           `json:"enabled"`
	Config            map[string]any `json:"config"`
	ConfiguredSecrets []string       `json:"configured_secrets,omitempty"`
	EndpointHint      string         `json:"endpoint_hint,omitempty"`
	Events            []string       `json:"events"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
}

// ChannelCreateInput 创建渠道参数
type ChannelCreateInput struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Enabled *bool          `json:"enabled"`
	Config  map[string]any `json:"config"`
	Events  []string       `json:"events"`
}

// ChannelUpdateInput 更新或热切换渠道参数（支持局部字段更新）
type ChannelUpdateInput struct {
	Name    *string        `json:"name"`
	Type    *string        `json:"type"`
	Enabled *bool          `json:"enabled"`
	Config  map[string]any `json:"config"`
	Events  *[]string      `json:"events"`
}

// TestChannelResult 单渠道测试推送结果
type TestChannelResult struct {
	Success     bool   `json:"success"`
	ChannelID   uint   `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	ChannelType string `json:"channel_type"`
	EventType   string `json:"event_type"`
	LatencyMS   int64  `json:"latency_ms"`
	Error       string `json:"error,omitempty"`
}

func toChannelView(ch loadedChannel) ChannelView {
	masked, secrets, hint := MaskConfig(ch.model.Type, ch.cfg)
	events := ch.events
	if events == nil {
		events = []string{}
	}
	return ChannelView{
		ID:                ch.model.ID,
		Name:              ch.model.Name,
		Type:              ch.model.Type,
		Enabled:           ch.model.Enabled,
		Config:            masked,
		ConfiguredSecrets: secrets,
		EndpointHint:      hint,
		Events:            events,
		CreatedAt:         ch.model.CreatedAt,
		UpdatedAt:         ch.model.UpdatedAt,
	}
}

func normalizeEventList(events []string) ([]string, error) {
	if len(events) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]bool, len(events))
	out := make([]string, 0, len(events))
	for _, raw := range events {
		ev := strings.TrimSpace(raw)
		if ev == "" {
			continue
		}
		if !IsValidEventType(ev) {
			return nil, fmt.Errorf("%w: 不支持的事件类型 %q", ErrValidation, ev)
		}
		if !seen[ev] {
			seen[ev] = true
			out = append(out, ev)
		}
	}
	return out, nil
}

// ListChannels 返回全部已配置通知渠道（脱敏视图）
func (b *Bus) ListChannels(ctx context.Context) ([]ChannelView, error) {
	db := b.dbOrDefault()
	if db == nil {
		return nil, errors.New("数据库未就绪")
	}
	var rows []database.NotificationChannel
	if err := db.WithContext(ctx).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ChannelView, 0, len(rows))
	for _, row := range rows {
		ch, err := decodeChannel(row)
		if err != nil {
			continue
		}
		out = append(out, toChannelView(ch))
	}
	return out, nil
}

// GetChannel 返回单个渠道的脱敏视图
func (b *Bus) GetChannel(ctx context.Context, id uint) (*ChannelView, error) {
	db := b.dbOrDefault()
	if db == nil {
		return nil, errors.New("数据库未就绪")
	}
	var row database.NotificationChannel
	if err := db.WithContext(ctx).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	ch, err := decodeChannel(row)
	if err != nil {
		return nil, err
	}
	view := toChannelView(ch)
	return &view, nil
}

// CreateChannel 创建新通知渠道并立即生效
func (b *Bus) CreateChannel(ctx context.Context, input ChannelCreateInput) (*ChannelView, error) {
	db := b.dbOrDefault()
	if db == nil {
		return nil, errors.New("数据库未就绪")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: 渠道名称不能为空", ErrValidation)
	}
	channelType := strings.ToLower(strings.TrimSpace(input.Type))
	plugin, ok := b.plugins[channelType]
	if !ok {
		return nil, fmt.Errorf("%w: 不支持的渠道类型 %q", ErrValidation, input.Type)
	}
	cfg := input.Config
	if cfg == nil {
		cfg = map[string]any{}
	}
	if err := plugin.Validate(cfg); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	events, err := normalizeEventList(input.Events)
	if err != nil {
		return nil, err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	cfgBytes, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	evBytes, err := json.Marshal(events)
	if err != nil {
		return nil, err
	}

	row := database.NotificationChannel{
		Name:       name,
		Type:       channelType,
		Enabled:    enabled,
		ConfigJSON: string(cfgBytes),
		EventsJSON: string(evBytes),
	}
	if err := db.WithContext(ctx).Select("*").Create(&row).Error; err != nil {
		return nil, err
	}
	view := toChannelView(loadedChannel{model: row, cfg: cfg, events: events})
	return &view, nil
}

// UpdateChannel 更新或热切换渠道配置（支持仅切换 enabled 或更新白名单，保留未改动的脱敏密钥）
func (b *Bus) UpdateChannel(ctx context.Context, id uint, input ChannelUpdateInput) (*ChannelView, error) {
	db := b.dbOrDefault()
	if db == nil {
		return nil, errors.New("数据库未就绪")
	}
	var row database.NotificationChannel
	if err := db.WithContext(ctx).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	existing, err := decodeChannel(row)
	if err != nil {
		return nil, err
	}

	name := row.Name
	if input.Name != nil {
		name = strings.TrimSpace(*input.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: 渠道名称不能为空", ErrValidation)
		}
	}

	channelType := row.Type
	typeChanged := false
	if input.Type != nil {
		nextType := strings.ToLower(strings.TrimSpace(*input.Type))
		if _, ok := b.plugins[nextType]; !ok {
			return nil, fmt.Errorf("%w: 不支持的渠道类型 %q", ErrValidation, *input.Type)
		}
		typeChanged = nextType != row.Type
		channelType = nextType
	}
	plugin := b.plugins[channelType]

	nextCfg := existing.cfg
	if input.Config != nil {
		if typeChanged {
			nextCfg = MergeConfigSecrets(channelType, nil, input.Config)
		} else {
			nextCfg = MergeConfigSecrets(channelType, existing.cfg, input.Config)
		}
	} else if typeChanged {
		nextCfg = map[string]any{}
	}
	if err := plugin.Validate(nextCfg); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}

	nextEvents := existing.events
	if input.Events != nil {
		normalized, err := normalizeEventList(*input.Events)
		if err != nil {
			return nil, err
		}
		nextEvents = normalized
	}

	nextEnabled := row.Enabled
	if input.Enabled != nil {
		nextEnabled = *input.Enabled
	}

	cfgBytes, err := json.Marshal(nextCfg)
	if err != nil {
		return nil, err
	}
	evBytes, err := json.Marshal(nextEvents)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	updates := map[string]any{
		"name":        name,
		"type":        channelType,
		"enabled":     nextEnabled,
		"config_json": string(cfgBytes),
		"events_json": string(evBytes),
		"updated_at":  now,
	}
	if err := db.WithContext(ctx).Model(&database.NotificationChannel{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}

	row.Name = name
	row.Type = channelType
	row.Enabled = nextEnabled
	row.ConfigJSON = string(cfgBytes)
	row.EventsJSON = string(evBytes)
	row.UpdatedAt = now
	view := toChannelView(loadedChannel{model: row, cfg: nextCfg, events: nextEvents})
	return &view, nil
}

// DeleteChannel 删除指定渠道
func (b *Bus) DeleteChannel(ctx context.Context, id uint) error {
	db := b.dbOrDefault()
	if db == nil {
		return errors.New("数据库未就绪")
	}
	res := db.WithContext(ctx).Delete(&database.NotificationChannel{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// TestChannel 向指定渠道发送一条 system.test 测试消息
func (b *Bus) TestChannel(ctx context.Context, id uint, customTitle, customMessage string) (*TestChannelResult, error) {
	db := b.dbOrDefault()
	if db == nil {
		return nil, errors.New("数据库未就绪")
	}
	var row database.NotificationChannel
	if err := db.WithContext(ctx).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	ch, err := decodeChannel(row)
	if err != nil {
		return nil, err
	}
	plugin, ok := b.plugins[strings.ToLower(strings.TrimSpace(row.Type))]
	if !ok {
		return nil, fmt.Errorf("%w: 不支持的渠道类型 %q", ErrValidation, row.Type)
	}

	title := strings.TrimSpace(customTitle)
	if title == "" {
		title = "Ani-Go 渠道连通性测试"
	}
	message := strings.TrimSpace(customMessage)
	if message == "" {
		message = fmt.Sprintf("这是一条来自 Ani-Go 事件总线的测试推送（渠道：%s）。收到即表示配置正常。", row.Name)
	}
	ev := Event{
		Type:       EventSystemTest,
		Severity:   SeverityInfo,
		Title:      title,
		Message:    message,
		Metadata:   map[string]any{"channel_id": row.ID, "channel_name": row.Name, "channel_type": row.Type},
		OccurredAt: b.now().UTC(),
	}

	start := time.Now()
	sendCtx, cancel := context.WithTimeout(ctx, defaultDeliveryTimeout)
	sendErr := plugin.Send(sendCtx, b.httpClient, ch.cfg, ev)
	cancel()
	b.recordDeliveryLog(ctx, row.Type, EventSystemTest, title, message, sendErr)

	result := &TestChannelResult{
		Success:     sendErr == nil,
		ChannelID:   row.ID,
		ChannelName: row.Name,
		ChannelType: row.Type,
		EventType:   EventSystemTest,
		LatencyMS:   time.Since(start).Milliseconds(),
	}
	if sendErr != nil {
		result.Error = sendErr.Error()
	}
	return result, nil
}

// ============================================================
// 站内告警中心查询与已读状态管理
// ============================================================

// AlertView 站内告警记录对外视图
type AlertView struct {
	ID        uint           `json:"id"`
	EventType string         `json:"event_type"`
	Severity  string         `json:"severity"`
	Title     string         `json:"title"`
	Message   string         `json:"message"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	DedupeKey string         `json:"dedupe_key,omitempty"`
	IsRead    bool           `json:"is_read"`
	ReadAt    *time.Time     `json:"read_at,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// AlertListQuery 告警列表查询参数
type AlertListQuery struct {
	Limit      int
	Offset     int
	UnreadOnly bool
	EventType  string
}

// AlertListResult 告警列表响应
type AlertListResult struct {
	Alerts      []AlertView `json:"alerts"`
	Total       int64       `json:"total"`
	UnreadCount int64       `json:"unread_count"`
}

func toAlertView(row database.NotificationAlert) AlertView {
	var meta map[string]any
	if strings.TrimSpace(row.MetadataJSON) != "" {
		_ = json.Unmarshal([]byte(row.MetadataJSON), &meta)
	}
	return AlertView{
		ID:        row.ID,
		EventType: row.EventType,
		Severity:  row.Severity,
		Title:     row.Title,
		Message:   row.Message,
		Metadata:  meta,
		DedupeKey: row.DedupeKey,
		IsRead:    row.IsRead,
		ReadAt:    row.ReadAt,
		CreatedAt: row.CreatedAt,
	}
}

// ListAlerts 查询站内告警记录（按最新倒序）
func (b *Bus) ListAlerts(ctx context.Context, query AlertListQuery) (*AlertListResult, error) {
	db := b.dbOrDefault()
	if db == nil {
		return nil, errors.New("数据库未就绪")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > MaxAlertRetention {
		limit = MaxAlertRetention
	}
	offset := query.Offset
	if offset < 0 {
		offset = 0
	}

	q := db.WithContext(ctx).Model(&database.NotificationAlert{})
	if query.UnreadOnly {
		q = q.Where("is_read = ?", false)
	}
	if evType := strings.TrimSpace(query.EventType); evType != "" {
		q = q.Where("event_type = ?", evType)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	var rows []database.NotificationAlert
	if err := q.Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, err
	}

	unread, err := b.UnreadCount(ctx)
	if err != nil {
		return nil, err
	}

	alerts := make([]AlertView, 0, len(rows))
	for _, row := range rows {
		alerts = append(alerts, toAlertView(row))
	}

	return &AlertListResult{
		Alerts:      alerts,
		Total:       total,
		UnreadCount: unread,
	}, nil
}

// UnreadCount 返回当前未读告警总数
func (b *Bus) UnreadCount(ctx context.Context) (int64, error) {
	db := b.dbOrDefault()
	if db == nil {
		return 0, errors.New("数据库未就绪")
	}
	var count int64
	err := db.WithContext(ctx).Model(&database.NotificationAlert{}).Where("is_read = ?", false).Count(&count).Error
	return count, err
}

// MarkAlertRead 将单条告警标记为已读，并返回最新未读数
func (b *Bus) MarkAlertRead(ctx context.Context, id uint) (int64, error) {
	db := b.dbOrDefault()
	if db == nil {
		return 0, errors.New("数据库未就绪")
	}
	var alert database.NotificationAlert
	if err := db.WithContext(ctx).First(&alert, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	if !alert.IsRead {
		now := b.now().UTC()
		if err := db.WithContext(ctx).Model(&database.NotificationAlert{}).
			Where("id = ?", id).
			Updates(map[string]any{"is_read": true, "read_at": &now}).Error; err != nil {
			return 0, err
		}
	}
	return b.UnreadCount(ctx)
}

// MarkAllAlertsRead 将所有未读告警标记为已读，返回本次更新条数
func (b *Bus) MarkAllAlertsRead(ctx context.Context) (int64, error) {
	db := b.dbOrDefault()
	if db == nil {
		return 0, errors.New("数据库未就绪")
	}
	now := b.now().UTC()
	res := db.WithContext(ctx).Model(&database.NotificationAlert{}).
		Where("is_read = ?", false).
		Updates(map[string]any{"is_read": true, "read_at": &now})
	return res.RowsAffected, res.Error
}

// ============================================================
// core.EventBus 桥接：自动接管业务入库/洗版/中转与静默故障事件
// ============================================================

// AttachCoreBus 订阅 core.EventBus 上的标准事件与整理事件
func (b *Bus) AttachCoreBus(coreBus core.EventBus) {
	if coreBus == nil {
		return
	}
	b.DetachCoreBus()

	b.mu.Lock()
	b.coreBus = coreBus
	var subs []coreSub

	// 1. 桥接既有文件整理事件 -> media.imported / media.washed
	subs = append(subs, coreSub{
		eventType: core.EventFileOrganized,
		id: coreBus.Subscribe(core.EventFileOrganized, func(raw core.Event) {
			payload := raw.Payload
			if payload == nil || toBool(payload["notify_handled"]) {
				return
			}
			success := toInt(payload["success"])
			finalPath := strings.TrimSpace(toString(payload["final_path"]))
			if success <= 0 && finalPath == "" {
				return
			}
			animeTitle := strings.TrimSpace(toString(payload["anime_title"]))
			epStr := strings.TrimSpace(toString(payload["episode"]))

			evType := EventMediaImported
			title := "新番入库完成"
			if toBool(payload["washed"]) || toBool(payload["upgraded"]) {
				evType = EventMediaWashed
				title = "自动洗版替换完成"
			}
			if animeTitle != "" {
				if epStr != "" && epStr != "0" {
					title = fmt.Sprintf("%s · %s 第 %s 集", title, animeTitle, epStr)
				} else {
					title = fmt.Sprintf("%s · %s", title, animeTitle)
				}
			}
			msg := finalPath
			if msg == "" {
				msg = fmt.Sprintf("本次共完成 %d 个文件整理入库", success)
			}
			b.Emit(context.Background(), Event{
				Type:       evType,
				Title:      title,
				Message:    msg,
				Metadata:   payload,
				OccurredAt: raw.Time,
			})
		}),
	})

	// 2. 直接订阅全部 7 类标准事件，供 scheduler / wash / relay / 插件透明发射
	for _, eventType := range AllEventTypeNames() {
		et := eventType
		subs = append(subs, coreSub{
			eventType: et,
			id: coreBus.Subscribe(et, func(raw core.Event) {
				b.Emit(context.Background(), eventFromCore(et, raw))
			}),
		})
	}

	b.coreSubs = subs
	b.mu.Unlock()
}

// DetachCoreBus 取消所有 core.EventBus 订阅
func (b *Bus) DetachCoreBus() {
	b.mu.Lock()
	cb := b.coreBus
	subs := b.coreSubs
	b.coreBus = nil
	b.coreSubs = nil
	b.mu.Unlock()

	if cb != nil {
		for _, sub := range subs {
			cb.Unsubscribe(sub.eventType, sub.id)
		}
	}
}

func eventFromCore(eventType string, raw core.Event) Event {
	ev := Event{
		Type:       eventType,
		OccurredAt: raw.Time,
	}
	if p := raw.Payload; p != nil {
		ev.Title = strings.TrimSpace(toString(p["title"]))
		ev.Message = strings.TrimSpace(toString(p["message"]))
		ev.Severity = strings.TrimSpace(toString(p["severity"]))
		ev.DedupeKey = strings.TrimSpace(toString(p["dedupe_key"]))
		if meta, ok := p["metadata"].(map[string]any); ok {
			ev.Metadata = meta
		} else {
			ev.Metadata = p
		}
	}
	return ev
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case float32:
		return strconv.FormatFloat(float64(s), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	case int:
		return strconv.Itoa(s)
	case int64:
		return strconv.FormatInt(s, 10)
	default:
		return fmt.Sprint(s)
	}
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case float32:
		return int(n)
	default:
		i, _ := strconv.Atoi(strings.TrimSpace(toString(v)))
		return i
	}
}

func toBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(strings.TrimSpace(b), "true")
	default:
		return false
	}
}
