package scheduler

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"gorm.io/gorm"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

// 自动订阅：从 Mikan RSS 未匹配的种子自动创建订阅
// ============================================================

// autoCreateSubscription 自动创建订阅
// 从种子详情页爬取 Mikan BangumiID，然后创建 Subscription 记录
func autoCreateSubscription(ctx context.Context, s *Scheduler, item core.TorrentItem) (uint, error) {
	// 1. 提取 CleanTitle
	parsed := source.ParseMikanTitle(item.Title)
	cleanTitle := parsed.Title
	if cleanTitle == "" {
		cleanTitle = strings.TrimSpace(item.Title)
	}

	// 2. 尝试从种子详情页爬取 Mikan BangumiID 和封面图
	mikanBangumiID, mikanCover := extractMikanMetadata(ctx, s, item)

	// 3. 如果没有详情页 URL 或爬取失败，回退到标题搜索
	if mikanBangumiID == "" {
		log.Printf("ℹ️  [自动订阅] 尝试通过标题搜索 BangumiID: %s", cleanTitle)
		return createSubscriptionFromTitle(ctx, s, item, cleanTitle)
	}

	// 同一批次中新建的订阅也可能再次命中蜜柑条目。
	var prior database.Subscription
	if result := database.DB.Where("mikan_id = ?", mikanBangumiID).Limit(1).Find(&prior); result.Error != nil {
		return 0, result.Error
	} else if prior.ID != 0 {
		if prior.Enabled != nil && !*prior.Enabled {
			return 0, fmt.Errorf("订阅已停用")
		}
		return prior.ID, nil
	}

	// 5. 创建订阅（事务内）
	rssURL := ""
	if mikan := source.MikanFrom(s.source); mikan != nil {
		rssURL, _ = mikan.ResolveFirstRSSURL(ctx, mikanBangumiID)
	}
	var subID uint
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		// 事务内再次检查重复
		var existing database.Subscription
		result := tx.Where("mikan_id = ?", mikanBangumiID).First(&existing)
		if result.RowsAffected > 0 {
			if existing.Enabled != nil && !*existing.Enabled {
				return fmt.Errorf("订阅已停用")
			}
			subID = existing.ID
			return nil
		}

		sub := database.Subscription{
			TitleCN:    cleanTitle,
			BangumiID:  mikanBangumiID,
			MikanID:    mikanBangumiID,
			RSSURL:     rssURL,
			CoverURL:   mikanCover,
			Enabled:    &[]bool{true}[0],
			SourceName: "Mikan",
		}

		if err := tx.Create(&sub).Error; err != nil {
			return fmt.Errorf("创建订阅失败: %w", err)
		}
		subID = sub.ID
		log.Printf("✅ [自动订阅] 已创建订阅 ID=%d: %s (BangumiID=%s)", subID, cleanTitle, mikanBangumiID)
		return nil
	})
	if err != nil {
		return 0, err
	}

	// 6. 触发补全扫描（非事务，可失败）
	if s.metadataProvider != nil {
		s.launch(ctx, func(ctx context.Context) {
			suppCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			var sub database.Subscription
			if database.DB.First(&sub, subID).Error == nil {
				s.supplementOne(suppCtx, sub)
			}
		})
	}

	return subID, nil
}

// extractMikanMetadata 从 Mikan 种子详情页提取 BangumiID 和封面图
// 详情页 URL 在 TorrentItem.EpisodeURL 中，格式如 https://mikanime.tv/Home/Episode/<hash>
// 页面中包含: <button data-bangumiid="3899" ...> 或 <a href="/Home/Bangumi/3899">
// 封面图从 <div class="bangumi-poster" style="background-image:url('/path/to/poster')"> 提取
func extractMikanMetadata(ctx context.Context, s *Scheduler, item core.TorrentItem) (string, string) {
	if item.EpisodeURL == "" {
		return "", ""
	}

	// 使用 MikanSource 的抓取能力（镜像回退等）
	mikanSrc := source.MikanFrom(s.source)
	if mikanSrc == nil {
		return "", ""
	}

	// 解析详情页 URL 的路径
	u, err := url.Parse(item.EpisodeURL)
	if err != nil {
		return "", ""
	}

	// 用 MikanSource 的域名构造完整 URL
	domain := mikanSrc.GetDomain()
	detailURL := fmt.Sprintf("https://%s%s", domain, u.Path)

	// 自己发起 HTTP 请求抓取详情页（复用全局 HTTP 连接池，避免每请求新建 Client）
	httpClient := httpx.Default
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, detailURL, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := httpClient.Do(req)
	if err != nil {
		log.Printf("⚠️  [自动订阅] 抓取详情页失败: %v", err)
		return "", ""
	}
	defer resp.Body.Close()

	// 限制详情页读取上限 10MB（正常页面远小于此值），防止异常响应撑爆内存
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return "", ""
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return "", ""
	}

	// 优先从 data-bangumiid 属性提取（最精确）
	var bangumiID string
	doc.Find("button.js-subscribe_bangumi_page").Each(func(_ int, sel *goquery.Selection) {
		if id, exists := sel.Attr("data-bangumiid"); exists && id != "" {
			bangumiID = id
		}
	})

	// 回退：从 /Home/Bangumi/<id> 链接中提取
	if bangumiID == "" {
		re := regexp.MustCompile(`/Home/Bangumi/(\d+)`)
		doc.Find("a[href*='/Home/Bangumi/']").Each(func(_ int, sel *goquery.Selection) {
			if href, exists := sel.Attr("href"); exists {
				if m := re.FindStringSubmatch(href); m != nil {
					bangumiID = m[1]
				}
			}
		})
	}

	// 提取海报图
	var coverURL string
	doc.Find(".bangumi-poster").Each(func(_ int, sel *goquery.Selection) {
		style, exists := sel.Attr("style")
		if exists && strings.Contains(style, "background-image") {
			// 提取 background-image:url('/path') 中的路径
			re := regexp.MustCompile(`url\(['"]?([^'"]+)['"]?\)`)
			if m := re.FindStringSubmatch(style); m != nil {
				path := m[1]
				if strings.HasPrefix(path, "/") {
					coverURL = "https://" + domain + path
				} else {
					coverURL = path
				}
			}
		}
	})

	return bangumiID, coverURL
}

// createSubscriptionFromTitle 当无法从详情页获取 BangumiID 时，通过标题搜索回退创建
func createSubscriptionFromTitle(ctx context.Context, s *Scheduler, item core.TorrentItem, cleanTitle string) (uint, error) {
	if s.metadataProvider == nil || cleanTitle == "" {
		return 0, fmt.Errorf("无法识别番剧: %s", cleanTitle)
	}

	provider := s.metadataProvider.Name()
	season := 0
	if strings.EqualFold(provider, "TMDB") {
		detail := parser.ExtractEpisodeDetailed(item.Title)
		if detail.ExplicitSeason && detail.Season > 0 {
			season = detail.Season
			// TMDB 按整部作品搜索；资源标题中明确指定的季号用于建立订阅。
			cleanTitle = strings.TrimSpace(releaseSeason.ReplaceAllString(cleanTitle, ""))
			if cleanTitle == "" {
				return 0, fmt.Errorf("无法识别番剧: %s", item.Title)
			}
		}
	}
	results, err := s.metadataProvider.SearchAnime(ctx, cleanTitle)
	if err != nil {
		return 0, fmt.Errorf("搜索番剧失败: %w", err)
	}
	if len(results) == 0 {
		return 0, fmt.Errorf("未找到匹配的番剧: %s", cleanTitle)
	}

	for _, anime := range results {
		sub := database.Subscription{TitleCN: cleanTitle}
		if sameAnimeTitle(sub, anime) {
			anime.Provider = provider
			if season > 0 {
				anime.Season = season
			}
			return s.autoSubscribe(ctx, anime)
		}
	}
	return 0, fmt.Errorf("无法核实番剧: %s", cleanTitle)
}

// bestMatch 从 Bangumi 搜索结果中选最佳匹配
func bestMatch(results []core.Anime, cleanTitle string) *core.Anime {
	if len(results) == 0 {
		return nil
	}

	cleanLower := strings.ToLower(cleanTitle)

	// 1. TitleCN 完全匹配优先
	for i := range results {
		if strings.ToLower(results[i].TitleCN) == cleanLower ||
			strings.ToLower(results[i].TitleEN) == cleanLower {
			return &results[i]
		}
	}

	// 2. CleanTitle 包含在 TitleCN 中且长度最长
	var best *core.Anime
	var maxLen int
	for i := range results {
		title := strings.ToLower(results[i].TitleCN)
		if strings.Contains(title, cleanLower) || strings.Contains(cleanLower, title) {
			if len(title) > maxLen {
				maxLen = len(title)
				best = &results[i]
			}
		}
	}

	if best != nil {
		return best
	}

	// 3. 直接返回第一个结果（兜底）
	return &results[0]
}
