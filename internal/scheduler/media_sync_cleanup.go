package scheduler

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
)

func (s *Scheduler) resolveBGMProvider() *metadata.BGMTVProvider {
	token := runtimeSetting("BGMTV_USER_TOKEN")
	domain := runtimeSetting("BGMTV_DOMAIN")
	mirrorsRaw := runtimeSetting("BGMTV_MIRROR_DOMAINS")

	var mirrors []string
	if domain != "" {
		mirrors = append(mirrors, domain)
	}
	if mirrorsRaw != "" {
		for _, part := range strings.Split(mirrorsRaw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				mirrors = append(mirrors, p)
			}
		}
	}

	if s.metadataProvider != nil {
		if p, ok := s.metadataProvider.(*metadata.BGMTVProvider); ok {
			if token != "" {
				p.SetUserToken(token)
			}
			if len(mirrors) > 0 {
				p.SetMirrorDomains(mirrors)
			}
			return p
		}
	}

	if token == "" {
		if cfg := s.runtimeConfig(); cfg != nil {
			token = cfg.Metadata.BGMTV.UserToken
		}
	}
	if len(mirrors) == 0 {
		if cfg := s.runtimeConfig(); cfg != nil && len(cfg.Metadata.BGMTV.MirrorDomains) > 0 {
			mirrors = cfg.Metadata.BGMTV.MirrorDomains
		}
	}
	return metadata.NewBGMTVProvider(token, mirrors)
}

// pollBGMTokenGuard 定时健康校验 Bangumi Access Token，捕获 401/失效并持久化守护状态
func (s *Scheduler) pollBGMTokenGuard(ctx context.Context) {
	if database.DB == nil {
		return
	}
	if !s.pollBGMGuardRunning.CompareAndSwap(false, true) {
		return
	}
	defer s.pollBGMGuardRunning.Store(false)

	provider := s.resolveBGMProvider()
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	st := mediasync.CheckBGMToken(checkCtx, database.DB, provider, "scheduled")
	switch st.Status {
	case mediasync.BGMTokenStatusValid:
		log.Printf("✅ [BGM Token 守护] 令牌校验正常 (用户: %s)", st.Username)
	case mediasync.BGMTokenStatusExpired:
		log.Printf("⚠️ [BGM Token 守护] 令牌已失效 (HTTP %d): %s", st.HTTPStatus, st.Message)
	}
}

// pollMediaSync 定时执行媒体服务器与 Bangumi 双向观影进度同步（全热切换生效）
func (s *Scheduler) pollMediaSync(ctx context.Context) {
	if database.DB == nil {
		return
	}
	cfg := mediasync.LoadConfig(database.DB)
	if !cfg.SyncEnabled || cfg.Adapter == mediasync.AdapterDisabled {
		return
	}
	if !s.pollMediaSyncRunning.CompareAndSwap(false, true) {
		log.Println("⏳ 上一轮媒体服务器双向同步尚未完成，跳过本次触发")
		return
	}
	defer s.pollMediaSyncRunning.Store(false)

	adapter, err := mediasync.NewAdapter(cfg, nil)
	if err != nil {
		log.Printf("⚠️ [媒体同步] 构造适配器失败: %v", err)
		return
	}

	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	report, err := mediasync.RunSync(runCtx, database.DB, cfg, adapter, s.resolveBGMProvider())
	if err != nil {
		log.Printf("❌ [媒体同步] 定时同步失败 (%s): %v", cfg.Adapter, err)
		return
	}
	log.Printf("🔄 [媒体同步] %s", report.Message)
}

// pollAutoSeedCleanup 定时执行看完/入库超期自动清旧种（独立热开关 + dry-run + 路径防线）
func (s *Scheduler) pollAutoSeedCleanup(ctx context.Context) {
	if database.DB == nil || s.downloader == nil {
		return
	}
	cfg := seedcleanup.LoadConfig(database.DB)
	if !cfg.Enabled {
		return
	}
	if !s.pollAutoSeedCleanupRunning.CompareAndSwap(false, true) {
		log.Println("⏳ 上一轮自动清旧种尚未完成，跳过本次触发")
		return
	}
	defer s.pollAutoSeedCleanupRunning.Store(false)

	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	report, err := seedcleanup.Run(runCtx, database.DB, s.downloader, seedcleanup.RunOptions{})
	if err != nil {
		log.Printf("❌ [清旧种] 定时任务执行失败: %v", err)
		return
	}
	log.Printf("🧹 [清旧种] 定时执行完成: %s", report.Message)
}
