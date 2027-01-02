package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
	"gorm.io/gorm"
)

// WashDeps 模块 D1（自动洗版 AutoWash）依赖注入。
type WashDeps struct {
	Downloader core.Downloader
	DeleteMu   *sync.Mutex
	SettingsMu *sync.Mutex
}

func toMCPWashAuditView(row database.WashAuditLog, subTitle string) map[string]any {
	out := map[string]any{
		"id":                  row.ID,
		"subscription_id":     row.SubscriptionID,
		"subscription_title":  subTitle,
		"season":              row.Season,
		"episode_number":      row.EpisodeNumber,
		"old_episode_id":      row.OldEpisodeID,
		"new_episode_id":      row.NewEpisodeID,
		"old_title":           row.OldTitle,
		"new_title":           row.NewTitle,
		"old_group":           row.OldGroup,
		"new_group":           row.NewGroup,
		"old_score":           row.OldScore,
		"new_score":           row.NewScore,
		"score_delta":         row.ScoreDelta,
		"old_file_path":       row.OldFilePath,
		"new_file_path":       row.NewFilePath,
		"old_torrent_hash":    row.OldTorrentHash,
		"new_torrent_hash":    row.NewTorrentHash,
		"cleanup_policy":      row.CleanupPolicy,
		"cleanup_delay_hours": row.CleanupDelayHours,
		"cleanup_cancelled":   row.CleanupCancelled,
		"status":              row.Status,
		"reason":              row.Reason,
		"error_msg":           sanitizeLogLine(row.ErrorMsg),
		"created_at":          row.CreatedAt.Format(time.RFC3339),
		"updated_at":          row.UpdatedAt.Format(time.RFC3339),
	}
	if row.CleanupAfter != nil {
		out["cleanup_after"] = row.CleanupAfter.Format(time.RFC3339)
	}
	if row.CleanedAt != nil {
		out["cleaned_at"] = row.CleanedAt.Format(time.RFC3339)
	}
	if strings.TrimSpace(row.OldBreakdownJSON) != "" {
		var bd wash.ScoreBreakdown
		if err := json.Unmarshal([]byte(row.OldBreakdownJSON), &bd); err == nil {
			out["old_breakdown"] = bd
		}
	}
	if strings.TrimSpace(row.NewBreakdownJSON) != "" {
		var bd wash.ScoreBreakdown
		if err := json.Unmarshal([]byte(row.NewBreakdownJSON), &bd); err == nil {
			out["new_breakdown"] = bd
		}
	}
	return out
}

func decodeWashJSONArg(raw any, dst any) error {
	data, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// RegisterWashTools 注册模块 D1 全部 9 个自动洗版工具。
func (s *Server) RegisterWashTools(deps WashDeps) {
	deleteMu := resolveDownloadMutex(deps.DeleteMu)
	settingsMu := resolveDownloadMutex(deps.SettingsMu)

	s.registerWashConfigTools(settingsMu)
	s.registerScoreWashCandidate()
	s.registerWashAuditTools(deps, deleteMu)
	s.registerSubscriptionWashTools()
}

func (s *Server) registerWashConfigTools(settingsMu *sync.Mutex) {
	s.RegisterTool(Tool{
		Name:        "get_wash_config",
		Description: "读取全局自动洗版（AutoWash）热配置与默认值",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		cfg, err := wash.LoadGlobalConfig(database.DB.WithContext(ctx))
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		return jsonResult(map[string]any{"config": cfg, "defaults": wash.DefaultConfig()})
	})

	s.RegisterTool(Tool{
		Name:        "update_wash_config",
		Description: "更新全局自动洗版热配置（支持直接传 config 对象或顶层字段）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"config":              {Type: "object", Description: "完整 wash.Config 对象（可选；不传则解析顶层字段）"},
				"enabled":             {Type: "boolean"},
				"dry_run":             {Type: "boolean"},
				"min_score_delta":     {Type: "integer"},
				"cleanup_policy":      {Type: "string", Enum: []string{"immediate", "delayed"}},
				"cleanup_delay_hours": {Type: "integer"},
				"min_file_size_bytes": {Type: "integer"},
				"version_step_score":  {Type: "integer"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		if key, found := containsSensitiveKey(args); found {
			return ErrorResult(fmt.Sprintf("安全拦截：自动洗版配置拒收敏感参数 %q", key)), nil
		}
		var cfg wash.Config
		if rawCfg, ok := args["config"]; ok && rawCfg != nil {
			if err := decodeWashJSONArg(rawCfg, &cfg); err != nil {
				return ErrorResult(fmt.Sprintf("解析 wash config 失败: %v", err)), nil
			}
		} else {
			if err := decodeWashJSONArg(args, &cfg); err != nil {
				return ErrorResult(fmt.Sprintf("解析洗版配置失败: %v", err)), nil
			}
		}
		settingsMu.Lock()
		saved, err := wash.SaveGlobalConfig(database.DB.WithContext(ctx), cfg)
		settingsMu.Unlock()
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		return jsonResult(map[string]any{"config": saved, "defaults": wash.DefaultConfig()})
	})
}

func (s *Server) registerScoreWashCandidate() {
	s.RegisterTool(Tool{
		Name:        "score_wash_candidate",
		Description: "试算单个候选标题的洗版评分，或与旧版本对比判定是否触发升级",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"title":              {Type: "string", Description: "新候选标题"},
				"group_name":         {Type: "string"},
				"resolution":         {Type: "string"},
				"compare_title":      {Type: "string", Description: "可选：用于对比的旧版标题"},
				"compare_group_name": {Type: "string"},
				"compare_resolution": {Type: "string"},
				"subscription_id":    {Type: "integer", Minimum: floatPtr(1)},
				"config":             {Type: "object", Description: "可选：临时评分配置覆盖"},
			},
			Required: []string{"title"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		title, hasTitle, err := parseStringArg(args, "title")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		title = strings.TrimSpace(title)
		if !hasTitle || title == "" {
			return ErrorResult("title 不能为空"), nil
		}
		groupName, _, _ := parseStringArg(args, "group_name")
		resolution, _, _ := parseStringArg(args, "resolution")
		compareTitle, _, _ := parseStringArg(args, "compare_title")
		compareGroup, _, _ := parseStringArg(args, "compare_group_name")
		compareRes, _, _ := parseStringArg(args, "compare_resolution")

		var cfg wash.Config
		if rawCfg, ok := args["config"]; ok && rawCfg != nil {
			if err := decodeWashJSONArg(rawCfg, &cfg); err != nil {
				return ErrorResult(fmt.Sprintf("解析 config 失败: %v", err)), nil
			}
			if err := wash.ValidateConfig(cfg); err != nil {
				return ErrorResult(err.Error()), nil
			}
			cfg = wash.NormalizeConfig(cfg)
		} else if rawSub, ok := args["subscription_id"]; ok && rawSub != nil {
			subID, err := parsePositiveUintValue(rawSub, "subscription_id")
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			if database.DB == nil {
				return ErrorResult("数据库未就绪"), nil
			}
			var sub database.Subscription
			if err := database.DB.WithContext(ctx).First(&sub, subID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrorResult("订阅不存在"), nil
				}
				return ErrorResult(err.Error()), nil
			}
			cfg, _, err = wash.LoadEffectiveConfig(database.DB.WithContext(ctx), sub)
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
		} else {
			cfg, err = wash.LoadGlobalConfig(database.DB)
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
		}

		cand := wash.Candidate{Title: title, GroupName: strings.TrimSpace(groupName), Resolution: strings.TrimSpace(resolution)}
		resp := map[string]any{"breakdown": wash.ScoreCandidate(cfg, cand)}
		if strings.TrimSpace(compareTitle) != "" {
			oldCand := wash.Candidate{Title: strings.TrimSpace(compareTitle), GroupName: strings.TrimSpace(compareGroup), Resolution: strings.TrimSpace(compareRes)}
			evalCfg := cfg
			evalCfg.Enabled = true
			decision := wash.EvaluateUpgrade(evalCfg, oldCand, cand)
			if !cfg.Enabled {
				decision.Reason += "（注：当前全局洗版开关处于关闭状态）"
			}
			resp["comparison"] = decision
		}
		return jsonResult(resp)
	})
}

func (s *Server) registerWashAuditTools(deps WashDeps, deleteMu *sync.Mutex) {
	s.RegisterTool(Tool{
		Name:        "list_wash_audits",
		Description: "分页查询自动洗版审计队列与状态统计",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"status":          {Type: "string", Enum: []string{"dry_run", "upgraded", "pending_cleanup", "cleaned", "failed"}},
				"subscription_id": {Type: "integer", Minimum: floatPtr(1)},
				"limit":           {Type: "integer", Minimum: floatPtr(1), Maximum: floatPtr(200)},
				"offset":          {Type: "integer", Minimum: floatPtr(0)},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		db := database.DB.WithContext(ctx)
		statusFilter, _, err := parseStringArg(args, "status")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		statusFilter = strings.TrimSpace(statusFilter)
		if statusFilter != "" {
			switch statusFilter {
			case wash.StatusDryRun, wash.StatusUpgraded, wash.StatusPendingCleanup, wash.StatusCleaned, wash.StatusFailed:
			default:
				return ErrorResult("无效的 status 过滤值"), nil
			}
		}
		var subID uint
		if rawSub, ok := args["subscription_id"]; ok && rawSub != nil {
			subID, err = parsePositiveUintValue(rawSub, "subscription_id")
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 50, 1, 200, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, 1000000, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		q := db.Model(&database.WashAuditLog{})
		if statusFilter != "" {
			q = q.Where("status = ?", statusFilter)
		}
		if subID > 0 {
			q = q.Where("subscription_id = ?", subID)
		}
		var total int64
		if err := q.Count(&total).Error; err != nil {
			return ErrorResult(fmt.Sprintf("统计洗版审计失败: %v", err)), nil
		}
		var rows []database.WashAuditLog
		if err := q.Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
			return ErrorResult(fmt.Sprintf("查询洗版审计失败: %v", err)), nil
		}
		subTitles := make(map[uint]string)
		subIDs := make([]uint, 0, len(rows))
		for _, r := range rows {
			if r.SubscriptionID > 0 {
				subIDs = append(subIDs, r.SubscriptionID)
			}
		}
		if len(subIDs) > 0 {
			var subs []database.Subscription
			if err := db.Unscoped().Select("id", "title_cn").Where("id IN ?", subIDs).Find(&subs).Error; err == nil {
				for _, sub := range subs {
					subTitles[sub.ID] = sub.TitleCN
				}
			}
		}
		items := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			items = append(items, toMCPWashAuditView(r, subTitles[r.SubscriptionID]))
		}
		stats := map[string]int64{
			wash.StatusDryRun: 0, wash.StatusUpgraded: 0,
			wash.StatusPendingCleanup: 0, wash.StatusCleaned: 0, wash.StatusFailed: 0,
		}
		var statRows []struct {
			Status string
			Count  int64
		}
		statQ := db.Model(&database.WashAuditLog{}).Select("status, COUNT(*) AS count")
		if subID > 0 {
			statQ = statQ.Where("subscription_id = ?", subID)
		}
		if err := statQ.Group("status").Scan(&statRows).Error; err == nil {
			for _, sr := range statRows {
				stats[sr.Status] = sr.Count
			}
		}
		return jsonResult(map[string]any{
			"items": items, "total": total,
			"pending_cleanup_count": stats[wash.StatusPendingCleanup],
			"stats":                 stats,
		})
	})

	s.RegisterTool(Tool{
		Name:        "cleanup_wash_audit",
		Description: "清理 pending_cleanup 状态的洗版旧文件与旧种子（默认 dry_run=true；实删需 dry_run=false + confirm=true + 持有 DeleteMu）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"audit_id":      {Type: "integer", Minimum: floatPtr(1), Description: "洗版审计记录 ID"},
				"dry_run":       {Type: "boolean", Default: true, Description: "默认 true 仅预览旧文件与做种信息"},
				"confirm":       {Type: "boolean", Default: false, Description: "实删二次确认（dry_run=false 时必须为 true）"},
				"allow_seeding": {Type: "boolean", Default: false, Description: "旧种子仍在做种时是否允许清理（默认 false）"},
			},
			Required: []string{"audit_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		auditID, err := parseRequiredPositiveUint(args, "audit_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		allowSeeding, err := parseBoolArg(args, "allow_seeding", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "cleanup_wash_audit"); err != nil {
			return ErrorResult(err.Error()), nil
		}

		dl := unwrapCurrentDownloader(deps.Downloader)
		checkTorrent := func(callCtx context.Context, hash string) (seeding bool, status string, ratio float64, seedTime int64) {
			hash = strings.TrimSpace(hash)
			if dl == nil || hash == "" {
				return false, "", 0, 0
			}
			task, err := dl.GetStatus(callCtx, hash)
			if err != nil {
				return false, "", 0, 0
			}
			return isActiveSeedingStatus(task.Status), task.Status, task.Ratio, task.SeedingTime
		}

		if dryRun {
			var audit database.WashAuditLog
			if err := database.DB.WithContext(ctx).First(&audit, auditID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrorResult(wash.ErrAuditNotFound.Error()), nil
				}
				return ErrorResult(err.Error()), nil
			}
			callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			seeding, tStatus, ratio, seedTime := checkTorrent(callCtx, audit.OldTorrentHash)
			return jsonResult(map[string]any{
				"dry_run":           true,
				"audit_id":          audit.ID,
				"status":            audit.Status,
				"cleanup_cancelled": audit.CleanupCancelled,
				"eligible":          audit.Status == wash.StatusPendingCleanup && !audit.CleanupCancelled,
				"old_file_path":     audit.OldFilePath,
				"old_torrent_hash":  audit.OldTorrentHash,
				"old_title":         audit.OldTitle,
				"torrent_status":    tStatus,
				"ratio":             ratio,
				"seeding_time":      seedTime,
				"seeding_protected": seeding,
				"message":           "dry-run 预览完成，未执行删除；实删请传 dry_run=false 且 confirm=true",
			})
		}

		deleteMu.Lock()
		defer deleteMu.Unlock()
		var audit database.WashAuditLog
		if err := database.DB.WithContext(ctx).First(&audit, auditID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult(wash.ErrAuditNotFound.Error()), nil
			}
			return ErrorResult(err.Error()), nil
		}
		if audit.Status != wash.StatusPendingCleanup || audit.CleanupCancelled {
			return ErrorResult(wash.ErrAuditNotPending.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if seeding, tStatus, ratio, seedTime := checkTorrent(callCtx, audit.OldTorrentHash); seeding && !allowSeeding {
			return ErrorResult(fmt.Sprintf("安全拦截：旧种子 %s 正在做种 (%s，时长=%ds，分享率=%.2f)，如需强制清理请传 allow_seeding=true", audit.OldTorrentHash, tStatus, seedTime, ratio)), nil
		}
		updated, err := wash.CleanupAuditEntry(callCtx, database.DB, dl, auditID, time.Now())
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(toMCPWashAuditView(*updated, ""))
	})

	s.RegisterTool(Tool{
		Name:        "cancel_wash_audit",
		Description: "取消待清理洗版任务，永久保留旧文件与旧种子",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"audit_id": {Type: "integer", Minimum: floatPtr(1)},
				"reason":   {Type: "string"},
			},
			Required: []string{"audit_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		auditID, err := parseRequiredPositiveUint(args, "audit_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		reason, _, err := parseStringArg(args, "reason")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		deleteMu.Lock()
		defer deleteMu.Unlock()
		updated, err := wash.CancelAuditCleanup(ctx, database.DB, auditID, reason)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		return jsonResult(toMCPWashAuditView(*updated, ""))
	})
}

func (s *Server) registerSubscriptionWashTools() {
	s.RegisterTool(Tool{
		Name:        "get_subscription_wash",
		Description: "查看指定订阅的洗版策略覆盖与生效配置",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"subscription_id": {Type: "integer", Minimum: floatPtr(1)}},
			Required:   []string{"subscription_id"},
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
				return ErrorResult("订阅不存在"), nil
			}
			return ErrorResult(err.Error()), nil
		}
		eff, ov, err := wash.LoadEffectiveConfig(database.DB.WithContext(ctx), sub)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		return jsonResult(map[string]any{
			"subscription_id": sub.ID,
			"has_override":    ov != nil && !ov.IsEmpty(),
			"override":        ov,
			"effective":       eff,
		})
	})

	s.RegisterTool(Tool{
		Name:        "update_subscription_wash",
		Description: "更新指定订阅的自动洗版覆盖策略",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id": {Type: "integer", Minimum: floatPtr(1)},
				"override":        {Type: "object", Description: "wash.SubscriptionOverride 覆盖对象"},
			},
			Required: []string{"subscription_id", "override"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		if key, found := containsSensitiveKey(args); found {
			return ErrorResult(fmt.Sprintf("安全拦截：订阅洗版策略拒收敏感参数 %q", key)), nil
		}
		subID, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rawOv, ok := args["override"]
		if !ok || rawOv == nil {
			return ErrorResult("缺少参数 override"), nil
		}
		var ov wash.SubscriptionOverride
		if err := decodeWashJSONArg(rawOv, &ov); err != nil {
			return ErrorResult(fmt.Sprintf("解析 override 失败: %v", err)), nil
		}
		if err := wash.ValidateOverride(&ov); err != nil {
			return ErrorResult(err.Error()), nil
		}
		raw := ""
		if !ov.IsEmpty() {
			encoded, err := json.Marshal(ov)
			if err != nil {
				return ErrorResult(fmt.Sprintf("序列化洗版覆盖配置失败: %v", err)), nil
			}
			raw = string(encoded)
		}
		db := database.DB.WithContext(ctx)
		var sub database.Subscription
		if err := db.First(&sub, subID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult("订阅不存在"), nil
			}
			return ErrorResult(err.Error()), nil
		}
		if err := db.Model(&database.Subscription{}).Where("id = ?", sub.ID).Update("wash_policy_json", raw).Error; err != nil {
			return ErrorResult(fmt.Sprintf("保存订阅洗版配置失败: %v", err)), nil
		}
		sub.WashPolicyJSON = raw
		eff, parsedOv, err := wash.LoadEffectiveConfig(db, sub)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		return jsonResult(map[string]any{
			"subscription_id": sub.ID,
			"has_override":    parsedOv != nil && !parsedOv.IsEmpty(),
			"override":        parsedOv,
			"effective":       eff,
		})
	})

	s.RegisterTool(Tool{
		Name:        "reset_subscription_wash",
		Description: "重置指定订阅的洗版覆盖策略为继承全局默认",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"subscription_id": {Type: "integer", Minimum: floatPtr(1)}},
			Required:   []string{"subscription_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		subID, err := parseRequiredPositiveUint(args, "subscription_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		db := database.DB.WithContext(ctx)
		var sub database.Subscription
		if err := db.First(&sub, subID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrorResult("订阅不存在"), nil
			}
			return ErrorResult(err.Error()), nil
		}
		if err := db.Model(&database.Subscription{}).Where("id = ?", sub.ID).Update("wash_policy_json", "").Error; err != nil {
			return ErrorResult(fmt.Sprintf("重置订阅洗版配置失败: %v", err)), nil
		}
		globalCfg, err := wash.LoadGlobalConfig(db)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		return jsonResult(map[string]any{
			"subscription_id": sub.ID,
			"has_override":    false,
			"override":        nil,
			"effective":       globalCfg,
		})
	})
}
