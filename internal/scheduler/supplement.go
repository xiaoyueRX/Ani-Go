package scheduler

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

// pollSupplement 执行补全扫描：查找集数不完整的订阅，爬取历史种子补全
func (s *Scheduler) pollSupplement(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	default:
	}
	if !s.pollSupplementRunning.CompareAndSwap(false, true) {
		log.Println("⏳ 上一轮追番补全检查尚未完成，跳过本次触发")
		return
	}
	defer s.pollSupplementRunning.Store(false)

	log.Println("🔍 开始补全扫描...")

	var subs []database.Subscription
	db := database.DB.WithContext(ctx)
	if err := db.Where("enabled = ?", true).Find(&subs).Error; err != nil {
		log.Printf("读取待补全订阅失败: %v", err)
		return
	}
	ids := make([]uint, 0, len(subs))
	for _, sub := range subs {
		ids = append(ids, sub.ID)
	}
	counts, err := database.FinishedEpisodeCounts(db, ids)
	if err != nil {
		log.Printf("读取补全进度失败: %v", err)
		return
	}
	for i := range subs {
		sub := &subs[i]
		count := counts[sub.ID]
		if count != sub.CurrentEpisodes || (sub.TotalEpisodes > 0 && sub.Completed != (count >= sub.TotalEpisodes)) {
			current, err := database.SyncEpisodeProgress(db, sub.ID, true)
			if err != nil {
				log.Printf("修复订阅进度失败: %v", err)
				return
			}
			sub.CurrentEpisodes = current
			if sub.TotalEpisodes > 0 {
				sub.Completed = current >= sub.TotalEpisodes
			}
		}
	}

	if len(subs) == 0 {
		log.Println("✅ 补全扫描完成: 无需补全的订阅")
		return
	}

	// 过滤：(未完结 AND 集数不足) OR (已完结但本地 organized 集数少于总集数)
	var targets []database.Subscription
	for _, sub := range subs {
		// 情况 1: 未完结且集数不足
		if !sub.Completed && (sub.TotalEpisodes == 0 || sub.CurrentEpisodes < sub.TotalEpisodes) {
			targets = append(targets, sub)
			continue
		}
		// 情况 2: 虽然标记为已完结，但本地 organized 的集数依然少于总集数（可能用户手动删除了文件或之前下载不全）
		if sub.Completed && sub.TotalEpisodes > 0 && sub.CurrentEpisodes < sub.TotalEpisodes {
			log.Printf("ℹ️  订阅 [%s] 虽然已完结，但本地集数 (%d/%d) 不全，加入补全扫描", sub.TitleCN, sub.CurrentEpisodes, sub.TotalEpisodes)
			targets = append(targets, sub)
		}
	}

	if len(targets) == 0 {
		log.Println("✅ 补全扫描完成: 所有订阅集数已齐备")
		return
	}

	log.Printf("📋 发现 %d 个需要补全的订阅", len(targets))

	for i, sub := range targets {
		if ctx.Err() != nil {
			return
		}
		if i > 0 {
			if delay := s.nextSupplementJitter(); delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					return
				case <-timer.C:
				}
			}
		}
		s.supplementOne(ctx, sub)
	}

	log.Println("✅ 补全扫描完成")
}

// TriggerSupplement 对单个订阅执行补全扫描（供 API 调用）
func (s *Scheduler) TriggerSupplement(ctx context.Context, subID uint) error {
	ctx, finish, err := s.beginWork(ctx)
	if err != nil {
		return err
	}
	defer finish()
	var sub database.Subscription
	if err := database.DB.WithContext(ctx).First(&sub, subID).Error; err != nil {
		return err
	}
	if sub.Enabled != nil && !*sub.Enabled {
		return fmt.Errorf("订阅 %d 已停用", subID)
	}
	return s.supplementOne(ctx, sub)
}

// supplementOne 对单个订阅执行补全逻辑
type supplementRun struct {
	done chan struct{}
	err  error
}

func (s *Scheduler) supplementOne(ctx context.Context, sub database.Subscription) error {
	s.runMu.Lock()
	if previous := s.scans[sub.ID]; previous != nil {
		s.runMu.Unlock()
		select {
		case <-previous.done:
			return previous.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if s.scans == nil {
		s.scans = make(map[uint]*supplementRun)
	}
	run := &supplementRun{done: make(chan struct{})}
	s.scans[sub.ID] = run
	s.runMu.Unlock()
	defer func() { s.runMu.Lock(); delete(s.scans, sub.ID); close(run.done); s.runMu.Unlock() }()
	run.err = s.scanSubscription(ctx, sub)
	return run.err
}

func (s *Scheduler) scanSubscription(ctx context.Context, sub database.Subscription) (scanErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	// 多季同名时，仅凭片名无法判断未标季号的资源或数据源的搜索结果属于哪一季。
	// 有明确的站点 ID 时，仍可按该 ID 匹配。
	var peer database.Subscription
	matches := database.DB.WithContext(ctx).Where("enabled = ? AND title_cn = ? AND id <> ? AND COALESCE(NULLIF(season, 0), 1) <> ?", true, sub.TitleCN, sub.ID, max(1, sub.Season)).Select("id").Limit(1).Find(&peer)
	if matches.Error != nil {
		return matches.Error
	}
	multipleSeasons := matches.RowsAffected != 0
	if !multipleSeasons {
		current, err := s.resolveSubscriptionIDs(ctx, &sub)
		if err != nil || !current {
			return err
		}
	}
	if id := s.subscriptionMetadataID(sub); id != "" {
		getCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var anime core.Anime
		var err error
		if md, ok := s.metadataProvider.(core.SeasonMetadataProvider); ok {
			anime, err = md.GetAnimeForSeason(getCtx, id, max(1, sub.Season))
		} else {
			anime, err = s.metadataProvider.GetAnime(getCtx, id)
		}
		cancel()
		if err == nil {
			updates := map[string]interface{}{}
			if sub.MetadataID == "" {
				updates["metadata_id"] = id
			}
			if sub.TotalEpisodes == 0 && anime.TotalEps > 0 {
				updates["total_episodes"] = gorm.Expr("COALESCE(NULLIF(total_episodes, 0), ?)", anime.TotalEps)
			}
			if sub.Year == 0 && anime.Year > 0 {
				updates["year"] = anime.Year
			}
			if sub.AnimeType == "" && anime.Type != "" {
				updates["anime_type"] = anime.Type
			}
			if sub.Description == "" && anime.Description != "" {
				updates["description"] = anime.Description
			}
			if sub.CoverURL == "" && anime.CoverURL != "" {
				updates["cover_url"] = anime.CoverURL
			}
			if sub.MetadataProvider == "" {
				updates["metadata_provider"] = s.metadataProvider.Name()
			}
			if sub.TMDBID == "" && anime.TMDBID != "" {
				updates["tmdb_id"] = anime.TMDBID
			}
			if sub.IMDBID == "" && anime.IMDBID != "" {
				updates["imdb_id"] = anime.IMDBID
			}

			if len(updates) > 0 {
				saved := database.DB.WithContext(ctx).Model(&sub).
					Where("COALESCE(NULLIF(season, 0), 1) = ? AND COALESCE(metadata_id, '') = ? AND COALESCE(metadata_provider, '') = ? AND COALESCE(tmdb_id, '') = ?",
						max(1, sub.Season), sub.MetadataID, sub.MetadataProvider, sub.TMDBID).
					Clauses(clause.Returning{}).Updates(updates)
				if saved.Error != nil || saved.RowsAffected == 0 {
					return saved.Error
				}
				log.Printf("✅ 已通过 %s 补全订阅 [%s] 的元数据", s.metadataProvider.Name(), sub.TitleCN)
			}
		}
	} else if sub.MikanID != "" {
		// 兜底：如果没配 metadataProvider，或者 BGM 获取失败，尝试从 Mikan 页面直接抓取
		if mikan := source.MikanFrom(s.source); mikan != nil {
			info, err := mikan.GetAnimeInfo(ctx, sub.MikanID)
			if err == nil {
				updates := map[string]interface{}{}
				if sub.TotalEpisodes == 0 && info.TotalEpisodes > 0 {
					updates["total_episodes"] = info.TotalEpisodes
				}
				if sub.Year == 0 && info.Year > 0 {
					updates["year"] = info.Year
				}
				if len(updates) > 0 {
					database.DB.Model(&sub).Updates(updates)
					log.Printf("✅ 已通过 Mikan 详情页补全订阅 [%s] 的元数据: %+v", sub.TitleCN, updates)
				}
			}
		}
	}

	filter := buildFilter(sub)

	newCount := 0
	currentEpisodes := sub.CurrentEpisodes
	if s.bus != nil {
		s.bus.Publish(core.Event{
			Type: core.EventSupplementTriggered,
			Payload: map[string]any{
				"subscription_id": sub.ID,
				"bangumi_id":      sub.BangumiID,
				"title":           sub.TitleCN,
			},
			Time: time.Now(),
		})
		defer func() {
			data := map[string]any{
				"subscription_id": sub.ID, "title": sub.TitleCN, "new_count": newCount,
				"current_episodes": currentEpisodes, "total_episodes": sub.TotalEpisodes,
			}
			if scanErr != nil {
				data["error"] = scanErr.Error()
			}
			s.bus.Publish(core.Event{Type: core.EventSupplementCompleted, Time: time.Now(), Payload: data})
		}()
	}

	items, err := s.source.FetchHistory(ctx, sub.MikanID, filter)
	if err != nil {
		scanErr = err
		log.Printf("❌ 获取历史种子失败 [%s]: %v", sub.TitleCN, err)
		return
	}

	log.Printf("ℹ️  补全 [%s]: 获取到 %d 个历史种子", sub.TitleCN, len(items))

	if s.bus != nil {
		s.bus.Publish(core.Event{
			Type: "supplement.progress",
			Payload: map[string]any{
				"subscription_id": sub.ID,
				"title":           sub.TitleCN,
				"stage":           "fetched",
				"count":           len(items),
				"message":         fmt.Sprintf("获取到 %d 个种子，准备筛选...", len(items)),
			},
			Time: time.Now(),
		})
	}

	candidates := make([]core.TorrentItem, 0, len(items))
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if multipleSeasons {
			if strings.EqualFold(item.SourceName, "Mikan") && sub.MikanID != "" {
				if item.BangumiID != "" && item.BangumiID != sub.MikanID {
					continue
				}
			} else {
				episode := parser.ExtractEpisodeDetailed(item.Title)
				if !episode.ExplicitSeason || episode.Season != max(1, sub.Season) {
					continue
				}
			}
		}
		if matchesHistoryRelease(item, sub, filter) {
			candidates = append(candidates, item)
		}
	}

	known := prefetchKnownReleases(ctx, candidates)
	for _, item := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if known.hasURL(item.URL) || known.hasHash(item.InfoHash) {
			continue
		}

		season, epNum := s.resolveSubscriptionEpisode(ctx, item, sub)
		added, err := s.enqueue(ctx, sub, item, season, epNum)
		if err != nil {
			scanErr = err
			log.Printf("添加补全下载失败 [%s]: %v", item.Title, err)
			continue
		}
		if !added {
			continue
		}
		known.mark(item)

		if s.bus != nil {
			s.bus.Publish(core.Event{
				Type: "supplement.progress",
				Payload: map[string]any{
					"subscription_id": sub.ID,
					"title":           sub.TitleCN,
					"stage":           "added",
					"message":         fmt.Sprintf("已添加下载: %s", item.Title),
				},
				Time: time.Now(),
			})
		}
		newCount++
	}

	if newCount > 0 {
		log.Printf("✅ 补全 [%s]: 新增 %d 个下载", sub.TitleCN, newCount)
	}

	currentEpisodes, err = database.SyncEpisodeProgress(database.DB.WithContext(ctx), sub.ID, true)
	if err != nil {
		scanErr = err
		log.Printf("更新订阅 %d 补全进度失败: %v", sub.ID, err)
	}
	return scanErr
}

func (s *Scheduler) nextSupplementJitter() time.Duration {
	if s.supplementJitter != nil {
		return s.supplementJitter()
	}
	return 300*time.Millisecond + time.Duration(rand.IntN(201))*time.Millisecond
}
