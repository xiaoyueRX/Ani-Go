// Package metadata 实现元数据提供者与外部平台映射
package metadata

import (
	"context"
	"encoding/json"
	"fmt"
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
)

// Mapper 提供 Bangumi ID 到 TMDB/IMDB 及统一系列的自动映射
type Mapper struct {
	httpClient   *http.Client
	tmdb         *TMDBProvider
	armEndpoints []string

	armWarnMu     sync.Mutex
	armWarnLastAt map[string]time.Time
	armWarnHidden map[string]int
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
		armWarnLastAt: make(map[string]time.Time),
		armWarnHidden: make(map[string]int),
	}
}

// MapBangumiToExternal 将 Bangumi ID 映射为 TMDB/IMDB ID
func (m *Mapper) MapBangumiToExternal(ctx context.Context, bgmID string, title string, year int) (tmdbID, imdbID string) {
	// 1. 优先查社区在线映射表 (API: arm.moe)
	tmdbID, imdbID = m.queryARM(ctx, bgmID)
	if tmdbID != "" {
		return tmdbID, imdbID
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
	m.armWarnMu.Lock()
	if m.armWarnLastAt == nil {
		m.armWarnLastAt = make(map[string]time.Time)
	}
	if m.armWarnHidden == nil {
		m.armWarnHidden = make(map[string]int)
	}
	now := time.Now()
	last := m.armWarnLastAt[endpointKey]
	if !last.IsZero() && now.Sub(last) < defaultARMWarnFoldWindow {
		m.armWarnHidden[endpointKey]++
		m.armWarnMu.Unlock()
		return
	}
	suppressed := m.armWarnHidden[endpointKey]
	m.armWarnLastAt[endpointKey] = now
	m.armWarnHidden[endpointKey] = 0
	m.armWarnMu.Unlock()

	msg := fmt.Sprintf(format, args...)
	if suppressed > 0 {
		log.Printf("⚠️ [Metadata] %s (过去 %s 内已折叠 %d 条同类告警)", msg, defaultARMWarnFoldWindow, suppressed)
		return
	}
	log.Printf("⚠️ [Metadata] %s", msg)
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
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, armURL, nil)
		if err != nil {
			m.logARMWarnFolded(hostKey, "ARM 映射请求构建失败 (%s, bgm=%s): %v", hostKey, cleanID, err)
			continue
		}
		resp, err := m.httpClient.Do(req)
		if err != nil {
			m.logARMWarnFolded(hostKey, "ARM 映射上游请求失败 (%s, bgm=%s): %v", hostKey, cleanID, err)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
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
			m.logARMWarnFolded(hostKey, "ARM 映射响应解析失败 (%s, bgm=%s): %v", hostKey, cleanID, decErr)
			continue
		}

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
