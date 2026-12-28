package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

// pollDownloads 查询下载状态并更新数据库
// 优化点（OPTIMIZE_TASK.md 第 2 条）：原先对每个完成的 qB 任务逐条 First 查询，
// 日志中大量 "record not found" 即来自这里；改为一次性批量拉取所有
// downloading 状态的 episodes 建内存索引，再与 qB 任务列表匹配，
// 将每轮 N+1 次查询降为 1 次，消除无谓的 DB 往返与日志噪音
func (s *Scheduler) pollDownloads(ctx context.Context) {
	if s.downloader == nil || database.DB == nil {
		return
	}
	if !s.pollDownloadsRunning.CompareAndSwap(false, true) {
		return
	}
	defer s.pollDownloadsRunning.Store(false)

	var episodes []database.Episode
	// 显式限定队列状态，确保 SQLite 优先命中部分索引 idx_episode_download_work。
	if err := database.DB.WithContext(ctx).
		Where("status IN ('downloading', 'submitting', 'retrying', 'downloaded', 'organized')").
		Where(database.DownloadQueuePredicate).
		Find(&episodes).Error; err != nil {
		log.Printf("查询待核对的剧集失败: %v", err)
		return
	}
	if len(episodes) == 0 {
		return
	}

	tasks, err := s.downloader.List(ctx)
	if err != nil {
		if errors.Is(err, downloader.ErrQBLoginCooldown) || errors.Is(err, downloader.ErrQBListCooldown) {
			if s.downloadCooldownLogged.CompareAndSwap(false, true) {
				log.Printf("⚠️ 下载器处于冷却熔断窗口，暂停轮询下载列表直至窗口结束: %v", err)
			}
			return
		}
		s.downloadCooldownLogged.Store(false)
		log.Printf("❌ 获取下载列表失败: %v", err)
		return
	}
	s.downloadCooldownLogged.Store(false)

	index := newDownloadIndex(tasks, episodes)
	for _, ep := range episodes {
		task, ok := index.match(ep)
		if !ok {
			if (ep.Status == "submitting" || ep.Status == "retrying") && time.Since(ep.UpdatedAt) > 5*time.Minute {
				if err := s.retryEpisode(ctx, ep); err != nil {
					log.Printf("重试剧集 %d 失败: %v", ep.ID, err)
				}
			} else if s.bus != nil && ep.Status == "downloading" && strings.TrimSpace(ep.TorrentHash) != "" && time.Since(ep.UpdatedAt) > 10*time.Minute {
				s.bus.Publish(core.Event{
					Type: "fault.not_in_qb",
					Time: time.Now(),
					Payload: map[string]any{
						"title":        "推送种子不在下载器队列中",
						"message":      fmt.Sprintf("剧集 #%d（%s，Hash: %s）在数据库中仍为下载中，但下载器中未找到对应种子。", ep.ID, ep.Title, ep.TorrentHash),
						"severity":     "warning",
						"dedupe_key":   ep.TorrentHash,
						"episode_id":   ep.ID,
						"torrent_hash": ep.TorrentHash,
					},
				})
			}
			continue
		}
		updates := map[string]any{}
		if ep.TorrentHash != task.Hash {
			updates["torrent_hash"] = task.Hash
		}
		active := ep.Status == "downloading" || ep.Status == "submitting" || ep.Status == "retrying"
		if s.bus != nil && active && !task.IsComplete() {
			st := strings.ToLower(strings.TrimSpace(task.Status))
			isBroken := st == "missingfiles" || st == "error"
			isStalled := st == "stalleddl" && task.SpeedDown == 0 && task.AddedAt != nil && time.Since(*task.AddedAt) > 2*time.Hour
			if isBroken || isStalled {
				sev := "warning"
				if isBroken {
					sev = "error"
				}
				s.bus.Publish(core.Event{
					Type: "fault.queue_stalled",
					Time: time.Now(),
					Payload: map[string]any{
						"title":        "下载队列堵塞 / 异常死种",
						"message":      fmt.Sprintf("任务 %s 当前处于 %s 状态（进度 %.1f%%），请检查下载器或更换资源。", task.Name, task.Status, task.Progress*100),
						"severity":     sev,
						"dedupe_key":   task.Hash,
						"torrent_hash": task.Hash,
						"status":       task.Status,
					},
				})
			}
		}
		awaitingFile := (active || ep.Status == "downloaded") && ep.SourceFile == "" && ep.FinalPath == ""
		if awaitingFile && len(task.FollowedBy) == 0 && task.Size > 0 && task.Size != ep.FileSize {
			// RSS 可能只给出种子文件大小；绑定到合集成员之后则要保留该文件自己的大小。
			updates["file_size"] = task.Size
		}
		now := time.Now()
		done := active && task.IsComplete()
		if ep.Status == "downloaded" && ep.TorrentHash != task.Hash && !task.IsComplete() {
			updates["status"] = "downloading"
			updates["download_finished_at"] = nil
		}
		if done {
			updates["status"] = "downloaded"
			updates["download_finished_at"] = now
		} else if active && ep.Status != "downloading" {
			updates["status"] = "downloading"
		}
		if len(updates) == 0 {
			continue
		}
		r := ep.OrganizationSnapshot(database.DB.WithContext(ctx)).Updates(updates)
		if r.Error != nil {
			log.Printf("更新剧集下载状态失败: %v", r.Error)
			continue
		}
		if !done || r.RowsAffected != 1 {
			continue
		}

		log.Printf("📥 下载完成: %s", task.Name)

		// 计算下载耗时（用于通知展示；无起始时间则留空）
		elapsed := ""
		if ep.DownloadStartedAt != nil {
			elapsed = now.Sub(*ep.DownloadStartedAt).Truncate(time.Second).String()
		}

		var animeTitle string
		if ep.SubscriptionID > 0 {
			var sub database.Subscription
			if err := database.DB.Select("title_cn").First(&sub, ep.SubscriptionID).Error; err == nil && sub.TitleCN != "" {
				animeTitle = sub.TitleCN
			}
		}

		if s.bus != nil {
			s.bus.Publish(core.Event{
				Type: core.EventDownloadCompleted,
				Payload: map[string]any{
					"episode_id":  ep.ID,
					"title":       ep.Title,
					"anime_title": animeTitle,
					"episode":     ep.Number,
					"hash":        task.Hash, // 使用 task.Hash，确保即使刚更新也能传正确值
					"size":        task.Size, // 文件大小（字节），通知格式化用
					"duration":    elapsed,   // 下载耗时，通知展示用
				},
				Time: now,
			})
		}
	}
}

// publishDownloadFailure 将下载器拒绝添加任务的结果送到通知与 Webhook。
func (s *Scheduler) publishDownloadFailure(item core.TorrentItem, subID uint, err error) {
	if s.bus != nil {
		s.bus.Publish(core.Event{Type: core.EventDownloadFailed, Time: time.Now(), Payload: map[string]any{
			"subscription_id": subID, "title": item.Title, "error": err.Error(),
		}})
	}
}

// pollSeedCleanup 清理已做种满足条件的种子（仅删任务记录，不删文件）
func (s *Scheduler) pollSeedCleanup(ctx context.Context) {
	if s.downloader == nil {
		return
	}
	if !s.pollSeedCleanupRunning.CompareAndSwap(false, true) {
		return
	}
	defer s.pollSeedCleanupRunning.Store(false)

	log.Println("🧹 开始种子自动清理扫描...")

	var defaultMinSeedTime time.Duration = 48 * time.Hour
	var defaultMinRatio float64 = 1.0
	if cfg := s.runtimeConfig(); cfg != nil {
		defaultMinSeedTime = cfg.Scheduler.SeedCleanupMinSeedTime
		defaultMinRatio = cfg.Scheduler.SeedCleanupMinRatio
	}
	minSeedTime := s.durationSetting("SEED_CLEANUP_MIN_SEED_TIME", defaultMinSeedTime, 0)
	minRatio := defaultMinRatio
	if value, err := strconv.ParseFloat(runtimeSetting("SEED_CLEANUP_MIN_RATIO"), 64); err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 {
		minRatio = value
	}

	canDelete := func(task core.DownloadTask) bool {
		// 严密保护：如果数据库未就绪或未在本地剧集库找到对应记录，坚决拒绝清理（防止误伤用户私人种子）
		if database.DB == nil {
			return false
		}
		cleanHash := strings.TrimSpace(task.Hash)
		if cleanHash == "" {
			return false
		}

		var eps []database.Episode
		if err := database.DB.Select("status", "final_path", "organized_at").Where("torrent_hash = ? COLLATE NOCASE", cleanHash).Find(&eps).Error; err != nil || len(eps) == 0 {
			// 未在本地剧集库中找到对应记录（非本系统管理或尚未关联），为安全起见绝不删除未受管种子
			return false
		}

		// 检查关联的所有剧集：必须严格满足状态为 organized，且 FinalPath 非空且 OrganizedAt != nil
		for _, ep := range eps {
			if ep.Status != "organized" || strings.TrimSpace(ep.FinalPath) == "" || ep.OrganizedAt == nil {
				return false
			}
		}
		return true
	}

	cleaned, err := downloader.CleanSatisfiedSeeds(ctx, s.downloader, minSeedTime, minRatio, canDelete)
	if err != nil {
		log.Printf("❌ 种子自动清理执行失败: %v", err)
		return
	}

	if cleaned > 0 {
		log.Printf("✅ 种子自动清理完成：清理 %d 个", cleaned)
	}
}
