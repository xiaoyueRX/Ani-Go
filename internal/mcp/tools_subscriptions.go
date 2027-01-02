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

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
	"gorm.io/gorm"
)

// SubscriptionDeps 模块 A（订阅 / 多字幕组 / 番表 / 预览 / 归并 / 封面）依赖注入。
// 严禁反向 import internal/api；强耦合能力统一通过回调或底层包实例注入。
type SubscriptionDeps struct {
	TriggerSupplement       func(ctx context.Context, subID uint) error
	DeleteMu                *sync.Mutex
	// DeleteSubscriptionFiles 在 delete_files=true 时负责按 hash 删种子并同步软删关联剧集记录（返回已删剧集数）。
	DeleteSubscriptionFiles func(ctx context.Context, subIDs []uint) (int, error)
	FetchMikanSubgroups     func(ctx context.Context, id string) ([]source.SubgroupInfo, error)
	FetchSchedule           func(ctx context.Context, src string, year, season int, refresh bool) (any, error)
	PreviewRSS              func(ctx context.Context, rssURL string, limit int) (any, error)
	Organizer               *organizer.TVOrganizer
	TMDBProvider            *metadata.TMDBProvider
	CountCoversNeedingHeal  func(ctx context.Context) (int, error)
	HealCovers              func(ctx context.Context, includeMikan bool) (any, error)
}

// RegisterSubscriptionTools 注册模块 A 新增的 15 个工具（加扩展后的 add_subscription 共 16 个）。
func (s *Server) RegisterSubscriptionTools(deps SubscriptionDeps) {
	s.registerBatchAddSubscriptions(deps)
	s.registerGetSubscription()
	s.registerUpdateSubscription()
	s.registerTriggerSubscriptionSupplement(deps)
	s.registerBatchDeleteSubscriptions(deps)
	s.registerBatchRestoreSubscriptions()
	s.registerListDeletedSubscriptions()
	s.registerScheduleAndPreviewTools(deps)
}

func (s *Server) registerBatchAddSubscriptions(deps SubscriptionDeps) {
	s.RegisterTool(Tool{
		Name:        "batch_add_subscriptions",
		Description: "批量新增追番订阅（上限 20 条，支持每条配置多字幕组 subgroups）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"items": {
					Type:        "array",
					Description: "待创建订阅数组（1~20 条）",
					Items: &Property{
						Type: "object",
						Properties: map[string]Property{
							"title_cn":          {Type: "string", Description: "番剧中文标题"},
							"season":            {Type: "integer", Description: "季号（1-100）"},
							"mikan_id":          {Type: "string"},
							"bangumi_id":        {Type: "string"},
							"metadata_id":       {Type: "string"},
							"metadata_provider": {Type: "string"},
							"cover_url":         {Type: "string"},
							"subgroups":         {Type: "array", Items: &Property{Type: "string"}},
							"total_episodes":    {Type: "integer"},
							"is_finished":       {Type: "boolean"},
						},
						Required: []string{"title_cn"},
					},
				},
			},
			Required: []string{"items"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		rawItems, ok := args["items"].([]interface{})
		if !ok || len(rawItems) == 0 {
			return ErrorResult("参数 items 必须是非空数组"), nil
		}
		if len(rawItems) > 20 {
			return ErrorResult("单次批量订阅最多支持 20 条"), nil
		}

		type itemResult struct {
			Index            int    `json:"index"`
			TitleCN          string `json:"title_cn"`
			Success          bool   `json:"success"`
			SubscriptionID   uint   `json:"subscription_id,omitempty"`
			SubgroupName     string `json:"subgroup_name,omitempty"`
			AllowedSubgroups string `json:"allowed_subgroups,omitempty"`
			Error            string `json:"error,omitempty"`
		}
		results := make([]itemResult, 0, len(rawItems))
		successCount := 0

		for idx, raw := range rawItems {
			obj, ok := raw.(map[string]interface{})
			if !ok {
				results = append(results, itemResult{Index: idx, Error: "条目必须是对象"})
				continue
			}
			title, _, err := parseStringArg(obj, "title_cn")
			if err != nil {
				results = append(results, itemResult{Index: idx, Error: err.Error()})
				continue
			}
			title = strings.TrimSpace(title)
			if title == "" {
				results = append(results, itemResult{Index: idx, Error: "title_cn 不能为空"})
				continue
			}
			season, hasSeason, err := parseBoundedIntArg(obj, "season", 1, 1, 100, false)
			if err != nil {
				results = append(results, itemResult{Index: idx, TitleCN: title, Error: err.Error()})
				continue
			}
			if !hasSeason {
				season = parser.CatalogSeason(title)
			}
			coverURL, _, _ := parseStringArg(obj, "cover_url")
			coverURL, err = validateOptionalHTTPURL(coverURL)
			if err != nil {
				results = append(results, itemResult{Index: idx, TitleCN: title, Error: "cover_url 无效"})
				continue
			}
			subgroups, _, err := parseStringSliceArg(obj, "subgroups", 32)
			if err != nil {
				results = append(results, itemResult{Index: idx, TitleCN: title, Error: err.Error()})
				continue
			}
			totalEps, _, err := parseBoundedIntArg(obj, "total_episodes", 0, 0, 10000, false)
			if err != nil {
				results = append(results, itemResult{Index: idx, TitleCN: title, Error: err.Error()})
				continue
			}
			isFinished, err := parseBoolArg(obj, "is_finished", false)
			if err != nil {
				results = append(results, itemResult{Index: idx, TitleCN: title, Error: err.Error()})
				continue
			}
			mikanID, _, _ := parseStringArg(obj, "mikan_id")
			bangumiID, _, _ := parseStringArg(obj, "bangumi_id")
			metaID, _, _ := parseStringArg(obj, "metadata_id")
			metaProvider, _, _ := parseStringArg(obj, "metadata_provider")

			preferred, allowedJSON := subscriptionGroups("", subgroups, nil)
			enabled := true
			sub := database.Subscription{
				TitleCN:          title,
				Season:           season,
				MikanID:          strings.TrimSpace(mikanID),
				BangumiID:        strings.TrimSpace(bangumiID),
				MetadataID:       strings.TrimSpace(metaID),
				MetadataProvider: strings.TrimSpace(metaProvider),
				CoverURL:         coverURL,
				SubgroupName:     preferred,
				AllowedSubgroups: allowedJSON,
				TotalEpisodes:    totalEps,
				Completed:        isFinished,
				Enabled:          &enabled,
			}
			if err := database.CreateSubscription(database.DB.WithContext(ctx), &sub); err != nil {
				results = append(results, itemResult{Index: idx, TitleCN: title, Error: err.Error()})
				continue
			}
			successCount++
			results = append(results, itemResult{
				Index: idx, TitleCN: title, Success: true, SubscriptionID: sub.ID,
				SubgroupName: sub.SubgroupName, AllowedSubgroups: sub.AllowedSubgroups,
			})
			if deps.TriggerSupplement != nil && !isFinished {
				subID := sub.ID
				go func() {
					defer func() {
						if r := recover(); r != nil {
							log.Printf("❌ [MCP] batch_add_subscriptions TriggerSupplement panic: %v", r)
						}
					}()
					bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
					defer cancel()
					_ = deps.TriggerSupplement(bgCtx, subID)
				}()
			}
		}

		return jsonResult(map[string]any{
			"total":   len(rawItems),
			"success": successCount,
			"failed":  len(rawItems) - successCount,
			"results": results,
		})
	})
}

func (s *Server) registerGetSubscription() {
	s.RegisterTool(Tool{
		Name:        "get_subscription",
		Description: "查看订阅详情、进度统计、停滞计数及关联剧集列表",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id":  {Type: "integer", Description: "订阅 ID", Minimum: floatPtr(1)},
				"include_episodes": {Type: "boolean", Description: "是否包含剧集明细（默认 true）", Default: true},
			},
			Required: []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		id, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		includeEps, err := parseBoolArg(args, "include_episodes", true)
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
		finishedMap, _ := database.FinishedEpisodeCounts(database.DB.WithContext(ctx), []uint{sub.ID})
		timeout := getStallTimeout(ctx, sub)
		stalledMap := batchStalledCounts(ctx, []uint{sub.ID}, timeout)

		resp := map[string]any{
			"subscription":      sub,
			"finished_episodes": finishedMap[sub.ID],
			"stalled_count":     stalledMap[sub.ID],
		}
		if includeEps {
			var eps []database.Episode
			if err := database.DB.WithContext(ctx).Where("subscription_id = ?", sub.ID).
				Order("season ASC, number ASC, id ASC").Limit(200).Find(&eps).Error; err == nil {
				views := make([]map[string]any, 0, len(eps))
				for _, ep := range eps {
					views = append(views, buildEpisodeView(ep, timeout))
				}
				resp["episodes"] = views
			}
		}
		return jsonResult(resp)
	})
}

func (s *Server) registerUpdateSubscription() {
	s.RegisterTool(Tool{
		Name:        "update_subscription",
		Description: "更新订阅元数据、字幕组（支持多选 subgroups）、启用状态与过滤规则",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id":     {Type: "integer", Description: "订阅 ID", Minimum: floatPtr(1)},
				"title_cn":            {Type: "string"},
				"title_en":            {Type: "string"},
				"title_jp":            {Type: "string"},
				"year":                {Type: "integer"},
				"season":              {Type: "integer", Minimum: floatPtr(1), Maximum: floatPtr(100)},
				"bangumi_id":          {Type: "string"},
				"mikan_id":            {Type: "string"},
				"subgroup":            {Type: "string"},
				"subgroups":           {Type: "array", Items: &Property{Type: "string"}},
				"allowed_subgroups":   {Type: "array", Items: &Property{Type: "string"}},
				"metadata_id":         {Type: "string"},
				"metadata_provider":   {Type: "string"},
				"cover_url":           {Type: "string"},
				"description":         {Type: "string"},
				"anime_type":          {Type: "string"},
				"total_episodes":      {Type: "integer", Minimum: floatPtr(0)},
				"enabled":             {Type: "boolean"},
				"completed":           {Type: "boolean"},
				"filter_json":         {Type: "string"},
				"rss_url":             {Type: "string"},
				"custom_path":         {Type: "string"},
				"excluded_keywords":   {Type: "string"},
				"skip_bulk_update":    {Type: "boolean"},
				"stall_timeout_hours": {Type: "integer", Minimum: floatPtr(0)},
				"wash_policy_json":    {Type: "string"},
			},
			Required: []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		id, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		changes := make(map[string]interface{})
		stringFields := []string{
			"title_cn", "title_en", "title_jp", "bangumi_id", "mikan_id",
			"metadata_id", "metadata_provider", "description", "anime_type",
			"custom_path", "excluded_keywords", "wash_policy_json",
		}
		for _, k := range stringFields {
			if val, exists, err := parseStringArg(args, k); err != nil {
				return ErrorResult(err.Error()), nil
			} else if exists {
				if k == "title_cn" && strings.TrimSpace(val) == "" {
					return ErrorResult("title_cn 不能为空"), nil
				}
				if k == "wash_policy_json" {
					if err := validateFilterJSON(val); err != nil {
						return ErrorResult(err.Error()), nil
					}
				}
				changes[k] = strings.TrimSpace(val)
			}
		}
		for _, urlKey := range []string{"rss_url", "cover_url"} {
			if val, exists, err := parseStringArg(args, urlKey); err != nil {
				return ErrorResult(err.Error()), nil
			} else if exists {
				clean, err := validateOptionalHTTPURL(val)
				if err != nil {
					return ErrorResult(fmt.Sprintf("%s 格式无效，仅支持 http/https", urlKey)), nil
				}
				changes[urlKey] = clean
			}
		}
		if val, exists, err := parseStringArg(args, "filter_json"); err != nil {
			return ErrorResult(err.Error()), nil
		} else if exists {
			if err := validateFilterJSON(val); err != nil {
				return ErrorResult(err.Error()), nil
			}
			changes["filter_json"] = strings.TrimSpace(val)
		}
		for _, intSpec := range []struct {
			key      string
			min, max int
		}{
			{"year", 0, 2100}, {"season", 1, 100},
			{"total_episodes", 0, 10000}, {"stall_timeout_hours", 0, 8760},
		} {
			if v, exists, err := parseBoundedIntArg(args, intSpec.key, 0, intSpec.min, intSpec.max, false); err != nil {
				return ErrorResult(err.Error()), nil
			} else if exists {
				changes[intSpec.key] = v
			}
		}
		for _, boolKey := range []string{"enabled", "completed", "skip_bulk_update"} {
			if raw, exists := args[boolKey]; exists && raw != nil {
				v, err := parseBoolArg(args, boolKey, false)
				if err != nil {
					return ErrorResult(err.Error()), nil
				}
				changes[boolKey] = v
			}
		}
		preferred, hasSubgroup, err := parseStringArg(args, "subgroup")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if utf8.RuneCountInString(strings.TrimSpace(preferred)) > 128 {
			return ErrorResult("字幕组名称不能超过 128 个字符"), nil
		}
		groups, hasGroups, err := parseStringSliceArg(args, "subgroups", 32)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		allowed, hasAllowed, err := parseStringSliceArg(args, "allowed_subgroups", 32)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if hasSubgroup || hasGroups || hasAllowed {
			pref, allowedJSON := subscriptionGroups(strings.TrimSpace(preferred), groups, allowed)
			changes["subgroup_name"] = pref
			changes["allowed_subgroups"] = allowedJSON
		}
		if len(changes) == 0 {
			return ErrorResult("未提供任何需要更新的字段"), nil
		}
		updated, err := database.UpdateSubscription(database.DB.WithContext(ctx), id, changes)
		if err != nil {
			return ErrorResult(fmt.Sprintf("更新订阅失败: %v", err)), nil
		}
		return jsonResult(updated)
	})
}

func (s *Server) registerTriggerSubscriptionSupplement(deps SubscriptionDeps) {
	s.RegisterTool(Tool{
		Name:        "trigger_subscription_supplement",
		Description: "手动触发指定已启用订阅的单部历史补全任务",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"subscription_id": {Type: "integer", Minimum: floatPtr(1)}},
			Required:   []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		if deps.TriggerSupplement == nil {
			return ErrorResult("单部补全触发器未配置"), nil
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
		if sub.Enabled != nil && !*sub.Enabled {
			return ErrorResult(fmt.Sprintf("订阅 [ID: %d] %s 当前已停用，请先启用后再触发补全", sub.ID, sub.TitleCN)), nil
		}
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("❌ [MCP] trigger_subscription_supplement panic: %v", r)
				}
			}()
			bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			if err := deps.TriggerSupplement(bgCtx, sub.ID); err != nil {
				log.Printf("⚠️ [MCP] 订阅 %d 补全失败: %v", sub.ID, err)
			}
		}()
		return TextResult(fmt.Sprintf("已异步触发订阅 [ID: %d] %s 的历史补全任务（超时 5m）", sub.ID, sub.TitleCN)), nil
	})
}

func (s *Server) registerBatchDeleteSubscriptions(deps SubscriptionDeps) {
	s.RegisterTool(Tool{
		Name:        "batch_delete_subscriptions",
		Description: "批量删除订阅（默认 dry_run=true 仅预览；实删需 dry_run=false 且 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"ids":          {Type: "array", Description: "订阅 ID 列表（1~100）", Items: &Property{Type: "integer", Minimum: floatPtr(1)}},
				"delete_files": {Type: "boolean", Description: "是否同步删除关联磁盘文件（默认 false）", Default: false},
				"dry_run":      {Type: "boolean", Description: "仅预览不执行删除（默认 true）", Default: true},
				"confirm":      {Type: "boolean", Description: "实删二次确认开关（默认 false）", Default: false},
			},
			Required: []string{"ids"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		ids, hasIDs, err := parseUintSliceArg(args, "ids", 100)
		if err != nil || !hasIDs || len(ids) == 0 {
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			return ErrorResult("参数 ids 必须是非空正整数数组"), nil
		}
		deleteFiles, err := parseBoolArg(args, "delete_files", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "batch_delete_subscriptions"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		var subs []database.Subscription
		if err := database.DB.WithContext(ctx).Where("id IN ?", ids).Find(&subs).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
		}
		var epCount int64
		database.DB.WithContext(ctx).Model(&database.Episode{}).Where("subscription_id IN ?", ids).Count(&epCount)
		if dryRun {
			return jsonResult(map[string]any{
				"dry_run": true, "matched_count": len(subs),
				"episode_count": epCount, "delete_files": deleteFiles,
				"subscriptions": subs,
			})
		}
		if deleteFiles && deps.DeleteSubscriptionFiles == nil {
			return ErrorResult("安全拦截：当前未注入带做种/归属校验的文件删除回调，拒绝执行 delete_files=true"), nil
		}
		if deps.DeleteMu != nil {
			deps.DeleteMu.Lock()
			defer deps.DeleteMu.Unlock()
		}
		filesDeleted := 0
		episodesDeletedByCallback := false
		if deleteFiles && len(subs) > 0 {
			subIDs := make([]uint, 0, len(subs))
			for _, sub := range subs {
				subIDs = append(subIDs, sub.ID)
			}
			filesDeleted, err = deps.DeleteSubscriptionFiles(ctx, subIDs)
			if err != nil {
				return ErrorResult(fmt.Sprintf("删除关联文件失败: %v", err)), nil
			}
			episodesDeletedByCallback = true
		}
		if err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// 回调已在 deleteOwnedFiles 内按 hash 逐批软删关联 episodes，避免重复 DELETE SQL
			if !episodesDeletedByCallback {
				if err := tx.Where("subscription_id IN ?", ids).Delete(&database.Episode{}).Error; err != nil {
					return err
				}
			}
			return tx.Where("id IN ?", ids).Delete(&database.Subscription{}).Error
		}); err != nil {
			return ErrorResult(fmt.Sprintf("批量删除订阅失败: %v", err)), nil
		}
		deletedEpisodes := epCount
		if episodesDeletedByCallback {
			deletedEpisodes = int64(filesDeleted)
		}
		return jsonResult(map[string]any{
			"dry_run": false, "deleted_subscriptions": len(subs),
			"deleted_episodes": deletedEpisodes, "deleted_files": filesDeleted,
		})
	})
}

func (s *Server) registerBatchRestoreSubscriptions() {
	s.RegisterTool(Tool{
		Name:        "batch_restore_subscriptions",
		Description: "批量恢复回收站中的软删除订阅及其关联剧集记录",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"ids": {Type: "array", Description: "订阅 ID 列表（1~100）", Items: &Property{Type: "integer", Minimum: floatPtr(1)}}},
			Required:   []string{"ids"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		ids, hasIDs, err := parseUintSliceArg(args, "ids", 100)
		if err != nil || !hasIDs || len(ids) == 0 {
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			return ErrorResult("参数 ids 必须是非空正整数数组"), nil
		}
		var restoredSubs, restoredEps int64
		if err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			r1 := tx.Unscoped().Model(&database.Subscription{}).Where("id IN ? AND deleted_at IS NOT NULL", ids).Update("deleted_at", nil)
			if r1.Error != nil {
				return r1.Error
			}
			restoredSubs = r1.RowsAffected
			r2 := tx.Unscoped().Model(&database.Episode{}).Where("subscription_id IN ? AND deleted_at IS NOT NULL", ids).Update("deleted_at", nil)
			if r2.Error != nil {
				return r2.Error
			}
			restoredEps = r2.RowsAffected
			return nil
		}); err != nil {
			return ErrorResult(fmt.Sprintf("批量恢复订阅失败: %v", err)), nil
		}
		return jsonResult(map[string]any{"restored_subscriptions": restoredSubs, "restored_episodes": restoredEps})
	})
}

func (s *Server) registerListDeletedSubscriptions() {
	s.RegisterTool(Tool{
		Name:        "list_deleted_subscriptions",
		Description: "分页查看回收站中已被软删除的订阅",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"limit":  {Type: "integer", Description: "每页数量（1~100，默认 50）", Minimum: floatPtr(1), Maximum: floatPtr(100)},
				"offset": {Type: "integer", Description: "偏移量（默认 0）", Minimum: floatPtr(0)},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 50, 1, 100, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, math.MaxInt32, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		var total int64
		q := database.DB.WithContext(ctx).Unscoped().Model(&database.Subscription{}).Where("deleted_at IS NOT NULL")
		if err := q.Count(&total).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询回收站失败: %v", err)), nil
		}
		var subs []database.Subscription
		if err := q.Order("deleted_at DESC").Limit(limit).Offset(offset).Find(&subs).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询回收站失败: %v", err)), nil
		}
		return jsonResult(map[string]any{"total": total, "limit": limit, "offset": offset, "items": subs})
	})
}
