package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xiaoyueRX/Ani-Go/internal/ai"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/search"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

// encodeSourceWarningsHeader 将告警列表序列化为纯 ASCII JSON（非 ASCII 字符转义为 \uXXXX），
// 可直接被前端 JSON.parse(res.headers.get("X-Source-Warnings")) 解析且满足 HTTP 响应头安全要求。
func encodeSourceWarningsHeader(warnings []source.SourceWarning) (string, error) {
	raw, err := json.Marshal(warnings)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range string(raw) {
		if r < 0x20 || r == 0x7f || r > 0x7f {
			if r <= 0xffff {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				// 代理对编码
				r1, r2 := r-0x10000, r-0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r1>>10), 0xdc00+(r2&0x3ff))
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String(), nil
}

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

	selectedSources, parseErr := source.ParseSourceFilter(r.URL.Query()["source"]...)
	if parseErr != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: parseErr.Error()})
		return
	}

	type searchFilteredWithWarningsSource interface {
		SearchAnimeFilteredWithWarnings(ctx context.Context, title string, onlySources []string) ([]core.TorrentItem, []source.SourceWarning, error)
	}
	type searchWithWarningsSource interface {
		SearchAnimeWithWarnings(ctx context.Context, title string) ([]core.TorrentItem, []source.SourceWarning, error)
	}
	var (
		items    []core.TorrentItem
		warnings []source.SourceWarning
		err      error
	)
	if len(selectedSources) > 0 {
		if sfw, ok := s.multiSrc.(searchFilteredWithWarningsSource); ok {
			items, warnings, err = sfw.SearchAnimeFilteredWithWarnings(r.Context(), q, selectedSources)
		} else {
			if sw, ok := s.multiSrc.(searchWithWarningsSource); ok {
				items, warnings, err = sw.SearchAnimeWithWarnings(r.Context(), q)
			} else {
				items, err = s.multiSrc.SearchAnime(r.Context(), q)
			}
			// 兜底：若底层实现不支持前置过滤，则在结果层按 Source 过滤（不吞告警）
			wanted := make(map[string]struct{}, len(selectedSources))
			for _, k := range selectedSources {
				wanted[k] = struct{}{}
			}
			filtered := make([]core.TorrentItem, 0, len(items))
			for _, it := range items {
				if canon, ok := source.CanonicalSourceKey(it.SourceName); ok {
					if _, want := wanted[canon]; want {
						filtered = append(filtered, it)
					}
				}
			}
			items = filtered
		}
	} else if sw, ok := s.multiSrc.(searchWithWarningsSource); ok {
		items, warnings, err = sw.SearchAnimeWithWarnings(r.Context(), q)
	} else {
		items, err = s.multiSrc.SearchAnime(r.Context(), q)
	}
	if len(warnings) > 0 {
		if encoded, merr := encodeSourceWarningsHeader(warnings); merr == nil {
			w.Header().Set("X-Source-Warnings", encoded)
		}
	}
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
// GET /api/mikan/groups?mikan_id=xxx (兼容 ?bangumi_id=xxx)
func (s *Server) handleMikanGroups(w http.ResponseWriter, r *http.Request) {
	mikanID := strings.TrimSpace(r.URL.Query().Get("mikan_id"))
	if mikanID == "" {
		mikanID = strings.TrimSpace(r.URL.Query().Get("bangumi_id"))
	}
	if mikanID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "mikan_id 或 bangumi_id 不能为空"})
		return
	}

	if s.mikanSrc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "Mikan 服务未初始化"})
		return
	}

	groups, err := s.mikanSrc.FetchSubgroups(r.Context(), mikanID)
	if err != nil {
		if errors.Is(err, source.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "未找到对应的 Mikan 番剧，请确认传入的是 Mikan 番剧 ID（而非 Bangumi 条目 ID）或该番剧已下架"})
			return
		}
		log.Printf("⚠️  获取 Mikan 字幕组失败 [%s]: %v", mikanID, err)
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
	var mirrors []string
	if database.DB != nil {
		var setting database.Setting
		if err := database.DB.Where("key = ?", "BGMTV_USER_TOKEN").First(&setting).Error; err == nil {
			token = setting.Value
		}
		if err := database.DB.Where("key = ?", "BGMTV_MIRROR_DOMAINS").First(&setting).Error; err == nil && setting.Value != "" {
			mirrors = strings.Split(setting.Value, ",")
		}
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
	var episodesError string
	if err != nil {
		log.Printf("⚠️  获取 BGM 剧集列表失败 [%s]: %v", id, err)
		errMsg := err.Error()
		if !strings.Contains(errMsg, "未找到") && !strings.Contains(errMsg, "404") {
			episodesError = errMsg
		}
		episodes = []core.Episode{}
	}

	resp := map[string]interface{}{
		"anime":    anime,
		"episodes": episodes,
	}
	if episodesError != "" {
		resp["episodes_error"] = episodesError
	}
	writeJSON(w, http.StatusOK, resp)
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

		if len(candidate) > 0 && countScheduleItems(candidate) > 0 {
			return candidate, fy, fs
		}
	}
	return nil, 0, 0
}

func (s *Server) handleSchedule(w http.ResponseWriter, r *http.Request) {
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	season, _ := strconv.Atoi(r.URL.Query().Get("season"))
	sourceParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
	if sourceParam == "bangumi" {
		s.handleScheduleBangumi(w, r)
		return
	}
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
	if snap.FallbackSource != "" {
		resp["fallback_source"] = snap.FallbackSource
		w.Header().Set("X-Schedule-Fallback-Source", snap.FallbackSource)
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
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	results := p.TestLatency(ctx)
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleTestMirrors(w http.ResponseWriter, r *http.Request) {
	if s.mikanSrc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "Mikan 服务未初始化"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	results := s.mikanSrc.TestLatency(ctx)
	writeJSON(w, http.StatusOK, results)
}

var (
	defaultMikanMirrors = []string{"mikanani.me", "mikanime.tv", "mikanani.kas.pub"}
	defaultBGMMirrors   = []string{"api.bgm.tv", "api.bangumi.tv", "api.chii.in"}
)

func allowedMirrorDomains(defaults, runtimeDomains []string, dbSettingKey string) (map[string]struct{}, []string) {
	allowed := make(map[string]struct{}, len(defaults)+len(runtimeDomains))
	ordered := make([]string, 0, len(defaults)+len(runtimeDomains))
	add := func(raw string) {
		d := strings.ToLower(strings.TrimSpace(raw))
		if d == "" {
			return
		}
		if _, ok := allowed[d]; ok {
			return
		}
		allowed[d] = struct{}{}
		ordered = append(ordered, d)
	}
	for _, d := range defaults {
		add(d)
	}
	for _, d := range runtimeDomains {
		add(d)
	}
	if database.DB != nil && dbSettingKey != "" {
		var setting database.Setting
		if err := database.DB.Where("key = ?", dbSettingKey).First(&setting).Error; err == nil && setting.Value != "" {
			for _, part := range strings.Split(setting.Value, ",") {
				add(part)
			}
		}
	}
	return allowed, ordered
}

// handleSelectMirror 选择镜像域名（校验白名单、保存到数据库并热更新运行时 Provider）
// POST /api/mikan/select-mirror  body: {"domain": "mikanime.tv"}
func (s *Server) handleSelectMirror(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "domain 不能为空"})
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if domain == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "domain 不能为空"})
		return
	}
	var runtimeMirrors []string
	if s.mikanSrc != nil {
		runtimeMirrors = s.mikanSrc.MirrorDomains()
	}
	allowed, _ := allowedMirrorDomains(defaultMikanMirrors, runtimeMirrors, "MIKAN_MIRROR_DOMAINS")
	if _, ok := allowed[domain]; !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "不支持的 Mikan 镜像域名，仅允许已配置的已知镜像"})
		return
	}
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库不可用"})
		return
	}
	if err := database.DB.Save(&database.Setting{Key: "MIKAN_DOMAIN", Value: domain}).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存 Mikan 镜像配置失败"})
		return
	}
	if s.mikanSrc != nil {
		s.mikanSrc.SetDomain(domain)
	}
	writeJSON(w, http.StatusOK, map[string]string{"domain": domain})
}

func (s *Server) handleBGMSelectMirror(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "domain 不能为空"})
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if domain == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "domain 不能为空"})
		return
	}
	var bgmProvider *metadata.BGMTVProvider
	var runtimeMirrors []string
	if s.md != nil {
		if p, ok := s.md.(*metadata.BGMTVProvider); ok {
			bgmProvider = p
			runtimeMirrors = p.MirrorDomains()
		}
	}
	allowed, ordered := allowedMirrorDomains(defaultBGMMirrors, runtimeMirrors, "BGMTV_MIRROR_DOMAINS")
	if _, ok := allowed[domain]; !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "不支持的 Bangumi 镜像域名，仅允许已配置的已知镜像"})
		return
	}
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库不可用"})
		return
	}
	if err := database.DB.Save(&database.Setting{Key: "BGMTV_DOMAIN", Value: domain}).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存 Bangumi 镜像配置失败"})
		return
	}
	if bgmProvider != nil {
		reordered := make([]string, 0, len(ordered))
		reordered = append(reordered, domain)
		for _, m := range ordered {
			if m != domain {
				reordered = append(reordered, m)
			}
		}
		bgmProvider.SetMirrorDomains(reordered)
	}
	writeJSON(w, http.StatusOK, map[string]string{"domain": domain})
}

// handleProxyImage 代理图片请求（绕过 Bilibili CDN 热链保护，加白名单限制）
// GET /api/proxy/image?url=https://i0.hdslb.com/...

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
// AI 智能搜索
// ============================================================

type smartSearchRequest struct {
	Query   string   `json:"query"`
	Limit   int      `json:"limit"`
	Offset  int      `json:"offset"`
	Sources []string `json:"sources"`
}

type smartSearchResponse struct {
	Items           []core.TorrentItem     `json:"items"`
	Total           int                    `json:"total"`
	HasMore         bool                   `json:"has_more"`
	ExpandedQueries []string               `json:"expanded_queries"`
	UsedAI          bool                   `json:"used_ai"`
	AIError         string                 `json:"ai_error,omitempty"`
	Warnings        []source.SourceWarning `json:"warnings,omitempty"`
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
	var queries []string
	var err error
	if s.smartExpander != nil {
		queries, err = s.smartExpander.Expand(r.Context(), req.Query)
	} else {
		queries = []string{req.Query}
	}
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

	var filteredSources []string
	if len(req.Sources) > 0 {
		parsed, parseErr := source.ParseSourceFilter(req.Sources...)
		if parseErr != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: parseErr.Error()})
			return
		}
		filteredSources = parsed
	}

	items, warnings, err := s.smartAggregator.AggregateSearchWithWarnings(r.Context(), queries, filteredSources)
	if len(warnings) > 0 {
		if encoded, merr := encodeSourceWarningsHeader(warnings); merr == nil {
			w.Header().Set("X-Source-Warnings", encoded)
		}
	}
	if err != nil && len(items) == 0 {
		log.Printf("⚠️ 智能搜索失败 [%s]: %v", req.Query, err)
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "资源站搜索失败: " + err.Error()})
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
		Warnings: warnings,
	})
}

// queriesCircuitOpen 检查熔断器状态
func queriesCircuitOpen(expander *search.Expander) bool {
	return expander == nil || expander.CircuitOpen()
}
