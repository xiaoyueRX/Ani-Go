// Package scheduler 实现定时任务调度
// 负责周期性轮询 RSS、去重检查、下发下载任务
package scheduler

import (
	"context"
	"encoding/json"
	"log"
	"math/rand"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/ai"
	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/magnet"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"github.com/xiaoyueRX/Ani-Go/internal/relay"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
)

// Scheduler 调度器，管理所有定时任务
type Scheduler struct {
	runMu            sync.Mutex
	run              *schedulerRun
	scans            map[uint]*supplementRun
	defaults         *config.Config
	cfg              *config.Config
	mikanRSSURL      string
	source           core.Source
	downloader       core.Downloader
	organizer        core.Organizer
	bus              core.EventBus
	metadataProvider core.MetadataProvider // 元数据提供者（可选）
	aiClient         ai.Classifier         // AI 分类器（可选）
	backupManager    *backup.BackupManager // 备份管理器

	pollRSSRunning             atomic.Bool
	pollOrganizerRunning       atomic.Bool
	pollDownloadsRunning       atomic.Bool
	downloadCooldownLogged     atomic.Bool
	pollSupplementRunning      atomic.Bool
	pollSyncBangumiRunning     atomic.Bool
	bgmAuthCooldownLogged      atomic.Bool
	bgmAuthCooldownSuppressed  atomic.Uint64
	relayManager               atomic.Pointer[relay.Manager]
	pollSeedCleanupRunning     atomic.Bool
	pollWashCleanupRunning     atomic.Bool
	pollBGMGuardRunning        atomic.Bool
	pollMediaSyncRunning       atomic.Bool
	pollAutoSeedCleanupRunning atomic.Bool
	pollCloud115StrmRunning    atomic.Bool
	pluginManager              *plugin.Manager
	taskParser                 core.TaskParser
	pollRelayRunning           atomic.Bool
	supplementJitter           func() time.Duration
}

// New 创建调度器实例
func New(cfg *config.Config, source core.Source, dl core.Downloader, org core.Organizer, bus core.EventBus, md core.MetadataProvider, aic ai.Classifier, startupDefaults ...*config.Config) *Scheduler {
	s := &Scheduler{
		cfg:              cfg,
		mikanRSSURL:      cfg.Mikan.PersonalRSSURL,
		source:           source,
		downloader:       dl,
		organizer:        org,
		bus:              bus,
		metadataProvider: md,
		aiClient:         aic,
		backupManager:    backup.NewBackupManager(cfg),
	}
	if len(startupDefaults) > 0 && startupDefaults[0] != nil {
		s.defaults = startupDefaults[0]
		s.mikanRSSURL = s.defaults.Mikan.PersonalRSSURL
	}
	return s
}

func (s *Scheduler) runtimeConfig() *config.Config {
	if s.defaults != nil {
		return s.defaults
	}
	return s.cfg
}

// 与启动时相同的优先级。执行中的任务只读取已经提交的设置。
func runtimeSetting(key string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	if database.DB == nil {
		return ""
	}
	var raw string
	database.DB.Model(&database.Setting{}).Select("value").Where("key = ?", key).Scan(&raw)
	return strings.TrimSpace(raw)
}

func (s *Scheduler) GetBackupManager() *backup.BackupManager {
	return s.backupManager
}

// SetRelayManager 绑定远程中转下载管理器（支持运行期热开关调度）。
func (s *Scheduler) SetRelayManager(mgr *relay.Manager) {
	s.relayManager.Store(mgr)
}

// TriggerOrganizer 立即触发一轮文件整理扫描（供远程中转校验落盘后即时入库使用）。
func (s *Scheduler) TriggerOrganizer(ctx context.Context) {
	s.launch(ctx, s.pollOrganizer)
}

func (s *Scheduler) pollRelay(ctx context.Context) {
	mgr := s.relayManager.Load()
	if mgr == nil {
		return
	}
	if !s.pollRelayRunning.CompareAndSwap(false, true) {
		return
	}
	defer s.pollRelayRunning.Store(false)
	mgr.Tick(ctx)
}

// jitteredTicker 创建带随机抖动（±20%）的定时器
// 优化点：固定间隔会让多个 ticker 在同一时刻集中触发，造成周期性 CPU 尖峰；
// 抖动把触发点打散，削平峰值且不改变轮询频率的期望值
func jitteredTicker(interval time.Duration) *time.Ticker {
	return time.NewTicker(jitteredInterval(interval))
}

func jitteredInterval(interval time.Duration) time.Duration {
	if interval <= 0 {
		interval = time.Minute
	}
	// rand 数值仅用于调度抖动，无安全要求，直接用全局源即可
	jitter := time.Duration(rand.Float64()*0.4*float64(interval)) - interval/5 // ±20%
	delay := interval + jitter
	if delay <= 0 {
		return interval
	}
	return delay
}

func (s *Scheduler) getInterval(key string, defaultVal time.Duration) time.Duration {
	return s.durationSetting(key, defaultVal, time.Nanosecond)
}

func (s *Scheduler) durationSetting(key string, defaultVal, minimum time.Duration) time.Duration {
	if d, err := time.ParseDuration(runtimeSetting(key)); err == nil && d >= minimum {
		return d
	}
	return defaultVal
}

func (s *Scheduler) getMikanRSSURL() string {
	if raw := runtimeSetting("MIKAN_RSS_URL"); raw != "" {
		return raw
	}
	return s.mikanRSSURL
}

func (s *Scheduler) getTVBasePath() string {
	if raw := runtimeSetting("TV_BASE_PATH"); raw != "" {
		return raw
	}
	if cfg := s.runtimeConfig(); cfg != nil {
		return cfg.Organizer.TVBasePath
	}
	return ""
}

func (s *Scheduler) getRSSMode() string {
	if raw := runtimeSetting("MIKAN_RSS_MODE"); raw != "" {
		return raw
	}
	if cfg := s.runtimeConfig(); cfg != nil {
		return cfg.Mikan.RSSMode
	}
	return core.RSSModePersonal
}

func (s *Scheduler) isSeedCleanupEnabled() bool {
	if raw := runtimeSetting("SEED_CLEANUP_ENABLED"); raw != "" {
		return strings.EqualFold(raw, "true") || raw == "1"
	}
	if cfg := s.runtimeConfig(); cfg != nil {
		return cfg.Scheduler.SeedCleanupEnabled
	}
	return false
}

// Start 启动调度器，运行所有定时任务
func (s *Scheduler) Start(ctx context.Context) { <-s.StartAsync(ctx) }

func (s *Scheduler) runTimers(ctx context.Context, settingsChanged <-chan struct{}) {
	log.Println("⏰ 调度器已启动")
	if err := s.repairLegacyEpisodes(ctx); err != nil {
		log.Printf("修复既有剧集标识失败: %v", err)
	}

	// 启动定时备份
	if s.backupManager != nil {
		if err := s.backupManager.Start(); err != nil {
			log.Printf("⚠️ 启动定时备份失败: %v", err)
		}
		defer s.backupManager.Stop()
	}

	schedule := s.runtimeConfig().Scheduler
	rssTicker := s.scheduleTicker("RSS_INTERVAL", schedule.RSSInterval)
	defer rssTicker.Stop()

	orgTicker := s.scheduleTicker("ORGANIZER_INTERVAL", schedule.OrganizerInterval)
	defer orgTicker.Stop()

	suppTicker := s.scheduleTicker("SUPPLEMENT_INTERVAL", schedule.SupplementInterval)
	bgmTicker := s.scheduleTicker("BGMTV_SYNC_INTERVAL", schedule.SyncBangumiInterval)
	defer bgmTicker.Stop()
	defer suppTicker.Stop()

	// 种子自动清理定时器（常驻检查，动态响应设置变化）
	seedCleanupTicker := s.scheduleTicker("SEED_CLEANUP_INTERVAL", schedule.SeedCleanupInterval)
	defer seedCleanupTicker.Stop()

	// 洗版延迟旧版定时清理器（常驻轻量检查，响应热配置）
	washCleanupTicker := s.scheduleTicker("WASH_CLEANUP_INTERVAL", 10*time.Minute)
	defer washCleanupTicker.Stop()

	// Bangumi Token 守护、媒体服务器双向同步与看完/超期清旧种定时器（全热切换响应）
	bgmGuardTicker := s.scheduleTicker(mediasync.SettingBGMTokenCheckInterval, mediasync.DefaultBGMTokenCheckInterval)
	defer bgmGuardTicker.Stop()

	mediaSyncTicker := s.scheduleTicker(mediasync.SettingSyncInterval, mediasync.DefaultSyncInterval)
	defer mediaSyncTicker.Stop()

	autoSeedTicker := s.scheduleTicker(seedcleanup.SettingInterval, seedcleanup.DefaultInterval)
	defer autoSeedTicker.Stop()

	// 115 离线完成自动导出 .strm 定时器（响应热配置）
	cloud115Interval := s.cloud115StrmInterval()
	cloud115Ticker := jitteredTicker(cloud115Interval)
	defer cloud115Ticker.Stop()
	if s.isSeedCleanupEnabled() {
		log.Printf("🧹 种子自动清理已启用：间隔=%v, 最小做种时间=%v, 最小比率=%.1f",
			seedCleanupTicker.interval, schedule.SeedCleanupMinSeedTime, schedule.SeedCleanupMinRatio)
	}

	// 下载状态扫描原为 10s 高频轮询（OPTIMIZE_TASK.md 优化点 1）：
	// 每次都会请求 qBittorrent API 并查询数据库，CPU 尖峰主要来源之一。
	// 改为 60s 基础间隔 + 每次触发后重新抖动，下载完成事件的感知延迟从 ~10s 变为 ~60s，
	// 对"整理文件"这一下游动作（本身 2 分钟一轮）无实际影响
	downloadInterval := 60 * time.Second
	downloadTicker := jitteredTicker(downloadInterval)
	defer downloadTicker.Stop()

	relayInterval := 60 * time.Second
	relayTicker := jitteredTicker(relayInterval)
	defer relayTicker.Stop()

	// 启动后立即执行一次 RSS 轮询
	s.launch(ctx, s.pollRSS)

	// 延迟 30 秒后执行首次补全扫描
	s.launch(ctx, func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
		s.pollSupplement(ctx)
	})
	s.launch(ctx, s.pollSyncBangumi)

	for {
		select {
		case <-ctx.Done():
			log.Println("⏰ 调度器已停止")
			return
		case <-settingsChanged:
			for _, ticker := range []*scheduleTicker{rssTicker, orgTicker, bgmTicker, suppTicker, seedCleanupTicker, washCleanupTicker, bgmGuardTicker, mediaSyncTicker, autoSeedTicker} {
				ticker.refresh(s, false)
			}
			if next := s.cloud115StrmInterval(); next != cloud115Interval {
				cloud115Interval = next
				resetWithJitter(cloud115Ticker, cloud115Interval)
			}
		case <-rssTicker.C:
			// 每次触发后按基础间隔重新抖动，避免抖动量被反复累加或固化
			rssTicker.refresh(s, true)
			s.launch(ctx, s.pollRSS)
		case <-orgTicker.C:
			orgTicker.refresh(s, true)
			s.launch(ctx, s.pollOrganizer)
		case <-bgmTicker.C:
			bgmTicker.refresh(s, true)
			s.launch(ctx, s.pollSyncBangumi)
		case <-suppTicker.C:
			suppTicker.refresh(s, true)
			s.launch(ctx, s.pollSupplement)
		case <-downloadTicker.C:
			resetWithJitter(downloadTicker, downloadInterval)
			s.launch(ctx, s.pollDownloads)
		case <-relayTicker.C:
			resetWithJitter(relayTicker, relayInterval)
			s.launch(ctx, s.pollRelay)
		case <-seedCleanupTicker.C:
			seedCleanupTicker.refresh(s, true)
			if s.isSeedCleanupEnabled() {
				s.launch(ctx, s.pollSeedCleanup)
			}
		case <-washCleanupTicker.C:
			washCleanupTicker.refresh(s, true)
			s.launch(ctx, s.pollWashCleanup)
		case <-bgmGuardTicker.C:
			bgmGuardTicker.refresh(s, true)
			s.launch(ctx, s.pollBGMTokenGuard)
		case <-mediaSyncTicker.C:
			mediaSyncTicker.refresh(s, true)
			s.launch(ctx, s.pollMediaSync)
		case <-autoSeedTicker.C:
			autoSeedTicker.refresh(s, true)
			s.launch(ctx, s.pollAutoSeedCleanup)
		case <-cloud115Ticker.C:
			cloud115Interval = s.cloud115StrmInterval()
			resetWithJitter(cloud115Ticker, cloud115Interval)
			s.launch(ctx, s.pollCloud115Strm)
		}
	}
}

// resetWithJitter 停止旧 ticker 并以新的抖动间隔重启
// 注意：Stop 后 channel 中可能残留一个未消费的 tick，这里主动排空防止紧跟着立即重复触发
func resetWithJitter(ticker *time.Ticker, base time.Duration) {
	ticker.Stop()
	select {
	case <-ticker.C:
	default:
	}
	ticker.Reset(jitteredInterval(base))
}

// pollRSS 执行单次 RSS 轮询
// RSSMode 为 "classic" 时启用自动建番剧（未匹配种子自动创建订阅）
// RSSMode 为 "personal" 时仅下载已匹配订阅的种子
func (s *Scheduler) pollRSS(ctx context.Context) {
	if !s.pollRSSRunning.CompareAndSwap(false, true) {
		log.Println("⏳ 上一轮 RSS 轮询尚未完成，跳过本次触发")
		return
	}
	defer s.pollRSSRunning.Store(false)

	log.Println("🔍 开始 RSS 轮询...")

	var subs []database.Subscription
	if err := database.DB.Where("enabled = ?", true).Find(&subs).Error; err != nil {
		log.Printf("❌ 获取订阅列表失败: %v", err)
		return
	}
	globalURL := strings.TrimSpace(s.getMikanRSSURL())
	mode := s.getRSSMode()
	feeds := make(map[string][]database.Subscription)
	var urls []string
	for _, sub := range subs {
		url := strings.TrimSpace(sub.RSSURL)
		if url == "" {
			continue
		}
		if _, seen := feeds[url]; !seen {
			urls = append(urls, url)
		}
		feeds[url] = append(feeds[url], sub)
	}
	if globalURL != "" {
		if _, seen := feeds[globalURL]; !seen {
			urls = append(urls, globalURL)
		}
		feeds[globalURL] = subs
	}
	feedsTotal := len(urls)
	feedsFailed := 0
	totalNew := 0
	totalSkipped := 0
	totalGlobalSkipped := 0
	totalSubSkipped := 0
	skipSampleSeen := make(map[string]struct{}, 2)
	skipSamples := make([]string, 0, 2)

	for _, url := range urls {
		if ctx.Err() != nil {
			return
		}
		items, err := s.source.FetchRSS(ctx, url)
		if err != nil {
			feedsFailed++
			log.Printf("RSS 抓取失败: %v", err)
			continue
		}
		stats := s.processRSSFeedWithStats(ctx, items, feeds[url], mode, url == globalURL)
		totalNew += stats.newCount
		totalSkipped += stats.personalSkipped
		totalGlobalSkipped += stats.globalSkipped
		totalSubSkipped += stats.subSkipped
		for _, sample := range stats.skippedSamples {
			if len(skipSamples) >= 2 {
				break
			}
			if _, exists := skipSampleSeen[sample]; !exists {
				skipSampleSeen[sample] = struct{}{}
				skipSamples = append(skipSamples, sample)
			}
		}
	}

	if feedsTotal == 0 {
		return
	}
	if totalSkipped > 0 {
		switch {
		case totalGlobalSkipped > 0 && totalSubSkipped > 0:
			log.Printf("ℹ️  个人RSS模式: 共跳过 %d 个未匹配种子（全局个人RSS %d / 单订阅RSS %d，样例: %s）", totalSkipped, totalGlobalSkipped, totalSubSkipped, strings.Join(skipSamples, "；"))
		case totalSubSkipped > 0:
			log.Printf("ℹ️  个人RSS模式: [单订阅RSS] 共跳过 %d 个未匹配种子（样例: %s）", totalSkipped, strings.Join(skipSamples, "；"))
		default:
			log.Printf("ℹ️  个人RSS模式: [全局个人RSS] 共跳过 %d 个未匹配种子（样例: %s）", totalSkipped, strings.Join(skipSamples, "；"))
		}
	}
	if feedsFailed > 0 {
		if totalNew > 0 {
			log.Printf("✅ RSS 轮询完成: 扫描 %d 个源（失败 %d），新增 %d 个下载", feedsTotal, feedsFailed, totalNew)
		} else {
			log.Printf("✅ RSS 轮询完成: 扫描 %d 个源（失败 %d），无新内容", feedsTotal, feedsFailed)
		}
	} else if totalNew > 0 {
		log.Printf("✅ RSS 轮询完成: 扫描 %d 个源，新增 %d 个下载", feedsTotal, totalNew)
	} else {
		log.Printf("✅ RSS 轮询完成: 扫描 %d 个源，无新内容", feedsTotal)
	}
}

type rssFeedStats struct {
	newCount        int
	personalSkipped int
	globalSkipped   int
	subSkipped      int
	skippedSamples  []string
}

func (s *Scheduler) processRSSFeed(ctx context.Context, items []core.TorrentItem, subs []database.Subscription, mode string, global bool) {
	stats := s.processRSSFeedWithStats(ctx, items, subs, mode, global)
	if stats.personalSkipped > 0 {
		sourceTag := "[单订阅RSS]"
		if global {
			sourceTag = "[全局个人RSS]"
		}
		log.Printf("ℹ️  个人RSS模式: %s 共跳过 %d 个未匹配种子（样例: %s）", sourceTag, stats.personalSkipped, strings.Join(stats.skippedSamples, "；"))
	}
	if stats.newCount > 0 {
		log.Printf("✅ RSS 轮询完成: 新增 %d 个下载", stats.newCount)
	} else {
		log.Println("✅ RSS 轮询完成: 无新内容")
	}
}

func (s *Scheduler) processRSSFeedWithStats(ctx context.Context, items []core.TorrentItem, subs []database.Subscription, mode string, global bool) rssFeedStats {
	// 批量去重查询：一次性拉取批次内已有 URL 到内存集合，消除循环 N 次 DB 查询 (OPTIMIZE_TASK.md 第 2 条)
	existingURLs := make(map[string]bool, len(items))
	if len(items) > 0 {
		urls := make([]string, 0, len(items))
		for _, it := range items {
			if it.URL != "" {
				urls = append(urls, it.URL)
			}
		}
		if len(urls) > 0 {
			var records []string
			database.DB.Model(&database.DownloadRecord{}).Where("torrent_url IN ?", urls).Pluck("torrent_url", &records)
			for _, u := range records {
				existingURLs[u] = true
			}
		}
	}

	newCount := 0
	personalSkippedCount := 0
	personalSkippedSamples := make([]string, 0, 2)
	for _, item := range items {
		// 去重检查：通过内存集合判断是否已下载
		if existingURLs[item.URL] {
			continue
		}

		var matchedSub *database.Subscription
		if !global && len(subs) == 1 && mikanFeedMatchesID(subs[0].RSSURL, subs[0].MikanID) {
			matchedSub = &subs[0]
		} else {
			var ambiguous bool
			matchedSub, ambiguous = matchFeedSubscription(item, subs)
			if ambiguous {
				continue
			}
		}
		// 如果匹配到了订阅，或者在 Classic 模式下成功自动创建了订阅，才下发下载任务
		var targetSubID uint
		var targetSeason int
		var targetEpNum float32

		if matchedSub != nil {
			targetSubID = matchedSub.ID

			// 校验订阅过滤器（包含词、排除词、分辨率、允许字幕组）
			subFilter := buildFilter(*matchedSub)
			if !matchSubscriptionFilter(item, subFilter) {
				log.Printf("⏭️ [过滤器拦截] 种子 [%s] 未满足订阅 [%s] 过滤规则", item.Title, matchedSub.TitleCN)
				continue
			}

			targetSeason, targetEpNum = s.resolveSubscriptionEpisode(ctx, item, *matchedSub)
			added, err := s.enqueue(ctx, *matchedSub, item, targetSeason, targetEpNum)
			if err != nil {
				log.Printf("添加下载失败 [%s]: %v", item.Title, err)
				continue
			}
			if !added {
				continue
			}
			log.Printf("📥 匹配订阅下载: %s (ID=%d, S%02dE%.1f)", item.Title, targetSubID, targetSeason, targetEpNum)
		} else {
			// 未匹配到现有订阅，检查 RSS 模式
			if global && mode == core.RSSModeClassic {
				autoSubID, err := autoCreateSubscription(ctx, s, item)
				if err != nil {
					log.Printf("⚠️ 自动创建订阅失败 [%s]: %v", item.Title, err)
					continue
				}
				targetSubID = autoSubID
				log.Printf("✅ 自动创建订阅 [%s]: ID=%d", item.Title, autoSubID)

				var sub database.Subscription
				if err := database.DB.First(&sub, autoSubID).Error; err != nil {
					continue
				}
				if !matchSubscriptionFilter(item, buildFilter(sub)) {
					continue
				}
				targetSeason, targetEpNum = s.resolveSubscriptionEpisode(ctx, item, sub)
				added, err := s.enqueue(ctx, sub, item, targetSeason, targetEpNum)
				if err != nil {
					log.Printf("添加自动下载失败 [%s]: %v", item.Title, err)
					continue
				}
				if !added {
					continue
				}

			} else {
				personalSkippedCount++
				if len(personalSkippedSamples) < 2 {
					personalSkippedSamples = append(personalSkippedSamples, item.Title)
				}
				continue
			}
		}

		// 记录到数据库并创建剧集记录
		if item.URL != "" {
			existingURLs[item.URL] = true
		}
		newCount++

		if s.bus != nil {
			s.bus.Publish(core.Event{
				Type: core.EventDownloadStarted,
				Payload: map[string]any{
					"title": item.Title,
					"url":   item.URL,
					"size":  item.Size,
				},
				Time: time.Now(),
			})
		}
	}

	stats := rssFeedStats{
		newCount:        newCount,
		personalSkipped: personalSkippedCount,
		skippedSamples:  personalSkippedSamples,
	}
	if global {
		stats.globalSkipped = personalSkippedCount
	} else {
		stats.subSkipped = personalSkippedCount
	}
	return stats
}

// buildFilter 从订阅的 FilterJSON 构建 core.Filter
func buildFilter(sub database.Subscription) core.Filter {
	filter := core.Filter{
		PreferSubgroup: sub.SubgroupName,
		Titles:         subscriptionTitleVariants(sub),
	}

	// 解析 AllowedSubgroups (JSON 数组字符串)
	if sub.AllowedSubgroups != "" && sub.AllowedSubgroups != "[]" {
		var allowedSubgroups []string
		if err := json.Unmarshal([]byte(sub.AllowedSubgroups), &allowedSubgroups); err == nil {
			filter.AllowedSubgroups = allowedSubgroups
		}
	}
	// 兼容老版本将时间表多选保存为一个逗号分隔名称的记录。
	if groups := strings.Split(filter.PreferSubgroup, ","); len(groups) > 1 {
		filter.PreferSubgroup = ""
		if len(filter.AllowedSubgroups) == 0 {
			for _, group := range groups {
				if group = strings.TrimSpace(group); group != "" {
					filter.AllowedSubgroups = append(filter.AllowedSubgroups, group)
				}
			}
		}
	}

	// 解析 ExcludedKeywords
	if sub.ExcludedKeywords != "" {
		var excludedKeywords []string
		if err := json.Unmarshal([]byte(sub.ExcludedKeywords), &excludedKeywords); err == nil {
			filter.ExcludeKeywords = excludedKeywords
		}
	}

	if sub.FilterJSON != "" {
		var stored struct {
			IncludeKeywords []string `json:"include_keywords"`
			ExcludeKeywords []string `json:"exclude_keywords"`
			Resolution      string   `json:"resolution"`
		}
		if err := json.Unmarshal([]byte(sub.FilterJSON), &stored); err == nil {
			filter.IncludeKeywords = stored.IncludeKeywords
			// Merge exclude keywords from FilterJSON
			if len(stored.ExcludeKeywords) > 0 {
				filter.ExcludeKeywords = append(filter.ExcludeKeywords, stored.ExcludeKeywords...)
			}
			if stored.Resolution != "" {
				filter.Resolution = stored.Resolution
			}
		}
	}
	return filter
}

// matchSubscriptionFilter 校验种子条目是否匹配订阅的过滤规则（包含词、排除词、分辨率、允许字幕组）
func matchSubscriptionFilter(item core.TorrentItem, filter core.Filter) bool {
	title := item.Title
	titleLower := strings.ToLower(title)

	// 1. 排除关键词：一旦命中任意一个排除词，立即拒绝
	for _, kw := range filter.ExcludeKeywords {
		trimmed := strings.TrimSpace(kw)
		if trimmed != "" && strings.Contains(titleLower, strings.ToLower(trimmed)) {
			return false
		}
	}

	// 2. 包含关键词：若配置了包含词列表，则必须至少包含其中一个
	if len(filter.IncludeKeywords) > 0 {
		matched := false
		for _, kw := range filter.IncludeKeywords {
			trimmed := strings.TrimSpace(kw)
			if trimmed != "" && strings.Contains(titleLower, strings.ToLower(trimmed)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	// 3. 分辨率过滤
	if filter.Resolution != "" {
		res := strings.ToLower(strings.TrimSpace(filter.Resolution))
		if !strings.Contains(titleLower, res) && !strings.EqualFold(item.Resolution, res) {
			return false
		}
	}

	// 指定首选字幕组时，历史与实时来源使用同一筛选条件。
	if preferred := strings.TrimSpace(filter.PreferSubgroup); preferred != "" && !strings.Contains(titleLower, strings.ToLower(preferred)) && !strings.EqualFold(item.GroupName, preferred) {
		return false
	}

	// 4. 允许的字幕组列表
	if len(filter.AllowedSubgroups) > 0 {
		matched := false
		for _, allowed := range filter.AllowedSubgroups {
			trimmed := strings.TrimSpace(allowed)
			if trimmed != "" && (strings.Contains(title, trimmed) || strings.EqualFold(item.GroupName, trimmed)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	return true
}

// isDuplicate 检查种子 URL 是否已存在下载记录
func isDuplicate(torrentURL string) bool {
	if database.DB == nil {
		return false
	}
	var count int64
	database.DB.Model(&database.DownloadRecord{}).
		Where("torrent_url = ?", torrentURL).
		Count(&count)
	return count > 0
}

// isEpisodeExists 检查通过 InfoHash 是否已存在 Episode 记录
func isEpisodeExists(infoHash string) bool {
	if database.DB == nil {
		return false
	}
	trimmed := strings.TrimSpace(infoHash)
	if trimmed == "" {
		return false
	}
	var count int64
	if magnet.IsHexInfoHash(trimmed) {
		database.DB.Model(&database.Episode{}).
			Where("origin_key = ? OR torrent_hash = ? COLLATE NOCASE", strings.ToLower(trimmed), trimmed).
			Count(&count)
		return count > 0
	}
	database.DB.Model(&database.Episode{}).
		Where("origin_key = ? OR torrent_hash = ?", strings.ToLower(trimmed), trimmed).
		Count(&count)
	return count > 0
}

type knownReleaseSet struct {
	urls       map[string]bool
	originKeys map[string]bool
	hexHashes  map[string]bool
	rawHashes  map[string]bool
}

// prefetchKnownReleases 批量预查待补全候选中已下载的 URL 与哈希集合，消除循环内 N+1 查询。
func prefetchKnownReleases(ctx context.Context, items []core.TorrentItem) knownReleaseSet {
	set := knownReleaseSet{
		urls:       make(map[string]bool),
		originKeys: make(map[string]bool),
		hexHashes:  make(map[string]bool),
		rawHashes:  make(map[string]bool),
	}
	if database.DB == nil || len(items) == 0 {
		return set
	}
	var urls, origins, hexes, raws []string
	seenURL, seenOrigin, seenHex, seenRaw := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, item := range items {
		if item.URL != "" && !seenURL[item.URL] {
			seenURL[item.URL] = true
			urls = append(urls, item.URL)
		}
		h := strings.TrimSpace(item.InfoHash)
		if h == "" {
			continue
		}
		lower := strings.ToLower(h)
		if !seenOrigin[lower] {
			seenOrigin[lower] = true
			origins = append(origins, lower)
		}
		if magnet.IsHexInfoHash(h) {
			if !seenHex[lower] {
				seenHex[lower] = true
				hexes = append(hexes, lower)
			}
		} else if !seenRaw[h] {
			seenRaw[h] = true
			raws = append(raws, h)
		}
	}
	db := database.DB.WithContext(ctx)
	for chunk := range slices.Chunk(urls, 200) {
		var found []string
		if err := db.Model(&database.DownloadRecord{}).Where("torrent_url IN ?", chunk).Pluck("torrent_url", &found).Error; err == nil {
			for _, u := range found {
				set.urls[u] = true
			}
		}
	}
	for chunk := range slices.Chunk(origins, 200) {
		var found []string
		if err := db.Model(&database.Episode{}).Where("origin_key IN ?", chunk).Pluck("origin_key", &found).Error; err == nil {
			for _, o := range found {
				set.originKeys[o] = true
			}
		}
	}
	for chunk := range slices.Chunk(hexes, 200) {
		var found []string
		if err := db.Model(&database.Episode{}).Where("torrent_hash COLLATE NOCASE IN ?", chunk).Pluck("torrent_hash", &found).Error; err == nil {
			for _, h := range found {
				set.hexHashes[strings.ToLower(h)] = true
			}
		}
	}
	for chunk := range slices.Chunk(raws, 200) {
		var found []string
		if err := db.Model(&database.Episode{}).Where("torrent_hash IN ?", chunk).Pluck("torrent_hash", &found).Error; err == nil {
			for _, h := range found {
				set.rawHashes[h] = true
			}
		}
	}
	return set
}

func (k knownReleaseSet) hasURL(raw string) bool {
	return raw != "" && k.urls[raw]
}

func (k knownReleaseSet) hasHash(infoHash string) bool {
	trimmed := strings.TrimSpace(infoHash)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	if k.originKeys[lower] {
		return true
	}
	if magnet.IsHexInfoHash(trimmed) {
		return k.hexHashes[lower]
	}
	return k.rawHashes[trimmed]
}

func (k knownReleaseSet) mark(item core.TorrentItem) {
	if item.URL != "" {
		k.urls[item.URL] = true
	}
	trimmed := strings.TrimSpace(item.InfoHash)
	if trimmed == "" {
		return
	}
	lower := strings.ToLower(trimmed)
	k.originKeys[lower] = true
	if magnet.IsHexInfoHash(trimmed) {
		k.hexHashes[lower] = true
	} else {
		k.rawHashes[trimmed] = true
	}
}

// episodeGroupExists 检查同一订阅下该季该集该组是否已有记录（多组共存核心逻辑）
func episodeGroupExists(subscriptionID uint, season int, number float32, groupName string) bool {
	if database.DB == nil {
		return false
	}
	var count int64
	database.DB.Model(&database.Episode{}).
		Where("subscription_id = ? AND season = ? AND number = ? AND group_name = ? AND deleted_at IS NULL",
			subscriptionID, season, number, groupName).
		Count(&count)
	return count > 0
}
