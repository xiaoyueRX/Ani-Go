// Package api 提供 HTTP REST API 服务
// 包含 JWT 鉴权、路由注册、服务启动
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/ai"
	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mcp"
	"github.com/xiaoyueRX/Ani-Go/internal/notifier"
	"github.com/xiaoyueRX/Ani-Go/internal/notifier/v2"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"github.com/xiaoyueRX/Ani-Go/internal/relay"
	"github.com/xiaoyueRX/Ani-Go/internal/search"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

// Server 持有 API 所需的依赖
type Server struct {
	deleteMu          sync.Mutex // 串行化 Web 删除请求的归属检查与执行
	bgmFlows          bangumiFlows
	settingsMu        sync.Mutex
	appContext        context.Context
	reloadIntervals   func()
	downloader        core.Downloader
	triggerSupplement func(ctx context.Context, subID uint) error
	pluginManager     *plugin.Manager
	taskParser        core.TaskParser
	mikanSrc          *source.MikanSource // Mikan 资源源，用于字幕组查询
	multiSrc          core.Source         // 聚合资源源，用于搜索
	smartExpander     *search.Expander
	smartAggregator   *search.Aggregator
	yucSrc            *source.YucWikiSource // yuc.wiki 资源源，用于时间表
	version           string
	logPath           string
	eventBus          core.EventBus
	notifyMgr         *v2.NotifyManager
	notifyBusMu       sync.Mutex
	eventNotify       *notify.Bus
	backupManager     *backup.BackupManager // 备份管理器
	md                core.MetadataProvider
	mcpServer         *mcp.Server            // MCP 服务端
	organizer         *organizer.TVOrganizer // 文件整理器（用于 Dry-Run 预览）
	pluginReloadMu    sync.Mutex             // 保护插件并发重载与状态切换
	mediaSyncRunning  atomic.Bool            // 保护手动媒体双向同步并发执行
	relayMu           sync.Mutex
	relayManager      *relay.Manager
	scheduleStoreOnce sync.Once
	scheduleStore     *scheduleSnapshotStore
	startedAt         time.Time
}

func (s *Server) jobContext() context.Context {
	if s.appContext == nil {
		return context.Background()
	}
	return s.appContext
}

// StartServer 启动 HTTP API 服务（支持优雅关闭）
// staticHandler 为嵌入式前端静态文件服务，若为 nil 则仅提供 API 服务
type ServerOptions struct {
	Stopped            chan<- struct{}
	ReloadIntervals    func()
	SmartSearchEnabled bool
	AIChat             ai.Classifier
	BackupManager      *backup.BackupManager
	Organizer          *organizer.TVOrganizer
	EventNotify        *notify.Bus
	RelayManager       *relay.Manager
}

func StartServer(ctx context.Context, host string, port int, version string, allowedOrigins []string, dl core.Downloader, triggerSupp func(ctx context.Context, subID uint) error, pluginMgr *plugin.Manager, parser core.TaskParser, mikan *source.MikanSource, yuc *source.YucWikiSource, multi core.Source, staticHandler http.Handler, logPath string, notifyMgr *v2.NotifyManager, md core.MetadataProvider, bus core.EventBus, options ...ServerOptions) *http.Server {
	opts := ServerOptions{}
	if len(options) > 0 {
		opts = options[0]
	}

	bm := opts.BackupManager
	if bm == nil {
		bm = backup.NewBackupManager(&config.Config{})
	}

	// 初始化 MCP 服务端
	mcpServer := mcp.NewServer(func() string {
		var s database.Setting
		if err := database.DB.Where("key = ?", "MCP_TOKEN").First(&s).Error; err == nil {
			return strings.TrimSpace(s.Value)
		}
		return ""
	})
	mcpServer.SetAllowedOrigins(allowedOrigins)
	opsDeps := mcp.AnimeOpsDeps{Downloader: dl, MultiSource: multi, TriggerSupplement: triggerSupp}
	if triggerSupp != nil {
		opsDeps.TriggerRefresh = func() {
			var ids []uint
			if err := database.DB.WithContext(ctx).Model(&database.Subscription{}).Where("enabled = ?", true).Pluck("id", &ids).Error; err != nil {
				if ctx.Err() == nil {
					log.Printf("[MCP] 查询历史补全订阅失败: %v", err)
				}
				return
			}
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				jobCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				err := triggerSupp(jobCtx, id)
				cancel()
				if err != nil && ctx.Err() == nil {
					log.Printf("[MCP] 订阅 %d 历史补全失败: %v", id, err)
				}
			}
		}
	}
	mcpServer.RegisterAnimeOpsTools(opsDeps)
	mcpServer.RegisterGovernanceTools(mcp.GovernanceDeps{
		PluginManager: pluginMgr,
		Downloader:    dl,
		Version:       version,
	})

	s := &Server{
		appContext: ctx, reloadIntervals: opts.ReloadIntervals,
		downloader:        dl,
		triggerSupplement: triggerSupp,
		pluginManager:     pluginMgr,
		taskParser:        parser,
		mikanSrc:          mikan,
		yucSrc:            yuc,
		multiSrc:          multi,
		eventBus:          bus,
		version:           version,
		smartExpander:     search.NewExpander(opts.AIChat, opts.SmartSearchEnabled),
		smartAggregator:   search.NewAggregator(multi),
		logPath:           logPath,
		notifyMgr:         notifyMgr,
		eventNotify:       opts.EventNotify,
		backupManager:     bm,
		md:                md,
		mcpServer:         mcpServer,
		organizer:         opts.Organizer,
		startedAt:         time.Now(),
		relayManager:      opts.RelayManager,
	}
	s.registerExtraMCPTools()
	s.loadMCPToolPolicy()

	mux := http.NewServeMux()
	s.registerRoutes(mux)

	apiHandler := auth.ProxyHeadersMiddleware(
		auth.CORSMiddleware(allowedOrigins)(
			gzipMiddleware(
				auth.AuthMiddleware(mux),
			),
		),
	)

	// 将 API 处理器与静态文件处理器合并
	var finalHandler http.Handler
	if staticHandler != nil {
		finalHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// API 与 MCP 路由优先走 API Handler（MCP 自带独立 Bearer Token 强鉴权）
			if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") {
				apiHandler.ServeHTTP(w, r)
				return
			}
			// 其余全部交给静态文件处理器（含 SPA 回退）
			staticHandler.ServeHTTP(w, r)
		})
		log.Println("✅ 前端静态文件处理器已挂载（非 /api/*、/mcp 或 /mcp/* 路径 → SPA 回退）")
	} else {
		finalHandler = apiHandler
	}

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	srv := &http.Server{
		BaseContext:  func(net.Listener) context.Context { return ctx },
		Addr:         addr,
		Handler:      finalHandler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 90 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		log.Printf("🌐 HTTP 服务启动: http://%s", addr)
		log.Printf("   API 文档: http://%s/api/login (POST)", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("❌ HTTP 服务异常退出: %v", err)
		}
	}()

	mirrorDone := make(chan struct{})
	scheduleDone := make(chan struct{})
	s.startScheduleRefresher(ctx, scheduleDone)
	go func() {
		<-ctx.Done()
		log.Println("🛑 HTTP 服务正在关闭...")
		if s.relayManager != nil {
			s.relayManager.StopAll()
		}
		if s.mcpServer != nil {
			s.mcpServer.Close()
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
		}
		<-mirrorDone
		<-scheduleDone
		if opts.Stopped != nil {
			close(opts.Stopped)
		}
	}()

	// 启动时自动测速，选择最快的 Mikan 镜像
	go func() {
		defer close(mirrorDone)
		if s.mikanSrc == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		log.Println("📡 正在测速 Mikan 镜像...")
		results := s.mikanSrc.TestLatency(ctx)
		if ctx.Err() != nil {
			return
		}
		best := source.BestDomain(results, s.mikanSrc.GetDomain())
		for _, r := range results {
			status := "✅"
			if !r.OK {
				status = "❌"
			}
			log.Printf("  %s %s: %dms", status, r.Domain, r.Latency)
		}
		if best != s.mikanSrc.GetDomain() {
			log.Printf("🚀 自动切换镜像: %s → %dms", best, func() int64 {
				for _, r := range results {
					if r.Domain == best {
						return r.Latency
					}
				}
				return 0
			}())
			s.mikanSrc.SetDomain(best)
		} else {
			log.Printf("✅ 当前镜像 %s 表现最佳", best)
		}
	}()

	return srv
}

func (s *Server) SetBackupManager(bm *backup.BackupManager) {
	s.backupManager = bm
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	// 认证接口（AuthMiddleware 放行）
	mux.HandleFunc("/api/login", handleLogin)
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/v1/health", s.handleHealth)

	// 用户信息与头像
	mux.HandleFunc("GET /api/me", handleMe)
	mux.HandleFunc("POST /api/user/change-password", s.handleChangePassword)
	mux.HandleFunc("POST /api/user/avatar", s.handleUploadAvatar)
	mux.HandleFunc("GET /api/user/avatar", s.handleGetAvatar)

	// 订阅管理 CRUD
	mux.HandleFunc("GET /api/subscriptions", s.handleListSubscriptions)
	mux.HandleFunc("POST /api/subscriptions", s.handleCreateSubscription)
	mux.HandleFunc("POST /api/subscriptions/batch", s.handleBatchCreateSubscriptions)
	mux.HandleFunc("GET /api/subgroups", s.handleGetSubgroups)
	mux.HandleFunc("GET /api/subscriptions/{id}", s.handleGetSubscription)
	mux.HandleFunc("GET /api/subscriptions/{id}/download-tasks", s.handleSubscriptionDownloadTasks)
	mux.HandleFunc("PUT /api/subscriptions/{id}", s.handleUpdateSubscription)
	mux.HandleFunc("DELETE /api/subscriptions/{id}", s.handleDeleteSubscription)
	mux.HandleFunc("POST /api/subscriptions/batch-delete", s.handleBatchDeleteSubscriptions)
	mux.HandleFunc("POST /api/subscriptions/batch-restore", s.handleBatchRestoreSubscriptions)
	mux.HandleFunc("POST /api/subscriptions/{id}/trigger-supplement", s.handleTriggerSupplement)
	mux.HandleFunc("POST /api/subscriptions/supplement-all", s.handleSupplementAll)

	// 剧集管理
	mux.HandleFunc("PUT /api/episodes/{id}/status", s.handleUpdateEpisodeStatus)
	mux.HandleFunc("POST /api/episodes/{id}/retry-organize", s.handleRetryOrganization)
	mux.HandleFunc("POST /api/subscriptions/{id}/episodes/batch-delete", s.handleBatchDeleteEpisodes)
	mux.HandleFunc("POST /api/subscriptions/{id}/episodes/cleanup-stalled", s.handleCleanupStalledEpisodes)
	mux.HandleFunc("POST /api/subscriptions/{id}/verify-files", s.handleVerifyFiles)
	mux.HandleFunc("POST /api/subscriptions/{id}/episodes/{episodeID}/restore-file", s.handleRestoreFile)

	// 下载队列
	mux.HandleFunc("GET /api/downloads", s.handleListDownloads)
	mux.HandleFunc("POST /api/downloads", s.handleCreateDownload)
	mux.HandleFunc("POST /api/downloads/pause-all", s.handlePauseAllDownloads)
	mux.HandleFunc("POST /api/downloads/resume-all", s.handleResumeAllDownloads)
	mux.HandleFunc("GET /api/downloads/qb/health", s.handleQBHealth)
	mux.HandleFunc("GET /api/downloads/orphans", s.handleScanOrphanTorrents)
	mux.HandleFunc("POST /api/downloads/orphans/cleanup", s.handleCleanupOrphanTorrents)
	mux.HandleFunc("DELETE /api/downloads/{hash}", s.handleDeleteDownload)
	mux.HandleFunc("POST /api/downloads/{hash}/pause", s.handlePauseDownload)
	mux.HandleFunc("POST /api/downloads/{hash}/resume", s.handleResumeDownload)
	mux.HandleFunc("POST /api/downloader/test", s.handleTestDownloader)

	// 远程中转下载（开源通用热配置）
	mux.HandleFunc("GET /api/relay/config", s.handleGetRelayConfig)
	mux.HandleFunc("PUT /api/relay/config", s.handleUpdateRelayConfig)
	mux.HandleFunc("POST /api/relay/test", s.handleTestRelay)
	mux.HandleFunc("GET /api/relay/tasks", s.handleListRelayTasks)
	mux.HandleFunc("POST /api/relay/scan", s.handleTriggerRelayScan)
	mux.HandleFunc("POST /api/relay/tasks/{id}/cancel", s.handleCancelRelayTask)
	mux.HandleFunc("POST /api/relay/tasks/{id}/retry", s.handleRetryRelayTask)

	// 设置
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handleUpdateSettings)
	mux.HandleFunc("GET /api/settings/custom-regex", s.handleGetCustomRegex)
	mux.HandleFunc("POST /api/settings/custom-regex/reload", s.handleReloadCustomRegex)
	mux.HandleFunc("POST /api/settings/custom-regex/test", s.handleTestCustomRegex)
	mux.HandleFunc("GET /api/logs", s.handleGetLogs)
	mux.HandleFunc("GET /api/system/cache-stats", s.handleGetCacheStats)

	// 自动洗版规则、试算与审计队列
	mux.HandleFunc("GET /api/wash/config", s.handleGetWashConfig)
	mux.HandleFunc("PUT /api/wash/config", s.handleUpdateWashConfig)
	mux.HandleFunc("POST /api/wash/score", s.handleScoreWashCandidate)
	mux.HandleFunc("GET /api/wash/audits", s.handleListWashAudits)
	mux.HandleFunc("POST /api/wash/audits/{id}/cleanup", s.handleCleanupWashAudit)
	mux.HandleFunc("POST /api/wash/audits/{id}/cancel", s.handleCancelWashAudit)
	mux.HandleFunc("GET /api/subscriptions/{id}/wash", s.handleGetSubscriptionWash)
	mux.HandleFunc("PUT /api/subscriptions/{id}/wash", s.handleUpdateSubscriptionWash)
	mux.HandleFunc("DELETE /api/subscriptions/{id}/wash", s.handleResetSubscriptionWash)

	// 备份管理
	mux.HandleFunc("GET /api/backup/list", s.handleListBackups)
	mux.HandleFunc("POST /api/backup/create", s.handleCreateBackup)
	mux.HandleFunc("POST /api/backup/restore", s.handleRestoreBackup)
	mux.HandleFunc("DELETE /api/backup/{name}", s.handleDeleteBackup)
	mux.HandleFunc("GET /api/backup/download/{name}", s.handleDownloadBackup)

	// 通知测试与投递日志监控
	mux.HandleFunc("POST /api/notify/test", s.handleTestNotify)
	mux.HandleFunc("GET /api/notifications/logs", s.handleListNotificationLogs)
	mux.HandleFunc("DELETE /api/notifications/logs", s.handleClearNotificationLogs)
	mux.HandleFunc("GET /api/notifications/stats", s.handleGetNotificationStats)

	// 统一事件推送多渠道热切换与站内告警中心
	mux.HandleFunc("GET /api/notifications/channels", s.handleListNotificationChannels)
	mux.HandleFunc("POST /api/notifications/channels", s.handleCreateNotificationChannel)
	mux.HandleFunc("PUT /api/notifications/channels/{id}", s.handleUpdateNotificationChannel)
	mux.HandleFunc("PATCH /api/notifications/channels/{id}", s.handleUpdateNotificationChannel)
	mux.HandleFunc("DELETE /api/notifications/channels/{id}", s.handleDeleteNotificationChannel)
	mux.HandleFunc("POST /api/notifications/channels/{id}/test", s.handleTestNotificationChannel)
	mux.HandleFunc("POST /api/notifications/qq/bind/start", s.handleQQBindStart)
	mux.HandleFunc("POST /api/notifications/qq/bind/poll", s.handleQQBindPoll)
	mux.HandleFunc("GET /api/notifications/config", s.handleGetNotificationConfig)
	mux.HandleFunc("PUT /api/notifications/config", s.handleUpdateNotificationConfig)
	mux.HandleFunc("GET /api/notifications/alerts", s.handleListNotificationAlerts)
	mux.HandleFunc("GET /api/notifications/alerts/unread-count", s.handleGetUnreadAlertCount)
	mux.HandleFunc("POST /api/notifications/alerts/read-all", s.handleMarkAllAlertsRead)
	mux.HandleFunc("POST /api/notifications/alerts/{id}/read", s.handleMarkAlertRead)

	// 通知模板系统 (Notification Templates)
	mux.HandleFunc("GET /api/notifications/templates", s.handleListNotificationTemplates)
	mux.HandleFunc("PUT /api/notifications/templates", s.handleUpdateNotificationTemplate)
	mux.HandleFunc("POST /api/notifications/templates/preview", s.handlePreviewNotificationTemplate)
	mux.HandleFunc("POST /api/notifications/templates/reset", s.handleResetNotificationTemplate)

	// 系列归并（TMDB Collection Auto-Merge）
	mux.HandleFunc("POST /api/subscriptions/merge-collections", s.handleMergeCollections)
	mux.HandleFunc("POST /api/subscriptions/{id}/resolve-collection", s.handleResolveSubscriptionCollection)

	// RSS 探针
	mux.HandleFunc("POST /api/rss/preview", s.handlePreviewRSS)

	// 整理路径 Dry-Run 预览
	mux.HandleFunc("POST /api/organize/preview", s.handlePreviewOrganize)

	// 数据迁移
	mux.HandleFunc("POST /api/migrate", s.handleMigrateData)

	// 任务解析
	mux.HandleFunc("POST /api/parse", s.handleParseTask)

	// 搜索番剧
	mux.HandleFunc("GET /api/search", s.handleSearchAnime)
	mux.HandleFunc("POST /api/search/smart", s.handleSmartSearch)
	mux.HandleFunc("GET /api/search/capabilities", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"smart_search": s.smartExpander.Enabled()})
	})

	// Mikan 字幕组查询（根据 BangumiID 获取字幕组 RSS URL）
	mux.HandleFunc("GET /api/mikan/groups", s.handleMikanGroups)

	// 插件管理
	mux.HandleFunc("GET /api/plugins", s.handleListPlugins)
	mux.HandleFunc("POST /api/plugins/save", s.handleSavePlugin)
	mux.HandleFunc("DELETE /api/plugins/{id}", s.handleDeletePlugin)
	mux.HandleFunc("POST /api/plugins/toggle", s.handleTogglePlugin)
	mux.HandleFunc("POST /api/plugins/{id}/toggle", s.handleTogglePlugin)
	mux.HandleFunc("GET /api/plugins/custom", s.handleGetCustomPlugins)
	mux.HandleFunc("POST /api/plugins/custom", s.handleSavePlugin)
	mux.HandleFunc("POST /api/plugins/reload", s.handleReloadPlugins)
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		mux.HandleFunc(method+" /api/plugins/cloud-115/config", s.withCloud115(s.handleCloud115Config))
		mux.HandleFunc(method+" /api/plugins/{id}/panel/credential", s.handlePanelCredential)
	}
	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /api/plugins/cloud-115/tasks", s.withCloud115(s.handleCloud115Tasks))
	}
	for _, method := range []string{"GET", "PUT"} {
		mux.HandleFunc(method+" /api/plugins/cloud-115/strm/config", s.withCloud115(s.handleCloud115StrmConfig))
	}
	mux.HandleFunc("POST /api/plugins/cloud-115/strm/export", s.withCloud115(s.handleCloud115StrmExport))

	mux.HandleFunc("POST /api/plugins/{id}/panel/actions/{action}", s.handlePanelAction)

	// 新番时间表（使用 yuc.wiki 数据源）
	mux.HandleFunc("GET /api/schedule", s.handleSchedule)
	mux.HandleFunc("GET /api/schedule/bangumi", s.handleScheduleBangumi)
	mux.HandleFunc("GET /api/schedule/hd-cover", s.handleScheduleHDCover)
	mux.HandleFunc("GET /api/subscriptions/heal-covers/status", s.handleGetHealCoversStatus)
	mux.HandleFunc("POST /api/subscriptions/heal-covers", s.handleHealSubscriptionCovers)
	mux.HandleFunc("GET /api/bangumi/subject/", s.handleGetBangumiSubject)
	mux.HandleFunc("GET /api/bangumi/auth/link", s.handleBangumiAuthLink)
	mux.HandleFunc("GET /api/bangumi/auth/callback", s.handleBangumiAuthCallback)

	// Bangumi Token 守护与媒体服务器双向同步
	mux.HandleFunc("GET /api/bgm/token/status", s.handleGetBGMTokenStatus)
	mux.HandleFunc("POST /api/bgm/token/check", s.handleCheckBGMToken)
	mux.HandleFunc("GET /api/mediasync/config", s.handleGetMediaSyncConfig)
	mux.HandleFunc("PUT /api/mediasync/config", s.handleUpdateMediaSyncConfig)
	mux.HandleFunc("POST /api/mediasync/test", s.handleTestMediaSyncConnection)
	mux.HandleFunc("POST /api/mediasync/run", s.handleRunMediaSync)
	mux.HandleFunc("GET /api/mediasync/history", s.handleListMediaSyncHistory)

	// 看完/入库超期自动清旧种
	mux.HandleFunc("GET /api/seedcleanup/config", s.handleGetSeedCleanupConfig)
	mux.HandleFunc("PUT /api/seedcleanup/config", s.handleUpdateSeedCleanupConfig)
	mux.HandleFunc("POST /api/seedcleanup/preview", s.handlePreviewSeedCleanup)
	mux.HandleFunc("POST /api/seedcleanup/run", s.handleRunSeedCleanup)

	// Mikan 镜像测速
	mux.HandleFunc("POST /api/mikan/test-mirrors", s.handleTestMirrors)
	mux.HandleFunc("POST /api/bgm/test-mirrors", s.handleBGMTestMirrors)
	mux.HandleFunc("POST /api/mikan/select-mirror", s.handleSelectMirror)
	mux.HandleFunc("POST /api/bgm/select-mirror", s.handleBGMSelectMirror)

	// AI 模型列表
	mux.HandleFunc("POST /api/ai/models", s.handleGetAIModels)

	// 图片代理（Bilibili CDN 热链保护绕过）
	mux.HandleFunc("GET /api/proxy/image", s.handleProxyImage)

	// 版本信息
	mux.HandleFunc("GET /api/version", s.handleGetVersion)
	mux.HandleFunc("GET /api/system/update/check", s.handleCheckUpdate)
	mux.HandleFunc("GET /api/system/update/progress", s.handleGetUpdateProgress)
	mux.HandleFunc("POST /api/system/update/execute", s.handleExecuteUpdate)

	// 事件流 (SSE)
	mux.HandleFunc("GET /api/events/stream", s.handleEventStream)

	// MCP 协议服务 (Streamable HTTP /mcp + 兼容旧 SSE + JSON-RPC)
	mux.HandleFunc("/mcp", s.mcpServer.HandleStreamableHTTP)
	mux.HandleFunc("GET /mcp/sse", s.mcpServer.HandleSSE)
	mux.HandleFunc("POST /mcp/messages", s.mcpServer.HandleMessages)
	mux.HandleFunc("POST /api/mcp/token/generate", s.handleGenerateMCPToken)
	mux.HandleFunc("GET /api/mcp/tools/policy", s.handleGetMCPToolPolicy)
	mux.HandleFunc("PUT /api/mcp/tools/policy", s.handleUpdateMCPToolPolicy)
	// 未匹配 /api/* 路径统一返回 404 JSON（不影响 SPA 回退与未鉴权 401 JSON）
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "接口不存在"})
	})
}

// ============================================================
// 请求/响应结构
// ============================================================

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	Message  string `json:"message"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// ============================================================
// 认证处理器
// ============================================================

const (
	loginMaxBodyBytes    = 64 << 10
	loginRateLimitWindow = time.Minute
	loginRateLimitMax    = 20
)

type loginRateLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
}

var defaultLoginLimiter = &loginRateLimiter{
	attempts: make(map[string][]time.Time),
}

func (l *loginRateLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-loginRateLimitWindow)
	// 周期性清理过期 IP 记录，避免内存长期增长
	if len(l.attempts) > 512 {
		for k, ts := range l.attempts {
			var kept []time.Time
			for _, t := range ts {
				if t.After(cutoff) {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				delete(l.attempts, k)
			} else {
				l.attempts[k] = kept
			}
		}
	}
	prev := l.attempts[ip]
	kept := prev[:0]
	for _, t := range prev {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= loginRateLimitMax {
		l.attempts[ip] = kept
		return false
	}
	l.attempts[ip] = append(kept, now)
	return true
}

func resetLoginRateLimiter() {
	defaultLoginLimiter.mu.Lock()
	defaultLoginLimiter.attempts = make(map[string][]time.Time)
	defaultLoginLimiter.mu.Unlock()
}

func clientIPFromRequest(r *http.Request) string {
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if ip := strings.TrimSpace(r.RemoteAddr); ip != "" {
		return ip
	}
	return "unknown"
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}

	if !defaultLoginLimiter.allow(clientIPFromRequest(r), time.Now()) {
		writeJSON(w, http.StatusTooManyRequests, errorResponse{Error: "登录尝试过于频繁，请稍后再试"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, loginMaxBodyBytes)
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{Error: "请求体过大"})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	if req.Username == "" || req.Password == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "用户名和密码不能为空"})
		return
	}

	var user database.User
	if err := database.DB.WithContext(r.Context()).Where("username = ?", req.Username).First(&user).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "账户数据暂时不可用"})
			return
		}
		log.Printf("⚠️  登录失败: 用户 %s 不存在", req.Username)
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "用户名或密码错误"})
		return
	}

	if !auth.CheckPassword(req.Password, user.PasswordHash) {
		log.Printf("⚠️  登录失败: 用户 %s 密码错误", req.Username)
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "用户名或密码错误"})
		return
	}

	token, err := auth.GenerateToken(req.Username, user.TokenVersion)
	if err != nil {
		log.Printf("❌ JWT 签发失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "Token 生成失败"})
		return
	}

	log.Printf("✅ 用户 %s 登录成功", req.Username)
	writeJSON(w, http.StatusOK, loginResponse{
		Token:    token,
		Username: req.Username,
		Message:  "登录成功",
	})
}

func handleMe(w http.ResponseWriter, r *http.Request) {
	token := extractToken(r)
	claims, err := auth.ValidateToken(token)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "Token 无效"})
		return
	}

	var user database.User
	if err := database.DB.WithContext(r.Context()).Where("username = ? AND token_version = ?", claims.Username, claims.TokenVersion).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "登录已过期，请重新登录"})
		} else {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "账户数据暂时不可用"})
		}
		return
	}

	isDefaultPassword := auth.CheckPassword("admin", user.PasswordHash)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"username":            claims.Username,
		"avatar_url":          user.AvatarURL,
		"is_default_password": isDefaultPassword,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": s.version,
		"time":    time.Now().Format(time.RFC3339),
	})
}

// ============================================================
// 辅助函数
// ============================================================

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func extractToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if len(auth) > 7 && auth[:7] == "Bearer " {
		return auth[7:]
	}
	return ""
}

// ============================================================
// 备份管理 API
// ============================================================

// handleListBackups 列出所有备份文件
// GET /api/backup/list
func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	if s.backupManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "备份管理器未初始化"})
		return
	}

	files, err := s.backupManager.ListBackups()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, files)
}

// handleCreateBackup 手动创建备份
// POST /api/backup/create body: {"include_episodes": false}
func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	if s.backupManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "备份管理器未初始化"})
		return
	}

	var req struct {
		IncludeEpisodes bool `json:"include_episodes"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	if err := s.backupManager.CreateBackup(ctx, req.IncludeEpisodes); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "备份创建成功"})
}

// handleRestoreBackup 从备份恢复
// POST /api/backup/restore body: {"name": "anigo_backup_20260830_full.json"}
func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	if s.backupManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "备份管理器未初始化"})
		return
	}

	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	if req.Name == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "备份文件名不能为空"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	restore := func() error { return s.backupManager.RestoreBackup(ctx, req.Name) }
	var err error
	if s.pluginManager == nil {
		err = restore()
	} else {
		err = s.pluginManager.RestoreConfiguration(restore)
	}
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "备份文件不存在"})
		return
	}
	var memberErr *backup.UnrepresentableMemberError
	if errors.As(err, &memberErr) {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: memberErr.Error()})
		return
	}
	if errors.Is(err, backup.ErrInvalidArchive) {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "备份格式或完整性校验失败，数据未恢复"})
		return
	}
	if errors.Is(err, plugin.ErrReloadAfterRestore) {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "备份已写入数据库，插件重新加载失败，请检查配置后重载插件"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "恢复备份失败，请检查备份文件和数据库状态"})
		return
	}

	// 同步热重载内存状态：自定义正则、通知管理器、下载器、Mikan/Bangumi 实例、定时备份计划与轮询周期
	if err := loadCustomPatternsFromDB(); err != nil {
		log.Printf("⚠️  恢复备份后重载自定义正则失败: %v", err)
	}
	if s.notifyMgr != nil {
		s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
		if err := s.notifyMgr.ReloadTemplates(); err != nil {
			log.Printf("⚠️  恢复备份后重载通知模板失败: %v", err)
		}
	}
	if database.DB != nil {
		if vals, err := settingValues(database.DB.WithContext(r.Context())); err != nil {
			log.Printf("⚠️  恢复备份后读取设置失败: %v", err)
		} else {
			s.reloadDownloader(configuredDownloaders(vals))
			s.reloadSourceAndMetadata(vals["MIKAN_DOMAIN"], true, true)
		}
	}
	if s.backupManager != nil {
		if err := s.backupManager.ReloadSchedule(); err != nil {
			log.Printf("⚠️  恢复备份后重载定时备份计划失败: %v", err)
		}
	}
	if s.reloadIntervals != nil {
		s.reloadIntervals()
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "恢复成功，已同步刷新运行时配置"})
}

// handleDeleteBackup 删除备份文件
// DELETE /api/backup/{name}
func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	if s.backupManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "备份管理器未初始化"})
		return
	}

	name := r.PathValue("name")
	if name == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "备份文件名不能为空"})
		return
	}

	if err := s.backupManager.DeleteBackup(name); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "备份文件不存在"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "备份文件已删除"})
}

// handleDownloadBackup 下载备份文件
// GET /api/backup/download/{name}
func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	if s.backupManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "备份管理器未初始化"})
		return
	}

	name := r.PathValue("name")
	if name == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "备份文件名不能为空"})
		return
	}

	filePath := s.backupManager.GetBackupPath(name)
	if filePath == "" {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "备份文件不存在"})
		return
	}

	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", name))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, filePath)
}
