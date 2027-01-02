package mcp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"gorm.io/gorm"
)

// AnimeOpsDeps 核心业务工具所需的依赖
type AnimeOpsDeps struct {
	Downloader        core.Downloader
	MultiSource       core.Source
	TriggerSupplement func(ctx context.Context, subID uint) error
	TriggerRefresh    func()
	DeleteMu          *sync.Mutex
}

// RegisterAnimeOpsTools 注册标准追番与下载业务工具
func (s *Server) RegisterAnimeOpsTools(deps AnimeOpsDeps) {
	// 1. search_anime
	s.RegisterTool(Tool{
		Name:        "search_anime",
		Description: "全网聚合搜索番剧资源，支持 Mikan / Bangumi 等源",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"keyword": {Type: "string", Description: "搜索关键词，例如番剧中文名或日文名"},
				"source":  {Type: "string", Description: "数据源名称（可选，如 mikan, bangumi, nyaa, acgrip, animetosho）"},
				"limit":   {Type: "integer", Description: "最大返回条数（默认 10，最大 50）"},
			},
			Required: []string{"keyword"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		kw, hasKW, err := parseStringArg(args, "keyword")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		kw = strings.TrimSpace(kw)
		if !hasKW || kw == "" {
			return ErrorResult("关键词不能为空"), nil
		}
		if utf8.RuneCountInString(kw) > 200 {
			return ErrorResult("关键词长度不能超过 200 个字符"), nil
		}
		sourceFilter, _, err := parseStringArg(args, "source")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		sourceFilter = strings.TrimSpace(sourceFilter)
		limit, _, err := parseBoundedIntArg(args, "limit", 10, 1, 50, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if deps.MultiSource == nil {
			return ErrorResult("聚合搜索源未配置"), nil
		}
		items, err := deps.MultiSource.SearchAnime(ctx, kw)
		if err != nil {
			return ErrorResult(fmt.Sprintf("搜索失败: %v", err)), nil
		}
		if sourceFilter != "" {
			items = filterItemsBySource(items, sourceFilter)
		}
		if len(items) == 0 {
			if sourceFilter != "" {
				return TextResult(fmt.Sprintf("未在数据源 %q 中找到关键词 %q 的相关番剧资源", sourceFilter, kw)), nil
			}
			return TextResult(fmt.Sprintf("未找到关键词 %q 的相关番剧资源", kw)), nil
		}
		displayCount := limit
		if len(items) < displayCount {
			displayCount = len(items)
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("共找到 %d 条关于 %q 的资源（展示前 %d 条）：\n\n", len(items), kw, displayCount))
		for i := 0; i < displayCount; i++ {
			item := items[i]
			sb.WriteString(fmt.Sprintf("%d. **%s**\n", i+1, item.Title))
			if item.SourceName != "" {
				sb.WriteString(fmt.Sprintf("   - 来源: %s\n", item.SourceName))
			}
			if item.GroupName != "" {
				sb.WriteString(fmt.Sprintf("   - 字幕组: %s\n", item.GroupName))
			}
			if item.Size > 0 {
				sb.WriteString(fmt.Sprintf("   - 大小: %.2f MB\n", float64(item.Size)/(1024*1024)))
			}
			if item.URL != "" {
				sb.WriteString(fmt.Sprintf("   - 链接: %s\n", item.URL))
			} else if item.MagnetURL != "" {
				sb.WriteString(fmt.Sprintf("   - 磁力: %s\n", item.MagnetURL))
			}
		}
		return TextResult(sb.String()), nil
	})

	// 2. list_subscriptions
	s.RegisterTool(Tool{
		Name:        "list_subscriptions",
		Description: "查询当前所有追番订阅状态、更新季度与集数进度",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"enabled_only": {Type: "boolean", Description: "是否仅列出已启用的订阅（默认为 false，列出全部）"},
				"limit":        {Type: "integer", Description: "每页返回数量（默认 50，最大 100）"},
				"offset":       {Type: "integer", Description: "分页偏移量（默认 0）"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		enabledOnly, err := parseBoolArg(args, "enabled_only", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 50, 1, 100, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, math.MaxInt32, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		query := database.DB.WithContext(ctx).Model(&database.Subscription{})
		if enabledOnly {
			query = query.Where("enabled = ? OR enabled IS NULL", true)
		}
		var total int64
		if err := query.Count(&total).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询订阅总数失败: %v", err)), nil
		}
		if total == 0 {
			return TextResult("当前没有任何追番订阅"), nil
		}
		var subs []database.Subscription
		if err := query.Order("id desc").Limit(limit).Offset(offset).Find(&subs).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
		}
		if len(subs) == 0 {
			return TextResult(fmt.Sprintf("当前共有 %d 部订阅，偏移量 %d 超出范围", total, offset)), nil
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("📋 当前订阅列表 (共 %d 部，本次展示 %d-%d)：\n\n", total, offset+1, offset+len(subs)))
		for _, sub := range subs {
			status := "🟢 追番中"
			if sub.Completed {
				status = "🏁 已完结"
			} else if sub.Enabled != nil && !*sub.Enabled {
				status = "⏸️ 已暂停"
			}
			sb.WriteString(fmt.Sprintf("• [ID: %d] **%s** (第 %d 季) - %s\n", sub.ID, sub.TitleCN, sub.Season, status))
			sb.WriteString(fmt.Sprintf("  进度: %d/%d 集", sub.CurrentEpisodes, sub.TotalEpisodes))
			if sub.SubgroupName != "" {
				sb.WriteString(fmt.Sprintf(" | 字幕组: %s", sub.SubgroupName))
			} else if sub.AllowedSubgroups != "" && sub.AllowedSubgroups != "[]" {
				sb.WriteString(fmt.Sprintf(" | 字幕组: %s", sub.AllowedSubgroups))
			}
			sb.WriteString("\n")
		}
		return TextResult(sb.String()), nil
	})

	// 3. add_subscription（扩展支持多字幕组与完整元数据字段）
	s.registerAddSubscriptionTool(deps)

	// 4. remove_subscription（强制 dry_run=true 默认预览 + confirm=true 实执行 + DeleteMu 锁保护）
	s.RegisterTool(Tool{
		Name:        "remove_subscription",
		Description: "取消订阅指定番剧（软删除，默认 dry_run=true 仅预览将软删的订阅及关联剧集数量；实删需 dry_run=false 且 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id": {Type: "integer", Description: "要取消订阅的番剧 ID", Minimum: floatPtr(1)},
				"dry_run":         {Type: "boolean", Description: "仅预览不修改（默认 true）", Default: true},
				"confirm":         {Type: "boolean", Description: "实执行二次确认（dry_run=false 时必须为 true，默认 false）", Default: false},
			},
			Required: []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		id, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult("请提供有效的正整数 subscription_id"), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "remove_subscription"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if dryRun {
			var sub database.Subscription
			if err := database.DB.WithContext(ctx).First(&sub, id).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的订阅", id)), nil
				}
				return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
			}
			var epCount int64
			if database.DB.WithContext(ctx).Migrator().HasTable(&database.Episode{}) {
				if err := database.DB.WithContext(ctx).Model(&database.Episode{}).Where("subscription_id = ?", id).Count(&epCount).Error; err != nil {
					return ErrorResult(fmt.Sprintf("统计关联剧集失败: %v", err)), nil
				}
			}
			return jsonResult(map[string]any{
				"dry_run":         true,
				"subscription_id": id,
				"title_cn":        sub.TitleCN,
				"season":          sub.Season,
				"episode_count":   epCount,
				"message":         "预演模式：未执行软删除。如需取消订阅，请传入 dry_run=false 且 confirm=true",
			})
		}

		if mu := s.resolveDeleteMu(deps.DeleteMu); mu != nil {
			mu.Lock()
			defer mu.Unlock()
		}

		var sub database.Subscription
		var epCount int64
		if err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.First(&sub, id).Error; err != nil {
				return err
			}
			if tx.Migrator().HasTable(&database.Episode{}) {
				res := tx.Where("subscription_id = ?", id).Delete(&database.Episode{})
				if res.Error != nil {
					return res.Error
				}
				epCount = res.RowsAffected
			}
			return tx.Delete(&sub).Error
		}); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的订阅", id)), nil
			}
			return ErrorResult(fmt.Sprintf("删除订阅失败: %v", err)), nil
		}
		return jsonResult(map[string]any{
			"dry_run":          false,
			"deleted":          true,
			"subscription_id":  id,
			"title_cn":         sub.TitleCN,
			"season":           sub.Season,
			"deleted_episodes": epCount,
		})
	})

	// 5. get_downloads
	s.RegisterTool(Tool{
		Name:        "get_downloads",
		Description: "实时查看下载器中的任务队列、下载速度与进度",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"status": {Type: "string", Description: "筛选状态: all(全部), downloading(下载中), completed(已完成)", Enum: []string{"all", "downloading", "completed"}},
				"limit":  {Type: "integer", Description: "最大返回条数（默认 20，最大 100）"},
				"offset": {Type: "integer", Description: "分页偏移量（默认 0）"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Downloader == nil {
			return ErrorResult("下载器未配置或未连接"), nil
		}
		statusFilter, _, err := parseStringArg(args, "status")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		statusFilter = strings.TrimSpace(statusFilter)
		if statusFilter == "" {
			statusFilter = "all"
		}
		switch statusFilter {
		case "all", "downloading", "completed":
		default:
			return ErrorResult(fmt.Sprintf("不支持的下载状态筛选值 %q，仅支持 all, downloading, completed", statusFilter)), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 20, 1, 100, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, math.MaxInt32, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		tasks, err := deps.Downloader.List(ctx)
		if err != nil {
			return ErrorResult(fmt.Sprintf("获取下载列表失败: %v", err)), nil
		}
		var filtered []core.DownloadTask
		for _, t := range tasks {
			if statusFilter == "downloading" && t.IsComplete() {
				continue
			}
			if statusFilter == "completed" && !t.IsComplete() {
				continue
			}
			filtered = append(filtered, t)
		}
		if len(filtered) == 0 {
			return TextResult(fmt.Sprintf("当前没有符合条件 (%s) 的下载任务", statusFilter)), nil
		}
		if offset >= len(filtered) {
			return TextResult(fmt.Sprintf("当前共有 %d 条符合条件 (%s) 的下载任务，偏移量 %d 超出范围", len(filtered), statusFilter, offset)), nil
		}
		end := offset + limit
		if end > len(filtered) {
			end = len(filtered)
		}
		page := filtered[offset:end]
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("📥 当前任务列表 (共 %d 条，本次展示 %d-%d)：\n\n", len(filtered), offset+1, end))
		for i, t := range page {
			speedStr := ""
			if t.SpeedDown > 0 {
				speedStr = fmt.Sprintf(" | 速度: %.1f KB/s", float64(t.SpeedDown)/1024)
			}
			sb.WriteString(fmt.Sprintf("%d. **%s**\n", offset+i+1, t.Name))
			sb.WriteString(fmt.Sprintf("   进度: %.1f%%%s | 状态: %s\n", t.Progress*100, speedStr, t.Status))
		}
		return TextResult(sb.String()), nil
	})

	// 6. trigger_refresh
	s.RegisterTool(Tool{
		Name:        "trigger_refresh",
		Description: "为已启用的订阅安排历史补全",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.TriggerRefresh == nil {
			return ErrorResult("刷新触发器未配置"), nil
		}
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("❌ [MCP] trigger_refresh 后台执行 panic: %v", r)
				}
			}()
			deps.TriggerRefresh()
		}()
		return TextResult("已提交已启用订阅的历史补全任务。"), nil
	})
}

func (s *Server) registerAddSubscriptionTool(deps AnimeOpsDeps) {
	s.RegisterTool(Tool{
		Name:        "add_subscription",
		Description: "新增一个番剧追番订阅，支持多字幕组（subgroups）与自动匹配规则",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"title":             {Type: "string", Description: "番剧中文标题"},
				"season":            {Type: "integer", Description: "季号（1-100）。省略时从标题提取，默认 1", Minimum: floatPtr(1), Maximum: floatPtr(100)},
				"rss_url":           {Type: "string", Description: "RSS 订阅链接（可选，仅支持 http/https）"},
				"subgroup":          {Type: "string", Description: "首选单个字幕组名称（向后兼容）"},
				"subgroups":         {Type: "array", Description: "多字幕组列表（1个写入 subgroup，多个写入 allowed_subgroups）", Items: &Property{Type: "string"}},
				"allowed_subgroups": {Type: "array", Description: "允许匹配的字幕组白名单", Items: &Property{Type: "string"}},
				"mikan_id":          {Type: "string", Description: "Mikan 番剧 ID"},
				"bangumi_id":        {Type: "string", Description: "Bangumi ID"},
				"metadata_id":       {Type: "string", Description: "元数据条目 ID"},
				"metadata_provider": {Type: "string", Description: "元数据提供方（如 TMDB / BGM.tv）"},
				"anime_type":        {Type: "string", Description: "类型（如 tv / movie）"},
				"total_episodes":    {Type: "integer", Description: "总集数（>=0）", Minimum: floatPtr(0)},
				"custom_path":       {Type: "string", Description: "自定义归档目录（可选）"},
				"cover_url":         {Type: "string", Description: "封面 URL（可选，仅支持 http/https）"},
				"excluded_keywords": {Type: "string", Description: "排除关键词（可选）"},
				"filter_json":       {Type: "string", Description: "过滤规则 JSON（可选，正则字段会校验可编译性）"},
			},
			Required: []string{"title"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		title, hasTitle, err := parseStringArg(args, "title")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		title = strings.TrimSpace(title)
		if !hasTitle || title == "" {
			return ErrorResult("番剧标题不能为空"), nil
		}
		if utf8.RuneCountInString(title) > 255 {
			return ErrorResult("番剧标题长度不能超过 255 个字符"), nil
		}
		season, hasSeason, err := parseBoundedIntArg(args, "season", 1, 1, 100, false)
		if err != nil {
			return ErrorResult("季号必须是 1~100 之间的整数"), nil
		}
		if !hasSeason {
			season = parser.CatalogSeason(title)
		}
		rssURL, _, err := parseStringArg(args, "rss_url")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rssURL, err = validateOptionalHTTPURL(rssURL)
		if err != nil {
			return ErrorResult("rss_url 格式无效，仅支持 http/https 协议的完整链接"), nil
		}
		coverURL, _, err := parseStringArg(args, "cover_url")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		coverURL, err = validateOptionalHTTPURL(coverURL)
		if err != nil {
			return ErrorResult("cover_url 格式无效，仅支持 http/https 协议的完整链接"), nil
		}
		subgroup, _, err := parseStringArg(args, "subgroup")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		subgroup = strings.TrimSpace(subgroup)
		if utf8.RuneCountInString(subgroup) > 128 {
			return ErrorResult("字幕组名称不能超过 128 个字符"), nil
		}
		subgroups, _, err := parseStringSliceArg(args, "subgroups", 32)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		allowed, _, err := parseStringSliceArg(args, "allowed_subgroups", 32)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		filterJSON, _, err := parseStringArg(args, "filter_json")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := validateFilterJSON(filterJSON); err != nil {
			return ErrorResult(err.Error()), nil
		}
		totalEps, _, err := parseBoundedIntArg(args, "total_episodes", 0, 0, 10000, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		mikanID, _, _ := parseStringArg(args, "mikan_id")
		bangumiID, _, _ := parseStringArg(args, "bangumi_id")
		metaID, _, _ := parseStringArg(args, "metadata_id")
		metaProvider, _, _ := parseStringArg(args, "metadata_provider")
		animeType, _, _ := parseStringArg(args, "anime_type")
		customPath, _, _ := parseStringArg(args, "custom_path")
		excludedKW, _, _ := parseStringArg(args, "excluded_keywords")

		preferred, allowedJSON := subscriptionGroups(subgroup, subgroups, allowed)
		enabled := true
		sub := database.Subscription{
			TitleCN:          title,
			Season:           season,
			RSSURL:           rssURL,
			SubgroupName:     preferred,
			AllowedSubgroups: allowedJSON,
			MikanID:          strings.TrimSpace(mikanID),
			BangumiID:        strings.TrimSpace(bangumiID),
			MetadataID:       strings.TrimSpace(metaID),
			MetadataProvider: strings.TrimSpace(metaProvider),
			AnimeType:        strings.TrimSpace(animeType),
			TotalEpisodes:    totalEps,
			CustomPath:       strings.TrimSpace(customPath),
			CoverURL:         coverURL,
			ExcludedKeywords: strings.TrimSpace(excludedKW),
			FilterJSON:       strings.TrimSpace(filterJSON),
			Enabled:          &enabled,
		}
		if err := database.CreateSubscription(database.DB.WithContext(ctx), &sub); err != nil {
			return ErrorResult(fmt.Sprintf("创建订阅失败: %v", err)), nil
		}
		if deps.TriggerSupplement != nil {
			subID := sub.ID
			go func() {
				defer func() {
					if r := recover(); r != nil {
						log.Printf("❌ [MCP] add_subscription TriggerSupplement panic: %v", r)
					}
				}()
				bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				_ = deps.TriggerSupplement(bgCtx, subID)
			}()
		}
		return TextResult(fmt.Sprintf("✅ 成功创建追番订阅: [ID: %d] %s (第 %d 季, subgroup=%q, allowed=%s)", sub.ID, sub.TitleCN, sub.Season, sub.SubgroupName, sub.AllowedSubgroups)), nil
	})
}

func filterItemsBySource(items []core.TorrentItem, sourceFilter string) []core.TorrentItem {
	normFilter := normalizeSourceName(sourceFilter)
	if normFilter == "" {
		return items
	}
	filtered := make([]core.TorrentItem, 0, len(items))
	for _, item := range items {
		normSource := normalizeSourceName(item.SourceName)
		if normSource != "" && (normSource == normFilter || strings.Contains(normSource, normFilter)) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func normalizeSourceName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}
