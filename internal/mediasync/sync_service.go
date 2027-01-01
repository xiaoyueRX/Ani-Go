package mediasync

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SyncActionItem 记录单集同步明细，用于前端展示与日志追溯
type SyncActionItem struct {
	Direction    string `json:"direction"`
	SeriesTitle  string `json:"series_title"`
	Season       int    `json:"season"`
	Episode      int    `json:"episode"`
	BGMSubjectID string `json:"bgm_subject_id,omitempty"`
	BGMEpisodeID int    `json:"bgm_episode_id,omitempty"`
	Status       string `json:"status"` // synced | skipped | failed
	Reason       string `json:"reason,omitempty"`
}

// SyncReport 为一次双向同步执行的完整摘要报告
type SyncReport struct {
	StartedAt        time.Time        `json:"started_at"`
	FinishedAt       time.Time        `json:"finished_at"`
	Adapter          AdapterType      `json:"adapter"`
	Direction        string           `json:"direction"`
	BGMTokenStatus   string           `json:"bgm_token_status"`
	FetchedWatched   int              `json:"fetched_watched"`
	MatchedLocal     int              `json:"matched_local"`
	PushedToBGM      int              `json:"pushed_to_bgm"`
	PulledFromBGM    int              `json:"pulled_from_bgm"`
	AlignedToMedia   int              `json:"aligned_to_media"`
	SkippedDuplicate int              `json:"skipped_duplicate"`
	SkippedUnmapped  int              `json:"skipped_unmapped"`
	FailedCount      int              `json:"failed_count"`
	Warnings         []string         `json:"warnings,omitempty"`
	Errors           []string         `json:"errors,omitempty"`
	Details          []SyncActionItem `json:"details,omitempty"`
	Message          string           `json:"message"`
}

// RunSync 执行一次完整的媒体服务器与 Bangumi 双向进度同步（带幂等历史防重复提交）
func RunSync(ctx context.Context, db *gorm.DB, cfg Config, adapter MediaServerAdapter, bgm BGMClient) (SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	started := nowSource().UTC()
	direction := cfg.SyncDirection
	if direction != DirectionPush && direction != DirectionBidirectional {
		direction = DirectionBidirectional
	}
	report := SyncReport{
		StartedAt: started,
		Adapter:   cfg.Adapter,
		Direction: direction,
		Warnings:  []string{},
		Errors:    []string{},
		Details:   []SyncActionItem{},
	}

	if db == nil {
		report.FinishedAt = nowSource().UTC()
		report.Message = "数据库未就绪"
		return report, fmt.Errorf("数据库未就绪")
	}
	// 防御性确保同步历史表存在（兼容最小化单测 DB）
	if !db.Migrator().HasTable(&database.MediaSyncHistory{}) {
		if err := db.AutoMigrate(&database.MediaSyncHistory{}); err != nil {
			report.FinishedAt = nowSource().UTC()
			return report, err
		}
	}

	if adapter == nil || adapter.Type() == AdapterDisabled {
		report.BGMTokenStatus = LoadBGMTokenStatus(db, bgm != nil && bgm.HasUserToken()).Status
		report.FinishedAt = nowSource().UTC()
		report.Message = "媒体服务器适配器已停用，跳过本次同步"
		saveLastSyncReport(db, report)
		return report, nil
	}

	// 1. 拉取媒体服务器已看剧集
	watchedList, err := adapter.FetchWatchedEpisodes(ctx)
	if err != nil {
		report.FinishedAt = nowSource().UTC()
		report.BGMTokenStatus = LoadBGMTokenStatus(db, bgm != nil && bgm.HasUserToken()).Status
		report.Errors = append(report.Errors, sanitizeError(err))
		report.Message = fmt.Sprintf("从 %s 拉取观看进度失败", adapter.Name())
		saveLastSyncReport(db, report)
		return report, err
	}
	report.FetchedWatched = len(watchedList)

	// 2. 加载本地订阅与剧集，建立匹配索引
	var subs []database.Subscription
	if err := db.Find(&subs).Error; err != nil {
		report.FinishedAt = nowSource().UTC()
		return report, err
	}
	var allEpisodes []database.Episode
	if err := db.Find(&allEpisodes).Error; err != nil {
		report.FinishedAt = nowSource().UTC()
		return report, err
	}
	matcher := buildLocalMatcher(subs, allEpisodes)

	// 记录媒体服务器已看集合（用于双向回写去重）
	mediaWatchedKeys := make(map[string]bool, len(watchedList))

	// 检查 Bangumi Token 是否可用
	bgmAvailable := bgm != nil && bgm.HasUserToken()
	if bgmAvailable {
		st := LoadBGMTokenStatus(db, true)
		report.BGMTokenStatus = st.Status
	} else {
		report.BGMTokenStatus = BGMTokenStatusUnconfigured
		report.Warnings = append(report.Warnings, "未配置 Bangumi Token，仅更新本地已看状态，跳过 Bangumi 点格子")
	}

	bgmEpisodesCache := make(map[string][]metadata.BGMUserEpisode)
	ensuredCollection := make(map[string]bool)
	bgmTokenExpiredNow := false

	// 3. 方向一：媒体服务器 -> 本地已看标记 & Bangumi 点格子
	for _, item := range watchedList {
		if ctx.Err() != nil {
			report.FinishedAt = nowSource().UTC()
			return report, ctx.Err()
		}
		if !item.Watched || item.Episode <= 0 {
			continue
		}
		season := item.Season
		if season <= 0 {
			season = 1
		}

		sub, matched := matcher.matchWatched(item)
		var subID uint
		subjectID := strings.TrimSpace(item.BangumiID)
		if matched {
			report.MatchedLocal++
			subID = sub.ID
			markLocalEpisodeWatched(db, sub.ID, season, item.Episode, item.WatchedAt)
			if subjectID == "" {
				subjectID = sub.BGMSubjectID()
			}
			mediaWatchedKeys[watchedKey(sub.ID, season, item.Episode)] = true
		}
		if subjectID != "" {
			mediaWatchedKeys[subjectWatchedKey(subjectID, item.Episode)] = true
		}

		if !bgmAvailable || bgmTokenExpiredNow {
			continue
		}
		if subjectID == "" {
			report.SkippedUnmapped++
			report.Details = append(report.Details, SyncActionItem{
				Direction:   "media_to_bgm",
				SeriesTitle: item.SeriesTitle,
				Season:      season,
				Episode:     item.Episode,
				Status:      "skipped",
				Reason:      "missing_bgm_subject_id",
			})
			continue
		}

		syncKey := fmt.Sprintf("media_to_bgm:%s:s%d:e%d", subjectID, season, item.Episode)
		if hasSyncedHistory(db, syncKey) {
			report.SkippedDuplicate++
			report.Details = append(report.Details, SyncActionItem{
				Direction:    "media_to_bgm",
				SeriesTitle:  item.SeriesTitle,
				Season:       season,
				Episode:      item.Episode,
				BGMSubjectID: subjectID,
				Status:       "skipped",
				Reason:       "already_synced",
			})
			continue
		}

		bgmEps, ok := bgmEpisodesCache[subjectID]
		if !ok {
			fetched, err := bgm.GetUserSubjectEpisodes(ctx, subjectID)
			if err != nil {
				if errors.Is(err, metadata.ErrBGMUnauthorized) {
					bgmTokenExpiredNow = true
					report.BGMTokenStatus = BGMTokenStatusExpired
					MarkBGMTokenExpired(db, 401, err, "sync")
					report.Errors = append(report.Errors, "Bangumi Token 已失效 (401)，已中止后续点格子写入")
					break
				}
				report.FailedCount++
				report.Errors = append(report.Errors, fmt.Sprintf("获取 BGM 剧集失败 (subject=%s): %s", subjectID, sanitizeError(err)))
				continue
			}
			bgmEpisodesCache[subjectID] = fetched
			bgmEps = fetched
		}

		targetBGMEp, foundEp := findBGMEpisodeByNumber(bgmEps, item.Episode)
		if !foundEp {
			report.SkippedUnmapped++
			report.Details = append(report.Details, SyncActionItem{
				Direction:    "media_to_bgm",
				SeriesTitle:  item.SeriesTitle,
				Season:       season,
				Episode:      item.Episode,
				BGMSubjectID: subjectID,
				Status:       "skipped",
				Reason:       "bgm_episode_not_found",
			})
			continue
		}

		if targetBGMEp.UserStatus == 2 {
			// Bangumi 远端已看过：记录同步历史确保后续幂等，不重复发写请求
			if err := recordSyncHistory(db, database.MediaSyncHistory{
				SyncKey:        syncKey,
				Direction:      "media_to_bgm",
				Adapter:        string(adapter.Type()),
				SubscriptionID: subID,
				BGMSubjectID:   subjectID,
				BGMEpisodeID:   targetBGMEp.EpisodeID,
				SeriesTitle:    firstNonEmpty(item.SeriesTitle, sub.TitleCN),
				Season:         season,
				Episode:        item.Episode,
				Status:         "synced",
				Message:        "already_watched_on_bgm",
				WatchedAt:      item.WatchedAt,
				SyncedAt:       nowSource().UTC(),
			}); err != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf("写入同步历史失败 (%s E%d): %s", subjectID, item.Episode, sanitizeError(err)))
			}
			report.SkippedDuplicate++
			report.Details = append(report.Details, SyncActionItem{
				Direction:    "media_to_bgm",
				SeriesTitle:  firstNonEmpty(item.SeriesTitle, sub.TitleCN),
				Season:       season,
				Episode:      item.Episode,
				BGMSubjectID: subjectID,
				BGMEpisodeID: targetBGMEp.EpisodeID,
				Status:       "skipped",
				Reason:       "already_watched_on_bgm",
			})
			continue
		}

		if !ensuredCollection[subjectID] {
			if err := bgm.EnsureSubjectCollection(ctx, subjectID, 3); err != nil {
				if errors.Is(err, metadata.ErrBGMUnauthorized) {
					bgmTokenExpiredNow = true
					report.BGMTokenStatus = BGMTokenStatusExpired
					MarkBGMTokenExpired(db, 401, err, "sync")
					report.Errors = append(report.Errors, "Bangumi Token 已失效 (401)，已中止后续点格子写入")
					break
				}
				report.Warnings = append(report.Warnings, fmt.Sprintf("确保 BGM 追番收藏失败 (subject=%s): %s", subjectID, sanitizeError(err)))
			} else {
				ensuredCollection[subjectID] = true
			}
		}

		if err := bgm.UpdateEpisodeCollection(ctx, targetBGMEp.EpisodeID, 2); err != nil {
			if errors.Is(err, metadata.ErrBGMUnauthorized) {
				bgmTokenExpiredNow = true
				report.BGMTokenStatus = BGMTokenStatusExpired
				MarkBGMTokenExpired(db, 401, err, "sync")
				report.Errors = append(report.Errors, "Bangumi Token 已失效 (401)，已中止后续点格子写入")
				break
			}
			report.FailedCount++
			report.Errors = append(report.Errors, fmt.Sprintf("BGM 点格子失败 (%s E%d): %s", subjectID, item.Episode, sanitizeError(err)))
			report.Details = append(report.Details, SyncActionItem{
				Direction:    "media_to_bgm",
				SeriesTitle:  firstNonEmpty(item.SeriesTitle, sub.TitleCN),
				Season:       season,
				Episode:      item.Episode,
				BGMSubjectID: subjectID,
				BGMEpisodeID: targetBGMEp.EpisodeID,
				Status:       "failed",
				Reason:       sanitizeError(err),
			})
			continue
		}

		// 更新内存缓存中的状态，防止同一批次内重复提交
		updateCachedBGMEpisodeStatus(bgmEpisodesCache[subjectID], targetBGMEp.EpisodeID, 2)
		if err := recordSyncHistory(db, database.MediaSyncHistory{
			SyncKey:        syncKey,
			Direction:      "media_to_bgm",
			Adapter:        string(adapter.Type()),
			SubscriptionID: subID,
			BGMSubjectID:   subjectID,
			BGMEpisodeID:   targetBGMEp.EpisodeID,
			SeriesTitle:    firstNonEmpty(item.SeriesTitle, sub.TitleCN),
			Season:         season,
			Episode:        item.Episode,
			Status:         "synced",
			Message:        "pushed_to_bgm",
			WatchedAt:      item.WatchedAt,
			SyncedAt:       nowSource().UTC(),
		}); err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("写入同步历史失败 (%s E%d): %s", subjectID, item.Episode, sanitizeError(err)))
		}
		report.PushedToBGM++
		report.Details = append(report.Details, SyncActionItem{
			Direction:    "media_to_bgm",
			SeriesTitle:  firstNonEmpty(item.SeriesTitle, sub.TitleCN),
			Season:       season,
			Episode:      item.Episode,
			BGMSubjectID: subjectID,
			BGMEpisodeID: targetBGMEp.EpisodeID,
			Status:       "synced",
			Reason:       "pushed_to_bgm",
		})
	}

	// 4. 方向二（双向模式）：Bangumi -> 本地已看状态 & 媒体服务器回写对齐
	if direction == DirectionBidirectional && bgmAvailable && !bgmTokenExpiredNow {
		var toAlign []StateAlignItem
		var toAlignMeta []struct {
			syncKey    string
			sub        database.Subscription
			subjectID  string
			bgmEpID    int
			season     int
			episodeNum int
		}

		for _, sub := range subs {
			if ctx.Err() != nil {
				report.FinishedAt = nowSource().UTC()
				return report, ctx.Err()
			}
			subjectID := sub.BGMSubjectID()
			if subjectID == "" {
				continue
			}
			bgmEps, ok := bgmEpisodesCache[subjectID]
			if !ok {
				fetched, err := bgm.GetUserSubjectEpisodes(ctx, subjectID)
				if err != nil {
					if errors.Is(err, metadata.ErrBGMUnauthorized) {
						bgmTokenExpiredNow = true
						report.BGMTokenStatus = BGMTokenStatusExpired
						MarkBGMTokenExpired(db, 401, err, "sync")
						report.Errors = append(report.Errors, "Bangumi Token 已失效 (401)，跳过反向对齐")
						break
					}
					report.FailedCount++
					report.Warnings = append(report.Warnings, fmt.Sprintf("反向同步获取 BGM 剧集失败 (subject=%s): %s", subjectID, sanitizeError(err)))
					continue
				}
				bgmEpisodesCache[subjectID] = fetched
				bgmEps = fetched
			}

			season := sub.Season
			if season <= 0 {
				season = 1
			}
			for _, ep := range bgmEps {
				if ep.UserStatus != 2 {
					continue
				}
				epNum := episodeIntFromBGM(ep)
				if epNum <= 0 {
					continue
				}
				now := nowSource().UTC()
				if updated := markLocalEpisodeWatched(db, sub.ID, season, epNum, &now); updated {
					report.PulledFromBGM++
				}

				// 若媒体服务器尚未标记已看且未在同步历史中对齐过，则加入回写列表
				if mediaWatchedKeys[watchedKey(sub.ID, season, epNum)] || mediaWatchedKeys[subjectWatchedKey(subjectID, epNum)] {
					continue
				}
				alignKey := fmt.Sprintf("bgm_to_media:%s:%s:s%d:e%d", adapter.Type(), subjectID, season, epNum)
				if hasSyncedHistory(db, alignKey) {
					continue
				}
				toAlign = append(toAlign, StateAlignItem{
					SeriesTitle: firstNonEmpty(sub.TitleCN, sub.TitleJP, sub.TitleEN),
					AltTitles:   dedupeNonEmpty(sub.TitleCN, sub.TitleJP, sub.TitleEN),
					Year:        sub.Year,
					Season:      season,
					Episode:     epNum,
					Watched:     true,
					TMDBID:      sub.TMDBID,
					IMDBID:      sub.IMDBID,
					BangumiID:   subjectID,
				})
				toAlignMeta = append(toAlignMeta, struct {
					syncKey    string
					sub        database.Subscription
					subjectID  string
					bgmEpID    int
					season     int
					episodeNum int
				}{
					syncKey:    alignKey,
					sub:        sub,
					subjectID:  subjectID,
					bgmEpID:    ep.EpisodeID,
					season:     season,
					episodeNum: epNum,
				})
			}
		}

		if len(toAlign) > 0 {
			alignRes, err := adapter.AlignWatchedState(ctx, toAlign)
			if err != nil {
				report.Warnings = append(report.Warnings, "媒体服务器反向对齐失败: "+sanitizeError(err))
			} else {
				report.AlignedToMedia += alignRes.Applied
				report.Warnings = append(report.Warnings, alignRes.Warnings...)
				if alignRes.Supported && (len(alignRes.AppliedIndices) > 0 || alignRes.Applied > 0) {
					var indices []int
					if len(alignRes.AppliedIndices) > 0 {
						indices = alignRes.AppliedIndices
					} else if alignRes.Applied == len(toAlignMeta) {
						for i := range toAlignMeta {
							indices = append(indices, i)
						}
					}
					seenIdx := make(map[int]struct{}, len(indices))
					for _, idx := range indices {
						if idx < 0 || idx >= len(toAlignMeta) {
							continue
						}
						if _, dup := seenIdx[idx]; dup {
							continue
						}
						seenIdx[idx] = struct{}{}
						m := toAlignMeta[idx]
						if err := recordSyncHistory(db, database.MediaSyncHistory{
							SyncKey:        m.syncKey,
							Direction:      "bgm_to_media",
							Adapter:        string(adapter.Type()),
							SubscriptionID: m.sub.ID,
							BGMSubjectID:   m.subjectID,
							BGMEpisodeID:   m.bgmEpID,
							SeriesTitle:    firstNonEmpty(m.sub.TitleCN, m.sub.TitleJP),
							Season:         m.season,
							Episode:        m.episodeNum,
							Status:         "synced",
							Message:        "aligned_to_media_server",
							SyncedAt:       nowSource().UTC(),
						}); err != nil {
							report.Warnings = append(report.Warnings, fmt.Sprintf("写入反向同步历史失败 (%s E%d): %s", m.subjectID, m.episodeNum, sanitizeError(err)))
						}
					}
				}
			}
		}
	}

	if bgmAvailable && !bgmTokenExpiredNow && report.BGMTokenStatus != BGMTokenStatusValid && len(bgmEpisodesCache) > 0 {
		report.BGMTokenStatus = BGMTokenStatusValid
	}

	report.FinishedAt = nowSource().UTC()
	report.Message = fmt.Sprintf(
		"同步完成 (%s): 读取已看 %d 集，推送 BGM 点格子 %d 集，反向拉取 %d 集，回写媒体库 %d 集，幂等跳过 %d 集",
		adapter.Name(), report.FetchedWatched, report.PushedToBGM, report.PulledFromBGM, report.AlignedToMedia, report.SkippedDuplicate,
	)
	saveLastSyncReport(db, report)
	return report, nil
}

// ListHistory 查询最近的同步历史记录
func ListHistory(db *gorm.DB, limit int) ([]database.MediaSyncHistory, error) {
	if db == nil {
		return []database.MediaSyncHistory{}, nil
	}
	if !db.Migrator().HasTable(&database.MediaSyncHistory{}) {
		return []database.MediaSyncHistory{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []database.MediaSyncHistory
	if err := db.Order("synced_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ============================================================
// 内部匹配、去重与持久化辅助
// ============================================================

type localMatcher struct {
	subs         []database.Subscription
	byBGMSubject map[string]database.Subscription
	byFilePath   map[string]uint
	bySubID      map[uint]database.Subscription
}

func buildLocalMatcher(subs []database.Subscription, episodes []database.Episode) localMatcher {
	m := localMatcher{
		subs:         subs,
		byBGMSubject: make(map[string]database.Subscription, len(subs)),
		byFilePath:   make(map[string]uint, len(episodes)*2),
		bySubID:      make(map[uint]database.Subscription, len(subs)),
	}
	for _, s := range subs {
		m.bySubID[s.ID] = s
		if bgmID := s.BGMSubjectID(); bgmID != "" {
			m.byBGMSubject[bgmID] = s
		}
	}
	for _, ep := range episodes {
		if p := normalizeMatchPath(ep.FinalPath); p != "" {
			m.byFilePath[p] = ep.SubscriptionID
			m.byFilePath[strings.ToLower(filepath.Base(p))] = ep.SubscriptionID
		}
		if p := normalizeMatchPath(ep.SourceFile); p != "" {
			m.byFilePath[p] = ep.SubscriptionID
		}
	}
	return m
}

func normalizeMatchPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	return strings.ToLower(filepath.ToSlash(filepath.Clean(s)))
}

func (m localMatcher) matchWatched(w WatchedEpisode) (database.Subscription, bool) {
	// 1. Bangumi Subject ID 精确匹配
	if bgmID := strings.TrimSpace(w.BangumiID); bgmID != "" {
		if sub, ok := m.byBGMSubject[bgmID]; ok {
			return sub, true
		}
	}

	// 2. 文件路径 / 文件名匹配
	if p := normalizeMatchPath(w.FilePath); p != "" {
		if subID, ok := m.byFilePath[p]; ok {
			return m.bySubID[subID], true
		}
		if subID, ok := m.byFilePath[strings.ToLower(filepath.Base(p))]; ok {
			return m.bySubID[subID], true
		}
	}

	wantSeason := w.Season
	if wantSeason <= 0 {
		wantSeason = 1
	}

	// 3. TMDB / IMDB ID + 季数匹配
	if tmdb := strings.TrimSpace(w.TMDBID); tmdb != "" {
		var fallback *database.Subscription
		for i := range m.subs {
			sub := m.subs[i]
			if strings.EqualFold(strings.TrimSpace(sub.TMDBID), tmdb) || strings.EqualFold(strings.TrimSpace(sub.TMDBID), "tv/"+tmdb) {
				s := sub.Season
				if s <= 0 {
					s = 1
				}
				if s == wantSeason {
					return sub, true
				}
				if fallback == nil {
					cp := sub
					fallback = &cp
				}
			}
		}
		if fallback != nil {
			return *fallback, true
		}
	}
	if imdb := strings.TrimSpace(w.IMDBID); imdb != "" {
		for _, sub := range m.subs {
			if strings.EqualFold(strings.TrimSpace(sub.IMDBID), imdb) {
				s := sub.Season
				if s <= 0 {
					s = 1
				}
				if s == wantSeason {
					return sub, true
				}
			}
		}
	}

	// 4. 标准化标题 + 季数匹配
	normTargets := []string{}
	if n := core.NormalizeTitle(w.SeriesTitle); n != "" {
		normTargets = append(normTargets, n)
	}
	if n := core.NormalizeTitle(w.OriginalTitle); n != "" {
		normTargets = append(normTargets, n)
	}
	if len(normTargets) == 0 {
		return database.Subscription{}, false
	}

	var titleFallback *database.Subscription
	for i := range m.subs {
		sub := m.subs[i]
		subTitles := []string{
			core.NormalizeTitle(sub.TitleCN),
			core.NormalizeTitle(sub.TitleJP),
			core.NormalizeTitle(sub.TitleEN),
		}
		matchedTitle := false
		for _, st := range subTitles {
			if st == "" {
				continue
			}
			for _, wt := range normTargets {
				if st == wt {
					matchedTitle = true
					break
				}
			}
			if matchedTitle {
				break
			}
		}
		if !matchedTitle {
			continue
		}
		s := sub.Season
		if s <= 0 {
			s = 1
		}
		if s == wantSeason {
			return sub, true
		}
		if titleFallback == nil {
			cp := sub
			titleFallback = &cp
		}
	}
	if titleFallback != nil {
		return *titleFallback, true
	}
	return database.Subscription{}, false
}

func markLocalEpisodeWatched(db *gorm.DB, subID uint, season, episode int, watchedAt *time.Time) bool {
	if db == nil || subID == 0 || episode <= 0 {
		return false
	}
	ts := nowSource().UTC()
	if watchedAt != nil && !watchedAt.IsZero() {
		ts = watchedAt.UTC()
	}
	var eps []database.Episode
	q := db.Where("subscription_id = ? AND number = ?", subID, float32(episode))
	if season > 0 {
		q = q.Where("season = ? OR season = 0", season)
	}
	if err := q.Find(&eps).Error; err != nil || len(eps) == 0 {
		return false
	}
	changed := false
	for _, ep := range eps {
		if ep.Watched {
			continue
		}
		updates := map[string]any{
			"watched":    true,
			"watched_at": &ts,
		}
		if err := db.Model(&database.Episode{}).Where("id = ?", ep.ID).Updates(updates).Error; err == nil {
			changed = true
		}
	}
	return changed
}

func hasSyncedHistory(db *gorm.DB, syncKey string) bool {
	if db == nil || syncKey == "" {
		return false
	}
	var count int64
	db.Model(&database.MediaSyncHistory{}).Where("sync_key = ? AND status = ?", syncKey, "synced").Count(&count)
	return count > 0
}

func recordSyncHistory(db *gorm.DB, row database.MediaSyncHistory) error {
	if db == nil || row.SyncKey == "" {
		return nil
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "sync_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "message", "bgm_episode_id", "watched_at", "synced_at", "updated_at"}),
	}).Create(&row).Error
}

func findBGMEpisodeByNumber(eps []metadata.BGMUserEpisode, epNum int) (metadata.BGMUserEpisode, bool) {
	for _, ep := range eps {
		if ep.Type == 0 && episodeIntFromBGM(ep) == epNum {
			return ep, true
		}
	}
	for _, ep := range eps {
		if episodeIntFromBGM(ep) == epNum {
			return ep, true
		}
	}
	return metadata.BGMUserEpisode{}, false
}

func episodeIntFromBGM(ep metadata.BGMUserEpisode) int {
	if ep.Ep > 0 {
		return int(math.Round(ep.Ep))
	}
	if ep.Sort > 0 {
		return int(math.Round(ep.Sort))
	}
	return 0
}

func updateCachedBGMEpisodeStatus(eps []metadata.BGMUserEpisode, epID, status int) {
	for i := range eps {
		if eps[i].EpisodeID == epID {
			eps[i].UserStatus = status
		}
	}
}

func watchedKey(subID uint, season, episode int) string {
	return fmt.Sprintf("sub:%d:s%d:e%d", subID, season, episode)
}

func subjectWatchedKey(subjectID string, episode int) string {
	return fmt.Sprintf("bgm:%s:e%d", strings.TrimSpace(subjectID), episode)
}

func dedupeNonEmpty(values ...string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		t := strings.TrimSpace(v)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out
}
