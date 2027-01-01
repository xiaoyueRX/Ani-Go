package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

var (
	reBGMCoverSize     = regexp.MustCompile(`(/pic/cover/)(?:s|g|m|c)(/)`)
	reTMDBPosterSize   = regexp.MustCompile(`(/t/p/)w(?:92|154|185|342|500)(/)`)
	reAniListCoverSize = regexp.MustCompile(`(/media/anime/cover/)(?:small|medium)(/)`)
)

// UpgradePosterURL 将各动漫平台缩略图 URL 无损升级为高清原图 URL
func UpgradePosterURL(raw string) string {
	uStr := strings.TrimSpace(raw)
	if uStr == "" {
		return ""
	}
	if strings.HasPrefix(uStr, "//") {
		uStr = "https:" + uStr
	}
	parsed, err := url.Parse(uStr)
	if err != nil || parsed.Host == "" {
		return uStr
	}

	host := strings.ToLower(parsed.Hostname())

	// 1. Mikan（蜜柑计划）：去掉 ?width=400&height=400&format=webp 缩略图裁剪参数，获取原始高清竖版海报
	if strings.Contains(host, "mikanani.") || strings.Contains(host, "mikanime.") {
		parsed.Scheme = "https"
		if strings.Contains(parsed.Path, "/images/Bangumi/") || strings.Contains(parsed.Path, "/images/") {
			parsed.RawQuery = ""
		}
		return parsed.String()
	}

	// 2. Bilibili / YucWiki CDN：去掉 @220w_300h.webp 等缩略图后缀，获取高清原图
	if host == "hdslb.com" || strings.HasSuffix(host, ".hdslb.com") {
		parsed.Scheme = "https"
		if idx := strings.Index(parsed.Path, "@"); idx > 0 {
			parsed.Path = parsed.Path[:idx]
		}
		parsed.RawQuery = ""
		return parsed.String()
	}

	// 3. Bangumi（lain.bgm.tv / bgm.tv / chii.in）：统一 https 并升级为 /pic/cover/l/ 大图
	if host == "lain.bgm.tv" || host == "bgm.tv" || strings.HasSuffix(host, ".bgm.tv") || host == "chii.in" || strings.HasSuffix(host, ".chii.in") {
		parsed.Scheme = "https"
		parsed.Path = reBGMCoverSize.ReplaceAllString(parsed.Path, "${1}l${2}")
		return parsed.String()
	}

	// 4. TMDB：将 w92~w500 升级为 w780 高清海报
	if host == "image.tmdb.org" {
		parsed.Scheme = "https"
		parsed.Path = reTMDBPosterSize.ReplaceAllString(parsed.Path, "${1}w780${2}")
		return parsed.String()
	}

	// 5. AniList：small/medium 升级为 large
	if host == "s4.anilist.co" {
		parsed.Scheme = "https"
		parsed.Path = reAniListCoverSize.ReplaceAllString(parsed.Path, "${1}large${2}")
		return parsed.String()
	}

	// 6. MyAnimeList (MAL)：缩略图升级为高清 l.jpg
	if host == "cdn.myanimelist.net" {
		parsed.Scheme = "https"
		if strings.HasSuffix(parsed.Path, "t.jpg") {
			parsed.Path = strings.TrimSuffix(parsed.Path, "t.jpg") + "l.jpg"
		} else if strings.HasSuffix(parsed.Path, "t.webp") {
			parsed.Path = strings.TrimSuffix(parsed.Path, "t.webp") + "l.webp"
		}
		return parsed.String()
	}

	return parsed.String()
}

// normalizePosterTitle 标准化番剧标题用于跨平台匹配
func normalizePosterTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r >= 0x4e00 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// enrichSchedulePosters 升级时间表全量封面为高清图，并用本地已订阅高清封面与缓存的 Bangumi 封面补齐缺失项
func (s *Server) enrichSchedulePosters(schedule []source.WeekDayItem, subs []database.Subscription) []source.WeekDayItem {
	// 1. 建立本地订阅高清封面索引（优先 TMDB 等高清竖版图）
	subCoverByMikan := make(map[string]string)
	subCoverByBGM := make(map[string]string)
	subCoverByTitle := make(map[string]string)
	for _, sub := range subs {
		hd := UpgradePosterURL(sub.CoverURL)
		if hd == "" {
			continue
		}
		if sub.MikanID != "" {
			subCoverByMikan[sub.MikanID] = hd
		}
		if sub.BangumiID != "" {
			subCoverByBGM[sub.BangumiID] = hd
		}
		for _, t := range []string{sub.TitleCN, sub.TitleEN, sub.TitleJP} {
			if key := normalizePosterTitle(t); key != "" {
				subCoverByTitle[key] = hd
			}
		}
	}

	for di := range schedule {
		for ii := range schedule[di].Items {
			item := &schedule[di].Items[ii]
			item.CoverURL = UpgradePosterURL(item.CoverURL)

			// 优先复用已订阅的高清 TMDB/BGM 封面（如原图为空或仍为 Mikan 封面）
			var subHD string
			if item.SourceName == "Mikan" && item.BangumiID != "" {
				subHD = subCoverByMikan[item.BangumiID]
			}
			if subHD == "" && item.BangumiID != "" {
				subHD = subCoverByBGM[item.BangumiID]
			}
			if subHD == "" {
				subHD = subCoverByTitle[normalizePosterTitle(item.Title)]
			}
			if subHD != "" && (item.CoverURL == "" || strings.Contains(subHD, "image.tmdb.org")) {
				item.CoverURL = subHD
			}
		}
	}
	return schedule
}

// ============================================================
// 多平台按需高清海报级联解析器（TMDB → Bangumi → AniList → MAL）
// ============================================================

type hdCoverCacheEntry struct {
	CoverURL  string
	Source    string
	ExpiresAt time.Time
}

var (
	hdCoverCacheMu sync.RWMutex
	hdCoverCache   = make(map[string]hdCoverCacheEntry)
	hdCoverSem     = make(chan struct{}, 6) // 限制上游并发，避免触发限流
)

func getCachedHDCover(key string) (hdCoverCacheEntry, bool) {
	hdCoverCacheMu.RLock()
	defer hdCoverCacheMu.RUnlock()
	ent, ok := hdCoverCache[key]
	if !ok || time.Now().After(ent.ExpiresAt) {
		return hdCoverCacheEntry{}, false
	}
	return ent, true
}

func setCachedHDCover(key, coverURL, src string) {
	hdCoverCacheMu.Lock()
	defer hdCoverCacheMu.Unlock()
	if len(hdCoverCache) > 2000 {
		now := time.Now()
		for k, v := range hdCoverCache {
			if now.After(v.ExpiresAt) {
				delete(hdCoverCache, k)
			}
		}
		if len(hdCoverCache) > 2000 {
			hdCoverCache = make(map[string]hdCoverCacheEntry)
		}
	}
	ttl := 24 * time.Hour
	if coverURL == "" {
		ttl = 15 * time.Minute
	}
	hdCoverCache[key] = hdCoverCacheEntry{
		CoverURL:  coverURL,
		Source:    src,
		ExpiresAt: time.Now().Add(ttl),
	}
}

// handleScheduleHDCover 多平台级联抓取高清番剧海报
// GET /api/schedule/hd-cover?title=...&bgm_id=...
func (s *Server) handleScheduleHDCover(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	bgmID := strings.TrimSpace(r.URL.Query().Get("bgm_id"))
	if title == "" && bgmID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "缺少 title 或 bgm_id 参数"})
		return
	}

	cacheKey := normalizePosterTitle(title) + "|" + bgmID
	if ent, ok := getCachedHDCover(cacheKey); ok {
		writeJSON(w, http.StatusOK, map[string]string{
			"cover_url": ent.CoverURL,
			"source":    ent.Source,
		})
		return
	}

	select {
	case hdCoverSem <- struct{}{}:
		defer func() { <-hdCoverSem }()
	case <-r.Context().Done():
		http.Error(w, "request canceled", http.StatusRequestTimeout)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	coverURL, src := s.resolveHDCoverAcrossPlatforms(ctx, title, bgmID)
	coverURL = UpgradePosterURL(coverURL)
	setCachedHDCover(cacheKey, coverURL, src)

	writeJSON(w, http.StatusOK, map[string]string{
		"cover_url": coverURL,
		"source":    src,
	})
}

func (s *Server) resolveHDCoverAcrossPlatforms(ctx context.Context, title, bgmID string) (string, string) {
	// 1. 优先尝试已配置的元数据提供者（若为 TMDB 则 w780 竖版海报画质最佳）
	_, mdIsBGM := s.md.(*metadata.BGMTVProvider)
	if s.md != nil && !mdIsBGM && title != "" {
		tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		animes, err := s.md.SearchAnime(tCtx, title)
		cancel()
		if err == nil {
			for _, a := range animes {
				if a.CoverURL != "" {
					return UpgradePosterURL(a.CoverURL), "tmdb"
				}
			}
		}
	}

	// 2. Bangumi 精确条目或标题搜索（lain.bgm.tv/pic/cover/l/）
	if p := s.getBGMProvider(); p != nil {
		if bgmID != "" {
			bCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			anime, err := p.GetAnime(bCtx, bgmID)
			cancel()
			if err == nil && anime.CoverURL != "" {
				return UpgradePosterURL(anime.CoverURL), "bangumi"
			}
		}
		if title != "" {
			bCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			animes, err := p.SearchAnime(bCtx, title)
			cancel()
			if err == nil {
				for _, a := range animes {
					if a.CoverURL != "" {
						return UpgradePosterURL(a.CoverURL), "bangumi"
					}
				}
			}
		}
	}

	// 3. AniList 公开 GraphQL API（免鉴权，提供 extraLarge 高清竖版海报）
	if title != "" {
		if cover := fetchAniListHDCover(ctx, title); cover != "" {
			return UpgradePosterURL(cover), "anilist"
		}
	}

	// 4. MyAnimeList (Jikan v4 公开 API，免鉴权兜底)
	if title != "" {
		if cover := fetchJikanHDCover(ctx, title); cover != "" {
			return UpgradePosterURL(cover), "mal"
		}
	}

	return "", ""
}

func fetchAniListHDCover(ctx context.Context, title string) string {
	aCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	payload, _ := json.Marshal(map[string]interface{}{
		"query": `query ($search: String) { Media(search: $search, type: ANIME) { coverImage { extraLarge large } } }`,
		"variables": map[string]string{
			"search": title,
		},
	})
	req, err := http.NewRequestWithContext(aCtx, http.MethodPost, "https://graphql.anilist.co", bytes.NewReader(payload))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Ani-Go/0.8.0")

	resp, err := newAPIHTTPClient(4 * time.Second).Do(req)
	if err != nil || resp == nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	var parsed struct {
		Data struct {
			Media struct {
				CoverImage struct {
					ExtraLarge string `json:"extraLarge"`
					Large      string `json:"large"`
				} `json:"coverImage"`
			} `json:"Media"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return ""
	}
	if parsed.Data.Media.CoverImage.ExtraLarge != "" {
		return parsed.Data.Media.CoverImage.ExtraLarge
	}
	return parsed.Data.Media.CoverImage.Large
}

func fetchJikanHDCover(ctx context.Context, title string) string {
	jCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	endpoint := "https://api.jikan.moe/v4/anime?q=" + url.QueryEscape(title) + "&limit=1"
	req, err := http.NewRequestWithContext(jCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Ani-Go/0.8.0")

	resp, err := newAPIHTTPClient(4 * time.Second).Do(req)
	if err != nil || resp == nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	var parsed struct {
		Data []struct {
			Images struct {
				WebP struct {
					LargeImageURL string `json:"large_image_url"`
				} `json:"webp"`
				JPG struct {
					LargeImageURL string `json:"large_image_url"`
				} `json:"jpg"`
			} `json:"images"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Data) == 0 {
		return ""
	}
	if parsed.Data[0].Images.JPG.LargeImageURL != "" {
		return parsed.Data[0].Images.JPG.LargeImageURL
	}
	return parsed.Data[0].Images.WebP.LargeImageURL
}

// needsCoverHeal 判断订阅封面是否缺失或仍为易失效的 Mikan 图片链接
func needsCoverHeal(coverURL string) bool {
	u := strings.TrimSpace(strings.ToLower(coverURL))
	if u == "" {
		return true
	}
	return strings.Contains(u, "mikanime.tv") || strings.Contains(u, "mikanani.")
}

// coverHealStatusResult 订阅封面缺失/易失效统计
type coverHealStatusResult struct {
	TotalSubscriptions int `json:"total_subscriptions"`
	MissingCount       int `json:"missing_count"`
	MikanCount         int `json:"mikan_count"`
	TotalNeedsHeal     int `json:"total_needs_heal"`
}

func countSubscriptionCoversNeedingHeal(ctx context.Context) coverHealStatusResult {
	var res coverHealStatusResult
	if database.DB == nil {
		return res
	}
	var subs []database.Subscription
	if err := database.DB.WithContext(ctx).Select("id, cover_url").Find(&subs).Error; err != nil {
		return res
	}
	res.TotalSubscriptions = len(subs)
	for _, sub := range subs {
		if strings.TrimSpace(sub.CoverURL) == "" {
			res.MissingCount++
			res.TotalNeedsHeal++
		} else if needsCoverHeal(sub.CoverURL) {
			res.MikanCount++
			res.TotalNeedsHeal++
		}
	}
	return res
}

// handleGetHealCoversStatus 获取订阅封面补全状态统计
// GET /api/subscriptions/heal-covers/status
func (s *Server) handleGetHealCoversStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, countSubscriptionCoversNeedingHeal(r.Context()))
}

// HealMissingSubscriptionCovers 批量为缺失或易失效封面的订阅补全多平台高清海报
func (s *Server) HealMissingSubscriptionCovers(ctx context.Context, forceMikan bool) (checked, healed int) {
	checked, healed, _ = s.healMissingSubscriptionCoversDetailed(ctx, forceMikan)
	return checked, healed
}

func (s *Server) healMissingSubscriptionCoversDetailed(ctx context.Context, forceMikan bool) (checked, healed, failed int) {
	if database.DB == nil {
		return 0, 0, 0
	}
	var subs []database.Subscription
	if err := database.DB.WithContext(ctx).Find(&subs).Error; err != nil {
		return 0, 0, 0
	}
	for _, sub := range subs {
		isEmpty := strings.TrimSpace(sub.CoverURL) == ""
		if !isEmpty && !(forceMikan && needsCoverHeal(sub.CoverURL)) {
			continue
		}
		checked++
		title := strings.TrimSpace(sub.TitleCN)
		if title == "" {
			title = strings.TrimSpace(sub.TitleJP)
		}
		if title == "" {
			title = strings.TrimSpace(sub.TitleEN)
		}
		bgmID := ""
		if strings.EqualFold(sub.MetadataProvider, "bangumi") && strings.TrimSpace(sub.MetadataID) != "" {
			bgmID = strings.TrimSpace(sub.MetadataID)
		}
		if bgmID == "" {
			bgmID = strings.TrimSpace(sub.BangumiID)
		}
		cCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		coverURL, _ := s.resolveHDCoverAcrossPlatforms(cCtx, title, bgmID)
		cancel()
		coverURL = UpgradePosterURL(coverURL)
		if coverURL == "" || coverURL == sub.CoverURL {
			failed++
			continue
		}
		if err := database.DB.WithContext(ctx).Model(&database.Subscription{}).
			Where("id = ?", sub.ID).
			Update("cover_url", coverURL).Error; err == nil {
			healed++
		} else {
			failed++
		}
	}
	return checked, healed, failed
}

// handleHealSubscriptionCovers 一键补全缺失或失效的订阅高清封面
// POST /api/subscriptions/heal-covers
func (s *Server) handleHealSubscriptionCovers(w http.ResponseWriter, r *http.Request) {
	forceMikan := r.URL.Query().Get("include_mikan") != "false"
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	checked, healed, failed := s.healMissingSubscriptionCoversDetailed(ctx, forceMikan)
	remaining := countSubscriptionCoversNeedingHeal(ctx).TotalNeedsHeal
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	writeJSON(w, http.StatusOK, map[string]any{
		"checked":   checked,
		"healed":    healed,
		"failed":    failed,
		"remaining": remaining,
		"timed_out": timedOut,
	})
}
