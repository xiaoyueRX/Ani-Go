package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"gorm.io/gorm"
)

// EpisodeDeps 模块 B（剧集 / 审核 / 整理重试 / 文件校验 / 恢复）依赖注入。
type EpisodeDeps struct {
	DeleteMu           *sync.Mutex
	Organizer          *organizer.TVOrganizer
	RetryOrganize      func(ctx context.Context, ep database.Episode, season *int, number *float32, confirmMovie bool) (any, error)
	// DeleteEpisodeFiles 在 delete_files=true 时负责按 hash 删种子并同步软删对应剧集记录（返回已删剧集数）。
	DeleteEpisodeFiles func(ctx context.Context, subID uint, episodes []database.Episode) (int, error)
	RestoreEpisodeFile func(ctx context.Context, sub database.Subscription, ep database.Episode, confirmUnmarkedVolume bool) (any, error)
}

func buildEpisodeView(ep database.Episode, stallTimeout time.Duration) map[string]any {
	canRetry := ep.CanRetryOrganization()
	hasBound := ep.HasBoundReviewFile()
	canAssign := ep.Status == "needs_review" && hasBound
	canConfirmMovie := ep.Status == "needs_review" && hasBound && ep.ReviewKind == "movie_feature"
	return map[string]any{
		"id":                 ep.ID,
		"subscription_id":    ep.SubscriptionID,
		"season":             ep.Season,
		"number":             ep.Number,
		"title":              ep.Title,
		"status":             ep.Status,
		"manual_status":      ep.ManualStatus,
		"review_reason":      ep.ReviewReason,
		"review_kind":        ep.ReviewKind,
		"movie_feature":      ep.MovieFeature,
		"group_name":         ep.GroupName,
		"resolution":         ep.Resolution,
		"file_size":          ep.FileSize,
		"torrent_hash":       ep.TorrentHash,
		"final_path":         ep.FinalPath,
		"is_stalled":         isEpisodeStalled(ep, stallTimeout),
		"can_retry_organize": canRetry,
		"can_assign_episode": canAssign,
		"can_confirm_movie":  canConfirmMovie,
	}
}

// RegisterEpisodeTools 注册模块 B 全部 7 个剧集与文件校验工具。
func (s *Server) RegisterEpisodeTools(deps EpisodeDeps) {
	s.registerListEpisodes()
	s.registerUpdateEpisodeStatus()
	s.registerRetryEpisodeOrganize(deps)
	s.registerBatchDeleteEpisodes(deps)
	s.registerCleanupStalledEpisodes()
	s.registerVerifyEpisodeFiles(deps)
	s.registerRestoreEpisodeFile(deps)
}

func (s *Server) registerListEpisodes() {
	s.RegisterTool(Tool{
		Name:        "list_episodes",
		Description: "分页查询指定订阅下的剧集列表，支持按状态、停滞、待审核筛选",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id":   {Type: "integer", Description: "订阅 ID", Minimum: floatPtr(1)},
				"status":            {Type: "string", Description: "按 status 精确筛选（如 pending/downloading/downloaded/organized/needs_review/failed）"},
				"stalled_only":      {Type: "boolean", Description: "仅返回超时停滞剧集（默认 false）", Default: false},
				"needs_review_only": {Type: "boolean", Description: "仅返回待人工审核剧集（默认 false）", Default: false},
				"limit":             {Type: "integer", Description: "每页数量（1~200，默认 50）", Minimum: floatPtr(1), Maximum: floatPtr(200)},
				"offset":            {Type: "integer", Description: "偏移量（默认 0）", Minimum: floatPtr(0)},
			},
			Required: []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		subID, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		var sub database.Subscription
		if err := database.DB.WithContext(ctx).First(&sub, subID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的订阅", subID)), nil
			}
			return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
		}
		statusFilter, _, err := parseStringArg(args, "status")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		statusFilter = strings.TrimSpace(statusFilter)
		stalledOnly, err := parseBoolArg(args, "stalled_only", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		needsReviewOnly, err := parseBoolArg(args, "needs_review_only", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 50, 1, 200, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, math.MaxInt32, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		q := database.DB.WithContext(ctx).Model(&database.Episode{}).Where("subscription_id = ?", subID)
		if statusFilter != "" {
			q = q.Where("status = ?", statusFilter)
		}
		if needsReviewOnly {
			q = q.Where("status = ?", "needs_review")
		}
		timeout := getStallTimeout(ctx, sub)
		if stalledOnly {
			cutoff := time.Now().Add(-timeout)
			q = q.Where(database.StalledEpisodePredicate).
				Where("(status = 'pending' AND created_at < ?) OR (status = 'downloading' AND download_started_at < ?)", cutoff, cutoff)
		}

		var total int64
		if err := q.Count(&total).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询剧集总数失败: %v", err)), nil
		}
		var eps []database.Episode
		if err := q.Order("season ASC, number ASC, id ASC").Limit(limit).Offset(offset).Find(&eps).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询剧集失败: %v", err)), nil
		}
		items := make([]map[string]any, 0, len(eps))
		for _, ep := range eps {
			items = append(items, buildEpisodeView(ep, timeout))
		}
		return jsonResult(map[string]any{
			"subscription_id": subID,
			"total":           total,
			"limit":           limit,
			"offset":          offset,
			"items":           items,
		})
	})
}

func (s *Server) registerUpdateEpisodeStatus() {
	s.RegisterTool(Tool{
		Name:        "update_episode_status",
		Description: "更新或清除剧集手工状态标记（仅写 manual_status，保留下载器原始状态）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"episode_id": {Type: "integer", Description: "剧集 ID", Minimum: floatPtr(1)},
				"status":     {Type: "string", Description: "手工状态（空字符串表示清除标记）", Enum: []string{"", "pending", "downloading", "completed", "failed"}},
			},
			Required: []string{"episode_id", "status"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		epID, err := parseRequiredPositiveUint(args, "episode_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		status, hasStatus, err := parseStringArg(args, "status")
		if err != nil || !hasStatus {
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			return ErrorResult("需要提供 status 参数"), nil
		}
		switch status {
		case "", "pending", "downloading", "completed", "failed":
		default:
			return ErrorResult(fmt.Sprintf("无效的状态值 %q", status)), nil
		}
		res := database.DB.WithContext(ctx).Model(&database.Episode{}).Where("id = ?", epID).UpdateColumn("manual_status", status)
		if res.Error != nil {
			return ErrorResult(fmt.Sprintf("更新剧集状态失败: %v", res.Error)), nil
		}
		if res.RowsAffected == 0 {
			return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的剧集", epID)), nil
		}
		return jsonResult(map[string]any{"episode_id": epID, "status": status, "manual_status": status})
	})
}

func (s *Server) registerRetryEpisodeOrganize(deps EpisodeDeps) {
	s.RegisterTool(Tool{
		Name:        "retry_episode_organize",
		Description: "重试剧集文件整理或执行人工审核确认（赋号与 confirm_movie 互斥）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"episode_id":    {Type: "integer", Description: "剧集 ID", Minimum: floatPtr(1)},
				"season":        {Type: "integer", Description: "人工指定季号（与 number 配合）", Minimum: floatPtr(0), Maximum: floatPtr(100)},
				"number":        {Type: "number", Description: "人工指定集号（与 confirm_movie 互斥）"},
				"confirm_movie": {Type: "boolean", Description: "确认为电影正片（与 season/number 互斥）", Default: false},
			},
			Required: []string{"episode_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		epID, err := parseRequiredPositiveUint(args, "episode_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		seasonVal, hasSeason, err := parseBoundedIntArg(args, "season", 0, 0, 100, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		numVal, hasNum, err := parseOptionalFloat32Arg(args, "number")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if hasNum && numVal <= 0 {
			return ErrorResult("参数 number 必须大于 0"), nil
		}
		confirmMovie, err := parseBoolArg(args, "confirm_movie", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if confirmMovie && (hasSeason || hasNum) {
			return ErrorResult("参数冲突：confirm_movie 与 season/number 赋号操作互斥"), nil
		}
		var ep database.Episode
		if err := database.DB.WithContext(ctx).First(&ep, epID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的剧集", epID)), nil
			}
			return ErrorResult(fmt.Sprintf("查询剧集失败: %v", err)), nil
		}
		if !ep.CanRetryOrganization() {
			return ErrorResult("该剧集当前不具备可重试整理的状态或绑定文件证据"), nil
		}
		if deps.RetryOrganize == nil {
			return ErrorResult("整理重试服务未配置"), nil
		}
		var seasonPtr *int
		var numPtr *float32
		if hasSeason {
			seasonPtr = &seasonVal
		}
		if hasNum {
			numPtr = &numVal
		}
		res, err := deps.RetryOrganize(ctx, ep, seasonPtr, numPtr, confirmMovie)
		if err != nil {
			return ErrorResult(fmt.Sprintf("重试整理失败: %v", err)), nil
		}
		return jsonResult(res)
	})
}

func (s *Server) registerBatchDeleteEpisodes(deps EpisodeDeps) {
	s.RegisterTool(Tool{
		Name:        "batch_delete_episodes",
		Description: "批量删除指定订阅下的剧集（整批归属校验防跨订阅误删；默认 dry_run=true，实删需 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id": {Type: "integer", Description: "所属订阅 ID", Minimum: floatPtr(1)},
				"ids":             {Type: "array", Description: "剧集 ID 列表（1~1000）", Items: &Property{Type: "integer", Minimum: floatPtr(1)}},
				"delete_files":    {Type: "boolean", Description: "是否同时删除关联磁盘文件（默认 false）", Default: false},
				"dry_run":         {Type: "boolean", Description: "仅预览不删除（默认 true）", Default: true},
				"confirm":         {Type: "boolean", Description: "实删二次确认（默认 false）", Default: false},
			},
			Required: []string{"subscription_id", "ids"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		subID, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		ids, hasIDs, err := parseUintSliceArg(args, "ids", 1000)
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
		if err := requireConfirm(args, dryRun, "batch_delete_episodes"); err != nil {
			return ErrorResult(err.Error()), nil
		}

		// 整批归属校验：任何 ID 不存在或归属其他订阅时整批拒绝
		var episodes []database.Episode
		if err := database.DB.WithContext(ctx).Where("id IN ?", ids).Find(&episodes).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询剧集失败: %v", err)), nil
		}
		if len(episodes) != len(ids) {
			return ErrorResult(fmt.Sprintf("归属校验失败：请求 %d 条剧集，仅找到 %d 条有效记录", len(ids), len(episodes))), nil
		}
		for _, ep := range episodes {
			if ep.SubscriptionID != subID {
				return ErrorResult(fmt.Sprintf("安全拦截：剧集 ID=%d 归属订阅 %d，而非 %d，整批拒绝删除", ep.ID, ep.SubscriptionID, subID)), nil
			}
		}

		if dryRun {
			return jsonResult(map[string]any{
				"dry_run":         true,
				"subscription_id": subID,
				"matched_count":   len(episodes),
				"delete_files":    deleteFiles,
				"ids":             ids,
			})
		}
		if deleteFiles && deps.DeleteEpisodeFiles == nil {
			return ErrorResult("安全拦截：当前未注入带做种/共享 hash 校验的文件删除回调，拒绝执行 delete_files=true"), nil
		}
		if deps.DeleteMu != nil {
			deps.DeleteMu.Lock()
			defer deps.DeleteMu.Unlock()
		}
		filesDeleted := 0
		if deleteFiles {
			filesDeleted, err = deps.DeleteEpisodeFiles(ctx, subID, episodes)
			if err != nil {
				return ErrorResult(fmt.Sprintf("删除剧集文件失败: %v", err)), nil
			}
		}
		if err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// delete_files=true 时回调已在 deleteOwnedFiles 内按 hash 软删 episodes，避免重复 DELETE SQL
			if !deleteFiles {
				if err := tx.Where("subscription_id = ? AND id IN ?", subID, ids).Delete(&database.Episode{}).Error; err != nil {
					return err
				}
			}
			_, err := database.SyncEpisodeProgress(tx, subID, false)
			return err
		}); err != nil {
			return ErrorResult(fmt.Sprintf("批量删除剧集失败: %v", err)), nil
		}
		deletedEpisodes := len(episodes)
		if deleteFiles {
			deletedEpisodes = filesDeleted
		}
		return jsonResult(map[string]any{
			"dry_run":          false,
			"subscription_id":  subID,
			"deleted_episodes": deletedEpisodes,
			"deleted_files":    filesDeleted,
		})
	})
}

func (s *Server) registerCleanupStalledEpisodes() {
	s.RegisterTool(Tool{
		Name:        "cleanup_stalled_episodes",
		Description: "安全清理订阅下超时停滞剧集记录（绝不删磁盘文件、绝不触碰已整理/已完成剧集；默认 dry_run=true，实执行需 confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id": {Type: "integer", Description: "订阅 ID", Minimum: floatPtr(1)},
				"mode":            {Type: "string", Description: "清理模式", Enum: []string{"all_stalled", "superseded_only", "mark_failed"}, Default: "all_stalled"},
				"dry_run":         {Type: "boolean", Description: "仅预览不修改（默认 true）", Default: true},
				"confirm":         {Type: "boolean", Description: "实执行二次确认（默认 false）", Default: false},
			},
			Required: []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		subID, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		mode, _, err := parseStringArg(args, "mode")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		mode = strings.TrimSpace(mode)
		if mode == "" {
			mode = "all_stalled"
		}
		switch mode {
		case "all_stalled", "superseded_only", "mark_failed":
		default:
			return ErrorResult("mode 仅支持 all_stalled / superseded_only / mark_failed"), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "cleanup_stalled_episodes"); err != nil {
			return ErrorResult(err.Error()), nil
		}

		var sub database.Subscription
		if err := database.DB.WithContext(ctx).First(&sub, subID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的订阅", subID)), nil
			}
			return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
		}
		var episodes []database.Episode
		if err := database.DB.WithContext(ctx).Where("subscription_id = ?", subID).
			Order("season ASC, number ASC, id ASC").Find(&episodes).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询剧集失败: %v", err)), nil
		}
		doneSet := make(map[string]bool)
		for _, e := range episodes {
			if e.Number > 0 && (e.Status == "organized" || e.Status == "completed") {
				doneSet[fmt.Sprintf("%d:%g", e.Season, e.Number)] = true
			}
		}
		timeout := getStallTimeout(ctx, sub)
		targetIDs := make([]uint, 0)
		items := make([]map[string]any, 0)
		for _, e := range episodes {
			if e.Status == "organized" || e.Status == "completed" {
				continue
			}
			if !isEpisodeStalled(e, timeout) {
				continue
			}
			superseded := e.Number > 0 && doneSet[fmt.Sprintf("%d:%g", e.Season, e.Number)]
			if mode == "superseded_only" && !superseded {
				continue
			}
			if mode == "mark_failed" && superseded {
				continue
			}
			targetIDs = append(targetIDs, e.ID)
			items = append(items, map[string]any{"id": e.ID, "season": e.Season, "number": e.Number, "status": e.Status, "superseded": superseded})
		}
		if !dryRun && len(targetIDs) > 0 {
			if mode == "mark_failed" {
				if err := database.DB.WithContext(ctx).Model(&database.Episode{}).
					Where("subscription_id = ? AND id IN ? AND status NOT IN ('organized','completed')", subID, targetIDs).
					UpdateColumn("manual_status", "failed").Error; err != nil {
					return ErrorResult(fmt.Sprintf("标记停滞剧集失败: %v", err)), nil
				}
			} else {
				if err := database.DB.WithContext(ctx).
					Where("subscription_id = ? AND id IN ? AND status NOT IN ('organized','completed')", subID, targetIDs).
					Delete(&database.Episode{}).Error; err != nil {
					return ErrorResult(fmt.Sprintf("清理停滞剧集失败: %v", err)), nil
				}
			}
		}
		return jsonResult(map[string]any{
			"dry_run":         dryRun,
			"mode":            mode,
			"subscription_id": subID,
			"affected_count":  len(targetIDs),
			"items":           items,
		})
	})
}

func (s *Server) registerVerifyEpisodeFiles(deps EpisodeDeps) {
	s.RegisterTool(Tool{
		Name:        "verify_episode_files",
		Description: "核验指定订阅下剧集在媒体库中的物理文件是否存在与大小一致",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id": {Type: "integer", Description: "订阅 ID", Minimum: floatPtr(1)},
				"ids":             {Type: "array", Description: "剧集 ID 列表（1~100）", Items: &Property{Type: "integer", Minimum: floatPtr(1)}},
			},
			Required: []string{"subscription_id", "ids"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		if deps.Organizer == nil {
			return ErrorResult("整理器未配置，无法核验媒体库文件"), nil
		}
		subID, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		ids, hasIDs, err := parseUintSliceArg(args, "ids", 100)
		if err != nil || !hasIDs || len(ids) == 0 {
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			return ErrorResult("参数 ids 必须是非空正整数数组"), nil
		}
		var sub database.Subscription
		if err := database.DB.WithContext(ctx).First(&sub, subID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的订阅", subID)), nil
			}
			return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
		}
		var episodes []database.Episode
		if err := database.DB.WithContext(ctx).Where("subscription_id = ? AND id IN ?", subID, ids).Find(&episodes).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询剧集失败: %v", err)), nil
		}
		checks, guarded, err := deps.Organizer.VerifyLibraryFiles(ctx, sub.AnimeType, episodes)
		if err != nil {
			return ErrorResult(fmt.Sprintf("核验文件失败: %v", err)), nil
		}
		return jsonResult(map[string]any{"subscription_id": subID, "volume_guarded": guarded, "results": checks})
	})
}

func (s *Server) registerRestoreEpisodeFile(deps EpisodeDeps) {
	s.RegisterTool(Tool{
		Name:        "restore_episode_file",
		Description: "从已完成的下载器源文件硬链接恢复缺失的媒体库剧集文件",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id":         {Type: "integer", Description: "订阅 ID", Minimum: floatPtr(1)},
				"episode_id":              {Type: "integer", Description: "剧集 ID", Minimum: floatPtr(1)},
				"confirm_unmarked_volume": {Type: "boolean", Description: "未配置卷标保护时显式确认（默认 false）", Default: false},
			},
			Required: []string{"subscription_id", "episode_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		subID, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		epID, err := parseRequiredPositiveUint(args, "episode_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		confirmUnmarked, err := parseBoolArg(args, "confirm_unmarked_volume", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		var sub database.Subscription
		if err := database.DB.WithContext(ctx).First(&sub, subID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("未找到 ID 为 %d 的订阅", subID)), nil
			}
			return ErrorResult(fmt.Sprintf("查询订阅失败: %v", err)), nil
		}
		var ep database.Episode
		if err := database.DB.WithContext(ctx).Where("id = ? AND subscription_id = ?", epID, subID).First(&ep).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(fmt.Sprintf("订阅 %d 下未找到剧集 %d", subID, epID)), nil
			}
			return ErrorResult(fmt.Sprintf("查询剧集失败: %v", err)), nil
		}
		if deps.RestoreEpisodeFile == nil {
			return ErrorResult("剧集文件恢复服务未配置"), nil
		}
		res, err := deps.RestoreEpisodeFile(ctx, sub, ep, confirmUnmarked)
		if err != nil {
			return ErrorResult(fmt.Sprintf("恢复剧集文件失败: %v", err)), nil
		}
		return jsonResult(res)
	})
}
