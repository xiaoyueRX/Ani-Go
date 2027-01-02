package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"gorm.io/gorm"
)

func (s *Server) registerScheduleAndPreviewTools(deps SubscriptionDeps) {
	// 1. list_mikan_groups
	s.RegisterTool(Tool{
		Name:        "list_mikan_groups",
		Description: "查询 Mikan 指定番剧的可用字幕组列表与 RSS 地址",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"mikan_id":   {Type: "string", Description: "Mikan 番剧 ID"},
				"bangumi_id": {Type: "string", Description: "兼容别名：Bangumi/Mikan 番剧 ID"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		mikanID, _, err := parseStringArg(args, "mikan_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		bangumiID, _, err := parseStringArg(args, "bangumi_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		targetID := strings.TrimSpace(mikanID)
		if targetID == "" {
			targetID = strings.TrimSpace(bangumiID)
		}
		if targetID == "" {
			return ErrorResult("mikan_id 或 bangumi_id 至少需要提供一个"), nil
		}
		if deps.FetchMikanSubgroups == nil {
			return ErrorResult("Mikan 字幕组查询服务未配置"), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		groups, err := deps.FetchMikanSubgroups(callCtx, targetID)
		if err != nil {
			return ErrorResult(fmt.Sprintf("获取字幕组列表失败: %v", err)), nil
		}
		return jsonResult(map[string]any{"id": targetID, "count": len(groups), "groups": groups})
	})

	// 2. list_subgroups
	s.RegisterTool(Tool{
		Name:        "list_subgroups",
		Description: "列出当前数据库剧集记录中出现过的所有字幕组名称",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		var groups []string
		if err := database.DB.WithContext(ctx).Model(&database.Episode{}).
			Where("group_name != ''").Distinct("group_name").Order("group_name ASC").Pluck("group_name", &groups).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询字幕组列表失败: %v", err)), nil
		}
		return jsonResult(map[string]any{"count": len(groups), "subgroups": groups})
	})

	// 3. get_schedule
	s.RegisterTool(Tool{
		Name:        "get_schedule",
		Description: "查询每日/季度新番时间表（支持 mikan / yuc / bangumi 数据源）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"source":  {Type: "string", Description: "数据源", Enum: []string{"mikan", "yuc", "bangumi"}, Default: "mikan"},
				"year":    {Type: "integer", Description: "年份（可选）", Minimum: floatPtr(2000), Maximum: floatPtr(2100)},
				"season":  {Type: "integer", Description: "季度 1-4（可选）", Minimum: floatPtr(1), Maximum: floatPtr(4)},
				"refresh": {Type: "boolean", Description: "是否强制刷新缓存（默认 false）", Default: false},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		src, _, err := parseStringArg(args, "source")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		src = strings.ToLower(strings.TrimSpace(src))
		if src == "" {
			src = "mikan"
		}
		switch src {
		case "mikan", "yuc", "bangumi":
		default:
			return ErrorResult("source 仅支持 mikan / yuc / bangumi"), nil
		}
		year, _, err := parseBoundedIntArg(args, "year", 0, 0, 2100, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		season, _, err := parseBoundedIntArg(args, "season", 0, 0, 4, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		refresh, err := parseBoolArg(args, "refresh", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if deps.FetchSchedule == nil {
			return ErrorResult("番表查询服务未配置"), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		data, err := deps.FetchSchedule(callCtx, src, year, season, refresh)
		if err != nil {
			return ErrorResult(fmt.Sprintf("获取新番时间表失败: %v", err)), nil
		}
		return jsonResult(data)
	})

	// 4. preview_rss
	s.RegisterTool(Tool{
		Name:        "preview_rss",
		Description: "预览公网 RSS 订阅源条目与解析结果（内置 SSRF 防护）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"url":   {Type: "string", Description: "公网 RSS URL（仅限 http/https）"},
				"limit": {Type: "integer", Description: "最多返回条数（1~100，默认 20）", Minimum: floatPtr(1), Maximum: floatPtr(100)},
			},
			Required: []string{"url"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		rssURL, hasURL, err := parseStringArg(args, "url")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rssURL = strings.TrimSpace(rssURL)
		if !hasURL || rssURL == "" {
			return ErrorResult("url 不能为空"), nil
		}
		if err := validatePublicRSSURL(rssURL); err != nil {
			return ErrorResult(err.Error()), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 20, 1, 100, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if deps.PreviewRSS == nil {
			return ErrorResult("RSS 预览服务未配置"), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		data, err := deps.PreviewRSS(callCtx, rssURL, limit)
		if err != nil {
			return ErrorResult(fmt.Sprintf("RSS 预览失败: %v", err)), nil
		}
		return jsonResult(data)
	})

	// 5. preview_organize
	s.RegisterTool(Tool{
		Name:        "preview_organize",
		Description: "Dry-Run 预览文件整理目标路径（纯模拟，不执行任何文件读写操作）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"file_path": {Type: "string", Description: "单个源文件路径"},
				"anime":     {Type: "object", Description: "core.Anime JSON 对象"},
				"episode":   {Type: "object", Description: "core.Episode JSON 对象"},
				"items":     {Type: "array", Description: "批量预览项数组（每项含 file_path/anime/episode）", Items: &Property{Type: "object"}},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Organizer == nil {
			return ErrorResult("整理器未配置"), nil
		}
		if rawItems, hasItems := args["items"]; hasItems && rawItems != nil {
			b, err := json.Marshal(rawItems)
			if err != nil {
				return ErrorResult("items 参数格式无效"), nil
			}
			var items []organizer.PreviewItem
			if err := json.Unmarshal(b, &items); err != nil {
				return ErrorResult(fmt.Sprintf("items 解析失败: %v", err)), nil
			}
			if len(items) > 100 {
				return ErrorResult("批量预览最多支持 100 条"), nil
			}
			res, err := deps.Organizer.PreviewBatch(ctx, items)
			if err != nil {
				return ErrorResult(fmt.Sprintf("批量预览失败: %v", err)), nil
			}
			return jsonResult(map[string]any{"count": len(res), "results": res})
		}
		filePath, _, err := parseStringArg(args, "file_path")
		if err != nil || strings.TrimSpace(filePath) == "" {
			return ErrorResult("需要提供 file_path 或 items"), nil
		}
		var anime core.Anime
		var ep core.Episode
		if raw, ok := args["anime"]; ok && raw != nil {
			if b, err := json.Marshal(raw); err != nil || json.Unmarshal(b, &anime) != nil {
				return ErrorResult("anime 参数格式无效"), nil
			}
		}
		if raw, ok := args["episode"]; ok && raw != nil {
			if b, err := json.Marshal(raw); err != nil || json.Unmarshal(b, &ep) != nil {
				return ErrorResult("episode 参数格式无效"), nil
			}
		}
		res, err := deps.Organizer.Preview(ctx, strings.TrimSpace(filePath), anime, ep)
		if err != nil {
			return ErrorResult(fmt.Sprintf("整理预览失败: %v", err)), nil
		}
		return jsonResult(res)
	})

	// 6. merge_collections
	s.RegisterTool(Tool{
		Name:        "merge_collections",
		Description: "TMDB 系列归并计划生成或执行（默认 apply=false 仅预览；写入需 apply=true 且 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_ids": {Type: "array", Description: "可选：限定处理的订阅 ID 列表", Items: &Property{Type: "integer", Minimum: floatPtr(1)}},
				"apply":            {Type: "boolean", Description: "是否实际写入数据库（默认 false）", Default: false},
				"overwrite":        {Type: "boolean", Description: "是否覆盖已有 series_id（默认 false）", Default: false},
				"confirm":          {Type: "boolean", Description: "apply=true 时必须显式传入 confirm=true", Default: false},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		subIDs, hasIDs, err := parseUintSliceArg(args, "subscription_ids", 200)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		apply, err := parseBoolArg(args, "apply", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		overwrite, err := parseBoolArg(args, "overwrite", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, !apply, "merge_collections"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		merger := metadata.NewCollectionMerger(database.DB.WithContext(ctx), deps.TMDBProvider)
		var summary metadata.CollectionMergeSummary
		if hasIDs && len(subIDs) > 0 {
			var subs []database.Subscription
			if err := database.DB.WithContext(ctx).Where("id IN ?", subIDs).Find(&subs).Error; err != nil {
				return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
			}
			summary, err = merger.GenerateMergePlans(ctx, subs, overwrite)
		} else {
			summary, err = merger.GenerateMergePlansFromDB(ctx, overwrite)
		}
		if err != nil {
			return ErrorResult(fmt.Sprintf("生成系列归并计划失败: %v", err)), nil
		}
		if apply && len(summary.Plans) > 0 {
			applied, err := merger.ApplyMergePlans(ctx, summary.Plans)
			if err != nil {
				return ErrorResult(fmt.Sprintf("执行系列归并失败: %v", err)), nil
			}
			summary.TotalApplied = applied
		}
		return jsonResult(map[string]any{"apply": apply, "overwrite": overwrite, "summary": summary})
	})

	// 7. resolve_subscription_collection
	s.RegisterTool(Tool{
		Name:        "resolve_subscription_collection",
		Description: "为单个订阅解析其 TMDB Collection 或规范化系列归属信息",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"subscription_id": {Type: "integer", Minimum: floatPtr(1)}},
			Required:   []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		id, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		var sub database.Subscription
		if err := database.DB.WithContext(ctx).First(&sub, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的订阅", id)), nil
			}
			return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
		}
		merger := metadata.NewCollectionMerger(database.DB.WithContext(ctx), deps.TMDBProvider)
		info, err := merger.ResolveSingleSubscription(ctx, &sub)
		if err != nil {
			return ErrorResult(fmt.Sprintf("解析系列归属失败: %v", err)), nil
		}
		return jsonResult(info)
	})

	// 8. heal_subscription_covers
	s.RegisterTool(Tool{
		Name:        "heal_subscription_covers",
		Description: "检测并修复缺失的订阅封面（默认 dry_run=true 仅统计待修复数量）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"dry_run":       {Type: "boolean", Description: "仅统计不执行修复（默认 true）", Default: true},
				"include_mikan": {Type: "boolean", Description: "是否尝试从 Mikan 回填封面（默认 true）", Default: true},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		includeMikan, err := parseBoolArg(args, "include_mikan", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if dryRun {
			if deps.CountCoversNeedingHeal != nil {
				count, err := deps.CountCoversNeedingHeal(ctx)
				if err != nil {
					return ErrorResult(fmt.Sprintf("统计待修复封面失败: %v", err)), nil
				}
				return jsonResult(map[string]any{"dry_run": true, "needing_heal_count": count})
			}
			if database.DB == nil {
				return ErrorResult("数据库未就绪且未配置封面统计回调"), nil
			}
			var count int64
			if err := database.DB.WithContext(ctx).Model(&database.Subscription{}).
				Where("TRIM(COALESCE(cover_url, '')) = ''").Count(&count).Error; err != nil {
				return ErrorResult(fmt.Sprintf("统计缺失封面失败: %v", err)), nil
			}
			return jsonResult(map[string]any{"dry_run": true, "needing_heal_count": count})
		}
		if deps.HealCovers == nil {
			return ErrorResult("封面修复服务未配置"), nil
		}
		res, err := deps.HealCovers(ctx, includeMikan)
		if err != nil {
			return ErrorResult(fmt.Sprintf("执行封面修复失败: %v", err)), nil
		}
		return jsonResult(map[string]any{"dry_run": false, "include_mikan": includeMikan, "result": res})
	})
}
