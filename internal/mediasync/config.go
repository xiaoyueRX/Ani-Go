package mediasync

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

const (
	SettingAdapter               = "MEDIA_SERVER_ADAPTER"
	SettingURL                   = "MEDIA_SERVER_URL"
	SettingToken                 = "MEDIA_SERVER_TOKEN"
	SettingUsername              = "MEDIA_SERVER_USERNAME"
	SettingPassword              = "MEDIA_SERVER_PASSWORD"
	SettingUserID                = "MEDIA_SERVER_USER_ID"
	SettingSQLitePath            = "MEDIA_SERVER_SQLITE_PATH"
	SettingWatchedThreshold      = "MEDIA_SERVER_WATCHED_THRESHOLD"
	SettingSyncEnabled           = "MEDIA_SYNC_ENABLED"
	SettingSyncDirection         = "MEDIA_SYNC_DIRECTION"
	SettingSyncInterval          = "MEDIA_SYNC_INTERVAL"
	SettingBGMTokenCheckInterval = "BGMTV_TOKEN_CHECK_INTERVAL"
	SettingBGMGuardState         = "BGM_GUARD_STATE"
	SettingSyncLastReport        = "MEDIA_SYNC_LAST_REPORT"

	DirectionBidirectional = "bidirectional"
	DirectionPush          = "push"

	DefaultWatchedThreshold      = 85.0
	DefaultSyncInterval          = 30 * time.Minute
	DefaultBGMTokenCheckInterval = 6 * time.Hour
)

var (
	urlCredRegexp  = regexp.MustCompile(`(://[^/\s:@]+:)[^/\s@]+@`)
	secretKVRegexp = regexp.MustCompile(`(?i)\b(token|password|passwd|api_key|apikey|authorization|cookie|set-cookie|sid)=([^;\s&]+)`)
)

// Config 描述媒体服务器适配器与双向同步的完整运行期配置（热加载）
type Config struct {
	Adapter               AdapterType `json:"adapter"`
	URL                   string      `json:"url"`
	Token                 string      `json:"token,omitempty"`
	Username              string      `json:"username"`
	Password              string      `json:"password,omitempty"`
	UserID                string      `json:"user_id"`
	SQLitePath            string      `json:"sqlite_path"`
	WatchedThreshold      float64     `json:"watched_threshold"`
	SyncEnabled           bool        `json:"sync_enabled"`
	SyncDirection         string      `json:"sync_direction"`
	SyncInterval          string      `json:"sync_interval"`
	BGMTokenCheckInterval string      `json:"bgm_token_check_interval"`
}

// ConfigView 为返回给前端的脱敏配置视图（绝不回传明文 Token/Password）
type ConfigView struct {
	Adapter               AdapterType `json:"adapter"`
	URL                   string      `json:"url"`
	TokenConfigured       bool        `json:"token_configured"`
	Username              string      `json:"username"`
	PasswordConfigured    bool        `json:"password_configured"`
	UserID                string      `json:"user_id"`
	SQLitePath            string      `json:"sqlite_path"`
	WatchedThreshold      float64     `json:"watched_threshold"`
	SyncEnabled           bool        `json:"sync_enabled"`
	SyncDirection         string      `json:"sync_direction"`
	SyncInterval          string      `json:"sync_interval"`
	BGMTokenCheckInterval string      `json:"bgm_token_check_interval"`
	EnvOverridden         []string    `json:"env_overridden"`
	LastReport            *SyncReport `json:"last_report,omitempty"`
	HistoryCount          int64       `json:"history_count"`
}

// ConfigUpdate 为接口更新配置及测试连接时接收的请求载荷
type ConfigUpdate struct {
	Adapter               *string  `json:"adapter,omitempty"`
	URL                   *string  `json:"url,omitempty"`
	Token                 *string  `json:"token,omitempty"`
	ClearToken            bool     `json:"clear_token,omitempty"`
	Username              *string  `json:"username,omitempty"`
	Password              *string  `json:"password,omitempty"`
	ClearPassword         bool     `json:"clear_password,omitempty"`
	UserID                *string  `json:"user_id,omitempty"`
	SQLitePath            *string  `json:"sqlite_path,omitempty"`
	WatchedThreshold      *float64 `json:"watched_threshold,omitempty"`
	SyncEnabled           *bool    `json:"sync_enabled,omitempty"`
	SyncDirection         *string  `json:"sync_direction,omitempty"`
	SyncInterval          *string  `json:"sync_interval,omitempty"`
	BGMTokenCheckInterval *string  `json:"bgm_token_check_interval,omitempty"`
}

// DefaultConfig 返回开源通用安全默认配置（不含任何私有地址或凭据）
func DefaultConfig() Config {
	return Config{
		Adapter:               AdapterDisabled,
		WatchedThreshold:      DefaultWatchedThreshold,
		SyncEnabled:           false,
		SyncDirection:         DirectionBidirectional,
		SyncInterval:          DefaultSyncInterval.String(),
		BGMTokenCheckInterval: DefaultBGMTokenCheckInterval.String(),
	}
}

func readSetting(db *gorm.DB, key string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	if db == nil {
		return ""
	}
	var raw string
	db.Model(&database.Setting{}).Select("value").Where("key = ?", key).Scan(&raw)
	return strings.TrimSpace(raw)
}

func readDBSetting(db *gorm.DB, key string) string {
	if db == nil {
		return ""
	}
	var raw string
	db.Model(&database.Setting{}).Select("value").Where("key = ?", key).Scan(&raw)
	return strings.TrimSpace(raw)
}

// LoadConfig 从环境变量与数据库设置表热加载当前媒体同步配置
func LoadConfig(db *gorm.DB) Config {
	cfg := DefaultConfig()
	if raw := readSetting(db, SettingAdapter); raw != "" {
		if a, ok := ParseAdapterType(raw); ok {
			cfg.Adapter = a
		}
	}
	cfg.URL = strings.TrimRight(readSetting(db, SettingURL), "/")
	cfg.Token = readSetting(db, SettingToken)
	cfg.Username = readSetting(db, SettingUsername)
	cfg.Password = readSetting(db, SettingPassword)
	cfg.UserID = readSetting(db, SettingUserID)
	cfg.SQLitePath = readSetting(db, SettingSQLitePath)
	if raw := readSetting(db, SettingWatchedThreshold); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 1 && v <= 100 {
			cfg.WatchedThreshold = v
		}
	}
	if raw := readSetting(db, SettingSyncEnabled); raw != "" {
		cfg.SyncEnabled = strings.EqualFold(raw, "true") || raw == "1"
	}
	if raw := strings.ToLower(readSetting(db, SettingSyncDirection)); raw == DirectionPush || raw == DirectionBidirectional {
		cfg.SyncDirection = raw
	}
	if raw := readSetting(db, SettingSyncInterval); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			cfg.SyncInterval = raw
		}
	}
	if raw := readSetting(db, SettingBGMTokenCheckInterval); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			cfg.BGMTokenCheckInterval = raw
		}
	}
	return cfg
}

// MergeConfigUpdate 将临时覆盖或更新载荷合并到当前配置并做合法性校验
func MergeConfigUpdate(base Config, upd ConfigUpdate) (Config, bool, error) {
	next := base
	intervalChanged := false

	if upd.Adapter != nil {
		parsed, ok := ParseAdapterType(*upd.Adapter)
		if !ok {
			return base, false, fmt.Errorf("无效的媒体服务器适配器: %q（仅支持 disabled/fnmedia/emby/jellyfin）", *upd.Adapter)
		}
		next.Adapter = parsed
	}
	if upd.URL != nil {
		clean := strings.TrimRight(strings.TrimSpace(*upd.URL), "/")
		if clean != "" {
			u, err := url.Parse(clean)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return base, false, fmt.Errorf("媒体服务器地址格式无效，须以 http:// 或 https:// 开头")
			}
		}
		next.URL = clean
	}
	if upd.ClearToken {
		next.Token = ""
	} else if upd.Token != nil && strings.TrimSpace(*upd.Token) != "" {
		next.Token = strings.TrimSpace(*upd.Token)
	}
	if upd.Username != nil {
		next.Username = strings.TrimSpace(*upd.Username)
	}
	if upd.ClearPassword {
		next.Password = ""
	} else if upd.Password != nil && strings.TrimSpace(*upd.Password) != "" {
		next.Password = strings.TrimSpace(*upd.Password)
	}
	if upd.UserID != nil {
		next.UserID = strings.TrimSpace(*upd.UserID)
	}
	if upd.SQLitePath != nil {
		next.SQLitePath = strings.TrimSpace(*upd.SQLitePath)
	}
	if upd.WatchedThreshold != nil {
		v := *upd.WatchedThreshold
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 1 || v > 100 {
			return base, false, fmt.Errorf("已看判定进度阈值必须位于 1 到 100 之间")
		}
		next.WatchedThreshold = v
	}
	if upd.SyncEnabled != nil {
		next.SyncEnabled = *upd.SyncEnabled
	}
	if upd.SyncDirection != nil {
		dir := strings.ToLower(strings.TrimSpace(*upd.SyncDirection))
		if dir != DirectionBidirectional && dir != DirectionPush {
			return base, false, fmt.Errorf("同步方向仅支持 bidirectional 或 push")
		}
		next.SyncDirection = dir
	}
	if upd.SyncInterval != nil {
		raw := strings.TrimSpace(*upd.SyncInterval)
		if raw == "" {
			raw = DefaultSyncInterval.String()
		}
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return base, false, fmt.Errorf("MEDIA_SYNC_INTERVAL 需要大于零的有效时长，例如 30m 或 1h")
		}
		if raw != next.SyncInterval {
			intervalChanged = true
		}
		next.SyncInterval = raw
	}
	if upd.BGMTokenCheckInterval != nil {
		raw := strings.TrimSpace(*upd.BGMTokenCheckInterval)
		if raw == "" {
			raw = DefaultBGMTokenCheckInterval.String()
		}
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return base, false, fmt.Errorf("BGMTV_TOKEN_CHECK_INTERVAL 需要大于零的有效时长，例如 6h")
		}
		if raw != next.BGMTokenCheckInterval {
			intervalChanged = true
		}
		next.BGMTokenCheckInterval = raw
	}

	return next, intervalChanged, nil
}

// SaveConfig 持久化媒体同步配置，所有改动无需重启即热生效
func SaveConfig(db *gorm.DB, upd ConfigUpdate) (Config, bool, error) {
	if db == nil {
		return Config{}, false, fmt.Errorf("数据库未就绪")
	}
	current := LoadConfig(db)
	next, intervalChanged, err := MergeConfigUpdate(current, upd)
	if err != nil {
		return Config{}, false, err
	}
	entries := []database.Setting{
		{Key: SettingAdapter, Value: string(next.Adapter)},
		{Key: SettingURL, Value: next.URL},
		{Key: SettingToken, Value: next.Token},
		{Key: SettingUsername, Value: next.Username},
		{Key: SettingPassword, Value: next.Password},
		{Key: SettingUserID, Value: next.UserID},
		{Key: SettingSQLitePath, Value: next.SQLitePath},
		{Key: SettingWatchedThreshold, Value: strconv.FormatFloat(next.WatchedThreshold, 'f', -1, 64)},
		{Key: SettingSyncEnabled, Value: strconv.FormatBool(next.SyncEnabled)},
		{Key: SettingSyncDirection, Value: next.SyncDirection},
		{Key: SettingSyncInterval, Value: next.SyncInterval},
		{Key: SettingBGMTokenCheckInterval, Value: next.BGMTokenCheckInterval},
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, item := range entries {
			if err := tx.Save(&item).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Config{}, false, err
	}
	return next, intervalChanged, nil
}

var envTrackedSettings = []string{
	SettingAdapter,
	SettingURL,
	SettingToken,
	SettingUsername,
	SettingPassword,
	SettingUserID,
	SettingSQLitePath,
	SettingWatchedThreshold,
	SettingSyncEnabled,
	SettingSyncDirection,
	SettingSyncInterval,
	SettingBGMTokenCheckInterval,
}

func envOverriddenSettings() []string {
	overridden := make([]string, 0)
	for _, key := range envTrackedSettings {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			overridden = append(overridden, key)
		}
	}
	return overridden
}

// ToView 将配置转换为脱敏视图并附带最近同步摘要与历史计数
func (c Config) ToView(db *gorm.DB) ConfigView {
	view := ConfigView{
		Adapter:               c.Adapter,
		URL:                   c.URL,
		TokenConfigured:       strings.TrimSpace(c.Token) != "",
		Username:              c.Username,
		PasswordConfigured:    strings.TrimSpace(c.Password) != "",
		UserID:                c.UserID,
		SQLitePath:            c.SQLitePath,
		WatchedThreshold:      c.WatchedThreshold,
		SyncEnabled:           c.SyncEnabled,
		SyncDirection:         c.SyncDirection,
		SyncInterval:          c.SyncInterval,
		BGMTokenCheckInterval: c.BGMTokenCheckInterval,
		EnvOverridden:         envOverriddenSettings(),
		LastReport:            LoadLastSyncReport(db),
	}
	if db != nil && db.Migrator().HasTable(&database.MediaSyncHistory{}) {
		db.Model(&database.MediaSyncHistory{}).Count(&view.HistoryCount)
	}
	return view
}

// LoadLastSyncReport 读取最近一次持久化的同步执行报告
func LoadLastSyncReport(db *gorm.DB) *SyncReport {
	raw := readDBSetting(db, SettingSyncLastReport)
	if raw == "" {
		return nil
	}
	var report SyncReport
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		return nil
	}
	return &report
}

func saveLastSyncReport(db *gorm.DB, report SyncReport) {
	if db == nil {
		return
	}
	trimmed := report
	if len(trimmed.Details) > 50 {
		trimmed.Details = trimmed.Details[:50]
	}
	raw, err := json.Marshal(trimmed)
	if err != nil {
		return
	}
	_ = db.Save(&database.Setting{Key: SettingSyncLastReport, Value: string(raw)}).Error
}

func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	msg = urlCredRegexp.ReplaceAllString(msg, "${1}***@")
	msg = secretKVRegexp.ReplaceAllString(msg, "${1}=***")
	if len(msg) > 260 {
		msg = msg[:260] + "..."
	}
	return msg
}
