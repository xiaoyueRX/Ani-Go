package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/magnet"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
	"gorm.io/gorm"
)

// tryEnqueueWashUpgrade 在同季同集已存在剧集时，按热配置的自动洗版规则评估是否发起升级下载或记录 Dry-Run。
func (s *Scheduler) tryEnqueueWashUpgrade(ctx context.Context, sub database.Subscription, item core.TorrentItem, season int, number float32, origin string) (bool, error) {
	if database.DB == nil || number <= 0 {
		return false, nil
	}

	policy, _, err := wash.LoadEffectiveConfig(database.DB.WithContext(ctx), sub)
	if err != nil {
		log.Printf("⚠️ 读取自动洗版配置失败 (sub=%d): %v", sub.ID, err)
		return false, nil
	}
	if !policy.Enabled {
		return false, nil
	}

	var existing []database.Episode
	if err := database.DB.WithContext(ctx).
		Where("subscription_id = ? AND season = ? AND number = ?", sub.ID, season, number).
		Find(&existing).Error; err != nil || len(existing) == 0 {
		return false, err
	}

	// 仅针对已入库 (organized) 的版本进行洗版评估；寻找当前最高分已入库版本作为基线。
	var bestOld *database.Episode
	bestOldScore := -1 << 30
	bestInFlightScore := -1 << 30
	hasInFlight := false
	for i := range existing {
		ep := existing[i]
		title := ep.OriginalName
		if title == "" {
			title = ep.Title
		}
		sc := wash.ScoreCandidate(policy, wash.Candidate{
			Title:      title,
			GroupName:  ep.GroupName,
			Resolution: ep.Resolution,
		}).TotalScore

		switch ep.Status {
		case "organized":
			if bestOld == nil || sc > bestOldScore {
				cp := ep
				bestOld = &cp
				bestOldScore = sc
			}
		case "submitting", "retrying", "downloading", "downloaded":
			hasInFlight = true
			if sc > bestInFlightScore {
				bestInFlightScore = sc
			}
		}
	}
	if bestOld == nil {
		return false, nil
	}

	oldTitle := bestOld.OriginalName
	if oldTitle == "" {
		oldTitle = bestOld.Title
	}
	decision := wash.EvaluateUpgrade(policy,
		wash.Candidate{Title: oldTitle, GroupName: bestOld.GroupName, Resolution: bestOld.Resolution},
		wash.Candidate{Title: item.Title, GroupName: item.GroupName, Resolution: item.Resolution},
	)
	if !decision.ShouldUpgrade {
		return false, nil
	}

	// 若已有同级或更高分的在途洗版任务，避免重复下载。
	if hasInFlight && bestInFlightScore >= decision.New.TotalScore {
		return false, nil
	}

	if policy.DryRun {
		if _, err := wash.RecordDryRun(ctx, database.DB, sub, *bestOld, item.Title, item.GroupName, item.InfoHash, decision, policy); err != nil {
			log.Printf("⚠️ 记录洗版 Dry-Run 审计失败 [%s]: %v", item.Title, err)
		} else {
			log.Printf("🧪 [洗版预演] %s S%02dE%g: %d -> %d (+%d) [%s]",
				sub.TitleCN, season, number, decision.Old.TotalScore, decision.New.TotalScore, decision.ScoreDelta, item.Title)
		}
		return false, nil
	}

	washKey := fmt.Sprintf("%d/%d/%g/wash/%s", sub.ID, season, number, origin)
	now := time.Now()
	washEp := database.Episode{
		SubscriptionID:      sub.ID,
		Season:              season,
		Number:              number,
		Title:               item.Title,
		OriginalName:        item.Title,
		Status:              "submitting",
		TorrentHash:         strings.TrimSpace(item.InfoHash),
		TorrentURL:          item.URL,
		MagnetURL:           item.MagnetURL,
		OriginKey:           origin,
		ReservationKey:      &washKey,
		GroupName:           item.GroupName,
		Resolution:          item.Resolution,
		FileSize:            item.Size,
		DownloadStartedAt:   &now,
		WashTargetEpisodeID: bestOld.ID,
	}

	reserved := false
	err = database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current database.Subscription
		r := tx.Where("id = ? AND enabled = ?", sub.ID, true).Limit(1).Find(&current)
		if r.Error != nil || r.RowsAffected == 0 {
			return r.Error
		}
		sub = current

		hashCondition := "origin_key = ? OR torrent_hash = ?"
		if magnet.IsHexInfoHash(origin) {
			hashCondition = "origin_key = ? OR torrent_hash = ? COLLATE NOCASE"
		}
		dupQuery := tx.Model(&database.Episode{}).Where(hashCondition, origin, origin)
		if item.URL != "" {
			dupQuery = dupQuery.Or("torrent_url = ?", item.URL)
		}
		var dupCount int64
		if err := dupQuery.Count(&dupCount).Error; err != nil || dupCount > 0 {
			return err
		}
		if err := tx.Create(&washEp).Error; err != nil {
			return err
		}
		reserved = true
		return nil
	})
	if err != nil || !reserved {
		return false, err
	}

	log.Printf("✨ [自动洗版] 发现更高画质版本: %s S%02dE%g (%d -> %d, +%d) [%s]",
		sub.TitleCN, season, number, decision.Old.TotalScore, decision.New.TotalScore, decision.ScoreDelta, item.Title)

	err = s.submitEpisode(ctx, sub, washEp, item)
	if errors.Is(err, errSubscriptionRemoved) {
		return false, nil
	}
	return err == nil, err
}

// commitWashUpgrade 在洗版候选下载完成并定位到真实媒体文件后，执行防误删校验、原子替换与旧版清理策略。
// 返回 handled=false 表示目标旧剧集已不存在，调用方可回落到普通入库流程。
func (s *Scheduler) commitWashUpgrade(ctx context.Context, ep database.Episode, sub database.Subscription, realPath string, anime core.Anime, coreEp core.Episode) (string, bool, error) {
	if ep.WashTargetEpisodeID == 0 || database.DB == nil {
		return "", false, nil
	}

	var oldEp database.Episode
	res := database.DB.WithContext(ctx).Where("id = ? AND status = ?", ep.WashTargetEpisodeID, "organized").Limit(1).Find(&oldEp)
	if res.Error != nil {
		return "", true, res.Error
	}
	if res.RowsAffected == 0 {
		// 旧剧集已被手动移除，直接交由常规整理流程入库。
		return "", false, nil
	}

	policy, _, err := wash.LoadEffectiveConfig(database.DB.WithContext(ctx), sub)
	if err != nil {
		return "", true, err
	}

	oldTitle := oldEp.OriginalName
	if oldTitle == "" {
		oldTitle = oldEp.Title
	}
	newTitle := ep.OriginalName
	if newTitle == "" {
		newTitle = ep.Title
	}
	decision := wash.EvaluateUpgrade(policy,
		wash.Candidate{Title: oldTitle, GroupName: oldEp.GroupName, Resolution: oldEp.Resolution},
		wash.Candidate{Title: newTitle, GroupName: ep.GroupName, Resolution: ep.Resolution},
	)

	targetPath := oldEp.FinalPath
	if previewer, ok := s.organizer.(interface {
		Preview(context.Context, string, core.Anime, core.Episode) (organizer.PreviewResult, error)
	}); ok {
		if plan, pErr := previewer.Preview(ctx, realPath, anime, coreEp); pErr == nil && strings.TrimSpace(plan.FinalPath) != "" {
			targetPath = plan.FinalPath
		}
	}

	audit, err := wash.ExecuteUpgrade(ctx, wash.UpgradeRequest{
		DB:              database.DB,
		Downloader:      s.downloader,
		Subscription:    sub,
		OldEpisode:      oldEp,
		NewEpisode:      ep,
		NewSourcePath:   realPath,
		TargetFinalPath: targetPath,
		ExpectedSize:    ep.FileSize,
		Policy:          policy,
		Decision:        decision,
	})
	if err != nil {
		return "", true, err
	}
	if audit != nil && audit.Status == wash.StatusDryRun {
		// 下载期间热切换开启了 Dry-Run：停止重复整理，不触碰旧文件。
		_ = database.DB.WithContext(ctx).Model(&database.Episode{}).Where("id = ?", ep.ID).Updates(map[string]any{
			"status":        database.EpisodeNeedsReview,
			"review_reason": "自动洗版当前处于 Dry-Run 预演模式，未执行覆盖替换",
		}).Error
		return "", true, nil
	}

	if audit != nil {
		log.Printf("✅ [自动洗版] 替换完成: %s S%02dE%g (%d -> %d, +%d, status=%s)",
			sub.TitleCN, ep.Season, ep.Number, audit.OldScore, audit.NewScore, audit.ScoreDelta, audit.Status)
		s.emitWashCompletedEvent(sub, ep, audit)
		return audit.NewFilePath, true, nil
	}
	return targetPath, true, nil
}

// pollWashCleanup 定时扫描并清理已超过缓冲期的洗版旧版本文件与旧种子。
func (s *Scheduler) pollWashCleanup(ctx context.Context) {
	if database.DB == nil {
		return
	}
	if !s.pollWashCleanupRunning.CompareAndSwap(false, true) {
		return
	}
	defer s.pollWashCleanupRunning.Store(false)

	cleaned, err := wash.ProcessDueCleanups(ctx, database.DB, s.downloader, time.Now())
	if err != nil {
		log.Printf("⚠️ 洗版延迟旧版清理出现异常 (已清理 %d 条): %v", cleaned, err)
		return
	}
	if cleaned > 0 {
		log.Printf("🧹 洗版延迟清理完成：共清理 %d 条到期旧版本", cleaned)
	}
}

func (s *Scheduler) emitWashCompletedEvent(sub database.Subscription, ep database.Episode, audit *database.WashAuditLog) {
	if s.bus == nil || audit == nil {
		return
	}
	animeTitle := strings.TrimSpace(sub.TitleCN)
	if animeTitle == "" {
		animeTitle = strings.TrimSpace(sub.TitleJP)
	}
	if animeTitle == "" {
		animeTitle = strings.TrimSpace(sub.TitleEN)
	}
	title := "自动洗版替换完成"
	if animeTitle != "" {
		title = fmt.Sprintf("自动洗版替换完成 · %s S%02dE%g", animeTitle, ep.Season, ep.Number)
	}
	msg := fmt.Sprintf("评分 %d -> %d (+%d)，清理策略: %s，路径: %s",
		audit.OldScore, audit.NewScore, audit.ScoreDelta, audit.CleanupPolicy, audit.NewFilePath)
	oldGroup := strings.TrimSpace(audit.OldGroup)
	newGroup := strings.TrimSpace(audit.NewGroup)
	if newGroup != "" {
		if oldGroup != "" && oldGroup != newGroup {
			msg = fmt.Sprintf("字幕组 %s -> %s，%s", oldGroup, newGroup, msg)
		} else {
			msg = fmt.Sprintf("字幕组 %s，%s", newGroup, msg)
		}
	}
	s.bus.Publish(core.Event{
		Type: notify.EventMediaWashed,
		Time: time.Now(),
		Payload: map[string]any{
			"title":           title,
			"message":         msg,
			"severity":        notify.SeverityInfo,
			"dedupe_key":      fmt.Sprintf("wash:%d", audit.ID),
			"anime_title":     animeTitle,
			"subscription_id": sub.ID,
			"season":          ep.Season,
			"episode":         ep.Number,
			"audit_id":        audit.ID,
			"old_score":       audit.OldScore,
			"new_score":       audit.NewScore,
			"score_delta":     audit.ScoreDelta,
			"old_group":       oldGroup,
			"new_group":       newGroup,
			"cleanup_policy":  audit.CleanupPolicy,
			"status":          audit.Status,
			"final_path":      audit.NewFilePath,
			"washed":          true,
		},
	})
}
