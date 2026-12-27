package relay

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

const (
	TransferModeHTTPPull  = "http_pull"
	TransferModeWebDAV    = "webdav"
	TransferModeSFTPRsync = "sftp_rsync"

	RedactedSecret = "********"

	DefaultMinSpeedKBps             = 50
	DefaultStallMinutes             = 25
	DefaultMaxConcurrent            = 2
	DefaultSSHPort                  = 22
	DefaultRemoteQBCategory         = "ani-go-relay"
	DefaultCleanupRemoteAfterVerify = true
)

const (
	settingKeyEnabled                  = "RELAY_ENABLED"
	settingKeyDryRun                   = "RELAY_DRY_RUN"
	settingKeyRemoteQBURL              = "RELAY_REMOTE_QB_URL"
	settingKeyRemoteQBUser             = "RELAY_REMOTE_QB_USER"
	settingKeyRemoteQBPass             = "RELAY_REMOTE_QB_PASS"
	settingKeyRemoteQBCategory         = "RELAY_REMOTE_QB_CATEGORY"
	settingKeyMinSpeedKBps             = "RELAY_MIN_SPEED_KBPS"
	settingKeyStallMinutes             = "RELAY_STALL_MINUTES"
	settingKeyMaxConcurrent            = "RELAY_MAX_CONCURRENT"
	settingKeyTransferMode             = "RELAY_TRANSFER_MODE"
	settingKeyTransferBaseURL          = "RELAY_TRANSFER_BASE_URL"
	settingKeyTransferUser             = "RELAY_TRANSFER_USER"
	settingKeyTransferPass             = "RELAY_TRANSFER_PASS"
	settingKeySSHHost                  = "RELAY_SSH_HOST"
	settingKeySSHPort                  = "RELAY_SSH_PORT"
	settingKeySSHKeyPath               = "RELAY_SSH_KEY_PATH"
	settingKeyRemoteDir                = "RELAY_REMOTE_DIR"
	settingKeyBandwidthLimitKBps       = "RELAY_BANDWIDTH_LIMIT_KBPS"
	settingKeyCleanupRemoteAfterVerify = "RELAY_CLEANUP_REMOTE_AFTER_VERIFY"
)

// Config 远程中转下载器完整热配置结构（所有参数均来自持久化设置，无任何私有硬编码）。
type Config struct {
	Enabled                  bool   `json:"enabled"`
	DryRun                   bool   `json:"dry_run"`
	RemoteQBURL              string `json:"remote_qb_url"`
	RemoteQBUser             string `json:"remote_qb_user"`
	RemoteQBPass             string `json:"remote_qb_pass"`
	RemoteQBCategory         string `json:"remote_qb_category"`
	MinSpeedKBps             int    `json:"min_speed_kbps"`
	StallMinutes             int    `json:"stall_minutes"`
	MaxConcurrent            int    `json:"max_concurrent"`
	TransferMode             string `json:"transfer_mode"`
	TransferBaseURL          string `json:"transfer_base_url"`
	TransferUser             string `json:"transfer_user"`
	TransferPass             string `json:"transfer_pass"`
	SSHHost                  string `json:"ssh_host"`
	SSHPort                  int    `json:"ssh_port"`
	SSHKeyPath               string `json:"ssh_key_path"`
	RemoteDir                string `json:"remote_dir"`
	BandwidthLimitKBps       int    `json:"bandwidth_limit_kbps"`
	CleanupRemoteAfterVerify bool   `json:"cleanup_remote_after_verify"`
}

// ConfigView 对外 API 返回的脱敏配置视图。
type ConfigView struct {
	Enabled                  bool   `json:"enabled"`
	DryRun                   bool   `json:"dry_run"`
	RemoteQBURL              string `json:"remote_qb_url"`
	RemoteQBUser             string `json:"remote_qb_user"`
	RemoteQBPass             string `json:"remote_qb_pass"`
	RemoteQBPassConfigured   bool   `json:"remote_qb_pass_configured"`
	RemoteQBCategory         string `json:"remote_qb_category"`
	MinSpeedKBps             int    `json:"min_speed_kbps"`
	StallMinutes             int    `json:"stall_minutes"`
	MaxConcurrent            int    `json:"max_concurrent"`
	TransferMode             string `json:"transfer_mode"`
	TransferBaseURL          string `json:"transfer_base_url"`
	TransferUser             string `json:"transfer_user"`
	TransferPass             string `json:"transfer_pass"`
	TransferPassConfigured   bool   `json:"transfer_pass_configured"`
	SSHHost                  string `json:"ssh_host"`
	SSHPort                  int    `json:"ssh_port"`
	SSHKeyPath               string `json:"ssh_key_path"`
	RemoteDir                string `json:"remote_dir"`
	BandwidthLimitKBps       int    `json:"bandwidth_limit_kbps"`
	CleanupRemoteAfterVerify bool   `json:"cleanup_remote_after_verify"`
}

// ConfigUpdate 配置更新请求（支持部分更新；密码字段留空或脱敏占位符均保留原值）。
type ConfigUpdate struct {
	Enabled                  *bool   `json:"enabled,omitempty"`
	DryRun                   *bool   `json:"dry_run,omitempty"`
	RemoteQBURL              *string `json:"remote_qb_url,omitempty"`
	RemoteQBUser             *string `json:"remote_qb_user,omitempty"`
	RemoteQBPass             *string `json:"remote_qb_pass,omitempty"`
	ClearRemoteQBPass        bool    `json:"clear_remote_qb_pass,omitempty"`
	RemoteQBPassConfigured   *bool   `json:"remote_qb_pass_configured,omitempty"`
	RemoteQBCategory         *string `json:"remote_qb_category,omitempty"`
	MinSpeedKBps             *int    `json:"min_speed_kbps,omitempty"`
	StallMinutes             *int    `json:"stall_minutes,omitempty"`
	MaxConcurrent            *int    `json:"max_concurrent,omitempty"`
	TransferMode             *string `json:"transfer_mode,omitempty"`
	TransferBaseURL          *string `json:"transfer_base_url,omitempty"`
	TransferUser             *string `json:"transfer_user,omitempty"`
	TransferPass             *string `json:"transfer_pass,omitempty"`
	ClearTransferPass        bool    `json:"clear_transfer_pass,omitempty"`
	TransferPassConfigured   *bool   `json:"transfer_pass_configured,omitempty"`
	SSHHost                  *string `json:"ssh_host,omitempty"`
	SSHPort                  *int    `json:"ssh_port,omitempty"`
	SSHKeyPath               *string `json:"ssh_key_path,omitempty"`
	RemoteDir                *string `json:"remote_dir,omitempty"`
	BandwidthLimitKBps       *int    `json:"bandwidth_limit_kbps,omitempty"`
	CleanupRemoteAfterVerify *bool   `json:"cleanup_remote_after_verify,omitempty"`
}

// DefaultConfig 返回开箱即用的安全默认配置。
func DefaultConfig() Config {
	return Config{
		Enabled:                  false,
		DryRun:                   false,
		RemoteQBCategory:         DefaultRemoteQBCategory,
		MinSpeedKBps:             DefaultMinSpeedKBps,
		StallMinutes:             DefaultStallMinutes,
		MaxConcurrent:            DefaultMaxConcurrent,
		TransferMode:             TransferModeHTTPPull,
		SSHPort:                  DefaultSSHPort,
		BandwidthLimitKBps:       0,
		CleanupRemoteAfterVerify: DefaultCleanupRemoteAfterVerify,
	}
}

// Redacted 返回敏感密码脱敏后的展示视图。
func (c Config) Redacted() ConfigView {
	qbPassSet := c.RemoteQBPass != ""
	transferPassSet := c.TransferPass != ""
	qbMask := ""
	if qbPassSet {
		qbMask = RedactedSecret
	}
	transferMask := ""
	if transferPassSet {
		transferMask = RedactedSecret
	}
	return ConfigView{
		Enabled:                  c.Enabled,
		DryRun:                   c.DryRun,
		RemoteQBURL:              c.RemoteQBURL,
		RemoteQBUser:             c.RemoteQBUser,
		RemoteQBPass:             qbMask,
		RemoteQBPassConfigured:   qbPassSet,
		RemoteQBCategory:         c.RemoteQBCategory,
		MinSpeedKBps:             c.MinSpeedKBps,
		StallMinutes:             c.StallMinutes,
		MaxConcurrent:            c.MaxConcurrent,
		TransferMode:             c.TransferMode,
		TransferBaseURL:          c.TransferBaseURL,
		TransferUser:             c.TransferUser,
		TransferPass:             transferMask,
		TransferPassConfigured:   transferPassSet,
		SSHHost:                  c.SSHHost,
		SSHPort:                  c.SSHPort,
		SSHKeyPath:               c.SSHKeyPath,
		RemoteDir:                c.RemoteDir,
		BandwidthLimitKBps:       c.BandwidthLimitKBps,
		CleanupRemoteAfterVerify: c.CleanupRemoteAfterVerify,
	}
}

// Normalize 规范化默认值与首尾空白。
func (c Config) Normalize() Config {
	c.RemoteQBURL = strings.TrimRight(strings.TrimSpace(c.RemoteQBURL), "/")
	c.RemoteQBUser = strings.TrimSpace(c.RemoteQBUser)
	c.RemoteQBCategory = strings.TrimSpace(c.RemoteQBCategory)
	if c.RemoteQBCategory == "" {
		c.RemoteQBCategory = DefaultRemoteQBCategory
	}
	c.TransferMode = strings.ToLower(strings.TrimSpace(c.TransferMode))
	if c.TransferMode == "" {
		c.TransferMode = TransferModeHTTPPull
	}
	c.TransferBaseURL = strings.TrimRight(strings.TrimSpace(c.TransferBaseURL), "/")
	c.TransferUser = strings.TrimSpace(c.TransferUser)
	c.SSHHost = strings.TrimSpace(c.SSHHost)
	c.SSHKeyPath = strings.TrimSpace(c.SSHKeyPath)
	c.RemoteDir = strings.TrimSpace(c.RemoteDir)
	if c.SSHPort == 0 {
		c.SSHPort = DefaultSSHPort
	}
	return c
}

// Validate 校验配置字段取值与格式合法性。
func (c Config) Validate() error {
	c = c.Normalize()
	if c.MinSpeedKBps < 0 {
		return fmt.Errorf("%w: min_speed_kbps 不能为负数", ErrInvalidConfig)
	}
	if c.StallMinutes < 1 {
		return fmt.Errorf("%w: stall_minutes 必须大于等于 1 分钟", ErrInvalidConfig)
	}
	if c.MaxConcurrent < 1 || c.MaxConcurrent > 20 {
		return fmt.Errorf("%w: max_concurrent 必须位于 1 到 20 之间", ErrInvalidConfig)
	}
	if c.BandwidthLimitKBps < 0 {
		return fmt.Errorf("%w: bandwidth_limit_kbps 不能为负数", ErrInvalidConfig)
	}
	if c.SSHPort < 1 || c.SSHPort > 65535 {
		return fmt.Errorf("%w: ssh_port 必须位于 1 到 65535 之间", ErrInvalidConfig)
	}
	switch c.TransferMode {
	case TransferModeHTTPPull, TransferModeWebDAV, TransferModeSFTPRsync:
	default:
		return fmt.Errorf("%w: 不支持的 transfer_mode %q（可选 http_pull / webdav / sftp_rsync）", ErrInvalidConfig, c.TransferMode)
	}
	if c.RemoteQBURL != "" {
		if err := validateHTTPURL(c.RemoteQBURL, "remote_qb_url"); err != nil {
			return err
		}
	}
	if c.TransferBaseURL != "" {
		if err := validateHTTPURL(c.TransferBaseURL, "transfer_base_url"); err != nil {
			return err
		}
	}
	if c.SSHHost != "" && strings.HasPrefix(c.SSHHost, "-") {
		return fmt.Errorf("%w: ssh_host 不能以短横线开头", ErrInvalidConfig)
	}
	return nil
}

func validateHTTPURL(raw, field string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return fmt.Errorf("%w: %s 必须为有效的 http:// 或 https:// 地址", ErrInvalidConfig, field)
	}
	return nil
}

// MergeConfig 将 ConfigUpdate 合并到基线 Config；密码留空或等于脱敏掩码时保留原值。
func MergeConfig(base Config, update ConfigUpdate) Config {
	out := base
	if update.Enabled != nil {
		out.Enabled = *update.Enabled
	}
	if update.DryRun != nil {
		out.DryRun = *update.DryRun
	}
	if update.RemoteQBURL != nil {
		out.RemoteQBURL = *update.RemoteQBURL
	}
	if update.RemoteQBUser != nil {
		out.RemoteQBUser = *update.RemoteQBUser
	}
	if update.ClearRemoteQBPass {
		out.RemoteQBPass = ""
	} else if update.RemoteQBPass != nil {
		val := *update.RemoteQBPass
		if val != "" && val != RedactedSecret {
			out.RemoteQBPass = val
		}
	}
	if update.RemoteQBCategory != nil {
		out.RemoteQBCategory = *update.RemoteQBCategory
	}
	if update.MinSpeedKBps != nil {
		out.MinSpeedKBps = *update.MinSpeedKBps
	}
	if update.StallMinutes != nil {
		out.StallMinutes = *update.StallMinutes
	}
	if update.MaxConcurrent != nil {
		out.MaxConcurrent = *update.MaxConcurrent
	}
	if update.TransferMode != nil {
		out.TransferMode = *update.TransferMode
	}
	if update.TransferBaseURL != nil {
		out.TransferBaseURL = *update.TransferBaseURL
	}
	if update.TransferUser != nil {
		out.TransferUser = *update.TransferUser
	}
	if update.ClearTransferPass {
		out.TransferPass = ""
	} else if update.TransferPass != nil {
		val := *update.TransferPass
		if val != "" && val != RedactedSecret {
			out.TransferPass = val
		}
	}
	if update.SSHHost != nil {
		out.SSHHost = *update.SSHHost
	}
	if update.SSHPort != nil {
		out.SSHPort = *update.SSHPort
	}
	if update.SSHKeyPath != nil {
		out.SSHKeyPath = *update.SSHKeyPath
	}
	if update.RemoteDir != nil {
		out.RemoteDir = *update.RemoteDir
	}
	if update.BandwidthLimitKBps != nil {
		out.BandwidthLimitKBps = *update.BandwidthLimitKBps
	}
	if update.CleanupRemoteAfterVerify != nil {
		out.CleanupRemoteAfterVerify = *update.CleanupRemoteAfterVerify
	}
	return out.Normalize()
}

// LoadConfig 从 SQLite 设置表热加载当前远程中转配置。
func LoadConfig(db *gorm.DB) (Config, error) {
	cfg := DefaultConfig()
	if db == nil {
		return cfg, nil
	}
	keys := []string{
		settingKeyEnabled,
		settingKeyDryRun,
		settingKeyRemoteQBURL,
		settingKeyRemoteQBUser,
		settingKeyRemoteQBPass,
		settingKeyRemoteQBCategory,
		settingKeyMinSpeedKBps,
		settingKeyStallMinutes,
		settingKeyMaxConcurrent,
		settingKeyTransferMode,
		settingKeyTransferBaseURL,
		settingKeyTransferUser,
		settingKeyTransferPass,
		settingKeySSHHost,
		settingKeySSHPort,
		settingKeySSHKeyPath,
		settingKeyRemoteDir,
		settingKeyBandwidthLimitKBps,
		settingKeyCleanupRemoteAfterVerify,
	}
	var rows []database.Setting
	if err := db.Where("key IN ?", keys).Find(&rows).Error; err != nil {
		return cfg, err
	}
	m := make(map[string]string, len(rows))
	for _, row := range rows {
		m[row.Key] = row.Value
	}
	if raw, ok := m[settingKeyEnabled]; ok && raw != "" {
		cfg.Enabled = strings.EqualFold(strings.TrimSpace(raw), "true")
	}
	if raw, ok := m[settingKeyDryRun]; ok && raw != "" {
		cfg.DryRun = strings.EqualFold(strings.TrimSpace(raw), "true")
	}
	if raw, ok := m[settingKeyRemoteQBURL]; ok {
		cfg.RemoteQBURL = raw
	}
	if raw, ok := m[settingKeyRemoteQBUser]; ok {
		cfg.RemoteQBUser = raw
	}
	if raw, ok := m[settingKeyRemoteQBPass]; ok {
		cfg.RemoteQBPass = raw
	}
	if raw, ok := m[settingKeyRemoteQBCategory]; ok && strings.TrimSpace(raw) != "" {
		cfg.RemoteQBCategory = raw
	}
	if raw, ok := m[settingKeyMinSpeedKBps]; ok && strings.TrimSpace(raw) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			cfg.MinSpeedKBps = v
		}
	}
	if raw, ok := m[settingKeyStallMinutes]; ok && strings.TrimSpace(raw) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			cfg.StallMinutes = v
		}
	}
	if raw, ok := m[settingKeyMaxConcurrent]; ok && strings.TrimSpace(raw) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			cfg.MaxConcurrent = v
		}
	}
	if raw, ok := m[settingKeyTransferMode]; ok && strings.TrimSpace(raw) != "" {
		cfg.TransferMode = raw
	}
	if raw, ok := m[settingKeyTransferBaseURL]; ok {
		cfg.TransferBaseURL = raw
	}
	if raw, ok := m[settingKeyTransferUser]; ok {
		cfg.TransferUser = raw
	}
	if raw, ok := m[settingKeyTransferPass]; ok {
		cfg.TransferPass = raw
	}
	if raw, ok := m[settingKeySSHHost]; ok {
		cfg.SSHHost = raw
	}
	if raw, ok := m[settingKeySSHPort]; ok && strings.TrimSpace(raw) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			cfg.SSHPort = v
		}
	}
	if raw, ok := m[settingKeySSHKeyPath]; ok {
		cfg.SSHKeyPath = raw
	}
	if raw, ok := m[settingKeyRemoteDir]; ok {
		cfg.RemoteDir = raw
	}
	if raw, ok := m[settingKeyBandwidthLimitKBps]; ok && strings.TrimSpace(raw) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			cfg.BandwidthLimitKBps = v
		}
	}
	if raw, ok := m[settingKeyCleanupRemoteAfterVerify]; ok && strings.TrimSpace(raw) != "" {
		cfg.CleanupRemoteAfterVerify = strings.EqualFold(strings.TrimSpace(raw), "true")
	}
	return cfg.Normalize(), nil
}

// SaveConfig 校验并事务性持久化配置到 SQLite 设置表，立即生效无需重启。
func SaveConfig(db *gorm.DB, update ConfigUpdate) (Config, error) {
	if db == nil {
		return Config{}, ErrDatabaseUnavailable
	}
	current, err := LoadConfig(db)
	if err != nil {
		return Config{}, err
	}
	next := MergeConfig(current, update)
	if err := next.Validate(); err != nil {
		return Config{}, err
	}
	pairs := []database.Setting{
		{Key: settingKeyEnabled, Value: strconv.FormatBool(next.Enabled)},
		{Key: settingKeyDryRun, Value: strconv.FormatBool(next.DryRun)},
		{Key: settingKeyRemoteQBURL, Value: next.RemoteQBURL},
		{Key: settingKeyRemoteQBUser, Value: next.RemoteQBUser},
		{Key: settingKeyRemoteQBPass, Value: next.RemoteQBPass},
		{Key: settingKeyRemoteQBCategory, Value: next.RemoteQBCategory},
		{Key: settingKeyMinSpeedKBps, Value: strconv.Itoa(next.MinSpeedKBps)},
		{Key: settingKeyStallMinutes, Value: strconv.Itoa(next.StallMinutes)},
		{Key: settingKeyMaxConcurrent, Value: strconv.Itoa(next.MaxConcurrent)},
		{Key: settingKeyTransferMode, Value: next.TransferMode},
		{Key: settingKeyTransferBaseURL, Value: next.TransferBaseURL},
		{Key: settingKeyTransferUser, Value: next.TransferUser},
		{Key: settingKeyTransferPass, Value: next.TransferPass},
		{Key: settingKeySSHHost, Value: next.SSHHost},
		{Key: settingKeySSHPort, Value: strconv.Itoa(next.SSHPort)},
		{Key: settingKeySSHKeyPath, Value: next.SSHKeyPath},
		{Key: settingKeyRemoteDir, Value: next.RemoteDir},
		{Key: settingKeyBandwidthLimitKBps, Value: strconv.Itoa(next.BandwidthLimitKBps)},
		{Key: settingKeyCleanupRemoteAfterVerify, Value: strconv.FormatBool(next.CleanupRemoteAfterVerify)},
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, item := range pairs {
			if err := tx.Save(&item).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Config{}, err
	}
	return next, nil
}
