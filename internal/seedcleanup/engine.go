package seedcleanup

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"gorm.io/gorm"
)

// WatchedEpisodeKey 用于从外部媒体服务器实时同步已看集合进行快速匹配
type WatchedEpisodeKey struct {
	SubscriptionID uint
	Season         int
	Episode        int
}

// WatchedLookupFunc 可选回调：在清理前返回媒体服务器最新已看剧集索引
type WatchedLookupFunc func(ctx context.Context) (map[WatchedEpisodeKey]bool, error)

// RunOptions 控制单次清旧种扫描/预演/执行的参数
type RunOptions struct {
	DryRun          *bool
	ConfigOverride  *ConfigUpdate
	WatchedProvider WatchedLookupFunc
}

// CleanupCandidate 表示单个种子在清旧种评估后的详细结果
type CleanupCandidate struct {
	Hash            string  `json:"hash"`
	Name            string  `json:"name"`
	SavePath        string  `json:"save_path,omitempty"`
	ContentPath     string  `json:"content_path,omitempty"`
	Size            int64   `json:"size"`
	Ratio           float64 `json:"ratio"`
	SeedingDays     float64 `json:"seeding_days"`
	ImportedDays    float64 `json:"imported_days"`
	AllWatched      bool    `json:"all_watched"`
	MatchedRule     string  `json:"matched_rule,omitempty"`
	Action          string  `json:"action"` // would_delete | deleted | skipped | rejected | failed
	SkipReason      string  `json:"skip_reason,omitempty"`
	Error           string  `json:"error,omitempty"`
	EpisodesCount   int     `json:"episodes_count"`
	SubscriptionIDs []uint  `json:"subscription_ids,omitempty"`
}

// CleanupReport 表示一次清旧种预演或执行的完整汇总
type CleanupReport struct {
	StartedAt         time.Time          `json:"started_at"`
	FinishedAt        time.Time          `json:"finished_at"`
	DryRun            bool               `json:"dry_run"`
	Mode              PolicyMode         `json:"mode"`
	DeleteFiles       bool               `json:"delete_files"`
	TotalTorrents     int                `json:"total_torrents"`
	EligibleCount     int                `json:"eligible_count"`
	DeletedCount      int                `json:"deleted_count"`
	SkippedCount      int                `json:"skipped_count"`
	RejectedPathCount int                `json:"rejected_path_count"`
	FailedCount       int                `json:"failed_count"`
	ReclaimedBytes    int64              `json:"reclaimed_bytes"`
	SkipReasons        map[string]int     `json:"skip_reasons"`
	Items              []CleanupCandidate `json:"items"`
	Message            string             `json:"message"`
	WatchedSyncWarning string             `json:"watched_sync_warning,omitempty"`
}

var nowSource = time.Now

func isQBittorrentDownloader(dl core.Downloader) bool {
	if dl == nil {
		return false
	}
	if downloader.UnwrapQBHealthInspector(dl) != nil {
		return true
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(dl.Name())), "qbittorrent")
}

// Run 执行一次看完/入库超期清旧种扫描（dry_run=true 时仅预演，严禁删除任何媒体库路径）
func Run(ctx context.Context, db *gorm.DB, dl core.Downloader, opts RunOptions) (CleanupReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	started := nowSource().UTC()
	cfg := LoadConfig(db)
	if opts.ConfigOverride != nil {
		merged, _, err := MergeConfigUpdate(cfg, *opts.ConfigOverride)
		if err != nil {
			return CleanupReport{StartedAt: started, FinishedAt: nowSource().UTC(), SkipReasons: map[string]int{}}, err
		}
		cfg = merged
	}
	dryRun := cfg.DryRun
	if opts.DryRun != nil {
		dryRun = *opts.DryRun
	}

	report := CleanupReport{
		StartedAt:   started,
		DryRun:      dryRun,
		Mode:        cfg.Mode,
		DeleteFiles: cfg.DeleteFiles,
		SkipReasons: make(map[string]int),
		Items:       []CleanupCandidate{},
	}

	if db == nil {
		report.FinishedAt = nowSource().UTC()
		return report, fmt.Errorf("数据库未就绪，拒绝执行清旧种")
	}
	if dl == nil {
		report.FinishedAt = nowSource().UTC()
		return report, fmt.Errorf("下载器未配置")
	}
	if !isQBittorrentDownloader(dl) {
		report.FinishedAt = nowSource().UTC()
		return report, fmt.Errorf("清旧种仅支持 qBittorrent 下载器，当前下载器为 %s", dl.Name())
	}

	// 若 qBittorrent 处于断网状态，拒绝执行实删
	if !dryRun {
		if insp := downloader.UnwrapQBHealthInspector(dl); insp != nil {
			if snap, err := insp.GetTransferSnapshot(ctx); err == nil && strings.EqualFold(snap.ConnectionStatus, "disconnected") {
				report.FinishedAt = nowSource().UTC()
				return report, fmt.Errorf("qBittorrent 当前网络已断开，拒绝执行实删清理")
			}
		}
	}

	tasks, err := dl.List(ctx)
	if err != nil {
		report.FinishedAt = nowSource().UTC()
		return report, fmt.Errorf("获取 qBittorrent 任务列表失败: %w", err)
	}
	report.TotalTorrents = len(tasks)

	// 可选叠加外部媒体服务器实时已看状态
	liveWatched := map[WatchedEpisodeKey]bool{}
	if opts.WatchedProvider != nil {
		if fetched, err := opts.WatchedProvider(ctx); err != nil {
			warn := fmt.Sprintf("同步媒体服务器已看状态失败: %v", err)
			report.WatchedSyncWarning = warn
			log.Printf("⚠️ [清旧种] %s", warn)
		} else if len(fetched) > 0 {
			liveWatched = fetched
		}
	}

	// 加载 MediaSyncHistory 中记录的已看剧集索引
	historyWatched := loadSyncedWatchedIndex(db)

	// 构建铁律路径防线
	pathGuard := BuildPathGuard(db, cfg)
	now := nowSource().UTC()
	processedEligible := 0

	addSkip := func(cand CleanupCandidate, reason string) {
		cand.Action = "skipped"
		cand.SkipReason = reason
		report.SkippedCount++
		report.SkipReasons[reason]++
		report.Items = append(report.Items, cand)
	}

	for _, task := range tasks {
		if ctx.Err() != nil {
			report.FinishedAt = nowSource().UTC()
			return report, ctx.Err()
		}

		hash := strings.TrimSpace(task.Hash)
		cand := CleanupCandidate{
			Hash:        hash,
			Name:        task.Name,
			SavePath:    task.SavePath,
			ContentPath: task.ContentPath,
			Size:        task.Size,
			Ratio:       round2(task.Ratio),
			SeedingDays: round2(float64(task.SeedingTime) / 86400.0),
		}

		if hash == "" {
			addSkip(cand, "empty_hash")
			continue
		}
		if !task.IsComplete() {
			addSkip(cand, "incomplete")
			continue
		}

		var eps []database.Episode
		if err := db.Where("torrent_hash = ? COLLATE NOCASE", hash).Find(&eps).Error; err != nil {
			addSkip(cand, "db_query_failed")
			continue
		}
		if len(eps) == 0 {
			addSkip(cand, "unmanaged")
			continue
		}
		cand.EpisodesCount = len(eps)
		cand.SubscriptionIDs = uniqueSubIDs(eps)

		// 必须所有关联剧集均已完成整理入库，防止误删尚未硬链/整理到媒体库的种子
		allOrganized := true
		var latestOrganized time.Time
		allWatched := true
		for _, ep := range eps {
			if ep.Status != "organized" || strings.TrimSpace(ep.FinalPath) == "" || ep.OrganizedAt == nil {
				allOrganized = false
				break
			}
			if ep.OrganizedAt.After(latestOrganized) {
				latestOrganized = *ep.OrganizedAt
			}
			epNum := int(math.Round(float64(ep.Number)))
			season := ep.Season
			if season <= 0 {
				season = 1
			}
			epKey := WatchedEpisodeKey{SubscriptionID: ep.SubscriptionID, Season: season, Episode: epNum}
			if !ep.Watched && !liveWatched[epKey] && !historyWatched[epKey] {
				allWatched = false
			}
		}
		if !allOrganized {
			addSkip(cand, "not_organized")
			continue
		}

		importedDays := now.Sub(latestOrganized).Hours() / 24.0
		if importedDays < 0 {
			importedDays = 0
		}
		cand.ImportedDays = round2(importedDays)
		cand.AllWatched = allWatched

		// 规则评估
		matchedRule, skipReason := evaluatePolicy(cfg, allWatched, float64(task.SeedingTime)/86400.0, importedDays, task.Ratio)
		if matchedRule == "" {
			addSkip(cand, skipReason)
			continue
		}
		cand.MatchedRule = matchedRule

		// 铁律路径防线：无论 dry-run 或实删，均硬拒绝任何位于 /TV 等媒体库路径的删除目标
		if rejectCode, pathErr := pathGuard.ValidateTorrentForDelete(task, eps, cfg.DeleteFiles); pathErr != nil {
			cand.Action = "rejected"
			cand.SkipReason = rejectCode
			cand.Error = pathErr.Error()
			report.RejectedPathCount++
			report.SkipReasons[rejectCode]++
			report.Items = append(report.Items, cand)
			log.Printf("🛡️ [清旧种路径防线] 硬拒绝删除种子 [%s] (%s): %v", task.Name, hash, pathErr)
			continue
		}

		// 批次保护上限
		if cfg.MaxBatch > 0 && processedEligible >= cfg.MaxBatch {
			addSkip(cand, "batch_limit_reached")
			continue
		}
		processedEligible++

		if dryRun {
			cand.Action = "would_delete"
			report.EligibleCount++
			report.ReclaimedBytes += task.Size
			report.Items = append(report.Items, cand)
			continue
		}

		// 执行 qBittorrent 删除（deleteFiles 仅作用于已通过路径防线校验的下载目录）
		if err := dl.Delete(ctx, hash, cfg.DeleteFiles); err != nil {
			cand.Action = "failed"
			cand.Error = err.Error()
			report.FailedCount++
			report.Items = append(report.Items, cand)
			log.Printf("⚠️ [清旧种] 删除 qBittorrent 任务失败 [%s]: %v", task.Name, err)
			continue
		}

		cand.Action = "deleted"
		report.EligibleCount++
		report.DeletedCount++
		report.ReclaimedBytes += task.Size
		report.Items = append(report.Items, cand)
		log.Printf("🧹 [清旧种] 已清理 qB 任务 [%s] (规则=%s, deleteFiles=%v, 保种=%.1f天, 入库=%.1f天, 分享率=%.2f)",
			task.Name, matchedRule, cfg.DeleteFiles, cand.SeedingDays, cand.ImportedDays, cand.Ratio)
	}

	report.FinishedAt = nowSource().UTC()
	if dryRun {
		report.Message = fmt.Sprintf(
			"清旧种预演完成 (dry-run, 模式=%s): 命中可清 %d 个，跳过 %d 个，路径防线硬拒绝 %d 个",
			cfg.Mode, report.EligibleCount, report.SkippedCount, report.RejectedPathCount,
		)
	} else {
		report.Message = fmt.Sprintf(
			"清旧种执行完成 (模式=%s, deleteFiles=%v): 已删 %d 个，跳过 %d 个，路径防线硬拒绝 %d 个，失败 %d 个",
			cfg.Mode, cfg.DeleteFiles, report.DeletedCount, report.SkippedCount, report.RejectedPathCount, report.FailedCount,
		)
	}
	log.Printf("📋 [清旧种摘要] %s | 跳过分布=%v", report.Message, report.SkipReasons)

	if opts.ConfigOverride == nil {
		saveLastReport(db, report)
	}
	return report, nil
}

func evaluatePolicy(cfg Config, allWatched bool, seedDays, importedDays, ratio float64) (matchedRule string, skipReason string) {
	watchedRuleOK := allWatched && seedDays >= cfg.MinSeedDays
	importedRuleOK := cfg.ImportedAgeDays > 0 && importedDays >= cfg.ImportedAgeDays && ratio >= cfg.MinRatio

	switch cfg.Mode {
	case ModeWatchedAndSeeded:
		if watchedRuleOK {
			return string(ModeWatchedAndSeeded), ""
		}
		if !allWatched {
			return "", "unwatched"
		}
		return "", "seed_days_insufficient"

	case ModeImportedAge:
		if cfg.ImportedAgeDays <= 0 {
			return "", "imported_age_threshold_disabled"
		}
		if importedRuleOK {
			return string(ModeImportedAge), ""
		}
		if importedDays < cfg.ImportedAgeDays {
			return "", "imported_age_insufficient"
		}
		return "", "ratio_insufficient"

	case ModeEither:
		if watchedRuleOK {
			return string(ModeWatchedAndSeeded), ""
		}
		if importedRuleOK {
			return string(ModeImportedAge), ""
		}
		if !allWatched && importedDays < cfg.ImportedAgeDays {
			return "", "unwatched_and_not_expired"
		}
		if !allWatched && ratio < cfg.MinRatio {
			return "", "unwatched_and_ratio_insufficient"
		}
		if allWatched && seedDays < cfg.MinSeedDays {
			return "", "seed_days_insufficient"
		}
		return "", "policy_not_matched"

	default:
		return "", "invalid_policy_mode"
	}
}

func loadSyncedWatchedIndex(db *gorm.DB) map[WatchedEpisodeKey]bool {
	out := make(map[WatchedEpisodeKey]bool)
	if db == nil || !db.Migrator().HasTable(&database.MediaSyncHistory{}) {
		return out
	}
	var rows []database.MediaSyncHistory
	if err := db.Select("subscription_id", "season", "episode").
		Where("status = ? AND subscription_id > 0", "synced").
		Find(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		s := r.Season
		if s <= 0 {
			s = 1
		}
		out[WatchedEpisodeKey{SubscriptionID: r.SubscriptionID, Season: s, Episode: r.Episode}] = true
	}
	return out
}

func uniqueSubIDs(eps []database.Episode) []uint {
	seen := make(map[uint]struct{}, len(eps))
	out := make([]uint, 0, len(eps))
	for _, ep := range eps {
		if ep.SubscriptionID == 0 {
			continue
		}
		if _, ok := seen[ep.SubscriptionID]; ok {
			continue
		}
		seen[ep.SubscriptionID] = struct{}{}
		out = append(out, ep.SubscriptionID)
	}
	return out
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
