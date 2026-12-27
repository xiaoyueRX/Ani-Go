package scheduler

import (
	"context"
	"log"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

// pollOrganizer 执行文件整理轮询
func (s *Scheduler) pollOrganizer(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	default:
	}
	if !s.pollOrganizerRunning.CompareAndSwap(false, true) {
		log.Println("⏳ 上一轮文件整理尚未完成，跳过本次触发")
		return
	}
	defer s.pollOrganizerRunning.Store(false)
	defer s.finishPendingMoves(ctx)

	// 查询数据库中的待整理 Episode 记录
	var episodes []database.Episode
	if err := database.DB.Where(database.OrganizerQueuePredicate).Order("CASE WHEN status = 'renaming' THEN 0 ELSE 1 END").Find(&episodes).Error; err != nil {
		log.Printf("❌ 查询待整理文件失败: %v", err)
		return
	}

	if len(episodes) == 0 {
		return
	}

	log.Printf("📂 发现 %d 个待整理的文件", len(episodes))

	// 批量预查相关订阅，避免循环逐条查询 DB (N+1)
	subIDs := make([]uint, 0, len(episodes))
	for _, ep := range episodes {
		if ep.SubscriptionID > 0 {
			subIDs = append(subIDs, ep.SubscriptionID)
		}
	}
	subMap := make(map[uint]database.Subscription, len(subIDs))
	if len(subIDs) > 0 {
		var subs []database.Subscription
		database.DB.Where("id IN ?", subIDs).Find(&subs)
		for _, s := range subs {
			subMap[s.ID] = s
		}
	}

	successCount := 0
	importedCount := 0
	washedCount := 0
	failureCount := 0
	volumeIssues := make(volumeDiagnostics)
	lastOrganizedPath := ""
	lastOrganizedAnimeTitle := ""
	var lastOrganizedEpNum float32
	for i := 0; i < len(episodes); i++ {
		ep := episodes[i]
		// 1. 根据 Subscription 获取番剧元数据
		sub, ok := subMap[ep.SubscriptionID]
		if !ok {
			log.Printf("⚠️  整理跳过，找不到对应的订阅记录: %d", ep.SubscriptionID)
			failureCount++
			continue
		}

		anime := organizedAnime(sub)

		coreEp := core.Episode{
			AnimeID: anime.ID,
			Season:  ep.Season,
			Number:  ep.Number,
			Title:   ep.Title,
		}

		// 只根据已绑定的任务标识整理，避免同名文件或正在校验的文件进入媒体库。
		realPath := ep.FinalPath
		dl := s.downloader
		if dynamic, ok := dl.(*downloader.DynamicDownloader); ok {
			dl = dynamic.GetCurrent()
		}
		if ep.Status == "renaming" {
			if unknownLegacyEpisode(ep, sub) {
				if err := s.recoverLegacyEpisode(ctx, ep, sub); err != nil {
					s.reportOrganizationError(ctx, ep, err)
				}
				continue
			}
			if !existingVideo(realPath) {
				continue
			}
			target, safe := s.legacyRenameDestination(ctx, ep, sub, ep.Season)
			if !safe {
				continue
			}
			var other int64
			if err := database.DB.Unscoped().Model(&database.Episode{}).Where("id <> ? AND final_path IN ?", ep.ID, []string{realPath, target}).Count(&other).Error; err != nil || other > 0 {
				continue
			}
		} else {
			var members []database.Episode
			var err error
			realPath, members, err = s.organizationSource(ctx, ep, sub, dl)
			if err != nil {
				s.reportOrganizationError(ctx, ep, err)
				failureCount++
				continue
			}
			episodes = append(episodes, members...)
			if realPath == "" {
				continue
			}
		}

		// 3. 应用路径模板并整理（洗版候选走防误删校验与原子替换闭环）
		var newPath string
		var err error
		wasWashed := false
		if ep.WashTargetEpisodeID > 0 {
			var handled bool
			newPath, handled, err = s.commitWashUpgrade(ctx, ep, sub, realPath, anime, coreEp)
			if handled {
				if err != nil {
					if !volumeIssues.collect(ep, err) {
						s.reportOrganizationError(ctx, ep, err)
					}
					failureCount++
					continue
				}
				if newPath == "" {
					continue
				}
				wasWashed = true
			} else {
				newPath, err = s.commitOrganization(ctx, ep, realPath, anime, coreEp)
				if err != nil {
					if !volumeIssues.collect(ep, err) {
						s.reportOrganizationError(ctx, ep, err)
					}
					failureCount++
					continue
				}
			}
		} else {
			newPath, err = s.commitOrganization(ctx, ep, realPath, anime, coreEp)
			if err != nil {
				if !volumeIssues.collect(ep, err) {
					s.reportOrganizationError(ctx, ep, err)
				}
				failureCount++
				continue
			}
		}
		successCount++
		if wasWashed {
			washedCount++
		} else {
			importedCount++
		}
		if !wasWashed || importedCount == 0 {
			lastOrganizedPath = newPath
			lastOrganizedAnimeTitle = anime.TitleCN
			if lastOrganizedAnimeTitle == "" {
				lastOrganizedAnimeTitle = anime.TitleJP
			}
			if lastOrganizedAnimeTitle == "" {
				lastOrganizedAnimeTitle = anime.TitleEN
			}
			lastOrganizedEpNum = coreEp.Number
		}

		if _, err := database.SyncEpisodeProgress(database.DB.WithContext(ctx), sub.ID, sub.Enabled == nil || *sub.Enabled); err != nil {
			log.Printf("更新订阅 %d 整理进度失败: %v", sub.ID, err)
		}
	}

	volumeIssues.report()

	if s.bus != nil && (successCount > 0 || failureCount > 0) {
		payload := map[string]any{
			"success":     successCount,
			"failed":      failureCount,
			"final_path":  lastOrganizedPath,
			"anime_title": lastOrganizedAnimeTitle,
			"episode":     lastOrganizedEpNum,
		}
		if washedCount > 0 {
			payload["washed_count"] = washedCount
			payload["imported_count"] = importedCount
			if importedCount == 0 {
				payload["washed"] = true
				payload["notify_handled"] = true
			}
		}
		s.bus.Publish(core.Event{
			Type:    core.EventFileOrganized,
			Payload: payload,
			Time:    time.Now(),
		})
	}

	if successCount > 0 || failureCount > 0 {
		if successCount == 0 {
			log.Printf("❌ 整理全部失败：共 %d 个文件失败", failureCount)
		} else if failureCount > 0 {
			log.Printf("⚠️  整理部分完成：成功 %d 个，失败 %d 个", successCount, failureCount)
		} else {
			log.Printf("✅ 整理完成：成功 %d 个", successCount)
		}
	}
}

// organizedAnime 保留整理路径所用标识，同时携带本地已有的刮削信息。
func organizedAnime(sub database.Subscription) core.Anime {
	id, provider := sub.MetadataID, sub.MetadataProvider
	if id == "" || provider == "" {
		id, provider = sub.MikanID, "mikan"
		if id == "" {
			id = sub.BangumiID
		}
	}
	return core.Anime{
		ID: id, Provider: provider, TitleCN: sub.TitleCN, TitleJP: sub.TitleJP, TitleEN: sub.TitleEN,
		Year: sub.Year, Season: sub.Season, Type: sub.AnimeType, TotalEps: sub.TotalEpisodes,
		Description: sub.Description, CoverURL: sub.CoverURL, SeriesID: sub.SeriesID,
		TMDBID: sub.TMDBID, IMDBID: sub.IMDBID,
	}
}
