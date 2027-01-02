package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	// PolicyProfileCompact 默认推荐：全部启用，仅高频追番工具直出，其余进入本地检索池
	PolicyProfileCompact = "compact"
	// PolicyProfileFull 全量直出：所有已启用工具直接暴露在 tools/list（兼容老客户端）
	PolicyProfileFull = "full"
	// PolicyProfileCustom 自定义：按工具分别控制 enabled 与 direct/search_only
	PolicyProfileCustom = "custom"

	// MetaToolSearchTools 本地同义词检索元工具名
	MetaToolSearchTools = "search_tools"
	// MetaToolCallTool 动态调用元工具名
	MetaToolCallTool = "call_tool"

	// SettingKeyToolPolicy 数据库 settings 表持久化键
	SettingKeyToolPolicy = "MCP_TOOL_POLICY_JSON"

	// ToolModeDirect 工具已启用且直出至 tools/list
	ToolModeDirect = "direct"
	// ToolModeSearchOnly 工具已启用但折叠进本地检索池
	ToolModeSearchOnly = "search_only"
	// ToolModeDisabled 工具已被彻底禁用
	ToolModeDisabled = "disabled"
)

// ToolPolicy 定义 MCP 工具暴露与启停策略。
// 严格拆分两个正交维度：
//   - enabled（权限）：DisabledTools 中的工具彻底禁用（tools/list、search_tools、tools/call、call_tool 全拦截）。
//   - direct vs search_only（展示）：仅作用于 enabled=true 的工具。
type ToolPolicy struct {
	Profile         string   `json:"profile"`
	DisabledTools   []string `json:"disabled_tools,omitempty"`
	DirectTools     []string `json:"direct_tools,omitempty"`
	SearchOnlyTools []string `json:"search_only_tools,omitempty"`
}

// ToolMeta 单个 MCP 工具的静态分类与本地检索元数据
type ToolMeta struct {
	Name            string   `json:"name"`
	Category        string   `json:"category"`
	CategoryLabel   string   `json:"category_label"`
	Description     string   `json:"description"`
	DefaultDirect   bool     `json:"default_direct"`
	Keywords        []string `json:"keywords"`
	EstimatedTokens int      `json:"estimated_tokens"`
}

// ToolPolicyItem 面向管理 API /前端渲染的工具策略明细项
type ToolPolicyItem struct {
	Name            string   `json:"name"`
	Category        string   `json:"category"`
	CategoryLabel   string   `json:"category_label"`
	Description     string   `json:"description"`
	DefaultDirect   bool     `json:"default_direct"`
	Keywords        []string `json:"keywords"`
	EstimatedTokens int      `json:"estimated_tokens"`
	Enabled         bool     `json:"enabled"`
	Direct          bool     `json:"direct"`
	Mode            string   `json:"mode"` // direct | search_only | disabled
}

// CategoryMeta 分类顺序与中文显示名
type CategoryMeta struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// CategorySummary 单分类汇总统计
type CategorySummary struct {
	Key             string `json:"key"`
	Label           string `json:"label"`
	TotalCount      int    `json:"total_count"`
	EnabledCount    int    `json:"enabled_count"`
	DisabledCount   int    `json:"disabled_count"`
	DirectCount     int    `json:"direct_count"`
	SearchOnlyCount int    `json:"search_only_count"`
}

// PolicySummary 全局策略与 Token 节省汇总统计
type PolicySummary struct {
	TotalTools            int     `json:"total_tools"`
	EnabledCount          int     `json:"enabled_count"`
	DisabledCount         int     `json:"disabled_count"`
	DirectCount           int     `json:"direct_count"`
	SearchOnlyCount       int     `json:"search_only_count"`
	MetaToolsExposed      bool    `json:"meta_tools_exposed"`
	MetaToolsCount        int     `json:"meta_tools_count"`
	MetaEstimatedTokens   int     `json:"meta_estimated_tokens"`
	DirectEstimatedTokens int     `json:"direct_estimated_tokens"`
	FullEstimatedTokens   int     `json:"full_estimated_tokens"`
	SavedTokens           int     `json:"saved_tokens"`
	SavedPct              float64 `json:"saved_pct"`
}

// PolicySnapshot 策略接口完整快照
type PolicySnapshot struct {
	Policy     ToolPolicy        `json:"policy"`
	Summary    PolicySummary     `json:"summary"`
	Categories []CategorySummary `json:"categories"`
	Tools      []ToolPolicyItem  `json:"tools"`
}

type staticToolMeta struct {
	Category      string
	DefaultDirect bool
	Keywords      []string
}

var categoryCatalog = []CategoryMeta{
	{Key: "subscription", Label: "追番订阅"},
	{Key: "schedule", Label: "时间表与预览"},
	{Key: "episode", Label: "剧集与文件"},
	{Key: "download", Label: "下载与做种"},
	{Key: "wash", Label: "自动洗版"},
	{Key: "relay", Label: "远程中转"},
	{Key: "mediasync", Label: "Bangumi 与媒体同步"},
	{Key: "plugin_cloud115", Label: "插件与 115 网盘"},
	{Key: "notification", Label: "通知与告警"},
	{Key: "ops", Label: "系统运维与备份"},
	{Key: "governance", Label: "系统治理与审计"},
}

var categoryLabelMap = func() map[string]string {
	m := make(map[string]string, len(categoryCatalog))
	for _, c := range categoryCatalog {
		m[c.Key] = c.Label
	}
	return m
}()

// CategoryCatalog 返回有序分类定义副本
func CategoryCatalog() []CategoryMeta {
	out := make([]CategoryMeta, len(categoryCatalog))
	copy(out, categoryCatalog)
	return out
}

// IsMetaTool 判断工具名是否为内置元工具
func IsMetaTool(name string) bool {
	return name == MetaToolSearchTools || name == MetaToolCallTool
}

// DefaultToolPolicy 返回推荐默认策略（compact）
func DefaultToolPolicy() ToolPolicy {
	return ToolPolicy{Profile: PolicyProfileCompact}
}

// EstimateToolTokens 按 JSON Schema 字节数估算工具消耗 Token：max(40, ceil(bytes/3.6))
func EstimateToolTokens(t Tool) int {
	b, err := json.Marshal(t)
	if err != nil {
		return 40
	}
	est := int(math.Ceil(float64(len(b)) / 3.6))
	if est < 40 {
		return 40
	}
	return est
}

// normalizeToolPolicy 规范化策略字段（去重、排序、去空、默认 profile=compact）
func normalizeToolPolicy(p ToolPolicy) ToolPolicy {
	profile := strings.ToLower(strings.TrimSpace(p.Profile))
	if profile == "" {
		profile = PolicyProfileCompact
	}
	return ToolPolicy{
		Profile:         profile,
		DisabledTools:   cleanUniqueSorted(p.DisabledTools),
		DirectTools:     cleanUniqueSorted(p.DirectTools),
		SearchOnlyTools: cleanUniqueSorted(p.SearchOnlyTools),
	}
}

func cloneToolPolicy(p ToolPolicy) ToolPolicy {
	out := ToolPolicy{Profile: p.Profile}
	if len(p.DisabledTools) > 0 {
		out.DisabledTools = append([]string(nil), p.DisabledTools...)
	}
	if len(p.DirectTools) > 0 {
		out.DirectTools = append([]string(nil), p.DirectTools...)
	}
	if len(p.SearchOnlyTools) > 0 {
		out.SearchOnlyTools = append([]string(nil), p.SearchOnlyTools...)
	}
	return out
}

func cleanUniqueSorted(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

func filterKnownToolNames(items []string, known map[string]bool) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, name := range cleanUniqueSorted(items) {
		if IsMetaTool(name) {
			continue
		}
		if known[name] {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SanitizeToolPolicy 过滤掉不存在或属于元工具的名称（供启动加载旧 DB 数据使用）
func SanitizeToolPolicy(p ToolPolicy, known map[string]bool) ToolPolicy {
	norm := normalizeToolPolicy(p)
	if !isValidProfile(norm.Profile) {
		norm.Profile = PolicyProfileCompact
	}
	norm.DisabledTools = filterKnownToolNames(norm.DisabledTools, known)
	norm.DirectTools = filterKnownToolNames(norm.DirectTools, known)
	norm.SearchOnlyTools = filterKnownToolNames(norm.SearchOnlyTools, known)
	return norm
}

func isValidProfile(profile string) bool {
	switch profile {
	case PolicyProfileCompact, PolicyProfileFull, PolicyProfileCustom:
		return true
	default:
		return false
	}
}

// ValidateToolPolicy 严格校验策略合法性（供管理 API PUT 写入使用）
func ValidateToolPolicy(p ToolPolicy, known map[string]bool) error {
	norm := normalizeToolPolicy(p)
	if !isValidProfile(norm.Profile) {
		return fmt.Errorf("无效的 profile: %q（仅支持 compact、full、custom）", norm.Profile)
	}
	checkList := func(field string, names []string) error {
		var unknown []string
		for _, name := range names {
			if IsMetaTool(name) {
				return fmt.Errorf("%s 不能包含内置元工具 %q", field, name)
			}
			if !known[name] {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			return fmt.Errorf("%s 包含不存在的工具: %s", field, strings.Join(unknown, ", "))
		}
		return nil
	}
	if err := checkList("disabled_tools", norm.DisabledTools); err != nil {
		return err
	}
	if err := checkList("direct_tools", norm.DirectTools); err != nil {
		return err
	}
	if err := checkList("search_only_tools", norm.SearchOnlyTools); err != nil {
		return err
	}
	return nil
}

type compiledPolicy struct {
	policy         ToolPolicy
	disabledSet    map[string]bool
	directSet      map[string]bool
	searchOnlySet  map[string]bool
	hasExplicitDir bool
}

func compilePolicy(p ToolPolicy) compiledPolicy {
	norm := normalizeToolPolicy(p)
	cp := compiledPolicy{
		policy:         norm,
		disabledSet:    make(map[string]bool, len(norm.DisabledTools)),
		directSet:      make(map[string]bool, len(norm.DirectTools)),
		searchOnlySet:  make(map[string]bool, len(norm.SearchOnlyTools)),
		hasExplicitDir: len(norm.DirectTools) > 0,
	}
	for _, n := range norm.DisabledTools {
		cp.disabledSet[n] = true
	}
	for _, n := range norm.DirectTools {
		cp.directSet[n] = true
	}
	for _, n := range norm.SearchOnlyTools {
		cp.searchOnlySet[n] = true
	}
	return cp
}

func (cp compiledPolicy) evalTool(name string) (enabled bool, direct bool) {
	if cp.disabledSet[name] {
		return false, false
	}
	meta := lookupStaticMeta(name)
	switch cp.policy.Profile {
	case PolicyProfileFull:
		return true, true
	case PolicyProfileCustom:
		if cp.directSet[name] {
			return true, true
		}
		if cp.searchOnlySet[name] {
			return true, false
		}
		if cp.hasExplicitDir {
			return true, false
		}
		return true, meta.DefaultDirect
	default: // compact
		return true, meta.DefaultDirect
	}
}

func lookupStaticMeta(name string) staticToolMeta {
	if m, ok := toolMetaCatalog[name]; ok {
		return m
	}
	return staticToolMeta{
		Category:      "governance",
		DefaultDirect: false,
	}
}

// GetToolMeta 返回单个工具的元数据（含分类中文名与估算 Token）
func GetToolMeta(t Tool) ToolMeta {
	sm := lookupStaticMeta(t.Name)
	label := categoryLabelMap[sm.Category]
	if label == "" {
		label = "系统治理与审计"
	}
	keywords := make([]string, len(sm.Keywords))
	copy(keywords, sm.Keywords)
	return ToolMeta{
		Name:            t.Name,
		Category:        sm.Category,
		CategoryLabel:   label,
		Description:     t.Description,
		DefaultDirect:   sm.DefaultDirect,
		Keywords:        keywords,
		EstimatedTokens: EstimateToolTokens(t),
	}
}

// SetToolPolicy 线程安全地热更新工具策略并广播 tools/list_changed 通知
func (s *Server) SetToolPolicy(p ToolPolicy) {
	norm := normalizeToolPolicy(p)
	if !isValidProfile(norm.Profile) {
		norm.Profile = PolicyProfileCompact
	}
	cp := compilePolicy(norm)

	s.mu.Lock()
	s.policy = norm
	s.compiledPolicy = cp
	s.policyEnabled = true
	hasStreamable := len(s.streamableSessions) > 0
	s.mu.Unlock()

	if hasStreamable {
		go s.BroadcastStreamableNotification("notifications/tools/list_changed", nil)
	}
}

// GetToolPolicy 返回当前生效的工具策略副本
func (s *Server) GetToolPolicy() ToolPolicy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.policyEnabled {
		return ToolPolicy{Profile: PolicyProfileFull}
	}
	return cloneToolPolicy(s.policy)
}

// KnownToolNames 返回当前所有已注册业务工具的集合（不含元工具）
func (s *Server) KnownToolNames() map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]bool, len(s.tools))
	for name := range s.tools {
		out[name] = true
	}
	return out
}

// ListAllTools 返回所有已注册的业务工具（忽略策略过滤，按名称排序）
func (s *Server) ListAllTools() []Tool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]Tool, 0, len(s.tools))
	for _, entry := range s.tools {
		list = append(list, entry.tool)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Name < list[j].Name
	})
	return list
}

func (s *Server) isToolEnabledLocked(name string) bool {
	if !s.policyEnabled {
		return true
	}
	enabled, _ := s.compiledPolicy.evalTool(name)
	return enabled
}

func (s *Server) shouldExposeMetaToolsLocked() bool {
	if !s.policyEnabled {
		return false
	}
	for name := range s.tools {
		enabled, direct := s.compiledPolicy.evalTool(name)
		if enabled && !direct {
			return true
		}
	}
	return false
}

// ListPolicySnapshot 生成当前策略、分类汇总、Token 统计与全部工具明细快照
func (s *Server) ListPolicySnapshot() PolicySnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	policy := s.policy
	policyEnabled := s.policyEnabled
	cp := s.compiledPolicy
	if !policyEnabled {
		policy = ToolPolicy{Profile: PolicyProfileFull}
		cp = compilePolicy(policy)
	}

	names := make([]string, 0, len(s.tools))
	for name := range s.tools {
		names = append(names, name)
	}
	sort.Strings(names)

	catStats := make(map[string]*CategorySummary, len(categoryCatalog))
	for _, cm := range categoryCatalog {
		catStats[cm.Key] = &CategorySummary{Key: cm.Key, Label: cm.Label}
	}

	items := make([]ToolPolicyItem, 0, len(names))
	summary := PolicySummary{TotalTools: len(names)}

	for _, name := range names {
		t := s.tools[name].tool
		meta := GetToolMeta(t)
		enabled, direct := cp.evalTool(name)
		mode := ToolModeDisabled
		if enabled {
			summary.EnabledCount++
			if direct {
				mode = ToolModeDirect
				summary.DirectCount++
				summary.DirectEstimatedTokens += meta.EstimatedTokens
			} else {
				mode = ToolModeSearchOnly
				summary.SearchOnlyCount++
			}
		} else {
			summary.DisabledCount++
		}
		summary.FullEstimatedTokens += meta.EstimatedTokens

		cs, ok := catStats[meta.Category]
		if !ok {
			cs = &CategorySummary{Key: meta.Category, Label: meta.CategoryLabel}
			catStats[meta.Category] = cs
		}
		cs.TotalCount++
		if enabled {
			cs.EnabledCount++
			if direct {
				cs.DirectCount++
			} else {
				cs.SearchOnlyCount++
			}
		} else {
			cs.DisabledCount++
		}

		items = append(items, ToolPolicyItem{
			Name:            meta.Name,
			Category:        meta.Category,
			CategoryLabel:   meta.CategoryLabel,
			Description:     meta.Description,
			DefaultDirect:   meta.DefaultDirect,
			Keywords:        meta.Keywords,
			EstimatedTokens: meta.EstimatedTokens,
			Enabled:         enabled,
			Direct:          enabled && direct,
			Mode:            mode,
		})
	}

	if policyEnabled && summary.SearchOnlyCount > 0 {
		summary.MetaToolsExposed = true
		summary.MetaToolsCount = 2
		metaTokens := metaToolsEstimatedTokens()
		summary.MetaEstimatedTokens = metaTokens
		summary.DirectEstimatedTokens += metaTokens
	}

	if summary.FullEstimatedTokens > summary.DirectEstimatedTokens {
		summary.SavedTokens = summary.FullEstimatedTokens - summary.DirectEstimatedTokens
	}
	if summary.FullEstimatedTokens > 0 {
		pct := float64(summary.SavedTokens) * 100 / float64(summary.FullEstimatedTokens)
		summary.SavedPct = math.Round(pct*10) / 10
	}

	cats := make([]CategorySummary, 0, len(categoryCatalog))
	seenCat := make(map[string]bool, len(categoryCatalog))
	for _, cm := range categoryCatalog {
		seenCat[cm.Key] = true
		cats = append(cats, *catStats[cm.Key])
	}
	for k, cs := range catStats {
		if !seenCat[k] {
			cats = append(cats, *cs)
		}
	}

	return PolicySnapshot{
		Policy:     cloneToolPolicy(policy),
		Summary:    summary,
		Categories: cats,
		Tools:      items,
	}
}

// toolMetaCatalog 覆盖全部 111 个 Ani-Go MCP 工具的分类、default_direct 与中文同义词/触发词表
var toolMetaCatalog = map[string]staticToolMeta{
	// === subscription (13) ===
	"search_anime": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"搜索", "搜番", "找番", "动漫", "番剧", "新番", "mikan", "bangumi", "资源搜索"},
	},
	"list_subscriptions": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"订阅列表", "追番列表", "我的追番", "查看订阅", "番剧列表", "进度"},
	},
	"get_subscription": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"订阅详情", "番剧详情", "追番进度", "单部番剧", "订阅信息"},
	},
	"add_subscription": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"添加订阅", "新增订阅", "追番", "订阅番剧", "新加番", "字幕组"},
	},
	"update_subscription": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"修改订阅", "更新订阅", "编辑订阅", "更换字幕组", "过滤规则", "启停订阅", "暂停追番"},
	},
	"remove_subscription": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"删除订阅", "取消订阅", "退订", "软删除", "移除追番", "删番"},
	},
	"batch_add_subscriptions": {
		Category:      "subscription",
		Keywords:      []string{"批量订阅", "批量添加", "批量追番", "导入订阅", "多个番剧"},
	},
	"batch_delete_subscriptions": {
		Category:      "subscription",
		Keywords:      []string{"批量删除订阅", "批量退订", "批量取消", "清理订阅", "移入回收站"},
	},
	"batch_restore_subscriptions": {
		Category:      "subscription",
		Keywords:      []string{"批量恢复订阅", "还原订阅", "撤销删除", "回收站恢复", "恢复追番"},
	},
	"list_deleted_subscriptions": {
		Category:      "subscription",
		Keywords:      []string{"回收站", "已删除订阅", "软删列表", "历史删除", "查看回收站"},
	},
	"trigger_refresh": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"刷新", "全量刷新", "历史补全", "重新抓rss", "补番", "更新资源"},
	},
	"trigger_subscription_supplement": {
		Category:      "subscription",
		DefaultDirect: true,
		Keywords:      []string{"补全", "补集", "缺集补下", "历史补全", "单部补全", "手动刷新"},
	},
	"batch_archive_completed_subscriptions": {
		Category:      "subscription",
		Keywords:      []string{"归档", "完结归档", "批量归档", "停用已完结", "完结番剧", "收尾"},
	},

	// === schedule (8) ===
	"list_mikan_groups": {
		Category:      "schedule",
		DefaultDirect: true,
		Keywords:      []string{"字幕组", "蜜柑", "mikan", "发布组", "rss地址", "选组"},
	},
	"list_subgroups": {
		Category:      "schedule",
		DefaultDirect: true,
		Keywords:      []string{"字幕组列表", "已有字幕组", "发布组", "subgroup", "汉化组"},
	},
	"get_schedule": {
		Category:      "schedule",
		DefaultDirect: true,
		Keywords:      []string{"时间表", "番表", "放送表", "新番表", "今日更新", "周表", "yuc", "bangumi", "mikan"},
	},
	"preview_rss": {
		Category:      "schedule",
		Keywords:      []string{"预览rss", "测试rss", "订阅源", "rss解析", "链接测试", "源预览"},
	},
	"preview_organize": {
		Category:      "schedule",
		Keywords:      []string{"预览整理", "整理路径", "重命名预览", "刮削预览", "dry-run", "模拟整理"},
	},
	"merge_collections": {
		Category:      "schedule",
		Keywords:      []string{"系列归并", "合集归并", "tmdb合集", "多季合并", "系列合并", "collection"},
	},
	"resolve_subscription_collection": {
		Category:      "schedule",
		Keywords:      []string{"解析合集", "系列归属", "tmdb系列", "规范化名称", "多季识别"},
	},
	"heal_subscription_covers": {
		Category:      "schedule",
		Keywords:      []string{"修复封面", "封面缺失", "补封面", "海报修复", "图片破损", "cover"},
	},

	// === episode (7) ===
	"list_episodes": {
		Category:      "episode",
		DefaultDirect: true,
		Keywords:      []string{"剧集列表", "分集", "集数", "单集状态", "待审核", "停滞剧集", "卡住"},
	},
	"update_episode_status": {
		Category:      "episode",
		DefaultDirect: true,
		Keywords:      []string{"修改剧集状态", "标记已看", "手工状态", "跳过", "剧集标记", "状态修改"},
	},
	"retry_episode_organize": {
		Category:      "episode",
		Keywords:      []string{"重试整理", "重新整理", "刮削重试", "人工审核", "赋号", "剧场版确认", "入库失败"},
	},
	"batch_delete_episodes": {
		Category:      "episode",
		Keywords:      []string{"批量删除剧集", "删集", "清除剧集记录", "删除分集"},
	},
	"cleanup_stalled_episodes": {
		Category:      "episode",
		Keywords:      []string{"停滞清理", "卡住", "下不动", "超时剧集", "清理死链", "没速度", "死种"},
	},
	"verify_episode_files": {
		Category:      "episode",
		Keywords:      []string{"核验文件", "文件检查", "校验文件", "媒体库缺失", "文件损坏", "大小一致"},
	},
	"restore_episode_file": {
		Category:      "episode",
		Keywords:      []string{"恢复文件", "硬链接恢复", "重建硬链接", "补回媒体库", "文件丢失"},
	},

	// === download (15) ===
	"get_downloads": {
		Category:      "download",
		DefaultDirect: true,
		Keywords:      []string{"下载列表", "下载队列", "下载速度", "任务状态", "进度", "qb", "qbittorrent"},
	},
	"add_download": {
		Category:      "download",
		DefaultDirect: true,
		Keywords:      []string{"添加下载", "手动下载", "磁力", "magnet", "种子", "torrent"},
	},
	"pause_download": {
		Category:      "download",
		DefaultDirect: true,
		Keywords:      []string{"暂停下载", "暂停任务", "停止下载", "pause"},
	},
	"resume_download": {
		Category:      "download",
		DefaultDirect: true,
		Keywords:      []string{"恢复下载", "继续下载", "开始任务", "resume"},
	},
	"pause_all_downloads": {
		Category:      "download",
		Keywords:      []string{"全部暂停", "批量暂停", "停止所有下载", "暂停队列"},
	},
	"resume_all_downloads": {
		Category:      "download",
		Keywords:      []string{"全部恢复", "批量恢复", "全部继续下载", "恢复队列"},
	},
	"delete_download": {
		Category:      "download",
		Keywords:      []string{"删除下载", "删任务", "移除种子", "取消下载", "delete"},
	},
	"test_downloader": {
		Category:      "download",
		Keywords:      []string{"测试下载器", "下载器连通性", "连接测试", "延迟", "qb连接", "aria2", "transmission"},
	},
	"qb_health_check": {
		Category:      "download",
		Keywords:      []string{"qb健康", "qb诊断", "qbittorrent", "磁盘预警", "下载器状态", "速率", "种子统计"},
	},
	"qb_orphan_preview": {
		Category:      "download",
		Keywords:      []string{"孤儿种子", "预览孤儿", "清种预览", "无主种子", "残留种子", "orphan"},
	},
	"qb_orphan_cleanup": {
		Category:      "download",
		Keywords:      []string{"清理孤儿", "清种", "孤儿种子", "删除残留种子", "释放空间", "orphan"},
	},
	"get_seed_cleanup_config": {
		Category:      "download",
		Keywords:      []string{"清种配置", "做种清理", "自动清种", "旧种规则", "保种时间"},
	},
	"update_seed_cleanup_config": {
		Category:      "download",
		Keywords:      []string{"修改清种配置", "更新做种清理", "自动清种设置", "旧种阈值", "保种设置"},
	},
	"preview_seed_cleanup": {
		Category:      "download",
		Keywords:      []string{"预览清种", "清种候选", "旧种预览", "看完清种", "超期种子"},
	},
	"run_seed_cleanup": {
		Category:      "download",
		Keywords:      []string{"执行清种", "清理旧种", "自动清种", "删除旧种子", "腾空间", "清种"},
	},

	// === wash (9) ===
	"get_wash_config": {
		Category:      "wash",
		Keywords:      []string{"洗版配置", "画质升级", "自动洗版", "分辨率规则", "wash"},
	},
	"update_wash_config": {
		Category:      "wash",
		Keywords:      []string{"修改洗版配置", "画质升级设置", "自动洗版开关", "更新洗版策略"},
	},
	"score_wash_candidate": {
		Category:      "wash",
		Keywords:      []string{"洗版评分", "画质打分", "对比画质", "候选评分", "升级判定", "1080p", "4k", "hevc"},
	},
	"list_wash_audits": {
		Category:      "wash",
		Keywords:      []string{"洗版审计", "洗版队列", "洗版记录", "画质升级记录", "待清理洗版"},
	},
	"cleanup_wash_audit": {
		Category:      "wash",
		Keywords:      []string{"清理洗版", "删旧版", "删除旧画质", "洗版收尾", "旧文件清理"},
	},
	"cancel_wash_audit": {
		Category:      "wash",
		Keywords:      []string{"取消洗版", "保留旧文件", "放弃洗版清理", "撤回洗版"},
	},
	"get_subscription_wash": {
		Category:      "wash",
		Keywords:      []string{"订阅洗版", "单番洗版", "番剧画质策略", "洗版覆盖"},
	},
	"update_subscription_wash": {
		Category:      "wash",
		Keywords:      []string{"修改订阅洗版", "单番画质升级", "设置洗版覆盖"},
	},
	"reset_subscription_wash": {
		Category:      "wash",
		Keywords:      []string{"重置订阅洗版", "恢复默认洗版", "继承全局洗版"},
	},

	// === relay (7) ===
	"get_relay_config": {
		Category:      "relay",
		Keywords:      []string{"中转配置", "远程中转", "远端下载", "慢种中转", "relay"},
	},
	"update_relay_config": {
		Category:      "relay",
		Keywords:      []string{"修改中转配置", "更新远程中转", "慢种阈值", "relay设置"},
	},
	"test_relay": {
		Category:      "relay",
		Keywords:      []string{"测试中转", "中转连通性", "远端连接测试", "relay测试"},
	},
	"list_relay_tasks": {
		Category:      "relay",
		Keywords:      []string{"中转任务", "远程下载列表", "中转队列", "慢种任务", "relay任务"},
	},
	"trigger_relay_scan": {
		Category:      "relay",
		Keywords:      []string{"扫描慢种", "下不动", "卡住", "触发中转", "没速度", "慢种扫描"},
	},
	"cancel_relay_task": {
		Category:      "relay",
		Keywords:      []string{"取消中转", "停止中转任务", "中止远程下载"},
	},
	"retry_relay_task": {
		Category:      "relay",
		Keywords:      []string{"重试中转", "重跑中转任务", "恢复失败中转"},
	},

	// === mediasync (7) ===
	"bgm_token_status": {
		Category:      "mediasync",
		Keywords:      []string{"bangumi", "bgm", "令牌状态", "token状态", "授权过期", "登录态"},
	},
	"bgm_token_check": {
		Category:      "mediasync",
		Keywords:      []string{"bangumi", "bgm", "校验token", "检查授权", "令牌有效性", "过期检查"},
	},
	"get_mediasync_config": {
		Category:      "mediasync",
		Keywords:      []string{"媒体同步配置", "emby", "jellyfin", "plex", "双向同步", "mediasync"},
	},
	"update_mediasync_config": {
		Category:      "mediasync",
		Keywords:      []string{"修改媒体同步", "emby配置", "jellyfin配置", "plex配置", "双向同步设置"},
	},
	"test_mediasync_connection": {
		Category:      "mediasync",
		Keywords:      []string{"测试媒体服务器", "emby测试", "jellyfin连接", "plex连通性", "同步测试"},
	},
	"run_mediasync": {
		Category:      "mediasync",
		Keywords:      []string{"执行同步", "双向同步", "同步观看进度", "bangumi同步", "emby同步", "jellyfin同步"},
	},
	"list_mediasync_history": {
		Category:      "mediasync",
		Keywords:      []string{"同步历史", "同步日志", "mediasync记录", "观看同步记录"},
	},

	// === plugin_cloud115 (9) ===
	"list_plugins": {
		Category:      "plugin_cloud115",
		DefaultDirect: true,
		Keywords:      []string{"插件列表", "已安装插件", "扩展", "plugin", "插件状态"},
	},
	"toggle_plugin": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"启停插件", "开启插件", "关闭插件", "禁用插件", "plugin"},
	},
	"reload_plugins": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"重载插件", "刷新插件", "重新加载插件", "热重载扩展"},
	},
	"run_plugin_panel_action": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"插件操作", "面板动作", "执行插件", "插件按钮", "cloud115动作"},
	},
	"cloud115_list_tasks": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"115", "网盘", "离线下载", "115任务", "云盘", "cloud115"},
	},
	"cloud115_add_task": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"115", "网盘", "离线添加", "提交磁力", "云盘下载", "cloud115"},
	},
	"cloud115_get_strm_config": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"115", "网盘", "strm", "导链", "strm配置", "直链规则"},
	},
	"cloud115_update_strm_config": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"115", "网盘", "strm", "导链设置", "修改strm", "自动导出"},
	},
	"cloud115_export_strm": {
		Category:      "plugin_cloud115",
		Keywords:      []string{"115", "网盘", "strm", "导链", "导出strm", "生成strm", "挂载"},
	},

	// === notification (18) ===
	"list_notification_channels": {
		Category:      "notification",
		Keywords:      []string{"通知渠道", "推送渠道", "告警渠道", "webhook", "tg", "telegram", "bark", "邮件"},
	},
	"create_notification_channel": {
		Category:      "notification",
		Keywords:      []string{"新增通知渠道", "创建推送", "添加告警渠道", "webhook"},
	},
	"update_notification_channel": {
		Category:      "notification",
		Keywords:      []string{"修改通知渠道", "启停推送", "编辑告警渠道", "订阅事件"},
	},
	"delete_notification_channel": {
		Category:      "notification",
		Keywords:      []string{"删除通知渠道", "移除推送渠道", "删webhook"},
	},
	"test_notification_channel": {
		Category:      "notification",
		Keywords:      []string{"测试通知", "测试推送", "发测试消息", "验证渠道", "webhook测试"},
	},
	"get_notification_config": {
		Category:      "notification",
		Keywords:      []string{"通知配置", "冷却", "去重", "静默窗口", "故障通知", "告警冷却"},
	},
	"update_notification_config": {
		Category:      "notification",
		Keywords:      []string{"修改通知配置", "冷却时间", "去重窗口", "防刷屏", "告警频率"},
	},
	"list_notification_templates": {
		Category:      "notification",
		Keywords:      []string{"通知模板", "消息模板", "推送文案", "模板列表"},
	},
	"update_notification_template": {
		Category:      "notification",
		Keywords:      []string{"修改模板", "自定义推送文案", "编辑通知模板"},
	},
	"preview_notification_template": {
		Category:      "notification",
		Keywords:      []string{"预览模板", "模板渲染", "文案效果", "消息预览"},
	},
	"reset_notification_template": {
		Category:      "notification",
		Keywords:      []string{"重置模板", "恢复默认模板", "还原文案"},
	},
	"list_notification_logs": {
		Category:      "notification",
		Keywords:      []string{"通知日志", "推送记录", "发送历史", "投递失败", "报错"},
	},
	"get_notification_stats": {
		Category:      "notification",
		Keywords:      []string{"通知统计", "推送成功率", "投递分布", "告警统计"},
	},
	"clear_notification_logs": {
		Category:      "notification",
		Keywords:      []string{"清空通知日志", "清理推送记录", "删除历史通知"},
	},
	"list_notification_alerts": {
		Category:      "notification",
		Keywords:      []string{"告警", "站内告警", "未读告警", "报警列表", "故障提醒", "异常提示"},
	},
	"get_unread_alert_count": {
		Category:      "notification",
		Keywords:      []string{"未读告警", "告警数量", "红点", "报警数"},
	},
	"mark_alert_read": {
		Category:      "notification",
		Keywords:      []string{"已读告警", "忽略告警", "消除红点", "确认报警"},
	},
	"mark_all_alerts_read": {
		Category:      "notification",
		Keywords:      []string{"全部已读", "一键已读", "清空未读告警", "批量确认告警"},
	},

	// === ops (13) ===
	"get_custom_regex": {
		Category:      "ops",
		Keywords:      []string{"正则", "自定义正则", "标题规则", "解析规则", "regex"},
	},
	"reload_custom_regex": {
		Category:      "ops",
		Keywords:      []string{"重载正则", "刷新正则", "应用正则", "regex热重载"},
	},
	"test_custom_regex": {
		Category:      "ops",
		Keywords:      []string{"测试正则", "标题解析", "沙箱测试", "匹配测试", "regex"},
	},
	"get_system_logs": {
		Category:      "ops",
		Keywords:      []string{"日志", "报错", "错误", "异常", "故障", "排查", "运行日志", "log", "traceback"},
	},
	"get_cache_stats": {
		Category:      "ops",
		Keywords:      []string{"缓存", "命中率", "熔断", "上游健康", "缓存占用", "cache"},
	},
	"list_backups": {
		Category:      "ops",
		Keywords:      []string{"备份列表", "快照", "数据库备份", "backup", "查看备份"},
	},
	"create_backup": {
		Category:      "ops",
		Keywords:      []string{"备份", "创建备份", "手动快照", "导出数据库", "backup"},
	},
	"delete_backup": {
		Category:      "ops",
		Keywords:      []string{"删除备份", "清理快照", "移除备份文件", "backup"},
	},
	"restore_backup": {
		Category:      "ops",
		Keywords:      []string{"还原", "恢复备份", "回滚数据库", "快照恢复", "restore"},
	},
	"test_mirrors": {
		Category:      "ops",
		Keywords:      []string{"镜像", "测速", "镜像延迟", "mikan镜像", "bangumi镜像", "换源"},
	},
	"select_mirror": {
		Category:      "ops",
		Keywords:      []string{"镜像", "切换镜像", "修改域名", "换源", "mikan域名", "bangumi域名"},
	},
	"check_update": {
		Category:      "ops",
		Keywords:      []string{"检查更新", "新版本", "升级检查", "版本号", "update"},
	},
	"get_update_progress": {
		Category:      "ops",
		Keywords:      []string{"更新进度", "升级状态", "下载进度", "update"},
	},

	// === governance (5) ===
	"get_system_status": {
		Category:      "governance",
		DefaultDirect: true,
		Keywords:      []string{"系统状态", "内存", "运行状态", "版本", "下载器连通性", "status"},
	},
	"update_system_config": {
		Category:      "governance",
		Keywords:      []string{"系统配置", "修改参数", "轮询间隔", "超时设置", "白名单配置", "主题"},
	},
	"media_library_audit": {
		Category:      "governance",
		Keywords:      []string{"媒体库审计", "重复文件", "孤儿文件", "悬空记录", "磁盘占用", "空间分析", "audit"},
	},
	"media_library_cleanup": {
		Category:      "governance",
		Keywords:      []string{"清理媒体库", "删除孤儿文件", "腾空间", "重复清理", "无关联视频"},
	},
	"full_health_check": {
		Category:      "governance",
		DefaultDirect: true,
		Keywords:      []string{"健康巡检", "全量体检", "诊断", "排查", "报错", "系统体检", "health"},
	},
}
