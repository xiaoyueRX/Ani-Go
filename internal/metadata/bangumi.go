// BGM.tv 元数据提供者
// 使用 BGM.tv API 获取番剧元数据，支持多域名镜像
package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

var (
	// ErrBGMUnauthorized 表示 Bangumi API 返回 401/403，令牌已失效或无权访问
	ErrBGMUnauthorized = errors.New("BGM UserToken 无效 (401)")
	// ErrBGMAuthCooldown 表示 BGM UserToken 401/403 后正处于鉴权冷却窗口
	ErrBGMAuthCooldown = errors.New("BGM UserToken 鉴权冷却中")
	// ErrBGMTokenUnconfigured 表示尚未配置 Bangumi Access Token
	ErrBGMTokenUnconfigured = errors.New("未配置 BGM UserToken")
	// ErrBGMMirrorCooldown 表示 BGM 所有镜像处于短暂熔断冷却窗口内
	ErrBGMMirrorCooldown = errors.New("BGM 镜像处于冷却熔断窗口")
)

const (
	defaultBGMMirrorCooldown      = 90 * time.Second
	defaultBGMMirrorFailThreshold = 2
	defaultBGMAuthCooldown        = 5 * time.Minute
	defaultBGMAuthCooldownMaxMult = 6 // 5m -> 15m -> 30m 封顶
)

// BGMUserProfile 表示 /v0/me 返回的认证用户信息
type BGMUserProfile struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Nickname string `json:"nickname"`
}

// BGMUserEpisode 表示用户在某条目下的单集进度信息
type BGMUserEpisode struct {
	EpisodeID  int     `json:"episode_id"`
	SubjectID  int     `json:"subject_id"`
	Type       int     `json:"type"` // 0=本篇, 1=SP, 2=OP, 3=ED
	Ep         float64 `json:"ep"`   // 本篇集号
	Sort       float64 `json:"sort"` // 排序集号
	Name       string  `json:"name"`
	NameCN     string  `json:"name_cn"`
	UserStatus int     `json:"user_status"` // 0=未看, 1=想看, 2=看过, 3=抛弃
}

// BGMTVProvider 实现 core.MetadataProvider 接口
// 使用 BGM.tv API 获取番剧元数据
type BGMTVProvider struct {
	mu            sync.RWMutex // 保护认证令牌、镜像列表和当前活跃域名
	httpClient    *http.Client
	userToken     string
	mirrorDomains []string // API 域名列表: api.bgm.tv, api.bangumi.tv, api.chii.in
	activeDomain  string
	calMu         sync.RWMutex
	calCache      []core.TorrentItem
	calTime       time.Time

	// 镜像熔断冷却状态（受 mu 保护）
	mirrorFailures          map[string]int
	mirrorCooldownUntil     map[string]time.Time
	allMirrorsCooldownUntil time.Time
	cooldownDuration        time.Duration
	mirrorFailThreshold     int
	nowFunc                 func() time.Time

	// 鉴权失败（401/403）冷却抑制状态（受 mu 保护）
	authCooldownDuration time.Duration
	authCooldownUntil    time.Time
	authCooldownToken    string
	authCooldownSkipped  int
	authCooldownStep     int // 0 -> 1x(5m), 1 -> 3x(15m), >=2 -> 6x(30m 封顶)
}

// NewBGMTVProvider 创建 BGM.tv 元数据提供者
func NewBGMTVProvider(userToken string, mirrorDomains []string) *BGMTVProvider {
	cleaned := cleanDomains(mirrorDomains)
	if len(cleaned) == 0 {
		cleaned = []string{"api.bgm.tv", "api.bangumi.tv", "api.chii.in"}
	}
	return &BGMTVProvider{
		httpClient:          httpx.New(30 * time.Second),
		userToken:           strings.TrimSpace(userToken),
		mirrorDomains:       cleaned,
		activeDomain:        cleaned[0],
		mirrorFailures:      make(map[string]int),
		mirrorCooldownUntil: make(map[string]time.Time),
		cooldownDuration:    defaultBGMMirrorCooldown,
		mirrorFailThreshold:  defaultBGMMirrorFailThreshold,
		nowFunc:              time.Now,
		authCooldownDuration: defaultBGMAuthCooldown,
	}
}

func cleanDomains(domains []string) []string {
	out := make([]string, 0, len(domains))
	seen := make(map[string]struct{}, len(domains))
	for _, d := range domains {
		d = strings.TrimRight(strings.TrimSpace(d), "/")
		if d == "" {
			continue
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	return out
}

func (p *BGMTVProvider) Name() string { return "BGM.tv" }

// SetUserToken 更新认证令牌，并在令牌变更时自动重置鉴权失败冷却状态
func (p *BGMTVProvider) SetUserToken(token string) {
	cleaned := strings.TrimSpace(token)
	p.mu.Lock()
	if cleaned != p.userToken {
		p.authCooldownUntil = time.Time{}
		p.authCooldownToken = ""
		p.authCooldownSkipped = 0
		p.authCooldownStep = 0
	}
	p.userToken = cleaned
	p.mu.Unlock()
}

// HasUserToken 返回当前是否配置了非空认证令牌
func (p *BGMTVProvider) HasUserToken() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return strings.TrimSpace(p.userToken) != ""
}

// MirrorDomains 返回当前配置的镜像域名副本
func (p *BGMTVProvider) MirrorDomains() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]string(nil), p.mirrorDomains...)
}

// SetHTTPClient 替换内部 HTTP 客户端（用于测试或自定义传输层）
func (p *BGMTVProvider) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.httpClient = client
}

// SetMirrorDomains 热更新 BGM 镜像域名列表
func (p *BGMTVProvider) SetMirrorDomains(domains []string) {
	cleaned := cleanDomains(domains)
	if len(cleaned) == 0 {
		cleaned = []string{"api.bgm.tv", "api.bangumi.tv", "api.chii.in"}
	}
	p.mu.Lock()
	p.mirrorDomains = cleaned
	p.activeDomain = cleaned[0]
	p.mirrorFailures = make(map[string]int)
	p.mirrorCooldownUntil = make(map[string]time.Time)
	p.allMirrorsCooldownUntil = time.Time{}
	p.mu.Unlock()
}

// LatencyResult 镜像延迟结果
type LatencyResult struct {
	Domain    string `json:"domain"`
	LatencyMS int64  `json:"latency_ms"`
	OK        bool   `json:"ok"`
}

func buildMirrorURL(domain, path string) string {
	base := strings.TrimRight(strings.TrimSpace(domain), "/")
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + base
	}
	return base + path
}

const bgmLatencyProbeTimeout = 5 * time.Second

// TestLatency 并发测试所有 BGM 镜像延迟（每个镜像使用独立短超时）
func (p *BGMTVProvider) TestLatency(ctx context.Context) []LatencyResult {
	if ctx == nil {
		ctx = context.Background()
	}
	p.mu.RLock()
	domains := append([]string(nil), p.mirrorDomains...)
	p.mu.RUnlock()

	results := make([]LatencyResult, len(domains))
	var wg sync.WaitGroup
	for i, domain := range domains {
		wg.Add(1)
		go func(idx int, d string) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, bgmLatencyProbeTimeout)
			defer cancel()

			start := time.Now()
			fullURL := buildMirrorURL(d, "/v0/subjects/1")
			req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, fullURL, nil)
			if err != nil {
				results[idx] = LatencyResult{
					Domain:    d,
					LatencyMS: 0,
					OK:        false,
				}
				return
			}
			req.Header.Set("User-Agent", "Ani-Go/1.0")

			resp, err := p.httpClient.Do(req)
			latency := time.Since(start).Milliseconds()

			ok := err == nil && resp != nil && resp.StatusCode == http.StatusOK
			if resp != nil {
				resp.Body.Close()
			}

			results[idx] = LatencyResult{
				Domain:    d,
				LatencyMS: latency,
				OK:        ok,
			}
		}(i, domain)
	}
	wg.Wait()
	return results
}

// ============================================================

type bgmCalendarItem struct {
	Weekday struct {
		ID int `json:"id"`
	} `json:"weekday"`
	Items []struct {
		ID     int    `json:"id"`
		Name   string `json:"name"`
		NameCN string `json:"name_cn"`
		Images struct {
			Large string `json:"large"`
		} `json:"images"`
		AirDate string `json:"air_date"`
	} `json:"items"`
}

// BGM.tv JSON 响应结构体
// ============================================================

type bgmSearchResponse struct {
	Results int             `json:"results"`
	List    []bgmSearchItem `json:"list"`
}

type bgmSearchItem struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	NameCN  string `json:"name_cn"`
	Summary string `json:"summary"`
	Images  struct {
		Large string `json:"large"`
	} `json:"images"`
	AirDate string `json:"air_date"`
}

type bgmSubject struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	NameCN  string `json:"name_cn"`
	Summary string `json:"summary"`
	Images  struct {
		Large string `json:"large"`
	} `json:"images"`
	TotalEpisodes int    `json:"total_episodes"`
	Eps           int    `json:"eps"`
	Date          string `json:"date"`
	Type          int    `json:"type"`
}

type bgmSubjectRelation struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	NameCN   string `json:"name_cn"`
	Relation string `json:"relation"`
}

type bgmEpisodeResponse struct {
	Total int          `json:"total"`
	Data  []bgmEpisode `json:"data"`
}

type bgmEpisode struct {
	ID       int    `json:"id"`
	Ep       int    `json:"ep"`
	Name     string `json:"name"`
	NameCN   string `json:"name_cn"`
	Airdate  string `json:"airdate"`
	Duration string `json:"duration"`
	Status   string `json:"status"`
}

// ============================================================
// 接口实现
// ============================================================

// SearchAnime 搜索番剧（使用旧版搜索接口，响应更简洁）
func (p *BGMTVProvider) SearchAnime(ctx context.Context, title string) ([]core.Anime, error) {
	if strings.TrimSpace(title) == "" {
		return []core.Anime{}, nil
	}
	path := fmt.Sprintf("/search/subject/%s?type=2&responseGroup=small",
		url.PathEscape(strings.TrimSpace(title)))

	resp, err := p.tryMirrors(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("BGM 搜索失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("BGM 搜索返回异常状态码: HTTP %d", resp.StatusCode)
	}

	var result bgmSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("BGM 响应解析失败: %w", err)
	}

	animes := make([]core.Anime, 0, len(result.List))
	for _, item := range result.List {
		year := 0
		if len(item.AirDate) >= 4 {
			year, _ = strconv.Atoi(item.AirDate[:4])
		}
		titleCN := item.NameCN
		if titleCN == "" {
			titleCN = item.Name
		}
		animes = append(animes, core.Anime{
			ID:          strconv.Itoa(item.ID),
			Provider:    "BGM.tv",
			TitleCN:     titleCN,
			TitleJP:     item.Name,
			Year:        year,
			Description: item.Summary,
			CoverURL:    item.Images.Large,
		})
	}
	return animes, nil
}

// GetAnime 获取番剧详情
func (p *BGMTVProvider) GetAnime(ctx context.Context, id string) (core.Anime, error) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return core.Anime{}, fmt.Errorf("BGM: 番剧 ID 不能为空")
	}
	escapedID := url.PathEscape(cleanID)
	path := fmt.Sprintf("/v0/subjects/%s", escapedID)

	resp, err := p.tryMirrors(ctx, path)
	if err != nil {
		return core.Anime{}, fmt.Errorf("BGM 获取详情失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return core.Anime{}, fmt.Errorf("BGM: 条目未找到 (ID: %s)", cleanID)
	}
	if resp.StatusCode != http.StatusOK {
		return core.Anime{}, fmt.Errorf("BGM 获取详情失败: HTTP %d", resp.StatusCode)
	}

	var subject bgmSubject
	if err := json.NewDecoder(resp.Body).Decode(&subject); err != nil {
		return core.Anime{}, fmt.Errorf("BGM 响应解析失败: %w", err)
	}

	year := 0
	if len(subject.Date) >= 4 {
		year, _ = strconv.Atoi(subject.Date[:4])
	}
	totalEps := subject.TotalEpisodes
	if totalEps == 0 {
		totalEps = subject.Eps
	}

	titleCN := subject.NameCN
	if titleCN == "" {
		titleCN = subject.Name
	}

	typeName := "TV"
	if subject.Type == 1 {
		typeName = "OVA"
	} else if subject.Type == 3 {
		typeName = "Movie"
	}

	seriesID := ""
	relPath := fmt.Sprintf("/v0/subjects/%s/subjects", escapedID)
	if relResp, err := p.tryMirrors(ctx, relPath); err == nil {
		if relResp.StatusCode == http.StatusOK {
			var relations []bgmSubjectRelation
			if json.NewDecoder(relResp.Body).Decode(&relations) == nil {
				for _, rel := range relations {
					if rel.Relation == "前传" || rel.Relation == "主线故事" {
						seriesID = strconv.Itoa(rel.ID)
						break
					}
				}
			}
		}
		relResp.Body.Close()
	}

	return core.Anime{
		ID:          strconv.Itoa(subject.ID),
		Provider:    "BGM.tv",
		TitleCN:     titleCN,
		TitleJP:     subject.Name,
		Year:        year,
		TotalEps:    totalEps,
		Type:        typeName,
		Description: subject.Summary,
		CoverURL:    subject.Images.Large,
		SeriesID:    seriesID,
	}, nil
}

// GetEpisodes 获取番剧集数列表
// 注意：BGM.tv 没有多季概念，每季是独立 subject
func (p *BGMTVProvider) GetEpisodes(ctx context.Context, animeID string, season int) ([]core.Episode, error) {
	cleanID := strings.TrimSpace(animeID)
	if cleanID == "" {
		return nil, fmt.Errorf("BGM: 番剧 ID 不能为空")
	}

	var allEpisodes []core.Episode
	offset := 0
	limit := 100

	for {
		path := fmt.Sprintf("/v0/episodes?subject_id=%s&type=0&limit=%d&offset=%d",
			url.QueryEscape(cleanID), limit, offset)

		resp, err := p.tryMirrors(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("BGM 获取剧集失败: %w", err)
		}

		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return nil, fmt.Errorf("BGM: 剧集条目未找到 (ID: %s)", cleanID)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("BGM 获取剧集失败: HTTP %d", resp.StatusCode)
		}

		var epResp bgmEpisodeResponse
		if err := json.NewDecoder(resp.Body).Decode(&epResp); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("BGM 响应解析失败: %w", err)
		}
		resp.Body.Close()

		for _, ep := range epResp.Data {
			airedAt := time.Time{}
			if ep.Airdate != "" {
				airedAt, _ = time.Parse("2006-01-02", ep.Airdate)
			}
			epTitle := ep.NameCN
			if epTitle == "" {
				epTitle = ep.Name
			}
			allEpisodes = append(allEpisodes, core.Episode{
				AnimeID: cleanID,
				Season:  season,
				Number:  float32(ep.Ep),
				Title:   epTitle,
				AiredAt: airedAt,
			})
		}

		if offset+limit >= epResp.Total || len(epResp.Data) == 0 {
			break
		}
		offset += limit
	}

	return allEpisodes, nil
}

// ============================================================
// 镜像重试
// ============================================================

// tryMirrors 依次尝试镜像域名发起 GET 请求，返回首个成功的响应

// GetCalendar 获取 Bangumi 每日放送时间表（带内存缓存与故障回退）
func (p *BGMTVProvider) GetCalendar(ctx context.Context) ([]core.TorrentItem, error) {
	p.calMu.RLock()
	if time.Since(p.calTime) < 1*time.Hour && len(p.calCache) > 0 {
		cached := make([]core.TorrentItem, len(p.calCache))
		copy(cached, p.calCache)
		p.calMu.RUnlock()
		return cached, nil
	}
	p.calMu.RUnlock()

	fallbackCache := func(cause error) ([]core.TorrentItem, error) {
		p.calMu.RLock()
		defer p.calMu.RUnlock()
		if len(p.calCache) > 0 {
			log.Printf("⚠️ 获取 Bangumi 每日放送失败 (%v)，回退至过往缓存数据", cause)
			cached := make([]core.TorrentItem, len(p.calCache))
			copy(cached, p.calCache)
			return cached, nil
		}
		return nil, cause
	}

	resp, err := p.tryMirrors(ctx, "/calendar")
	if err != nil {
		return fallbackCache(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fallbackCache(fmt.Errorf("BGM 日历接口返回异常状态码: HTTP %d", resp.StatusCode))
	}

	var calendar []bgmCalendarItem
	if err := json.NewDecoder(resp.Body).Decode(&calendar); err != nil {
		return fallbackCache(err)
	}

	var results []core.TorrentItem
	for _, day := range calendar {
		for _, item := range day.Items {
			title := item.NameCN
			if title == "" {
				title = item.Name
			}
			results = append(results, core.TorrentItem{
				Title:      title,
				BangumiID:  strconv.Itoa(item.ID),
				CoverURL:   item.Images.Large,
				AiredDate:  item.AirDate,
				SourceName: "BGM.tv",
				// 将星期信息暂存在 EpisodeURL 字段（稍后在 handler 转换）
				EpisodeURL: strconv.Itoa(day.Weekday.ID),
			})
		}
	}

	p.calMu.Lock()
	p.calCache = make([]core.TorrentItem, len(results))
	copy(p.calCache, results)
	p.calTime = time.Now()
	p.calMu.Unlock()

	return results, nil
}

// GetCollections 获取用户的 Bangumi 收藏（想看/在看）
func (p *BGMTVProvider) GetCollections(ctx context.Context, username string) ([]core.Anime, error) {
	cleanUser := strings.TrimSpace(username)
	if cleanUser == "" {
		return nil, fmt.Errorf("用户名不能为空")
	}
	escapedUser := url.PathEscape(cleanUser)

	// 状态码：1 = 想看, 3 = 在看
	statuses := []int{1, 3}
	var allAnime []core.Anime

	for _, status := range statuses {
		offset := 0
		limit := 30
		for {
			path := fmt.Sprintf("/v0/users/%s/collections?type=%d&limit=%d&offset=%d",
				escapedUser, status, limit, offset)

			resp, err := p.tryMirrorsRequest(ctx, http.MethodGet, path, nil)
			if err != nil {
				return nil, fmt.Errorf("获取收藏失败 (status=%s): %w", bgmCollectionStatusLabel(status), err)
			}

			if resp.StatusCode == http.StatusNotFound {
				resp.Body.Close()
				return nil, fmt.Errorf("BGM: 用户不存在或无权访问 (user=%s)", cleanUser)
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				return nil, fmt.Errorf("获取收藏失败 (status=%s): HTTP %d", bgmCollectionStatusLabel(status), resp.StatusCode)
			}

			var collResp struct {
				Total  int `json:"total"`
				Limit  int `json:"limit"`
				Offset int `json:"offset"`
				Data   []struct {
					SubjectID int `json:"subject_id"`
					Subject   struct {
						ID      int    `json:"id"`
						Name    string `json:"name"`
						NameCN  string `json:"name_cn"`
						Summary string `json:"summary"`
						Images  struct {
							Large string `json:"large"`
						} `json:"images"`
						Date          string `json:"date"`
						Eps           int    `json:"eps"`
						TotalEpisodes int    `json:"total_episodes"`
					} `json:"subject"`
				} `json:"data"`
			}

			if err := json.NewDecoder(resp.Body).Decode(&collResp); err != nil {
				resp.Body.Close()
				return nil, fmt.Errorf("解析收藏失败: %w", err)
			}
			resp.Body.Close()

			for _, item := range collResp.Data {
				s := item.Subject
				year := 0
				if len(s.Date) >= 4 {
					year, _ = strconv.Atoi(s.Date[:4])
				}
				titleCN := s.NameCN
				if titleCN == "" {
					titleCN = s.Name
				}
				totalEps := s.TotalEpisodes
				if totalEps == 0 {
					totalEps = s.Eps
				}

				allAnime = append(allAnime, core.Anime{
					ID:          strconv.Itoa(s.ID),
					Provider:    "BGM.tv",
					TitleCN:     titleCN,
					TitleJP:     s.Name,
					Year:        year,
					TotalEps:    totalEps,
					Description: s.Summary,
					CoverURL:    s.Images.Large,
				})
			}

			if offset+limit >= collResp.Total || len(collResp.Data) == 0 {
				break
			}
			offset += limit
		}
	}

	return allAnime, nil
}

// ValidateToken 校验当前配置的 Bangumi Access Token 有效性，返回用户信息与 HTTP 状态码
func (p *BGMTVProvider) ValidateToken(ctx context.Context) (BGMUserProfile, int, error) {
	if !p.HasUserToken() {
		return BGMUserProfile{}, 0, ErrBGMTokenUnconfigured
	}
	resp, err := p.tryMirrorsRequest(ctx, http.MethodGet, "/v0/me", nil)
	if err != nil {
		if errors.Is(err, ErrBGMUnauthorized) {
			return BGMUserProfile{}, http.StatusUnauthorized, err
		}
		return BGMUserProfile{}, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return BGMUserProfile{}, resp.StatusCode, fmt.Errorf("%w: HTTP %d", ErrBGMUnauthorized, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return BGMUserProfile{}, resp.StatusCode, fmt.Errorf("BGM 令牌校验失败: HTTP %d", resp.StatusCode)
	}
	var profile BGMUserProfile
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&profile); err != nil {
		return BGMUserProfile{}, resp.StatusCode, fmt.Errorf("解析 BGM 用户信息失败: %w", err)
	}
	if strings.TrimSpace(profile.Username) == "" && profile.ID <= 0 {
		return BGMUserProfile{}, resp.StatusCode, fmt.Errorf("BGM 返回空用户资料")
	}
	if strings.TrimSpace(profile.Username) == "" {
		profile.Username = strconv.Itoa(profile.ID)
	}
	return profile, resp.StatusCode, nil
}

// GetUserSubjectEpisodes 获取指定条目下当前用户的剧集进度列表；若用户尚未收藏该条目则回退读取公开剧集清单
func (p *BGMTVProvider) GetUserSubjectEpisodes(ctx context.Context, subjectID string) ([]BGMUserEpisode, error) {
	cleanID := strings.TrimSpace(subjectID)
	if cleanID == "" {
		return nil, fmt.Errorf("BGM: 番剧 ID 不能为空")
	}
	if !p.HasUserToken() {
		return nil, ErrBGMTokenUnconfigured
	}

	escapedID := url.PathEscape(cleanID)
	var all []BGMUserEpisode
	offset := 0
	limit := 100

	for {
		path := fmt.Sprintf("/v0/users/-/collections/%s/episodes?episode_type=0&limit=%d&offset=%d",
			escapedID, limit, offset)
		resp, err := p.tryMirrorsRequest(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return p.getSubjectEpisodesAsUnwatched(ctx, cleanID)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("获取用户剧集进度失败: HTTP %d", resp.StatusCode)
		}
		var page struct {
			Total int `json:"total"`
			Data  []struct {
				Episode struct {
					ID        int     `json:"id"`
					SubjectID int     `json:"subject_id"`
					Type      int     `json:"type"`
					Ep        float64 `json:"ep"`
					Sort      float64 `json:"sort"`
					Name      string  `json:"name"`
					NameCN    string  `json:"name_cn"`
				} `json:"episode"`
				Type int `json:"type"`
			} `json:"data"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&page); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("解析用户剧集进度失败: %w", err)
		}
		resp.Body.Close()

		for _, item := range page.Data {
			all = append(all, BGMUserEpisode{
				EpisodeID:  item.Episode.ID,
				SubjectID:  item.Episode.SubjectID,
				Type:       item.Episode.Type,
				Ep:         item.Episode.Ep,
				Sort:       item.Episode.Sort,
				Name:       item.Episode.Name,
				NameCN:     item.Episode.NameCN,
				UserStatus: item.Type,
			})
		}
		if offset+limit >= page.Total || len(page.Data) == 0 {
			break
		}
		offset += limit
	}
	return all, nil
}

func (p *BGMTVProvider) getSubjectEpisodesAsUnwatched(ctx context.Context, subjectID string) ([]BGMUserEpisode, error) {
	var all []BGMUserEpisode
	offset := 0
	limit := 100
	subInt, _ := strconv.Atoi(subjectID)
	for {
		path := fmt.Sprintf("/v0/episodes?subject_id=%s&type=0&limit=%d&offset=%d",
			url.QueryEscape(subjectID), limit, offset)
		resp, err := p.tryMirrorsRequest(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return nil, fmt.Errorf("BGM: 剧集条目未找到 (ID: %s)", subjectID)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("BGM 获取剧集失败: HTTP %d", resp.StatusCode)
		}
		var epResp struct {
			Total int `json:"total"`
			Data  []struct {
				ID     int     `json:"id"`
				Type   int     `json:"type"`
				Ep     float64 `json:"ep"`
				Sort   float64 `json:"sort"`
				Name   string  `json:"name"`
				NameCN string  `json:"name_cn"`
			} `json:"data"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&epResp); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("解析 BGM 剧集失败: %w", err)
		}
		resp.Body.Close()

		for _, ep := range epResp.Data {
			all = append(all, BGMUserEpisode{
				EpisodeID:  ep.ID,
				SubjectID:  subInt,
				Type:       ep.Type,
				Ep:         ep.Ep,
				Sort:       ep.Sort,
				Name:       ep.Name,
				NameCN:     ep.NameCN,
				UserStatus: 0,
			})
		}
		if offset+limit >= epResp.Total || len(epResp.Data) == 0 {
			break
		}
		offset += limit
	}
	return all, nil
}

// EnsureSubjectCollection 确保条目处于用户收藏中（如 type=3 在看），避免点格子返回 400/404
func (p *BGMTVProvider) EnsureSubjectCollection(ctx context.Context, subjectID string, collectionType int) error {
	cleanID := strings.TrimSpace(subjectID)
	if cleanID == "" {
		return fmt.Errorf("BGM: 番剧 ID 不能为空")
	}
	if !p.HasUserToken() {
		return ErrBGMTokenUnconfigured
	}
	if collectionType <= 0 {
		collectionType = 3
	}
	payload, err := json.Marshal(map[string]int{"type": collectionType})
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/v0/users/-/collections/%s", url.PathEscape(cleanID))
	resp, err := p.tryMirrorsRequest(ctx, http.MethodPost, path, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return fmt.Errorf("更新 Bangumi 条目收藏失败: HTTP %d", resp.StatusCode)
}

// UpdateEpisodeCollection 更新单集观看状态（点格子：type=2 表示看过）
func (p *BGMTVProvider) UpdateEpisodeCollection(ctx context.Context, episodeID int, statusType int) error {
	if episodeID <= 0 {
		return fmt.Errorf("BGM: 剧集 ID 必须大于 0")
	}
	if !p.HasUserToken() {
		return ErrBGMTokenUnconfigured
	}
	payload, err := json.Marshal(map[string]int{"type": statusType})
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/v0/users/-/collections/-/episodes/%d", episodeID)
	resp, err := p.tryMirrorsRequest(ctx, http.MethodPut, path, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusAccepted {
		return nil
	}
	return fmt.Errorf("更新 Bangumi 单集进度失败 (ep=%d): HTTP %d", episodeID, resp.StatusCode)
}

// tryMirrors 依次尝试镜像域名发起公开只读 GET 请求；若用户 Token 已过期导致 401/403，自动回退匿名重试，不阻断公开元数据查询
func (p *BGMTVProvider) tryMirrors(ctx context.Context, path string) (*http.Response, error) {
	return p.tryMirrorsRequestInternal(ctx, http.MethodGet, path, nil, true)
}

// tryMirrorsRequest 依次尝试镜像域名发起指定方法的 HTTP 请求，自动注入鉴权与 401 识别
func (p *BGMTVProvider) tryMirrorsRequest(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	return p.tryMirrorsRequestInternal(ctx, method, path, body, false)
}

func (p *BGMTVProvider) tryMirrorsRequestInternal(ctx context.Context, method, path string, body []byte, allowAnonymousFallback bool) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	now := p.now()
	p.mu.RLock()
	active := p.activeDomain
	mirrors := append([]string(nil), p.mirrorDomains...)
	userToken := p.userToken
	var expiredAuthSkipped int
	if !allowAnonymousFallback && userToken != "" && !p.authCooldownUntil.IsZero() && p.authCooldownToken == userToken {
		if now.Before(p.authCooldownUntil) {
			remain := p.authCooldownUntil.Sub(now).Round(time.Second)
			p.mu.RUnlock()
			p.mu.Lock()
			if p.authCooldownToken == userToken && now.Before(p.authCooldownUntil) {
				p.authCooldownSkipped++
			}
			p.mu.Unlock()
			return nil, fmt.Errorf("%w（%w，剩余 %s，请前往设置页更新 BGM UserToken）", ErrBGMUnauthorized, ErrBGMAuthCooldown, remain)
		}
		p.mu.RUnlock()
		p.mu.Lock()
		if !p.authCooldownUntil.IsZero() && !now.Before(p.authCooldownUntil) {
			expiredAuthSkipped = p.authCooldownSkipped
			p.authCooldownUntil = time.Time{}
			p.authCooldownSkipped = 0
			// 保留 authCooldownToken 与 authCooldownStep：若同一令牌再次 401 则继续指数退避
		}
		p.mu.Unlock()
		if expiredAuthSkipped > 0 {
			log.Printf("ℹ️ BGM UserToken 鉴权冷却已结束（期间跳过 %d 次重复鉴权请求），恢复尝试", expiredAuthSkipped)
		}
		p.mu.RLock()
	}
	if !p.allMirrorsCooldownUntil.IsZero() && now.Before(p.allMirrorsCooldownUntil) {
		remain := p.allMirrorsCooldownUntil.Sub(now).Round(time.Second)
		p.mu.RUnlock()
		return nil, fmt.Errorf("%w（剩余 %s）", ErrBGMMirrorCooldown, remain)
	}
	domains := make([]string, 0, 1+len(mirrors))
	addIfAvailable := func(d string) {
		if d == "" {
			return
		}
		if until, ok := p.mirrorCooldownUntil[d]; ok && now.Before(until) {
			return
		}
		domains = append(domains, d)
	}
	addIfAvailable(active)
	for _, d := range mirrors {
		if d != active {
			addIfAvailable(d)
		}
	}
	totalMirrors := len(mirrors)
	p.mu.RUnlock()

	if totalMirrors == 0 {
		return nil, fmt.Errorf("未配置可用的 BGM 镜像域名")
	}
	if len(domains) == 0 {
		return nil, fmt.Errorf("%w（所有镜像均处于冷却中）", ErrBGMMirrorCooldown)
	}

	doRequest := func(domain, token string) (*http.Response, error) {
		fullURL := buildMirrorURL(domain, path)
		var reader io.Reader
		if len(body) > 0 {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Ani-Go/1.0")
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return p.httpClient.Do(req)
	}

	var lastErr error
	var failedCount int
	for _, domain := range domains {
		resp, err := doRequest(domain, userToken)
		if err != nil {
			failedCount++
			p.recordMirrorFailure(domain, err)
			lastErr = err
			if ctx.Err() != nil {
				break
			}
			continue
		}
		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && allowAnonymousFallback && userToken != "" {
			resp.Body.Close()
			resp, err = doRequest(domain, "")
			if err != nil {
				failedCount++
				p.recordMirrorFailure(domain, err)
				lastErr = err
				if ctx.Err() != nil {
					break
				}
				continue
			}
		}
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNotFound {
			p.recordMirrorSuccess(domain, resp.StatusCode != http.StatusNotFound)
			if !allowAnonymousFallback && userToken != "" {
				p.resetAuthCooldownForToken(userToken)
			}
			return resp, nil
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			statusCode := resp.StatusCode
			resp.Body.Close()
			if !allowAnonymousFallback && userToken != "" {
				p.recordAuthFailure(userToken, statusCode)
			}
			return nil, fmt.Errorf("%w，请前往设置页更新 BGM UserToken", ErrBGMUnauthorized)
		}
		resp.Body.Close()
		lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("无可用响应")
	}
	// 所有尝试的镜像均发生网络/超时错误时，触发全局短暂冷却熔断，避免日志风暴
	if failedCount > 0 && failedCount == len(domains) && ctx.Err() == nil {
		cooldown := p.mirrorCooldownDuration()
		p.mu.Lock()
		p.allMirrorsCooldownUntil = p.now().Add(cooldown)
		p.mu.Unlock()
		log.Printf("⚠️ BGM 所有镜像连续不可达，已进入熔断冷却 %s: %v", cooldown, lastErr)
	}
	return nil, fmt.Errorf("所有 BGM 镜像均不可达: %w", lastErr)
}

func (p *BGMTVProvider) now() time.Time {
	if p.nowFunc != nil {
		return p.nowFunc()
	}
	return time.Now()
}

func (p *BGMTVProvider) mirrorCooldownDuration() time.Duration {
	if p.cooldownDuration > 0 {
		return p.cooldownDuration
	}
	return defaultBGMMirrorCooldown
}

func (p *BGMTVProvider) recordMirrorSuccess(domain string, setActive bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mirrorFailures != nil {
		delete(p.mirrorFailures, domain)
	}
	if p.mirrorCooldownUntil != nil {
		delete(p.mirrorCooldownUntil, domain)
	}
	p.allMirrorsCooldownUntil = time.Time{}
	if setActive {
		p.activeDomain = domain
	}
}

func (p *BGMTVProvider) recordMirrorFailure(domain string, err error) {
	threshold := p.mirrorFailThreshold
	if threshold <= 0 {
		threshold = defaultBGMMirrorFailThreshold
	}
	cooldown := p.mirrorCooldownDuration()
	now := p.now()
	shouldLogCooldown := false

	p.mu.Lock()
	if p.mirrorFailures == nil {
		p.mirrorFailures = make(map[string]int)
	}
	if p.mirrorCooldownUntil == nil {
		p.mirrorCooldownUntil = make(map[string]time.Time)
	}
	p.mirrorFailures[domain]++
	fails := p.mirrorFailures[domain]
	isTimeout := errors.Is(err, context.DeadlineExceeded)
	if fails >= threshold || isTimeout {
		p.mirrorCooldownUntil[domain] = now.Add(cooldown)
		shouldLogCooldown = true
	}
	p.mu.Unlock()

	if shouldLogCooldown {
		if isTimeout {
			log.Printf("⚠️ BGM 镜像 [%s] 超时，已直接冷却 %s: %v", domain, cooldown, err)
		} else {
			log.Printf("⚠️ BGM 镜像 [%s] 不可达，已冷却 %s: %v", domain, cooldown, err)
		}
	} else {
		log.Printf("⚠️ BGM 镜像不可达 [%s] (%d/%d): %v", domain, fails, threshold, err)
	}
}

// ResetMirrorCooldown 清空所有镜像的熔断冷却状态（供测试或手动重连使用）。
func (p *BGMTVProvider) ResetMirrorCooldown() {
	p.mu.Lock()
	p.mirrorFailures = make(map[string]int)
	p.mirrorCooldownUntil = make(map[string]time.Time)
	p.allMirrorsCooldownUntil = time.Time{}
	p.mu.Unlock()
}

func (p *BGMTVProvider) authCooldownDur() time.Duration {
	if p.authCooldownDuration > 0 {
		return p.authCooldownDuration
	}
	return defaultBGMAuthCooldown
}

func (p *BGMTVProvider) authCooldownDurForStep(step int) time.Duration {
	base := p.authCooldownDur()
	switch {
	case step <= 0:
		return base
	case step == 1:
		return base * 3
	default:
		return base * defaultBGMAuthCooldownMaxMult
	}
}

func (p *BGMTVProvider) recordAuthFailure(token string, statusCode int) {
	now := p.now()
	shouldLog := false
	var cooldown time.Duration
	var step int
	p.mu.Lock()
	if p.userToken == token {
		if p.authCooldownToken != token {
			p.authCooldownStep = 0
			p.authCooldownSkipped = 0
		}
		if p.authCooldownUntil.IsZero() || p.authCooldownToken != token || !now.Before(p.authCooldownUntil) {
			shouldLog = true
			p.authCooldownSkipped = 0
			step = p.authCooldownStep
			cooldown = p.authCooldownDurForStep(step)
			if p.authCooldownStep < 2 {
				p.authCooldownStep++
			}
		} else {
			step = p.authCooldownStep
			cooldown = p.authCooldownUntil.Sub(now)
		}
		p.authCooldownUntil = now.Add(cooldown)
		p.authCooldownToken = token
	}
	p.mu.Unlock()
	if shouldLog {
		log.Printf("⚠️ BGM UserToken 鉴权失败 (HTTP %d)，已进入冷却 %s（退避阶梯 %d），请前往设置页更新 UserToken（冷却期间将合并跳过重复请求）", statusCode, cooldown, step+1)
	}
}

func (p *BGMTVProvider) resetAuthCooldownForToken(token string) {
	p.mu.Lock()
	if p.authCooldownToken == token && (!p.authCooldownUntil.IsZero() || p.authCooldownStep > 0) {
		p.authCooldownUntil = time.Time{}
		p.authCooldownToken = ""
		p.authCooldownSkipped = 0
		p.authCooldownStep = 0
	}
	p.mu.Unlock()
}

// AuthCooldownStatus 返回当前 UserToken 401/403 冷却状态、剩余时间与跳过次数。
func (p *BGMTVProvider) AuthCooldownStatus() (bool, time.Duration, uint64) {
	if p == nil {
		return false, 0, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if p.authCooldownUntil.IsZero() || !now.Before(p.authCooldownUntil) {
		return false, 0, uint64(p.authCooldownSkipped)
	}
	return true, p.authCooldownUntil.Sub(now), uint64(p.authCooldownSkipped)
}

// AuthCooldownStep 返回当前 401/403 冷却退避阶梯（1-based；未处于冷却时返回 0）。
func (p *BGMTVProvider) AuthCooldownStep() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if p.authCooldownUntil.IsZero() || !now.Before(p.authCooldownUntil) {
		return 0
	}
	return p.authCooldownStep
}

// ResetAuthCooldown 清空鉴权失败冷却状态（供测试或手动重连使用）。
func (p *BGMTVProvider) ResetAuthCooldown() {
	p.mu.Lock()
	p.authCooldownUntil = time.Time{}
	p.authCooldownToken = ""
	p.authCooldownSkipped = 0
	p.authCooldownStep = 0
	p.mu.Unlock()
}

func bgmCollectionStatusLabel(status int) string {
	switch status {
	case 1:
		return "想看(1)"
	case 3:
		return "在看(3)"
	default:
		return fmt.Sprintf("状态(%d)", status)
	}
}
