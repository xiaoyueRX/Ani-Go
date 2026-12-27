package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xiaoyueRX/Ani-Go/internal/ai"
	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notifier"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/search"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
	"github.com/xiaoyueRX/Ani-Go/internal/update"
	"gorm.io/gorm"
)

// ============================================================
// 死种/超时检测
// ============================================================

// getStallTimeout 获取指定订阅的超时阈值，默认从设置表读取
func getStallTimeout(sub ...database.Subscription) time.Duration {
	if len(sub) > 0 && sub[0].StallTimeoutHours > 0 {
		return time.Duration(sub[0].StallTimeoutHours) * time.Hour
	}
	var setting database.Setting
	if err := database.DB.Where("key = ?", "stall_timeout_hours").First(&setting).Error; err == nil {
		if hours, err := strconv.Atoi(setting.Value); err == nil && hours > 0 {
			return time.Duration(hours) * time.Hour
		}
	}
	return 24 * time.Hour
}

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	v := s.version
	if v == "" {
		v = "v0.6.0"
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"version": v,
		"changelog": []string{
			"🏛️ 微内核与插件解耦架构：主干专注于五步极速流水线，周边生态全插拔，停用时 0 协程、0 网络、0 错误日志",
			"🧠 智能消歧与 Token 熔断保护：Bangumi 放送时间对齐（0 Token 化解 95% 歧义）、终身唯一 SQLite 解析缓存与每日限额熔断",
			"🤖 原生外部 AI 控制 (MCP Server)：标准 SSE + Bearer 强鉴权，暴露 6 项业务运维工具与 4 项系统治理工具",
			"🛡️ 做种生命周期与磁盘防爆急停：完成做种仅删任务记录永不删物理硬链接，剩余空间 < 5GB 自动熔断阻断新增下载",
			"👁️ 媒体整理 Dry-Run 预检：提供路径预览与冲突检测 API，无写入安全预测整理结果",
			"⚡ 下载器高可用与深度加固：Aria2 / Transmission URL 自动清洗、qB 超时防护、下载器连通性一键测试",
		},
	})
}

// handleCheckUpdate 检查云端最新版本
func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	mgr := update.DefaultManager
	if mgr == nil {
		mgr = update.InitManager(s.version)
	}
	info, err := mgr.CheckUpdate(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"current_version": s.version,
			"has_update":      false,
			"error":           err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// handleGetUpdateProgress 获取更新进度
func (s *Server) handleGetUpdateProgress(w http.ResponseWriter, r *http.Request) {
	mgr := update.DefaultManager
	if mgr == nil {
		mgr = update.InitManager(s.version)
	}
	writeJSON(w, http.StatusOK, mgr.GetProgress())
}

// handleExecuteUpdate 执行一键平滑更新
func (s *Server) handleExecuteUpdate(w http.ResponseWriter, r *http.Request) {
	mgr := update.DefaultManager
	if mgr == nil {
		mgr = update.InitManager(s.version)
	}
	if err := mgr.ExecuteUpdate(r.Context()); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "已成功下发平滑更新指令"})
}

// countStalledEpisodes 统计订阅下所有卡住的剧集数
func countStalledEpisodes(subID uint, timeout time.Duration) int {
	cutoff := time.Now().Add(-timeout)
	var count int64
	database.DB.Model(&database.Episode{}).
		Where("subscription_id = ?", subID).
		Where(database.StalledEpisodePredicate).
		Where("(status = 'pending' AND created_at < ?) OR (status = 'downloading' AND download_started_at < ?)", cutoff, cutoff).
		Count(&count)
	return int(count)
}

// batchStalledCounts 批量获取多个订阅的超时剧集数
func batchStalledCounts(subIDs []uint, timeout time.Duration) map[uint]int {
	if len(subIDs) == 0 {
		return map[uint]int{}
	}
	cutoff := time.Now().Add(-timeout)
	type stalledResult struct {
		SubscriptionID uint
		Count          int64
	}
	var results []stalledResult
	database.DB.Model(&database.Episode{}).
		Select("subscription_id, count(*) as count").
		Where("subscription_id IN ?", subIDs).
		Where(database.StalledEpisodePredicate).
		Where("(status = 'pending' AND created_at < ?) OR (status = 'downloading' AND download_started_at < ?)", cutoff, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM episodes AS done WHERE done.subscription_id = episodes.subscription_id AND done.deleted_at IS NULL AND done.season = episodes.season AND done.number = episodes.number AND done.number > 0 AND done.status IN ('organized', 'completed'))").
		Group("subscription_id").
		Find(&results)

	m := make(map[uint]int, len(results))
	for _, r := range results {
		m[r.SubscriptionID] = int(r.Count)
	}
	return m
}

// isEpisodeStalled 判断单个剧集是否超时
func isEpisodeStalled(ep database.Episode, timeout time.Duration) bool {
	cutoff := time.Now().Add(-timeout)
	switch ep.Status {
	case "pending":
		return ep.CreatedAt.Before(cutoff)
	case "downloading":
		return ep.DownloadStartedAt != nil && ep.DownloadStartedAt.Before(cutoff)
	default:
		return false
	}
}

// handleUpdateEpisodeStatus 更新或清除手工标记，保留下载器的状态和重试时间。
func (s *Server) handleUpdateEpisodeStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的剧集 ID"})
		return
	}
	var req struct {
		Status *string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Status == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "需要提供状态值"})
		return
	}
	switch *req.Status {
	case "", "pending", "downloading", "completed", "failed":
	default:
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的状态值"})
		return
	}
	updated := database.DB.WithContext(r.Context()).Model(&database.Episode{}).Where("id = ?", id).UpdateColumn("manual_status", *req.Status)
	if updated.Error != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "更新失败"})
		return
	}
	if updated.RowsAffected == 0 {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "剧集不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": *req.Status, "manual_status": *req.Status})
}

// ============================================================
// 设置
// ============================================================

type settingsRequest struct {
	Settings map[string]string `json:"settings"`
}

// handleGetSettings 获取所有设置
// GET /api/settings
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	var settings []database.Setting
	if err := database.DB.WithContext(r.Context()).Find(&settings).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "获取设置失败"})
		return
	}

	result := make(map[string]string, len(settings))
	for _, setting := range settings {
		if internalPluginSetting(setting.Key) || strings.EqualFold(setting.Key, "MCP_TOKEN_CONFIGURED") {
			continue
		}
		val := setting.Value
		if strings.EqualFold(setting.Key, "MCP_TOKEN") {
			result["MCP_TOKEN_CONFIGURED"] = strconv.FormatBool(strings.TrimSpace(val) != "")
			continue
		}
		if sensitiveSetting(setting.Key) {
			val = ""
		}
		result[setting.Key] = val
	}
	writeJSON(w, http.StatusOK, result)
}

// handleUpdateSettings 批量更新设置
// PUT /api/settings
func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	if len(req.Settings) == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "未提供任何设置项"})
		return
	}

	if err := validatePollingIntervals(req.Settings); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	var cfg config.DownloadersConfig
	var changed bool
	newAvatar, avatarChanged := req.Settings[avatarSettingKey]
	var previousAvatar string
	err := database.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if avatarChanged {
			if err := tx.Model(&database.Setting{}).Select("value").Where("key = ?", avatarSettingKey).Scan(&previousAvatar).Error; err != nil {
				return err
			}
		}
		var err error
		cfg, changed, err = applySettings(tx, req.Settings)
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存设置失败"})
		return
	}

	if avatarChanged && previousAvatar != newAvatar {
		removeUploadedAvatar(previousAvatar)
	}

	log.Printf("✅ 已更新 %d 项设置", len(req.Settings))
	for _, key := range []string{"RSS_INTERVAL", "ORGANIZER_INTERVAL", "SUPPLEMENT_INTERVAL", "BGMTV_SYNC_INTERVAL", "SEED_CLEANUP_INTERVAL", "WASH_CLEANUP_INTERVAL", "MEDIA_SYNC_INTERVAL", "BGMTV_TOKEN_CHECK_INTERVAL", "SEED_AUTO_CLEANUP_INTERVAL"} {
		if _, ok := req.Settings[key]; ok && s.reloadIntervals != nil {
			s.reloadIntervals()
			break
		}
	}

	// 热重载通知系统（全渠道即时生效）
	if s.notifyMgr != nil {
		s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
	}

	// 热重载下载器实例（支持切换 qBittorrent/Transmission/Aria2 无需重启）
	if dyn, ok := s.downloader.(*downloader.DynamicDownloader); ok && changed {
		dyn.Swap(downloader.NewConfigured(cfg))
	}

	// 热重载自定义正则规则
	loadCustomPatternsFromDB()

	_, cronChanged := req.Settings["BACKUP_CRON"]
	_, keepChanged := req.Settings["BACKUP_KEEP_COUNT"]
	if s.backupManager != nil && (cronChanged || keepChanged) {
		if err := s.backupManager.ReloadSchedule(); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "设置已保存，定时备份重载失败"})
			return
		}
	}

	// 若更新了 Bangumi Token 或镜像配置，立即热更新 BGM 客户端并触发 Token 健康校验
	_, bgmTokenUpdated := req.Settings["BGMTV_USER_TOKEN"]
	if bgmTokenUpdated {
		provider := s.resolveLiveBGMProvider("")
		if rawTok, ok := req.Settings["BGMTV_USER_TOKEN"]; ok && strings.TrimSpace(rawTok) != "" {
			provider.SetUserToken(rawTok)
		}
		checkCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		bgmStatus := mediasync.CheckBGMToken(checkCtx, database.DB, provider, "settings_update")
		if isBGMToken401Status(bgmStatus) {
			s.notifyBGMToken401(checkCtx, "settings_update", bgmStatus, "")
		}
		cancel()
		writeJSON(w, http.StatusOK, map[string]any{
			"message":          "设置已更新",
			"bgm_token_status": bgmStatus,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "设置已更新"})
}

// handleGetLogs 读取系统日志尾部，默认返回最近 100 行。
// GET /api/logs?lines=50
func (s *Server) handleGetLogs(w http.ResponseWriter, r *http.Request) {
	linesStr := r.URL.Query().Get("lines")
	lines := 100
	if linesStr != "" {
		if n, err := strconv.Atoi(linesStr); err == nil && n > 0 && n <= 500 {
			lines = n
		}
	}

	f, err := os.Open(s.logPath)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"lines": []string{},
			"total": 0,
		})
		return
	}
	defer f.Close()

	recent, total := readLogTail(f, lines)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"lines": recent,
		"total": total,
	})
}

func readLogTail(f *os.File, limit int) ([]string, int) {
	info, err := f.Stat()
	if err != nil {
		return []string{}, 0
	}
	var buf [4096]byte
	var chunks []string
	breaks := 0
	for pos := info.Size(); pos > 0 && breaks < limit; {
		n := min(pos, int64(len(buf)))
		pos -= n
		if _, err := f.ReadAt(buf[:n], pos); err != nil {
			return []string{}, 0
		}
		// 每个块保留独立内容，只统计本块的换行，最后一次合并。
		chunk := string(buf[:n])
		if len(chunks) == 0 {
			chunk = strings.TrimRight(chunk, "\n")
			if chunk == "" {
				continue
			}
		}
		chunks = append(chunks, chunk)
		breaks += strings.Count(chunk, "\n")
	}
	if len(chunks) == 0 {
		return []string{}, 0
	}
	slices.Reverse(chunks)
	all := strings.Split(strings.Join(chunks, ""), "\n")
	return all[max(0, len(all)-limit):], len(all)
}

func loadCustomRegexSettingsMap() map[string]string {
	result := make(map[string]string, 10)
	if database.DB == nil {
		return result
	}
	var rows []database.Setting
	if err := database.DB.Select("key", "value").Where("key LIKE ?", "custom_regex_%").Find(&rows).Error; err != nil {
		return result
	}
	for _, r := range rows {
		result[r.Key] = r.Value
	}
	return result
}

func loadCustomPatternsFromDB() {
	m := loadCustomRegexSettingsMap()
	source.LoadCustomPatternsFromSettings(func(key string) (string, bool) {
		v, ok := m[key]
		return v, ok
	})
}

// handleGetCustomRegex 获取当前自定义正则规则
// GET /api/settings/custom-regex
func (s *Server) handleGetCustomRegex(w http.ResponseWriter, r *http.Request) {
	m := loadCustomRegexSettingsMap()
	rawPatterns := make([]string, 10)
	for i := 0; i < 10; i++ {
		rawPatterns[i] = strings.TrimSpace(m[fmt.Sprintf("custom_regex_%d", i)])
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"patterns":      rawPatterns,
		"compiled":      source.GetCustomRegexPatterns(),
		"builtin_count": 8,
	})
}

// handleReloadCustomRegex 从数据库重新加载自定义正则
// POST /api/settings/custom-regex/reload
func (s *Server) handleReloadCustomRegex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}
	loadCustomPatternsFromDB()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message":  "自定义正则已重新加载",
		"compiled": source.GetCustomRegexPatterns(),
	})
}

// handleTestCustomRegex 测试自定义正则解析效果
// POST /api/settings/custom-regex/test
func (s *Server) handleTestCustomRegex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请输入测试标题"})
		return
	}

	info := source.ParseMikanTitle(req.Title)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"title":          info.Title,
		"raw_title":      info.RawTitle,
		"subgroup":       info.Subgroup,
		"season":         info.Season,
		"catalog_season": parser.CatalogSeason(req.Title),
		"episode":        info.Episode,
		"resolution":     info.Resolution,
		"is_batch":       info.IsBatch,
		"is_special":     info.IsSpecial,
	})
}

// ============================================================
// 插件管理
// ============================================================

// ============================================================
// 搜索番剧
// ============================================================

// handleSearchAnime 搜索番剧资源
// GET /api/search?q=xxx
func (s *Server) handleSearchAnime(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "搜索关键词不能为空"})
		return
	}

	if s.multiSrc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "搜索服务未配置"})
		return
	}

	items, err := s.multiSrc.SearchAnime(r.Context(), q)
	if err != nil {
		log.Printf("⚠️  搜索失败 [%s]: %v", q, err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "搜索失败: " + err.Error()})
		return
	}

	if items == nil {
		items = []core.TorrentItem{}
	}

	log.Printf("🔍 搜索完成 [%s]: 找到 %d 个结果", q, len(items))
	writeJSON(w, http.StatusOK, items)
}

// handleMikanGroups 获取 Mikan 番剧的字幕组列表
// GET /api/mikan/groups?bangumi_id=xxx
func (s *Server) handleMikanGroups(w http.ResponseWriter, r *http.Request) {
	bangumiID := r.URL.Query().Get("bangumi_id")
	if bangumiID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "bangumi_id 不能为空"})
		return
	}

	if s.mikanSrc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "Mikan 服务未初始化"})
		return
	}

	groups, err := s.mikanSrc.FetchSubgroups(r.Context(), bangumiID)
	if err != nil {
		log.Printf("⚠️  获取 Mikan 字幕组失败 [%s]: %v", bangumiID, err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "获取字幕组失败: " + err.Error()})
		return
	}

	if groups == nil {
		groups = []source.SubgroupInfo{}
	}

	writeJSON(w, http.StatusOK, groups)
}

// handleSchedule 获取指定季度新番时间表
// GET /api/schedule?year=2025&season=2

// handleScheduleBangumi 获取 Bangumi 渠道的时间表
// GET /api/schedule/bangumi

// handleGetBangumiSubject 获取指定番剧的详细元数据（含简介、全集标题等）
// GET /api/bangumi/subject/:id
func (s *Server) getBGMProvider() *metadata.BGMTVProvider {
	if s.md != nil {
		if p, ok := s.md.(*metadata.BGMTVProvider); ok {
			return p
		}
	}
	var token string
	var setting database.Setting
	if err := database.DB.Where("key = ?", "BGMTV_USER_TOKEN").First(&setting).Error; err == nil {
		token = setting.Value
	}
	var mirrors []string
	if err := database.DB.Where("key = ?", "BGMTV_MIRROR_DOMAINS").First(&setting).Error; err == nil && setting.Value != "" {
		mirrors = strings.Split(setting.Value, ",")
	}
	if len(mirrors) == 0 {
		mirrors = []string{"api.bgm.tv", "api.bangumi.tv", "api.chii.in"}
	}
	return metadata.NewBGMTVProvider(token, mirrors)
}

func (s *Server) handleGetBangumiSubject(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Path[len("/api/bangumi/subject/"):]
	if id == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "ID 不能为空"})
		return
	}

	p := s.getBGMProvider()
	if p == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "Bangumi 服务未就绪"})
		return
	}

	// 1. 获取基础元数据 (Anime 结构)
	anime, err := p.GetAnime(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}

	// 2. 获取剧集列表 (Episode 结构)
	episodes, err := p.GetEpisodes(r.Context(), id, 1)
	if err != nil {
		log.Printf("⚠️  获取 BGM 剧集列表失败 [%s]: %v", id, err)
		episodes = []core.Episode{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"anime":    anime,
		"episodes": episodes,
	})
}

func (s *Server) handleScheduleBangumi(w http.ResponseWriter, r *http.Request) {
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	season, _ := strconv.Atoi(r.URL.Query().Get("season"))
	forceRefresh := r.URL.Query().Get("refresh") == "1"

	snap, cacheStatus, _ := s.getOrFetchSchedule(r.Context(), "bangumi", year, season, forceRefresh)
	schedule := snap.Days
	if schedule == nil {
		schedule = []source.WeekDayItem{}
	}
	fallbackYear, fallbackSeason := snap.FallbackYear, snap.FallbackSeason

	// 同时获取订阅列表，标注已订阅的番剧
	var subs []database.Subscription
	database.DB.Find(&subs)
	schedule, subscribed := scheduleSubscriptions(schedule, subs)
	schedule = s.enrichSchedulePosters(schedule, subs)
	subStats := make(map[uint]map[string]int)
	for _, sub := range subs {
		subStats[sub.ID] = map[string]int{
			"downloaded": int(sub.CurrentEpisodes),
			"total":      sub.TotalEpisodes,
		}
	}

	resp := map[string]interface{}{
		"days":       schedule,
		"subscribed": subscribed,
		"stats":      subStats,
	}
	if !snap.UpdatedAt.IsZero() {
		updatedAt := snap.UpdatedAt.UTC().Format(time.RFC3339)
		resp["updated_at"] = updatedAt
		w.Header().Set("X-Schedule-Updated-At", updatedAt)
	}
	if cacheStatus != "" {
		w.Header().Set("X-Cache-Status", cacheStatus)
	}
	if fallbackYear > 0 {
		resp["fallback_year"] = fallbackYear
		resp["fallback_season"] = fallbackSeason
		resp["requested_year"] = year
		resp["requested_season"] = season
	}
	writeJSONWithETag(w, r, resp)
}

// fallbackPreviousSeason 当所选季度在数据源暂无内容时，向前回溯最近的可用季度
// 蜜柑计划对新季度时间表存在发布延迟，回退可保证界面始终有内容可看；返回回退到的年月与季度
func (s *Server) fallbackPreviousSeason(ctx context.Context, year, season, maxBack int) ([]source.WeekDayItem, int, int) {
	if year <= 0 || season <= 0 || maxBack <= 0 {
		return nil, 0, 0
	}

	yucEnabled := s.pluginManager != nil && s.pluginManager.IsPluginActive("yuc_schedule")
	fy, fs := year, season

	// 整体预算 20s，避免多次回退叠加拖垮前端请求（前端超时 30s）
	budgetCtx, budgetCancel := context.WithTimeout(ctx, 20*time.Second)
	defer budgetCancel()

	for i := 0; i < maxBack; i++ {
		if budgetCtx.Err() != nil {
			break
		}
		fs--
		if fs < 1 {
			fs, fy = 4, fy-1
		}
		if fy < 2000 {
			break
		}

		prevCtx, cancel := context.WithTimeout(budgetCtx, 10*time.Second)
		var candidate []source.WeekDayItem
		if s.mikanSrc != nil {
			candidate, _ = s.mikanSrc.FetchWeekSchedule(prevCtx, fy, fs)
		}
		if len(candidate) == 0 && yucEnabled && s.yucSrc != nil {
			candidate, _ = s.yucSrc.FetchWeekSchedule(prevCtx, fy, fs)
		}
		cancel()

		if len(candidate) > 0 {
			return candidate, fy, fs
		}
	}
	return nil, 0, 0
}

func (s *Server) handleSchedule(w http.ResponseWriter, r *http.Request) {
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	season, _ := strconv.Atoi(r.URL.Query().Get("season"))
	sourceParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
	if sourceParam != "yuc" {
		sourceParam = "mikan"
	}
	forceRefresh := r.URL.Query().Get("refresh") == "1"

	snap, cacheStatus, err := s.getOrFetchSchedule(r.Context(), sourceParam, year, season, forceRefresh)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "获取时间表失败: " + err.Error()})
		return
	}
	schedule := snap.Days
	if schedule == nil {
		schedule = []source.WeekDayItem{}
	}
	fallbackYear, fallbackSeason := snap.FallbackYear, snap.FallbackSeason

	// 同时获取订阅列表，标注已订阅的番剧（支持 ID 匹配和标准化标题模糊匹配）
	var subs []database.Subscription
	database.DB.Find(&subs)

	schedule, subscribed := scheduleSubscriptions(schedule, subs)
	schedule = s.enrichSchedulePosters(schedule, subs)
	subStats := make(map[uint]map[string]int) // subID → {downloaded, total}

	// 批量统计已下载集数（避免 N+1 查询）
	subIDs := make([]uint, len(subs))
	for i, sub := range subs {
		subIDs[i] = sub.ID
	}
	downloadedMap, err := database.FinishedEpisodeCounts(database.DB.WithContext(r.Context()), subIDs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取剧集进度失败"})
		return
	}

	for _, sub := range subs {
		subStats[sub.ID] = map[string]int{
			"downloaded": downloadedMap[sub.ID],
			"total":      sub.TotalEpisodes,
		}
	}

	resp := map[string]interface{}{
		"days":              schedule,
		"subscribed":        subscribed,
		"subscriptionCount": len(subs),
		"stats":             subStats,
	}
	if !snap.UpdatedAt.IsZero() {
		updatedAt := snap.UpdatedAt.UTC().Format(time.RFC3339)
		resp["updated_at"] = updatedAt
		w.Header().Set("X-Schedule-Updated-At", updatedAt)
	}
	if cacheStatus != "" {
		w.Header().Set("X-Cache-Status", cacheStatus)
	}
	// 若发生过季度回退，附带标记，前端据此提示用户实际展示的季度
	if fallbackYear > 0 {
		resp["fallback_year"] = fallbackYear
		resp["fallback_season"] = fallbackSeason
		resp["requested_year"] = year
		resp["requested_season"] = season
	}
	writeJSONWithETag(w, r, resp)
}

// handleTestMirrors 测试所有 Mikan 镜像延迟
// POST /api/mikan/test-mirrors
// handleBGMTestMirrors 测试所有 BGM 镜像延迟
// POST /api/bgm/test-mirrors
func (s *Server) handleBGMTestMirrors(w http.ResponseWriter, r *http.Request) {
	p := s.getBGMProvider()
	if p == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "Bangumi 服务未就绪"})
		return
	}
	results := p.TestLatency(r.Context())
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleTestMirrors(w http.ResponseWriter, r *http.Request) {
	if s.mikanSrc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "Mikan 服务未初始化"})
		return
	}
	results := s.mikanSrc.TestLatency(r.Context())
	writeJSON(w, http.StatusOK, results)
}

// handleSelectMirror 选择镜像域名（保存到数据库）
// POST /api/mikan/select-mirror  body: {"domain": "mikanime.tv"}
func (s *Server) handleSelectMirror(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Domain == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "domain 不能为空"})
		return
	}
	database.DB.Save(&database.Setting{Key: "MIKAN_DOMAIN", Value: req.Domain})
	writeJSON(w, http.StatusOK, map[string]string{"domain": req.Domain})
}

func (s *Server) handleBGMSelectMirror(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Domain == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "domain 不能为空"})
		return
	}
	database.DB.Save(&database.Setting{Key: "BGMTV_DOMAIN", Value: req.Domain})
	writeJSON(w, http.StatusOK, map[string]string{"domain": req.Domain})
}

// handleProxyImage 代理图片请求（绕过 Bilibili CDN 热链保护，加白名单限制）
// GET /api/proxy/image?url=https://i0.hdslb.com/...
func (s *Server) handleProxyImage(w http.ResponseWriter, r *http.Request) {
	imageURL := r.URL.Query().Get("url")
	if imageURL == "" {
		http.Error(w, "missing url", http.StatusBadRequest)
		return
	}

	parsedURL, err := url.Parse(imageURL)
	if err != nil || !allowedImageURL(parsedURL) {
		http.Error(w, "图片地址不在允许范围内", http.StatusForbidden)
		return
	}

	// 优先命中本地磁盘缓存（支持 If-None-Match -> 304）
	cacheDir := s.cacheDir()
	if serveCachedImage(w, r, cacheDir, imageURL) {
		return
	}

	client := httpx.New(15 * time.Second)
	client.CheckRedirect = checkImageRedirect
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, imageURL, nil)
	if err != nil {
		http.Error(w, "invalid url", http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")

	if strings.Contains(imageURL, "hdslb.com") || strings.Contains(imageURL, "bilibili.com") {
		req.Header.Set("Referer", "https://www.bilibili.com")
	} else if strings.Contains(imageURL, "lain.bgm.tv") || strings.Contains(imageURL, "bgm.tv") {
		req.Header.Set("Referer", "https://bgm.tv/")
	} else if strings.Contains(imageURL, "mikan") {
		req.Header.Set("Referer", "https://mikanime.tv/")
	} else if strings.Contains(imageURL, "yuc.wiki") || strings.Contains(imageURL, "yucc.wiki") {
		req.Header.Set("Referer", "https://yuc.wiki/")
	}

	resp, err := client.Do(req)
	hostLower := strings.ToLower(parsedURL.Hostname())
	isMikanHost := hostLower == "mikanani.me" || strings.HasSuffix(hostLower, ".mikanani.me") ||
		hostLower == "mikanime.tv" || strings.HasSuffix(hostLower, ".mikanime.tv")
	if (err != nil || (resp != nil && resp.StatusCode != http.StatusOK)) && isMikanHost {
		altHosts := []string{"mikanani.kas.pub", "mikanani.me", "mikanime.tv"}
		for _, altHost := range altHosts {
			if altHost == hostLower {
				continue
			}
			if resp != nil {
				resp.Body.Close()
				resp = nil
			}
			altCopy := *parsedURL
			altCopy.Host = altHost
			altURL := altCopy.String()
			if altParsed, aErr := url.Parse(altURL); aErr == nil && allowedImageURL(altParsed) {
				if altReq, rErr := http.NewRequestWithContext(r.Context(), http.MethodGet, altURL, nil); rErr == nil {
					altReq.Header.Set("User-Agent", req.Header.Get("User-Agent"))
					altReq.Header.Set("Referer", "https://"+altHost+"/")
					resp, err = client.Do(altReq)
					if err == nil && resp != nil && resp.StatusCode == http.StatusOK {
						break
					}
				}
			}
		}
	}
	if err != nil || resp == nil {
		http.Error(w, "fetch failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	serveAndCacheRasterImage(w, resp, cacheDir, imageURL)
}

// getSettingValue 从数据库获取设置值
func getSettingValue(key string) string {
	var s database.Setting
	if err := database.DB.Where("key = ?", key).Limit(1).Find(&s).Error; err != nil {
		return ""
	}
	return s.Value
}

// ============================================================
// 任务解析
// ============================================================

type parseRequest struct {
	Input string `json:"input"`
}

// handleParseTask 自然语言解析订阅任务
// POST /api/parse
func (s *Server) handleParseTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}

	if s.taskParser == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "任务解析器未初始化"})
		return
	}

	var req parseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	if req.Input == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请输入指令，如：追番 某科学的超电磁炮 第一季"})
		return
	}

	result, err := s.taskParser.Parse(r.Context(), req.Input)
	if err != nil {
		log.Printf("⚠️  任务解析失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "解析失败: " + err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// ============================================================
// 数据迁移
// ============================================================

type changePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if req.OldPassword == "" || req.NewPassword == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "密码不能为空"})
		return
	}
	if len(req.NewPassword) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "新密码不能少于6位"})
		return
	}
	if req.OldPassword == req.NewPassword {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "新密码不能与旧密码相同"})
		return
	}
	claims, ok := r.Context().Value("claims").(*auth.Claims)
	if !ok || claims == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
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
	if !auth.CheckPassword(req.OldPassword, user.PasswordHash) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "旧密码错误"})
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "密码加密失败"})
		return
	}
	result := database.DB.WithContext(r.Context()).Model(&database.User{}).
		Where("id = ? AND token_version = ?", user.ID, user.TokenVersion).
		Updates(map[string]any{"password_hash": hash, "token_version": gorm.Expr("token_version + 1")})
	if result.Error != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "无法保存密码，请稍后重试"})
		return
	}
	if result.RowsAffected == 0 {
		writeJSON(w, http.StatusConflict, errorResponse{Error: "账户已经更新，请重新登录"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "密码修改成功"})
}

// ============================================================
// AI 智能搜索
// ============================================================

type smartSearchRequest struct {
	Query   string   `json:"query"`
	Limit   int      `json:"limit"`
	Offset  int      `json:"offset"`
	Sources []string `json:"sources"`
}

type smartSearchResponse struct {
	Items           []core.TorrentItem `json:"items"`
	Total           int                `json:"total"`
	HasMore         bool               `json:"has_more"`
	ExpandedQueries []string           `json:"expanded_queries"`
	UsedAI          bool               `json:"used_ai"`
	AIError         string             `json:"ai_error,omitempty"`
}

// handleSmartSearch expands the query with optional AI suggestions, but every
// returned item is fetched by MultiSource from real configured sources.
// POST /api/search/smart
func (s *Server) handleSmartSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}
	if s.multiSrc == nil || s.smartAggregator == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "搜索服务未配置"})
		return
	}

	var req smartSearchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "query 不能为空"})
		return
	}
	if utf8.RuneCountInString(req.Query) > 200 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "query 长度不能超过 200 字符"})
		return
	}
	if req.Limit <= 0 {
		req.Limit = 20
	}
	if req.Limit > search.MaxResults {
		req.Limit = search.MaxResults
	}
	if req.Offset < 0 {
		req.Offset = 0
	}

	var usedAI bool
	aiError := ""
	queries, err := s.smartExpander.Expand(r.Context(), req.Query)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, search.ErrAITimeout):
			aiError = "timeout"
		case errors.Is(err, ai.ErrQuotaExceeded):
			aiError = "quota_exceeded"
		case errors.Is(err, search.ErrAIParse):
			aiError = "parse_failed"
		default:
			aiError = "model_unavailable"
		}
	} else if len(queries) > 1 && s.smartExpander != nil {
		usedAI = !queriesCircuitOpen(s.smartExpander)
	}

	items, err := s.smartAggregator.AggregateSearch(r.Context(), queries, req.Sources)
	if err != nil && len(items) == 0 {
		log.Printf("⚠️ 智能搜索失败 [%s]: %v", req.Query, err)
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "资源站搜索失败"})
		return
	}
	if items == nil {
		items = make([]core.TorrentItem, 0)
	}
	total := len(items)
	end := min(total, req.Offset+req.Limit)
	page := items[min(req.Offset, total):end]

	writeJSON(w, http.StatusOK, smartSearchResponse{
		Items: page, Total: total, HasMore: end < total,
		ExpandedQueries: queries, UsedAI: usedAI, AIError: aiError,
	})
}

// queriesCircuitOpen 检查熔断器状态
func queriesCircuitOpen(expander *search.Expander) bool {
	return expander == nil || expander.CircuitOpen()
}

// ============================================================
// RSS 源深度解析探针
// ============================================================

// handleGenerateMCPToken 生成并持久化新的 MCP Token
// POST /api/mcp/token/generate
func (s *Server) handleGenerateMCPToken(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "生成 Token 失败"})
		return
	}
	token := hex.EncodeToString(b)

	setting := database.Setting{Key: "MCP_TOKEN", Value: token}
	if err := database.DB.Where("key = ?", "MCP_TOKEN").Assign(setting).FirstOrCreate(&setting).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "持久化 Token 失败"})
		return
	}

	if s.mcpServer != nil {
		s.mcpServer.Close()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{
		"token": token,
	})
}

type organizePreviewRequest struct {
	FilePath string                  `json:"file_path"`
	Anime    core.Anime              `json:"anime"`
	Episode  core.Episode            `json:"episode"`
	Items    []organizer.PreviewItem `json:"items"`
}

// handlePreviewOrganize 文件整理 Dry-Run 路径预览（不产生任何文件操作）
// POST /api/organize/preview
func (s *Server) handlePreviewOrganize(w http.ResponseWriter, r *http.Request) {
	if s.organizer == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "文件整理器未初始化"})
		return
	}

	var req organizePreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的请求数据: " + err.Error()})
		return
	}

	ctx := r.Context()

	// 批量预览模式
	if len(req.Items) > 0 {
		results, err := s.organizer.PreviewBatch(ctx, req.Items)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "批量整理预览失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 0,
			"data": results,
		})
		return
	}

	// 单项预览模式
	if req.FilePath == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "file_path 或 items 不能为空"})
		return
	}

	result, err := s.organizer.Preview(ctx, req.FilePath, req.Anime, req.Episode)
	if err != nil && result.Action != "cancelled" {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "整理预览失败: " + err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 0,
		"data": result,
	})
}
