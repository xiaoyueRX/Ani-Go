package api

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mcp"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notifier"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

// registerExtraMCPTools 将 Phase 2A/2B/2C/2D 的全部扩展 MCP 工具模块装配到 s.mcpServer。
// 保持 internal/api/server.go 最小 1 行接入，避免膨胀主文件。
func (s *Server) registerExtraMCPTools() {
	if s == nil || s.mcpServer == nil {
		return
	}

	// 共享删除互斥锁，确保核心 remove_subscription 与 API 删文件流程串行执行
	s.mcpServer.SetDeleteMu(&s.deleteMu)

	reloadNotifiers := func() {
		if s.notifyMgr != nil {
			s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
		}
	}

	// 模块 A: 订阅、多字幕组、番表、RSS/整理预览、归并、封面修复
	s.mcpServer.RegisterSubscriptionTools(mcp.SubscriptionDeps{
		TriggerSupplement: s.triggerSupplement,
		DeleteMu:          &s.deleteMu,
		// 注意：调用方（batch_delete_subscriptions）已持有 DeleteMu，此处严禁再次 Lock s.deleteMu 避免死锁
		DeleteSubscriptionFiles: func(ctx context.Context, subIDs []uint) (int, error) {
			if len(subIDs) == 0 || database.DB == nil {
				return 0, nil
			}
			var episodes []database.Episode
			if err := database.DB.WithContext(ctx).Where("subscription_id IN ?", subIDs).Find(&episodes).Error; err != nil {
				return 0, err
			}
			deleted := 0
			// deleteOwnedFiles 会按 hash 逐批调用 remove 软删对应 episodes（保证部分失败一致性）；
			// 调用方 batch_delete_subscriptions 在回调成功后跳过重复 DELETE SQL。
			remove := func(episodeIDs []uint) error {
				if err := database.DB.WithContext(ctx).Where("subscription_id IN ? AND id IN ?", subIDs, episodeIDs).Delete(&database.Episode{}).Error; err != nil {
					return err
				}
				deleted += len(episodeIDs)
				return nil
			}
			if failure := s.deleteOwnedFiles(ctx, episodes, remove); failure != nil {
				return deleted, errors.New(failure.message)
			}
			return deleted, nil
		},
		FetchMikanSubgroups: func(ctx context.Context, id string) ([]source.SubgroupInfo, error) {
			if s.mikanSrc == nil {
				return nil, errors.New("Mikan 服务未初始化")
			}
			return s.mikanSrc.FetchSubgroups(ctx, id)
		},
		FetchSchedule: func(ctx context.Context, src string, year, season int, refresh bool) (any, error) {
			snap, cacheState, err := s.getOrFetchSchedule(ctx, src, year, season, refresh)
			if err != nil {
				return nil, err
			}
			days := snap.Days
			var subs []database.Subscription
			if database.DB != nil && database.DB.WithContext(ctx).Find(&subs).Error == nil {
				days, _ = scheduleSubscriptions(days, subs)
			}
			outYear, outSeason := year, season
			if snap.FallbackYear > 0 {
				outYear = snap.FallbackYear
			}
			if snap.FallbackSeason > 0 {
				outSeason = snap.FallbackSeason
			}
			return map[string]any{
				"source":          src,
				"year":            outYear,
				"season":          outSeason,
				"fallback_source": snap.FallbackSource,
				"cache_state":     cacheState,
				"days":            days,
			}, nil
		},
		PreviewRSS: s.previewRSSForMCP,
		Organizer:  s.organizer,
		TMDBProvider: func() *metadata.TMDBProvider {
			return s.resolveTMDBProvider()
		}(),
		CountCoversNeedingHeal: func(ctx context.Context) (int, error) {
			return countSubscriptionCoversNeedingHeal(ctx).TotalNeedsHeal, nil
		},
		HealCovers: func(ctx context.Context, includeMikan bool) (any, error) {
			checked, healed := s.HealMissingSubscriptionCovers(ctx, includeMikan)
			remaining := countSubscriptionCoversNeedingHeal(ctx).TotalNeedsHeal
			return map[string]any{
				"checked":   checked,
				"healed":    healed,
				"remaining": remaining,
			}, nil
		},
	})

	// 模块 B: 剧集、审核、整理重试、文件校验与恢复
	s.mcpServer.RegisterEpisodeTools(mcp.EpisodeDeps{
		DeleteMu:      &s.deleteMu,
		Organizer:     s.organizer,
		RetryOrganize: s.retryOrganizeForMCP,
		// 注意：调用方（batch_delete_episodes）已持有 DeleteMu，此处直接调用 deleteOwnedFiles 避免死锁
		DeleteEpisodeFiles: func(ctx context.Context, subID uint, episodes []database.Episode) (int, error) {
			if len(episodes) == 0 || database.DB == nil {
				return 0, nil
			}
			deleted := 0
			// deleteOwnedFiles 会按 hash 逐批调用 remove 软删对应 episodes（保证部分失败一致性）；
			// 调用方 batch_delete_episodes 在回调成功后跳过重复 DELETE SQL。
			remove := func(episodeIDs []uint) error {
				if err := database.DB.WithContext(ctx).Where("subscription_id = ? AND id IN ?", subID, episodeIDs).Delete(&database.Episode{}).Error; err != nil {
					return err
				}
				deleted += len(episodeIDs)
				return nil
			}
			if failure := s.deleteOwnedFiles(ctx, episodes, remove); failure != nil {
				return deleted, errors.New(failure.message)
			}
			return deleted, nil
		},
		RestoreEpisodeFile: func(ctx context.Context, sub database.Subscription, ep database.Episode, confirmUnmarkedVolume bool) (any, error) {
			if err := s.restoreEpisodeFile(ctx, uint64(sub.ID), uint64(ep.ID), confirmUnmarkedVolume); err != nil {
				return nil, err
			}
			return map[string]any{
				"subscription_id": sub.ID,
				"episode_id":      ep.ID,
				"restored":        true,
			}, nil
		},
	})

	// 模块 C: 下载队列与自动清种
	s.mcpServer.RegisterDownloadTools(mcp.DownloadToolsDeps{
		Downloader:      s.downloader,
		DeleteMu:        &s.deleteMu,
		SettingsMu:      &s.settingsMu,
		ReloadIntervals: s.reloadIntervals,
	})

	// 模块 D1: 自动洗版 AutoWash
	s.mcpServer.RegisterWashTools(mcp.WashDeps{
		Downloader: s.downloader,
		DeleteMu:   &s.deleteMu,
		SettingsMu: &s.settingsMu,
	})

	// 模块 D2: 远程中转 Remote Relay
	s.mcpServer.RegisterRelayTools(mcp.RelayDeps{
		Manager: s.relayManager,
	})

	// 模块 D3: 媒体库双向同步与 Bangumi
	s.mcpServer.RegisterMediaSyncTools(mcp.MediaSyncDeps{
		SettingsMu:         &s.settingsMu,
		ResolveBGMProvider: func() *metadata.BGMTVProvider { return s.resolveLiveBGMProvider("") },
		NotifyBGMToken401:  s.notifyBGMToken401,
		ReloadIntervals:    s.reloadIntervals,
		TryAcquireMediaSync: func() (func(), bool) {
			if !s.mediaSyncRunning.CompareAndSwap(false, true) {
				return nil, false
			}
			return func() { s.mediaSyncRunning.Store(false) }, true
		},
	})

	// 模块 E: 插件扩展与 115 STRM
	var strmResolver cloud115.StrmPathResolver
	if s.organizer != nil {
		strmResolver = func(ctx context.Context, filePath string, anime core.Anime, episode core.Episode) (cloud115.StrmPathPlan, error) {
			plan, err := s.organizer.Preview(ctx, filePath, anime, episode)
			if err != nil {
				return cloud115.StrmPathPlan{}, err
			}
			return cloud115.StrmPathPlan{
				RenderedPath: plan.RenderedPath,
				FinalPath:    plan.FinalPath,
			}, nil
		}
	}
	s.mcpServer.RegisterPluginsCloud115Tools(mcp.PluginsCloud115Deps{
		PluginManager:    s.pluginManager,
		PluginReloadMu:   &s.pluginReloadMu,
		SettingsMu:       &s.settingsMu,
		ReloadNotifiers:  reloadNotifiers,
		ReloadIntervals:  s.reloadIntervals,
		StrmPathResolver: strmResolver,
		TaskParser:       s.taskParser,
	})

	// 模块 F: 通知渠道、模板、日志统计与站内告警中心
	s.mcpServer.RegisterNotificationTools(mcp.NotificationDeps{
		NotifyBus:            s.notifyBus(),
		NotifyMgr:            s.notifyMgr,
		ReloadNotifiers:      reloadNotifiers,
		TestExtendedNotifier: s.testExtendedNotifier,
	})

	// 模块 G: 系统运维与排障
	s.mcpServer.RegisterOpsTools(mcp.OpsDeps{
		LogPath:            s.logPath,
		Version:            s.version,
		BackupManager:      s.backupManager,
		PluginManager:      s.pluginManager,
		MikanSource:        s.mikanSrc,
		ResolveBGMProvider: func() *metadata.BGMTVProvider { return s.resolveLiveBGMProvider("") },
		GetCacheStats:      func() any { return s.buildCacheStatsResponse() },
		AfterRestoreReload: s.afterRestoreReloadForMCP,
		SettingsMu:         &s.settingsMu,
	})

	// 模块 H: MCP 专属治理工具
	s.mcpServer.RegisterGovernanceExtraTools(mcp.GovernanceExtraDeps{
		Downloader:         s.downloader,
		DeleteMu:           &s.deleteMu,
		MikanSource:        s.mikanSrc,
		ResolveBGMProvider: func() *metadata.BGMTVProvider { return s.resolveLiveBGMProvider("") },
		PluginManager:      s.pluginManager,
		NotifyBus:          s.notifyBus(),
		GetCacheStats:      func() any { return s.buildCacheStatsResponse() },
		Version:            s.version,
	})
}

// TODO(merge-phase102): 合入 Phase 102 后需补加 s.reloadTMDBProvider()
func (s *Server) afterRestoreReloadForMCP(ctx context.Context) error {
	var errs []string
	if err := loadCustomPatternsFromDB(); err != nil {
		log.Printf("⚠️  [MCP] 恢复备份后重载自定义正则失败: %v", err)
		errs = append(errs, "自定义正则: "+err.Error())
	}
	if s.notifyMgr != nil {
		s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
		if err := s.notifyMgr.ReloadTemplates(); err != nil {
			log.Printf("⚠️  [MCP] 恢复备份后重载通知模板失败: %v", err)
			errs = append(errs, "通知模板: "+err.Error())
		}
	}
	if database.DB != nil {
		if vals, err := settingValues(database.DB.WithContext(ctx)); err != nil {
			log.Printf("⚠️  [MCP] 恢复备份后读取设置失败: %v", err)
			errs = append(errs, "读取设置: "+err.Error())
		} else {
			s.reloadDownloader(configuredDownloaders(vals))
			s.reloadSourceAndMetadata(vals["MIKAN_DOMAIN"], true, true)
		}
	}
	if s.backupManager != nil {
		if err := s.backupManager.ReloadSchedule(); err != nil {
			log.Printf("⚠️  [MCP] 恢复备份后重载定时备份计划失败: %v", err)
			errs = append(errs, "定时备份: "+err.Error())
		}
	}
	if s.reloadIntervals != nil {
		s.reloadIntervals()
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func (s *Server) retryOrganizeForMCP(ctx context.Context, ep database.Episode, season *int, number *float32, confirmMovie bool) (any, error) {
	if database.DB == nil {
		return nil, errors.New("数据库不可用")
	}
	if ep.Status != database.EpisodeNeedsReview {
		return nil, errors.New("记录已不处于复核状态")
	}
	kind := ""
	switch {
	case (season != nil || number != nil) && confirmMovie:
		return nil, errors.New("季集赋号与电影正片确认不能同时指定")
	case season != nil || number != nil:
		if season == nil || number == nil || *season <= 0 || *number <= 0 {
			return nil, errors.New("请同时提供有效的季号和集号（均须大于 0）")
		}
		kind = database.ReviewEpisodeIdentity
	case confirmMovie:
		kind = database.ReviewMovieSelection
	}
	recheck := kind == "" && ep.ReviewKind != "" && ep.CanRetryOrganization()
	if ep.ReviewKind != kind && !recheck {
		switch ep.ReviewKind {
		case database.ReviewEpisodeIdentity:
			return nil, errors.New("请核对源文件后指定季号和集号")
		case database.ReviewMovieSelection:
			return nil, errors.New("请单独确认该源文件是电影正片")
		default:
			return nil, errors.New("此记录只能重新校验文件")
		}
	}

	db := database.DB.WithContext(ctx)
	update := ep.OrganizationSnapshot(db)
	updates := map[string]any{"status": "downloaded", "review_reason": "", "review_kind": ""}
	if recheck {
		updates["review_kind"] = ep.ReviewKind
		updates["confirmed_identity"] = ""
		updates["number"] = 0
	} else if kind != "" {
		if ep.ConfirmationSignature(kind) == "" || !currentReviewSource(ep) {
			return nil, errors.New("源文件证据不足或已变化，请重新核验文件")
		}
		if kind == database.ReviewEpisodeIdentity {
			ep.Season, ep.Number = *season, *number
			updates["season"] = ep.Season
		} else {
			ep.Number = 0
		}
		updates["number"] = ep.Number
		updates["confirmed_identity"] = ep.ConfirmationSignature(kind)
		other := db.Model(&database.Episode{}).Select("1").Where("id <> ?", ep.ID)
		if ep.TorrentHash != "" {
			key := database.EpisodeFileReservationKey(ep.SubscriptionID, ep.TorrentHash, ep.SourceFile)
			other = other.Where("reservation_key = ?", key)
			updates["reservation_key"] = key
		} else {
			other = other.Unscoped().Where("final_path = ?", ep.FinalPath)
			updates["reservation_key"] = nil
		}
		update = update.Where("NOT EXISTS (?)", other)
	}
	res := update.Updates(updates)
	if res.Error != nil {
		return nil, errors.New("无法重新安排整理")
	}
	if res.RowsAffected != 1 {
		return nil, errors.New("记录已变化，或该源文件已被其他记录占用")
	}
	return map[string]any{"episode_id": ep.ID, "status": "downloaded"}, nil
}

func (s *Server) previewRSSForMCP(ctx context.Context, rssURL string, limit int) (any, error) {
	targetURL := strings.TrimSpace(rssURL)
	if err := validatePublicRSSURL(targetURL); err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	urlsToTry := []string{targetURL}
	if u, err := url.Parse(targetURL); err == nil && (strings.Contains(u.Host, "mikanani.me") || strings.Contains(u.Host, "mikanime.tv")) {
		for _, m := range []string{"mikanime.tv", "mikanani.me"} {
			alt := *u
			alt.Host = m
			if cand := alt.String(); cand != targetURL {
				urlsToTry = append(urlsToTry, cand)
			}
		}
	}

	client := rssPreviewClientFactory()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("重定向次数过多")
		}
		return validatePublicRSSURL(req.URL.String())
	}

	var resp *http.Response
	var lastErr error
	for _, tryURL := range urlsToTry {
		req, err := http.NewRequestWithContext(callCtx, http.MethodGet, tryURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Ani-Go RSS-Inspector)")
		r, err := client.Do(req)
		if err == nil && r.StatusCode == http.StatusOK {
			resp = r
			break
		}
		if r != nil {
			r.Body.Close()
			lastErr = fmt.Errorf("RSS 服务器返回状态码: %d", r.StatusCode)
		} else {
			lastErr = err
		}
	}
	if resp == nil {
		return nil, fmt.Errorf("拉取 RSS 内容失败: %v", lastErr)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 5*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("读取 RSS 数据失败: %w", err)
	}
	type rssItem struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		PubDate     string `xml:"pubDate"`
		Description string `xml:"description"`
		Enclosure   struct {
			URL    string `xml:"url,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"enclosure"`
		Torrent struct {
			MagnetURI string `xml:"magnetURI"`
		} `xml:"torrent"`
	}
	var parsed struct {
		Channel struct {
			Title string    `xml:"title"`
			Items []rssItem `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("解析 RSS XML 失败: %w", err)
	}
	items := make([]rssPreviewItem, 0, len(parsed.Channel.Items))
	for _, it := range parsed.Channel.Items {
		if limit > 0 && len(items) >= limit {
			break
		}
		info := source.ParseMikanTitle(it.Title)
		magnet := it.Torrent.MagnetURI
		if magnet == "" && strings.HasPrefix(it.Enclosure.URL, "magnet:") {
			magnet = it.Enclosure.URL
		}
		items = append(items, rssPreviewItem{
			Title:       it.Title,
			Link:        it.Link,
			PubDate:     it.PubDate,
			Magnet:      magnet,
			Size:        it.Enclosure.Length,
			ParsedTitle: info.Title,
			Episode:     info.Episode,
			Season:      info.Season,
			Subgroup:    info.Subgroup,
			Resolution:  info.Resolution,
			IsBatch:     info.IsBatch,
			IsSpecial:   info.IsSpecial,
		})
	}
	return map[string]any{
		"success": true,
		"feed":    map[string]any{"title": parsed.Channel.Title, "url": targetURL},
		"total":   len(items),
		"items":   items,
	}, nil
}
