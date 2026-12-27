package seedcleanup

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

// PolicyMode 表示自动清旧种规则模式
type PolicyMode string

const (
	ModeWatchedAndSeeded PolicyMode = "watched_and_seeded"
	ModeImportedAge      PolicyMode = "imported_age"
	ModeEither           PolicyMode = "either"

	SettingEnabled         = "SEED_AUTO_CLEANUP_ENABLED"
	SettingDryRun          = "SEED_AUTO_CLEANUP_DRY_RUN"
	SettingMode            = "SEED_AUTO_CLEANUP_MODE"
	SettingMinSeedDays     = "SEED_AUTO_CLEANUP_MIN_SEED_DAYS"
	SettingImportedAgeDays = "SEED_AUTO_CLEANUP_IMPORTED_AGE_DAYS"
	SettingMinRatio        = "SEED_AUTO_CLEANUP_MIN_RATIO"
	SettingDeleteFiles     = "SEED_AUTO_CLEANUP_DELETE_FILES"
	SettingDownloadRoots   = "SEED_AUTO_CLEANUP_DOWNLOAD_ROOTS"
	SettingMediaRoots      = "SEED_AUTO_CLEANUP_MEDIA_ROOTS"
	SettingInterval        = "SEED_AUTO_CLEANUP_INTERVAL"
	SettingMaxBatch        = "SEED_AUTO_CLEANUP_MAX_BATCH"
	SettingLastReport      = "SEED_AUTO_CLEANUP_LAST_REPORT"

	DefaultMinSeedDays     = 7.0
	DefaultImportedAgeDays = 14.0
	DefaultMinRatio        = 1.0
	DefaultInterval        = 6 * time.Hour
	DefaultMaxBatch        = 20
)

// ParsePolicyMode 校验并规范化清旧种模式枚举
func ParsePolicyMode(raw string) (PolicyMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(ModeWatchedAndSeeded):
		return ModeWatchedAndSeeded, true
	case string(ModeImportedAge):
		return ModeImportedAge, true
	case string(ModeEither):
		return ModeEither, true
	default:
		return "", false
	}
}

// Config 描述看完/入库超期自动清旧种的热配置（默认关闭 + 默认 dry_run=true）
type Config struct {
	Enabled         bool           `json:"enabled"`
	DryRun          bool           `json:"dry_run"`
	Mode            PolicyMode     `json:"mode"`
	MinSeedDays     float64        `json:"min_seed_days"`
	ImportedAgeDays float64        `json:"imported_age_days"`
	MinRatio        float64        `json:"min_ratio"`
	DeleteFiles     bool           `json:"delete_files"`
	DownloadRoots   []string       `json:"download_roots"`
	MediaRoots      []string       `json:"media_roots"`
	Interval        string         `json:"interval"`
	MaxBatch        int            `json:"max_batch"`
	LastReport      *CleanupReport `json:"last_report,omitempty"`
}

// ConfigUpdate 为热更新与单次覆盖清旧种配置的请求载荷
type ConfigUpdate struct {
	Enabled         *bool    `json:"enabled,omitempty"`
	DryRun          *bool    `json:"dry_run,omitempty"`
	Mode            *string  `json:"mode,omitempty"`
	MinSeedDays     *float64 `json:"min_seed_days,omitempty"`
	ImportedAgeDays *float64 `json:"imported_age_days,omitempty"`
	MinRatio        *float64 `json:"min_ratio,omitempty"`
	DeleteFiles     *bool    `json:"delete_files,omitempty"`
	DownloadRoots   []string `json:"download_roots,omitempty"`
	HasDownloadRoot bool     `json:"-"`
	MediaRoots      []string `json:"media_roots,omitempty"`
	HasMediaRoot    bool     `json:"-"`
	Interval        *string  `json:"interval,omitempty"`
	MaxBatch        *int     `json:"max_batch,omitempty"`
}

// DefaultConfig 返回开源通用安全默认配置（不含任何私有路径）
func DefaultConfig() Config {
	return Config{
		Enabled:         false,
		DryRun:          true,
		Mode:            ModeWatchedAndSeeded,
		MinSeedDays:     DefaultMinSeedDays,
		ImportedAgeDays: DefaultImportedAgeDays,
		MinRatio:        DefaultMinRatio,
		DeleteFiles:     false,
		DownloadRoots:   []string{},
		MediaRoots:      []string{},
		Interval:        DefaultInterval.String(),
		MaxBatch:        DefaultMaxBatch,
	}
}

func readSetting(db *gorm.DB, key string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return readDBSetting(db, key)
}

func readDBSetting(db *gorm.DB, key string) string {
	if db == nil {
		return ""
	}
	var raw string
	db.Model(&database.Setting{}).Select("value").Where("key = ?", key).Scan(&raw)
	return strings.TrimSpace(raw)
}

func parseBool(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return fallback
	}
}

func splitPaths(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';'
	})
	return cleanPathList(parts)
}

func cleanPathList(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, p := range items {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		norm := normalizePath(p)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, p)
	}
	return out
}

// LoadConfig 从环境变量与数据库设置表热加载清旧种配置
func LoadConfig(db *gorm.DB) Config {
	cfg := DefaultConfig()
	if raw := readSetting(db, SettingEnabled); raw != "" {
		cfg.Enabled = parseBool(raw, cfg.Enabled)
	}
	if raw := readSetting(db, SettingDryRun); raw != "" {
		cfg.DryRun = parseBool(raw, cfg.DryRun)
	}
	if raw := readSetting(db, SettingMode); raw != "" {
		if m, ok := ParsePolicyMode(raw); ok {
			cfg.Mode = m
		}
	}
	if raw := readSetting(db, SettingMinSeedDays); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			cfg.MinSeedDays = v
		}
	}
	if raw := readSetting(db, SettingImportedAgeDays); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			cfg.ImportedAgeDays = v
		}
	}
	if raw := readSetting(db, SettingMinRatio); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			cfg.MinRatio = v
		}
	}
	if raw := readSetting(db, SettingDeleteFiles); raw != "" {
		cfg.DeleteFiles = parseBool(raw, cfg.DeleteFiles)
	}
	if raw := readSetting(db, SettingDownloadRoots); raw != "" {
		cfg.DownloadRoots = splitPaths(raw)
	}
	if raw := readSetting(db, SettingMediaRoots); raw != "" {
		cfg.MediaRoots = splitPaths(raw)
	}
	if raw := readSetting(db, SettingInterval); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			cfg.Interval = raw
		}
	}
	if raw := readSetting(db, SettingMaxBatch); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			cfg.MaxBatch = v
		}
	}
	cfg.LastReport = LoadLastReport(db)
	return cfg
}

// MergeConfigUpdate 合并并校验清旧种配置更新载荷
func MergeConfigUpdate(base Config, upd ConfigUpdate) (Config, bool, error) {
	next := base
	intervalChanged := false

	if upd.Enabled != nil {
		next.Enabled = *upd.Enabled
	}
	if upd.DryRun != nil {
		next.DryRun = *upd.DryRun
	}
	if upd.Mode != nil {
		parsed, ok := ParsePolicyMode(*upd.Mode)
		if !ok {
			return base, false, fmt.Errorf("无效的清旧种模式: %q（仅支持 watched_and_seeded/imported_age/either）", *upd.Mode)
		}
		next.Mode = parsed
	}
	if upd.MinSeedDays != nil {
		v := *upd.MinSeedDays
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return base, false, fmt.Errorf("min_seed_days 必须为非负数值")
		}
		next.MinSeedDays = v
	}
	if upd.ImportedAgeDays != nil {
		v := *upd.ImportedAgeDays
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return base, false, fmt.Errorf("imported_age_days 必须为非负数值")
		}
		next.ImportedAgeDays = v
	}
	if upd.MinRatio != nil {
		v := *upd.MinRatio
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return base, false, fmt.Errorf("min_ratio 必须为非负数值")
		}
		next.MinRatio = v
	}
	if upd.DeleteFiles != nil {
		next.DeleteFiles = *upd.DeleteFiles
	}
	if upd.HasDownloadRoot || upd.DownloadRoots != nil {
		next.DownloadRoots = cleanPathList(upd.DownloadRoots)
	}
	if upd.HasMediaRoot || upd.MediaRoots != nil {
		next.MediaRoots = cleanPathList(upd.MediaRoots)
	}
	if upd.Interval != nil {
		raw := strings.TrimSpace(*upd.Interval)
		if raw == "" {
			raw = DefaultInterval.String()
		}
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return base, false, fmt.Errorf("SEED_AUTO_CLEANUP_INTERVAL 需要大于零的有效时长，例如 6h")
		}
		if raw != next.Interval {
			intervalChanged = true
		}
		next.Interval = raw
	}
	if upd.MaxBatch != nil {
		if *upd.MaxBatch <= 0 || *upd.MaxBatch > 500 {
			return base, false, fmt.Errorf("max_batch 必须位于 1 到 500 之间")
		}
		next.MaxBatch = *upd.MaxBatch
	}
	return next, intervalChanged, nil
}

// SaveConfig 持久化清旧种热配置，修改后无需重启即时生效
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
		{Key: SettingEnabled, Value: strconv.FormatBool(next.Enabled)},
		{Key: SettingDryRun, Value: strconv.FormatBool(next.DryRun)},
		{Key: SettingMode, Value: string(next.Mode)},
		{Key: SettingMinSeedDays, Value: strconv.FormatFloat(next.MinSeedDays, 'f', -1, 64)},
		{Key: SettingImportedAgeDays, Value: strconv.FormatFloat(next.ImportedAgeDays, 'f', -1, 64)},
		{Key: SettingMinRatio, Value: strconv.FormatFloat(next.MinRatio, 'f', -1, 64)},
		{Key: SettingDeleteFiles, Value: strconv.FormatBool(next.DeleteFiles)},
		{Key: SettingDownloadRoots, Value: strings.Join(next.DownloadRoots, ",")},
		{Key: SettingMediaRoots, Value: strings.Join(next.MediaRoots, ",")},
		{Key: SettingInterval, Value: next.Interval},
		{Key: SettingMaxBatch, Value: strconv.Itoa(next.MaxBatch)},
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
	next.LastReport = LoadLastReport(db)
	return next, intervalChanged, nil
}

// LoadLastReport 读取最近一次持久化的清旧种执行报告
func LoadLastReport(db *gorm.DB) *CleanupReport {
	raw := readDBSetting(db, SettingLastReport)
	if raw == "" {
		return nil
	}
	var report CleanupReport
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		return nil
	}
	return &report
}

func saveLastReport(db *gorm.DB, report CleanupReport) {
	if db == nil {
		return
	}
	trimmed := report
	if len(trimmed.Items) > 50 {
		trimmed.Items = trimmed.Items[:50]
	}
	raw, err := json.Marshal(trimmed)
	if err != nil {
		return
	}
	_ = db.Save(&database.Setting{Key: SettingLastReport, Value: string(raw)}).Error
}
