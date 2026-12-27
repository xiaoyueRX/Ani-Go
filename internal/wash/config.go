// Package wash 提供开源通用的番剧自动洗版评分引擎、原子替换闭环与可热切换旧版清理策略。
package wash

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// SettingKeyWashConfig 存储在 settings 表中的全局自动洗版配置键。
	SettingKeyWashConfig = "WASH_CONFIG_JSON"

	// 旧版清理策略常量。
	CleanupPolicyImmediate = "immediate"
	CleanupPolicyDelayed   = "delayed"

	// 默认参数常量。
	DefaultCleanupDelayHours = 24
	DefaultMinScoreDelta     = 50
	DefaultMinFileSizeBytes  = 1024
	MaxCleanupDelayHours     = 24 * 30 // 最长保留 30 天

	// 审计日志动作状态。
	StatusDryRun         = "dry_run"
	StatusUpgraded       = "upgraded"
	StatusPendingCleanup = "pending_cleanup"
	StatusCleaned        = "cleaned"
	StatusFailed         = "failed"
)

var (
	ErrInvalidConfig       = errors.New("无效的自动洗版配置")
	ErrDatabaseUnavailable = errors.New("数据库未就绪")
	ErrAuditNotFound       = errors.New("洗版审计记录不存在")
	ErrAuditNotPending     = errors.New("该洗版记录当前不处于待清理状态")
)

// WeightedRule 描述单个可热配置的打分规则项。
// 当 AllKeywords 非空时，每个元素可包含 "|" 分隔的同义词，所有元素均命中时规则生效；
// 同时 Name 与 Aliases 作为任意命中关键词生效。
type WeightedRule struct {
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases,omitempty"`
	AllKeywords []string `json:"all_keywords,omitempty"`
	Score       int      `json:"score"`
}

// Config 为全局自动洗版热配置。
type Config struct {
	Enabled           bool           `json:"enabled"`
	DryRun            bool           `json:"dry_run"`
	MinScoreDelta     int            `json:"min_score_delta"`
	CleanupPolicy     string         `json:"cleanup_policy"`
	CleanupDelayHours int            `json:"cleanup_delay_hours"`
	MinFileSizeBytes  int64          `json:"min_file_size_bytes"`
	SubgroupWeights   []WeightedRule `json:"subgroup_weights"`
	SourceWeights     []WeightedRule `json:"source_weights"`
	ResolutionWeights []WeightedRule `json:"resolution_weights"`
	CodecWeights      []WeightedRule `json:"codec_weights"`
	SubtitleWeights   []WeightedRule `json:"subtitle_weights"`
	VersionStepScore  int            `json:"version_step_score"`
}

// SubscriptionOverride 为单订阅洗版覆盖项；nil 字段表示继承全局设置。
type SubscriptionOverride struct {
	Enabled           *bool          `json:"enabled,omitempty"`
	DryRun            *bool          `json:"dry_run,omitempty"`
	MinScoreDelta     *int           `json:"min_score_delta,omitempty"`
	CleanupPolicy     *string        `json:"cleanup_policy,omitempty"`
	CleanupDelayHours *int           `json:"cleanup_delay_hours,omitempty"`
	MinFileSizeBytes  *int64         `json:"min_file_size_bytes,omitempty"`
	SubgroupWeights   []WeightedRule `json:"subgroup_weights,omitempty"`
	SourceWeights     []WeightedRule `json:"source_weights,omitempty"`
	ResolutionWeights []WeightedRule `json:"resolution_weights,omitempty"`
	CodecWeights      []WeightedRule `json:"codec_weights,omitempty"`
	SubtitleWeights   []WeightedRule `json:"subtitle_weights,omitempty"`
	VersionStepScore  *int           `json:"version_step_score,omitempty"`
}

// IsEmpty 判断单订阅覆盖是否未设置任何覆盖字段。
func (o *SubscriptionOverride) IsEmpty() bool {
	if o == nil {
		return true
	}
	return o.Enabled == nil &&
		o.DryRun == nil &&
		o.MinScoreDelta == nil &&
		o.CleanupPolicy == nil &&
		o.CleanupDelayHours == nil &&
		o.MinFileSizeBytes == nil &&
		o.VersionStepScore == nil &&
		len(o.SubgroupWeights) == 0 &&
		len(o.SourceWeights) == 0 &&
		len(o.ResolutionWeights) == 0 &&
		len(o.CodecWeights) == 0 &&
		len(o.SubtitleWeights) == 0
}

// DefaultConfig 返回开箱即用的开源通用默认洗版配置。
func DefaultConfig() Config {
	return Config{
		Enabled:           false,
		DryRun:            false,
		MinScoreDelta:     DefaultMinScoreDelta,
		CleanupPolicy:     CleanupPolicyDelayed,
		CleanupDelayHours: DefaultCleanupDelayHours,
		MinFileSizeBytes:  DefaultMinFileSizeBytes,
		VersionStepScore:  0,
		SubgroupWeights: []WeightedRule{
			{Name: "LoliHouse", Aliases: []string{"SweetSub"}, Score: 300},
			{Name: "喵萌奶茶屋", Aliases: []string{"Nekomoe kissaten", "喵萌Production", "Nekomoe"}, Score: 250},
			{Name: "北宇治字幕组", Aliases: []string{"KitaujiSub", "Kitauji"}, Score: 220},
			{Name: "桜都字幕组", Aliases: []string{"Sakurato"}, Score: 210},
			{Name: "悠哈璃羽字幕社", Aliases: []string{"UHA-WINGS"}, Score: 200},
			{Name: "千夏字幕组", Aliases: []string{"Airota"}, Score: 200},
			{Name: "ANi", Aliases: []string{"巴哈", "Bahamut", "Baha"}, Score: 150},
			{Name: "Lilith-Raws", Aliases: []string{"Lilith"}, Score: 120},
		},
		SourceWeights: []WeightedRule{
			{Name: "BDRip", Aliases: []string{"BDMV", "Blu-Ray", "BluRay", "BD"}, Score: 300},
			{Name: "REMUX", Aliases: []string{"BDRemux"}, Score: 280},
			{Name: "WEB-DL", Aliases: []string{"WEBDL"}, Score: 150},
			{Name: "WebRip", Aliases: []string{"WEB-Rip", "B-Global", "Baha"}, Score: 120},
			{Name: "HDTV", Aliases: []string{"TVRip", "AT-X"}, Score: 80},
		},
		ResolutionWeights: []WeightedRule{
			{Name: "2160p", Aliases: []string{"4K", "UHD", "3840x2160"}, Score: 250},
			{Name: "1440p", Aliases: []string{"2K", "2560x1440"}, Score: 200},
			{Name: "1080p", Aliases: []string{"1920x1080", "FHD"}, Score: 180},
			{Name: "720p", Aliases: []string{"1280x720"}, Score: 80},
			{Name: "480p", Aliases: []string{"540p", "848x480"}, Score: 30},
		},
		CodecWeights: []WeightedRule{
			{
				Name:        "HEVC-10bit",
				Aliases:     []string{"HEVC-10bit", "HEVC 10bit", "x265-10bit", "x265 10bit", "H265-10bit", "H265 10bit", "H.265 10bit", "Ma10p", "Main10"},
				AllKeywords: []string{"HEVC|x265|H265|H.265", "10bit|10-bit|Hi10P|Ma10p|Main10"},
				Score:       120,
			},
			{Name: "AV1", Aliases: []string{"AV1"}, Score: 110},
			{Name: "HEVC", Aliases: []string{"x265", "H.265", "H265"}, Score: 90},
			{Name: "10bit", Aliases: []string{"10-bit", "Hi10P"}, Score: 70},
			{Name: "AVC", Aliases: []string{"x264", "H.264", "H264"}, Score: 40},
		},
		SubtitleWeights: []WeightedRule{
			{
				Name:        "简繁内封",
				Aliases:     []string{"简繁内封", "简繁日内封", "简日繁日内封", "简繁双语内封", "简繁字幕内封", "简繁外挂", "CHS_CHT内封", "CHS&CHT内封"},
				AllKeywords: []string{"简繁|繁简|CHS&CHT|CHS_CHT|CHS+CHT|SC_TC|GB_BIG5", "内封|外挂|软字幕|MKV|ASS|SUP"},
				Score:       150,
			},
			{Name: "简繁双语", Aliases: []string{"简繁双语", "简繁", "繁简", "CHS&CHT", "CHS_CHT", "CHS+CHT", "SC&TC", "BIG5&GB"}, Score: 120},
			{Name: "简日", Aliases: []string{"简日双语", "简日", "繁日双语", "繁日", "CHS_JP", "CHS&JP", "CHT_JP", "JPSC", "JPTC", "Bilingual"}, Score: 100},
			{Name: "单简", Aliases: []string{"简体", "简中", "简体内嵌", "简体内封", "CHS", "SC", "GB"}, Score: 70},
			{Name: "单繁", Aliases: []string{"繁体", "繁中", "繁体内嵌", "繁体内封", "CHT", "TC", "BIG5"}, Score: 65},
			{Name: "生肉", Aliases: []string{"Raw", "Raws", "无字幕", "NoSub"}, Score: 0},
		},
	}
}

func cloneRules(in []WeightedRule) []WeightedRule {
	if in == nil {
		return nil
	}
	out := make([]WeightedRule, len(in))
	for i, r := range in {
		cp := r
		if r.Aliases != nil {
			cp.Aliases = append([]string(nil), r.Aliases...)
		}
		if r.AllKeywords != nil {
			cp.AllKeywords = append([]string(nil), r.AllKeywords...)
		}
		out[i] = cp
	}
	return out
}

func cleanRules(in []WeightedRule) []WeightedRule {
	if in == nil {
		return nil
	}
	out := make([]WeightedRule, 0, len(in))
	for _, r := range in {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		aliases := make([]string, 0, len(r.Aliases))
		for _, a := range r.Aliases {
			if t := strings.TrimSpace(a); t != "" {
				aliases = append(aliases, t)
			}
		}
		allKW := make([]string, 0, len(r.AllKeywords))
		for _, kw := range r.AllKeywords {
			if t := strings.TrimSpace(kw); t != "" {
				allKW = append(allKW, t)
			}
		}
		out = append(out, WeightedRule{
			Name:        name,
			Aliases:     aliases,
			AllKeywords: allKW,
			Score:       r.Score,
		})
	}
	return out
}

func validateRules(label string, rules []WeightedRule) error {
	for i, r := range rules {
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("%w: %s 第 %d 条规则名称不能为空", ErrInvalidConfig, label, i+1)
		}
		if r.Score < -10000 || r.Score > 10000 {
			return fmt.Errorf("%w: %s 规则 %q 分值超出范围 [-10000, 10000]", ErrInvalidConfig, label, r.Name)
		}
	}
	return nil
}

// ValidateConfig 校验全局洗版配置的合法性。
func ValidateConfig(cfg Config) error {
	policy := strings.ToLower(strings.TrimSpace(cfg.CleanupPolicy))
	if policy != "" && policy != CleanupPolicyImmediate && policy != CleanupPolicyDelayed {
		return fmt.Errorf("%w: cleanup_policy 必须为 immediate 或 delayed", ErrInvalidConfig)
	}
	if cfg.MinScoreDelta < 0 || cfg.MinScoreDelta > 100000 {
		return fmt.Errorf("%w: min_score_delta 必须位于 [0, 100000]", ErrInvalidConfig)
	}
	if cfg.CleanupDelayHours < 0 || cfg.CleanupDelayHours > MaxCleanupDelayHours {
		return fmt.Errorf("%w: cleanup_delay_hours 必须位于 [0, %d]", ErrInvalidConfig, MaxCleanupDelayHours)
	}
	if cfg.MinFileSizeBytes < 0 {
		return fmt.Errorf("%w: min_file_size_bytes 不能为负数", ErrInvalidConfig)
	}
	if cfg.VersionStepScore < 0 || cfg.VersionStepScore > 1000 {
		return fmt.Errorf("%w: version_step_score 必须位于 [0, 1000]", ErrInvalidConfig)
	}
	for label, list := range map[string][]WeightedRule{
		"subgroup_weights":   cfg.SubgroupWeights,
		"source_weights":     cfg.SourceWeights,
		"resolution_weights": cfg.ResolutionWeights,
		"codec_weights":      cfg.CodecWeights,
		"subtitle_weights":   cfg.SubtitleWeights,
	} {
		if err := validateRules(label, list); err != nil {
			return err
		}
	}
	return nil
}

// ValidateOverride 校验单订阅覆盖配置的合法性。
func ValidateOverride(ov *SubscriptionOverride) error {
	if ov == nil {
		return nil
	}
	if ov.CleanupPolicy != nil {
		policy := strings.ToLower(strings.TrimSpace(*ov.CleanupPolicy))
		if policy != "" && policy != CleanupPolicyImmediate && policy != CleanupPolicyDelayed {
			return fmt.Errorf("%w: cleanup_policy 必须为 immediate 或 delayed", ErrInvalidConfig)
		}
	}
	if ov.MinScoreDelta != nil && (*ov.MinScoreDelta < 0 || *ov.MinScoreDelta > 100000) {
		return fmt.Errorf("%w: min_score_delta 必须位于 [0, 100000]", ErrInvalidConfig)
	}
	if ov.CleanupDelayHours != nil && (*ov.CleanupDelayHours < 0 || *ov.CleanupDelayHours > MaxCleanupDelayHours) {
		return fmt.Errorf("%w: cleanup_delay_hours 必须位于 [0, %d]", ErrInvalidConfig, MaxCleanupDelayHours)
	}
	if ov.MinFileSizeBytes != nil && *ov.MinFileSizeBytes < 0 {
		return fmt.Errorf("%w: min_file_size_bytes 不能为负数", ErrInvalidConfig)
	}
	if ov.VersionStepScore != nil && (*ov.VersionStepScore < 0 || *ov.VersionStepScore > 1000) {
		return fmt.Errorf("%w: version_step_score 必须位于 [0, 1000]", ErrInvalidConfig)
	}
	for label, list := range map[string][]WeightedRule{
		"subgroup_weights":   ov.SubgroupWeights,
		"source_weights":     ov.SourceWeights,
		"resolution_weights": ov.ResolutionWeights,
		"codec_weights":      ov.CodecWeights,
		"subtitle_weights":   ov.SubtitleWeights,
	} {
		if err := validateRules(label, list); err != nil {
			return err
		}
	}
	return nil
}

// NormalizeConfig 补全缺省值并清理首尾空白，保证始终可执行。
func NormalizeConfig(cfg Config) Config {
	def := DefaultConfig()
	policy := strings.ToLower(strings.TrimSpace(cfg.CleanupPolicy))
	if policy == "" {
		policy = CleanupPolicyDelayed
	}
	cfg.CleanupPolicy = policy
	if cfg.CleanupPolicy == CleanupPolicyDelayed && cfg.CleanupDelayHours <= 0 {
		cfg.CleanupDelayHours = DefaultCleanupDelayHours
	}
	if cfg.MinFileSizeBytes <= 0 {
		cfg.MinFileSizeBytes = DefaultMinFileSizeBytes
	}
	if cfg.SubgroupWeights == nil {
		cfg.SubgroupWeights = def.SubgroupWeights
	} else {
		cfg.SubgroupWeights = cleanRules(cfg.SubgroupWeights)
	}
	if cfg.SourceWeights == nil {
		cfg.SourceWeights = def.SourceWeights
	} else {
		cfg.SourceWeights = cleanRules(cfg.SourceWeights)
	}
	if cfg.ResolutionWeights == nil {
		cfg.ResolutionWeights = def.ResolutionWeights
	} else {
		cfg.ResolutionWeights = cleanRules(cfg.ResolutionWeights)
	}
	if cfg.CodecWeights == nil {
		cfg.CodecWeights = def.CodecWeights
	} else {
		cfg.CodecWeights = cleanRules(cfg.CodecWeights)
	}
	if cfg.SubtitleWeights == nil {
		cfg.SubtitleWeights = def.SubtitleWeights
	} else {
		cfg.SubtitleWeights = cleanRules(cfg.SubtitleWeights)
	}
	return cfg
}

// MergeOverride 将单订阅覆盖合并到全局配置之上，返回新的有效配置副本。
func MergeOverride(base Config, override *SubscriptionOverride) Config {
	merged := NormalizeConfig(base)
	merged.SubgroupWeights = cloneRules(merged.SubgroupWeights)
	merged.SourceWeights = cloneRules(merged.SourceWeights)
	merged.ResolutionWeights = cloneRules(merged.ResolutionWeights)
	merged.CodecWeights = cloneRules(merged.CodecWeights)
	merged.SubtitleWeights = cloneRules(merged.SubtitleWeights)

	if override == nil {
		return merged
	}
	if override.Enabled != nil {
		merged.Enabled = *override.Enabled
	}
	if override.DryRun != nil {
		merged.DryRun = *override.DryRun
	}
	if override.MinScoreDelta != nil {
		merged.MinScoreDelta = *override.MinScoreDelta
	}
	if override.CleanupPolicy != nil && strings.TrimSpace(*override.CleanupPolicy) != "" {
		merged.CleanupPolicy = strings.ToLower(strings.TrimSpace(*override.CleanupPolicy))
	}
	if override.CleanupDelayHours != nil {
		merged.CleanupDelayHours = *override.CleanupDelayHours
	}
	if override.MinFileSizeBytes != nil {
		merged.MinFileSizeBytes = *override.MinFileSizeBytes
	}
	if override.VersionStepScore != nil {
		merged.VersionStepScore = *override.VersionStepScore
	}
	if len(override.SubgroupWeights) > 0 {
		merged.SubgroupWeights = cleanRules(override.SubgroupWeights)
	}
	if len(override.SourceWeights) > 0 {
		merged.SourceWeights = cleanRules(override.SourceWeights)
	}
	if len(override.ResolutionWeights) > 0 {
		merged.ResolutionWeights = cleanRules(override.ResolutionWeights)
	}
	if len(override.CodecWeights) > 0 {
		merged.CodecWeights = cleanRules(override.CodecWeights)
	}
	if len(override.SubtitleWeights) > 0 {
		merged.SubtitleWeights = cleanRules(override.SubtitleWeights)
	}
	return NormalizeConfig(merged)
}

// ParseSubscriptionOverride 解析订阅表保存的 JSON 覆盖配置。
func ParseSubscriptionOverride(raw string) (*SubscriptionOverride, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return nil, nil
	}
	var ov SubscriptionOverride
	if err := json.Unmarshal([]byte(trimmed), &ov); err != nil {
		return nil, fmt.Errorf("%w: 解析订阅洗版覆盖失败: %v", ErrInvalidConfig, err)
	}
	if err := ValidateOverride(&ov); err != nil {
		return nil, err
	}
	if ov.IsEmpty() {
		return nil, nil
	}
	return &ov, nil
}

// LoadGlobalConfig 从数据库 settings 表实时读取全局自动洗版配置（天然支持热切换）。
func LoadGlobalConfig(db *gorm.DB) (Config, error) {
	def := DefaultConfig()
	if db == nil {
		return def, nil
	}
	var row database.Setting
	res := db.Where("key = ?", SettingKeyWashConfig).Limit(1).Find(&row)
	if res.Error != nil {
		return def, res.Error
	}
	if res.RowsAffected == 0 {
		return def, nil
	}
	raw := strings.TrimSpace(row.Value)
	if raw == "" {
		return def, nil
	}
	var cfg Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return def, fmt.Errorf("%w: 解析全局洗版配置失败: %v", ErrInvalidConfig, err)
	}
	return NormalizeConfig(cfg), nil
}

// SaveGlobalConfig 校验并持久化全局自动洗版配置，立即生效无需重启。
func SaveGlobalConfig(db *gorm.DB, cfg Config) (Config, error) {
	if db == nil {
		return Config{}, ErrDatabaseUnavailable
	}
	if err := ValidateConfig(cfg); err != nil {
		return Config{}, err
	}
	normalized := NormalizeConfig(cfg)
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return Config{}, err
	}
	row := database.Setting{
		Key:   SettingKeyWashConfig,
		Value: string(encoded),
	}
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&row).Error; err != nil {
		return Config{}, err
	}
	return normalized, nil
}

// LoadEffectiveConfig 读取全局配置并合并指定订阅的覆盖配置。
func LoadEffectiveConfig(db *gorm.DB, sub database.Subscription) (Config, *SubscriptionOverride, error) {
	globalCfg, err := LoadGlobalConfig(db)
	if err != nil {
		return DefaultConfig(), nil, err
	}
	override, err := ParseSubscriptionOverride(sub.WashPolicyJSON)
	if err != nil {
		return globalCfg, nil, err
	}
	return MergeOverride(globalCfg, override), override, nil
}
