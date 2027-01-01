// Package metadata 实现元数据提供者与外部平台映射
package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

const (
	defaultARMPrimaryEndpoint  = "https://arm.haglund.dev/api/v2/ids?source=bangumi&id=%s"
	defaultARMFallbackEndpoint = "https://api.arm.moe/api/v1/relations/bgm/%s"
	defaultARMWarnFoldWindow   = 60 * time.Second
	defaultARMFailThreshold    = 2
	defaultARMBaseCooldown     = 15 * time.Minute
	defaultARMBadReqCooldown   = 30 * time.Minute
	defaultARMMaxCooldown      = 2 * time.Hour
	defaultARMNegativeCacheTTL = 6 * time.Hour
)

type armEndpointState struct {
	consecutiveFails int
	cooldownLevel    int
	cooldownUntil    time.Time
}

// 包级共享 ARM 冷却、负缓存与日志折叠状态，确保每次创建 Mapper 实例时仍跨番剧生效
var (
	sharedARMWarnMu     sync.Mutex
	sharedARMWarnLastAt = make(map[string]time.Time)
	sharedARMWarnHidden = make(map[string]int)

	sharedARMStateMu sync.Mutex
	sharedARMStates  = make(map[string]*armEndpointState)

	sharedARMNegCacheMu sync.Mutex
	sharedARMNegCache   = make(map[string]time.Time)
)

// Mapper 提供 Bangumi ID 到 TMDB/IMDB 及统一系列的自动映射
type Mapper struct {
	httpClient   *http.Client
	tmdb         *TMDBProvider
	armEndpoints []string
	nowFunc      func() time.Time
}

// NewMapper 创建外部元数据映射器
func NewMapper(tmdb *TMDBProvider) *Mapper {
	return &Mapper{
		httpClient: httpx.New(15 * time.Second),
		tmdb:       tmdb,
		armEndpoints: []string{
			defaultARMPrimaryEndpoint,
			defaultARMFallbackEndpoint,
		},
		nowFunc: time.Now,
	}
}

// MapBangumiToExternal 将 Bangumi ID 映射为 TMDB/IMDB ID
func (m *Mapper) MapBangumiToExternal(ctx context.Context, bgmID string, title string, year int) (tmdbID, imdbID string) {
	cleanID := strings.TrimSpace(bgmID)
	// 若未配置 TMDB 且该 bgmID 命中负缓存，直接返回空以避免每轮调度反复请求上游及刷屏告警
	if m.tmdb == nil && cleanID != "" && m.isARMNegCached(cleanID) {
		return "", ""
	}

	// 1. 优先查社区在线映射表 (API: arm.moe)
	tmdbID, imdbID = m.queryARM(ctx, bgmID)
	if tmdbID != "" {
		m.clearARMNegCache(cleanID)
		return tmdbID, imdbID
	}
	if m.tmdb == nil && imdbID == "" && cleanID != "" {
		m.setARMNegCache(cleanID)
	}

	// 2. 兜底：使用 TMDB TV 搜索
	cleanTitle := strings.TrimSpace(title)
	if m.tmdb != nil && cleanTitle != "" {
		results, err := m.tmdb.SearchAnime(ctx, cleanTitle)
		if err == nil && len(results) > 0 {
			best := results[0]
			for _, r := range results {
				if r.Year == year {
					best = r
					break
				}
			}
			tmdbID = "tv/" + best.ID
			imdb, _ := m.tmdb.GetExternalIDs(ctx, tmdbID)
			imdbID = imdb
			return tmdbID, imdbID
		}

		// 3. 剧场版/Movie 搜索兜底
		movieResults, err := m.tmdb.SearchMovies(ctx, cleanTitle)
		if err == nil && len(movieResults) > 0 {
			bestMovie := movieResults[0]
			for _, r := range movieResults {
				if r.Year == year {
					bestMovie = r
					break
				}
			}
			tmdbID = "movie/" + bestMovie.ID
			imdb, _ := m.tmdb.GetExternalIDs(ctx, tmdbID)
			imdbID = imdb
			return tmdbID, imdbID
		}
	}

	return tmdbID, imdbID
}

// MapBangumiToExternalWithSeries 在映射 TMDB/IMDB 的同时，解析其统一系列 ID
func (m *Mapper) MapBangumiToExternalWithSeries(ctx context.Context, bgmID string, title string, year int) (tmdbID, imdbID, seriesID string) {
	tmdbID, imdbID = m.MapBangumiToExternal(ctx, bgmID, title, year)
	cleanTitle := strings.TrimSpace(title)
	if m.tmdb != nil && (tmdbID != "" || cleanTitle != "") {
		if info, err := m.tmdb.ResolveSeriesCollection(ctx, tmdbID, cleanTitle); err == nil && info.SeriesID != "" {
			seriesID = info.SeriesID
		}
	}
	if seriesID == "" && cleanTitle != "" {
		seriesID = ExtractFranchiseTitle(cleanTitle)
	}
	return tmdbID, imdbID, seriesID
}

func (m *Mapper) armEndpointTemplates() []string {
	if len(m.armEndpoints) > 0 {
		return m.armEndpoints
	}
	return []string{defaultARMPrimaryEndpoint, defaultARMFallbackEndpoint}
}

func (m *Mapper) logARMWarnFolded(endpointKey string, format string, args ...any) {
	sharedARMWarnMu.Lock()
	now := m.now()
	last := sharedARMWarnLastAt[endpointKey]
	if !last.IsZero() && now.Sub(last) < defaultARMWarnFoldWindow {
		sharedARMWarnHidden[endpointKey]++
		sharedARMWarnMu.Unlock()
		return
	}
	suppressed := sharedARMWarnHidden[endpointKey]
	sharedARMWarnLastAt[endpointKey] = now
	sharedARMWarnHidden[endpointKey] = 0
	sharedARMWarnMu.Unlock()

	msg := fmt.Sprintf(format, args...)
	if suppressed > 0 {
		log.Printf("⚠️ [Metadata] %s (过去 %s 内已折叠 %d 条同类告警)", msg, defaultARMWarnFoldWindow, suppressed)
		return
	}
	log.Printf("⚠️ [Metadata] %s", msg)
}

func (m *Mapper) now() time.Time {
	if m.nowFunc != nil {
		return m.nowFunc()
	}
	return time.Now()
}

func (m *Mapper) isARMEndpointCoolingDown(endpointKey string) bool {
	sharedARMStateMu.Lock()
	defer sharedARMStateMu.Unlock()
	st, ok := sharedARMStates[endpointKey]
	if !ok || st.cooldownUntil.IsZero() {
		return false
	}
	return m.now().Before(st.cooldownUntil)
}

func (m *Mapper) recordARMSuccess(endpointKey string) {
	sharedARMStateMu.Lock()
	defer sharedARMStateMu.Unlock()
	delete(sharedARMStates, endpointKey)
}

func (m *Mapper) isARMNegCached(bgmID string) bool {
	if bgmID == "" {
		return false
	}
	sharedARMNegCacheMu.Lock()
	defer sharedARMNegCacheMu.Unlock()
	until, ok := sharedARMNegCache[bgmID]
	if !ok {
		return false
	}
	if m.now().Before(until) {
		return true
	}
	delete(sharedARMNegCache, bgmID)
	return false
}

func (m *Mapper) setARMNegCache(bgmID string) {
	if bgmID == "" {
		return
	}
	now := m.now()
	sharedARMNegCacheMu.Lock()
	defer sharedARMNegCacheMu.Unlock()
	if len(sharedARMNegCache) > 4096 {
		for k, exp := range sharedARMNegCache {
			if !now.Before(exp) {
				delete(sharedARMNegCache, k)
			}
		}
	}
	sharedARMNegCache[bgmID] = now.Add(defaultARMNegativeCacheTTL)
}

func (m *Mapper) clearARMNegCache(bgmID string) {
	if bgmID == "" {
		return
	}
	sharedARMNegCacheMu.Lock()
	defer sharedARMNegCacheMu.Unlock()
	delete(sharedARMNegCache, bgmID)
}

func (m *Mapper) recordARMFailure(endpointKey string, immediate bool) (tripped bool, cooldown time.Duration) {
	sharedARMStateMu.Lock()
	defer sharedARMStateMu.Unlock()
	st, ok := sharedARMStates[endpointKey]
	if !ok {
		st = &armEndpointState{}
		sharedARMStates[endpointKey] = st
	}
	st.consecutiveFails++
	if !immediate && st.consecutiveFails < defaultARMFailThreshold {
		return false, 0
	}
	base := defaultARMBaseCooldown
	if immediate {
		base = defaultARMBadReqCooldown
	}
	cooldown = base << st.cooldownLevel
	if cooldown > defaultARMMaxCooldown || cooldown <= 0 {
		cooldown = defaultARMMaxCooldown
	}
	if st.cooldownLevel < 8 {
		st.cooldownLevel++
	}
	st.consecutiveFails = 0
	st.cooldownUntil = m.now().Add(cooldown)
	return true, cooldown
}

// isARMNoMappingBadRequest recognizes arm.haglund.dev's Fastify schema validation
// response when a lookup returns null (missing mapping or unsupported source like bangumi).
// This is a "no mapping" result rather than an upstream outage and must not trip global cooldown.
func isARMNoMappingBadRequest(statusCode int, body []byte) bool {
	if statusCode != http.StatusBadRequest || len(body) == 0 {
		return false
	}
	s := string(body)
	return strings.Contains(s, "FST_ERR_VALIDATION") &&
		strings.Contains(strings.ToLower(s), "expected object but received null")
}

func (m *Mapper) queryARM(ctx context.Context, bgmID string) (tmdbID, imdbID string) {
	cleanID := strings.TrimSpace(bgmID)
	if cleanID == "" {
		return "", ""
	}
	escapedID := url.PathEscape(cleanID)
	for _, tmpl := range m.armEndpointTemplates() {
		armURL := fmt.Sprintf(tmpl, escapedID)
		hostKey := armURL
		if parsed, err := url.Parse(armURL); err == nil && parsed.Host != "" {
			hostKey = parsed.Host
		}
		if m.isARMEndpointCoolingDown(hostKey) {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, armURL, nil)
		if err != nil {
			m.logARMWarnFolded(hostKey, "ARM 映射请求构建失败 (%s, bgm=%s): %v", hostKey, cleanID, err)
			continue
		}
		resp, err := m.httpClient.Do(req)
		if err != nil {
			if tripped, cd := m.recordARMFailure(hostKey, false); tripped {
				m.logARMWarnFolded(hostKey, "ARM 映射上游请求失败 (%s, bgm=%s): %v，进入冷却 %s", hostKey, cleanID, err, cd)
			} else {
				m.logARMWarnFolded(hostKey, "ARM 映射上游请求失败 (%s, bgm=%s): %v", hostKey, cleanID, err)
			}
			continue
		}

		if resp.StatusCode != http.StatusOK {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if resp.StatusCode == http.StatusNotFound || isARMNoMappingBadRequest(resp.StatusCode, errBody) {
				m.recordARMSuccess(hostKey)
				if resp.StatusCode == http.StatusBadRequest {
					m.logARMWarnFolded(hostKey, "ARM 映射无匹配结果或源暂不支持 (%s, bgm=%s): HTTP 400 validation null，跳过不触发冷却", hostKey, cleanID)
				}
				continue
			}
			immediate := resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusGone
			if tripped, cd := m.recordARMFailure(hostKey, immediate); tripped {
				m.logARMWarnFolded(hostKey, "ARM 映射上游返回异常状态码 (%s, bgm=%s): HTTP %d，进入冷却 %s", hostKey, cleanID, resp.StatusCode, cd)
			} else {
				m.logARMWarnFolded(hostKey, "ARM 映射上游返回异常状态码 (%s, bgm=%s): HTTP %d", hostKey, cleanID, resp.StatusCode)
			}
			continue
		}

		var result struct {
			TheMovieDB *int   `json:"themoviedb"`
			TMDBID     *int   `json:"tmdb_id"`
			IMDB       string `json:"imdb"`
			IMDBID     string `json:"imdb_id"`
		}
		decErr := json.NewDecoder(resp.Body).Decode(&result)
		resp.Body.Close()
		if decErr != nil {
			if tripped, cd := m.recordARMFailure(hostKey, false); tripped {
				m.logARMWarnFolded(hostKey, "ARM 映射响应解析失败 (%s, bgm=%s): %v，进入冷却 %s", hostKey, cleanID, decErr, cd)
			} else {
				m.logARMWarnFolded(hostKey, "ARM 映射响应解析失败 (%s, bgm=%s): %v", hostKey, cleanID, decErr)
			}
			continue
		}
		m.recordARMSuccess(hostKey)

		var resolvedTMDB int
		if result.TheMovieDB != nil && *result.TheMovieDB > 0 {
			resolvedTMDB = *result.TheMovieDB
		} else if result.TMDBID != nil && *result.TMDBID > 0 {
			resolvedTMDB = *result.TMDBID
		}
		if resolvedTMDB > 0 {
			tmdbID = fmt.Sprintf("tv/%d", resolvedTMDB)
		}
		if s := strings.TrimSpace(result.IMDB); s != "" {
			imdbID = s
		} else if s := strings.TrimSpace(result.IMDBID); s != "" {
			imdbID = s
		}
		if tmdbID != "" || imdbID != "" {
			return tmdbID, imdbID
		}
	}
	return "", ""
}
