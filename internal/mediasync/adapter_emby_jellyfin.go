package mediasync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// embyLikeAdapter 实现 Emby 与 Jellyfin 共用的标准 REST API 协议适配
type embyLikeAdapter struct {
	kind       AdapterType
	cfg        Config
	httpClient *http.Client
}

// NewEmbyAdapter 创建 Emby 标准 API 适配器
func NewEmbyAdapter(cfg Config, httpClient *http.Client) MediaServerAdapter {
	return &embyLikeAdapter{kind: AdapterEmby, cfg: cfg, httpClient: httpClient}
}

// NewJellyfinAdapter 创建 Jellyfin 标准 API 适配器
func NewJellyfinAdapter(cfg Config, httpClient *http.Client) MediaServerAdapter {
	return &embyLikeAdapter{kind: AdapterJellyfin, cfg: cfg, httpClient: httpClient}
}

func (a *embyLikeAdapter) Type() AdapterType { return a.kind }

func (a *embyLikeAdapter) Name() string {
	if a.kind == AdapterJellyfin {
		return "Jellyfin"
	}
	return "Emby"
}

func (a *embyLikeAdapter) applyHeaders(req *http.Request) {
	req.Header.Set("User-Agent", "Ani-Go/1.0")
	req.Header.Set("Accept", "application/json")
	tok := strings.TrimSpace(a.cfg.Token)
	if tok == "" {
		return
	}
	if a.kind == AdapterJellyfin {
		req.Header.Set("X-MediaBrowser-Token", tok)
		req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Client="Ani-Go", Device="Ani-Go", DeviceId="ani-go-sync", Version="1.0", Token="%s"`, tok))
	} else {
		req.Header.Set("X-Emby-Token", tok)
		req.Header.Set("X-Emby-Authorization", fmt.Sprintf(`MediaBrowser Client="Ani-Go", Device="Ani-Go", DeviceId="ani-go-sync", Version="1.0", Token="%s"`, tok))
	}
}

func (a *embyLikeAdapter) TestConnection(ctx context.Context) ConnectionTestResult {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.URL), "/")
	if baseURL == "" {
		return ConnectionTestResult{
			Adapter: a.kind,
			OK:      false,
			Mode:    "api",
			Message: fmt.Sprintf("请先配置 %s 服务地址", a.Name()),
			Error:   "服务地址不能为空",
		}
	}
	if strings.TrimSpace(a.cfg.Token) == "" {
		return ConnectionTestResult{
			Adapter: a.kind,
			OK:      false,
			Mode:    "api",
			Message: fmt.Sprintf("请先配置 %s API Key / Token", a.Name()),
			Error:   "API Token 不能为空",
		}
	}

	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/System/Info", nil)
	if err != nil {
		return ConnectionTestResult{
			Adapter:   a.kind,
			OK:        false,
			Mode:      "api",
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("%s 地址构造失败", a.Name()),
			Error:     sanitizeError(err),
		}
	}
	a.applyHeaders(req)

	resp, err := a.httpClient.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return ConnectionTestResult{
			Adapter:   a.kind,
			OK:        false,
			Mode:      "api",
			LatencyMS: latency,
			Message:   fmt.Sprintf("无法连接 %s 服务", a.Name()),
			Error:     sanitizeError(err),
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ConnectionTestResult{
			Adapter:   a.kind,
			OK:        false,
			Mode:      "api",
			LatencyMS: latency,
			Message:   fmt.Sprintf("%s API Key 无效或无权访问", a.Name()),
			Error:     fmt.Sprintf("HTTP %d", resp.StatusCode),
		}
	}
	if resp.StatusCode != http.StatusOK {
		return ConnectionTestResult{
			Adapter:   a.kind,
			OK:        false,
			Mode:      "api",
			LatencyMS: latency,
			Message:   fmt.Sprintf("%s 返回异常状态码", a.Name()),
			Error:     fmt.Sprintf("HTTP %d", resp.StatusCode),
		}
	}

	var info struct {
		ServerName string `json:"ServerName"`
		Version    string `json:"Version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		return ConnectionTestResult{
			Adapter:   a.kind,
			OK:        false,
			Mode:      "api",
			LatencyMS: latency,
			Message:   fmt.Sprintf("解析 %s 系统信息失败", a.Name()),
			Error:     sanitizeError(err),
		}
	}

	return ConnectionTestResult{
		Adapter:    a.kind,
		OK:         true,
		Mode:       "api",
		ServerName: firstNonEmpty(info.ServerName, a.Name()),
		Version:    info.Version,
		LatencyMS:  latency,
		Message:    fmt.Sprintf("%s 标准 API 连接成功", a.Name()),
	}
}

func (a *embyLikeAdapter) resolveUserID(ctx context.Context, baseURL string) (string, error) {
	if uid := strings.TrimSpace(a.cfg.UserID); uid != "" {
		return uid, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/Users", nil)
	if err != nil {
		return "", err
	}
	a.applyHeaders(req)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("获取 %s 用户列表失败: HTTP %d", a.Name(), resp.StatusCode)
	}
	var users []struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&users); err != nil {
		return "", fmt.Errorf("解析 %s 用户列表失败: %w", a.Name(), err)
	}
	if len(users) == 0 {
		return "", fmt.Errorf("%s 未返回任何可用用户，请手动指定 User ID", a.Name())
	}
	wantName := strings.TrimSpace(a.cfg.Username)
	if wantName != "" {
		for _, u := range users {
			if strings.EqualFold(strings.TrimSpace(u.Name), wantName) {
				return u.ID, nil
			}
		}
	}
	return users[0].ID, nil
}

func (a *embyLikeAdapter) FetchWatchedEpisodes(ctx context.Context) ([]WatchedEpisode, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.URL), "/")
	if baseURL == "" || strings.TrimSpace(a.cfg.Token) == "" {
		return nil, fmt.Errorf("%s 未配置完整的服务地址或 API Token", a.Name())
	}
	userID, err := a.resolveUserID(ctx, baseURL)
	if err != nil {
		return nil, err
	}

	var all []WatchedEpisode
	startIndex := 0
	limit := 500
	for {
		endpoint := fmt.Sprintf(
			"%s/Users/%s/Items?Recursive=true&IncludeItemTypes=Episode&Filters=IsPlayed&Fields=Path,ProviderIds,UserData,SeriesName,ProductionYear&StartIndex=%d&Limit=%d",
			baseURL, escapeURLPathSegment(userID), startIndex, limit,
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		a.applyHeaders(req)
		resp, err := a.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("%s 获取已看剧集失败: HTTP %d", a.Name(), resp.StatusCode)
		}
		var page struct {
			TotalRecordCount int `json:"TotalRecordCount"`
			Items            []struct {
				ID                string            `json:"Id"`
				Name              string            `json:"Name"`
				SeriesName        string            `json:"SeriesName"`
				OriginalTitle     string            `json:"OriginalTitle"`
				ProductionYear    int               `json:"ProductionYear"`
				ParentIndexNumber int               `json:"ParentIndexNumber"`
				IndexNumber       int               `json:"IndexNumber"`
				Path              string            `json:"Path"`
				ProviderIds       map[string]string `json:"ProviderIds"`
				UserData          struct {
					Played         bool   `json:"Played"`
					LastPlayedDate string `json:"LastPlayedDate"`
					PlaybackTicks  int64  `json:"PlaybackPositionTicks"`
				} `json:"UserData"`
			} `json:"Items"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&page)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("解析 %s 已看剧集失败: %w", a.Name(), err)
		}

		for _, it := range page.Items {
			season := it.ParentIndexNumber
			if season <= 0 {
				season = 1
			}
			if it.IndexNumber <= 0 {
				continue
			}
			tmdbID := firstNonEmpty(it.ProviderIds["Tmdb"], it.ProviderIds["tmdb"], it.ProviderIds["TMDB"])
			imdbID := firstNonEmpty(it.ProviderIds["Imdb"], it.ProviderIds["imdb"], it.ProviderIds["IMDB"])
			bgmID := firstNonEmpty(it.ProviderIds["Bangumi"], it.ProviderIds["bangumi"], it.ProviderIds["bgm"])
			all = append(all, WatchedEpisode{
				SeriesTitle:   strings.TrimSpace(it.SeriesName),
				OriginalTitle: strings.TrimSpace(it.OriginalTitle),
				Year:          it.ProductionYear,
				Season:        season,
				Episode:       it.IndexNumber,
				Watched:       true,
				ProgressPct:   100,
				WatchedAt:     parseFlexibleTime(it.UserData.LastPlayedDate),
				TMDBID:        tmdbID,
				IMDBID:        imdbID,
				BangumiID:     bgmID,
				FilePath:      it.Path,
				ExternalID:    it.ID,
				Source:        string(a.kind),
			})
		}

		if startIndex+len(page.Items) >= page.TotalRecordCount || len(page.Items) == 0 {
			break
		}
		startIndex += len(page.Items)
	}
	return all, nil
}

func (a *embyLikeAdapter) AlignWatchedState(ctx context.Context, items []StateAlignItem) (StateAlignResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.URL), "/")
	if baseURL == "" || strings.TrimSpace(a.cfg.Token) == "" {
		return StateAlignResult{Skipped: len(items), Supported: false}, nil
	}
	if len(items) == 0 {
		return StateAlignResult{Supported: true}, nil
	}
	userID, err := a.resolveUserID(ctx, baseURL)
	if err != nil {
		return StateAlignResult{
			Skipped:   len(items),
			Supported: true,
			Warnings:  []string{sanitizeError(err)},
		}, nil
	}

	res := StateAlignResult{Supported: true}
	for idx, it := range items {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		itemID := strings.TrimSpace(it.ExternalID)
		if itemID == "" {
			itemID = a.findEpisodeItemID(ctx, baseURL, userID, it)
		}
		if itemID == "" {
			res.Skipped++
			continue
		}
		endpoint := fmt.Sprintf("%s/Users/%s/PlayedItems/%s", baseURL, escapeURLPathSegment(userID), escapeURLPathSegment(itemID))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
		if err != nil {
			res.Skipped++
			continue
		}
		a.applyHeaders(req)
		resp, err := a.httpClient.Do(req)
		if err != nil {
			res.Skipped++
			res.Warnings = append(res.Warnings, sanitizeError(err))
			continue
		}
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			res.Applied++
			res.AppliedIndices = append(res.AppliedIndices, idx)
		} else {
			res.Skipped++
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s 标记已看失败: HTTP %d (%s S%02dE%02d)", a.Name(), resp.StatusCode, it.SeriesTitle, it.Season, it.Episode))
		}
	}
	return res, nil
}

func collectAlignCandidateTitles(target StateAlignItem) []string {
	seen := make(map[string]struct{}, 1+len(target.AltTitles))
	var titles []string
	add := func(raw string) {
		t := strings.TrimSpace(raw)
		if t == "" {
			return
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		titles = append(titles, t)
	}
	add(target.SeriesTitle)
	for _, alt := range target.AltTitles {
		add(alt)
	}
	return titles
}

func providerIDsMatch(itemIDs map[string]string, target StateAlignItem) bool {
	if len(itemIDs) == 0 {
		return false
	}
	check := func(want string, keys ...string) bool {
		w := strings.TrimSpace(want)
		if w == "" {
			return false
		}
		for _, k := range keys {
			for ik, iv := range itemIDs {
				if strings.EqualFold(strings.TrimSpace(ik), k) && strings.EqualFold(strings.TrimSpace(iv), w) {
					return true
				}
			}
		}
		return false
	}
	return check(target.TMDBID, "Tmdb", "tmdb") ||
		check(target.IMDBID, "Imdb", "imdb") ||
		check(target.BangumiID, "Bangumi", "bangumi", "bgm")
}

func (a *embyLikeAdapter) findEpisodeItemID(ctx context.Context, baseURL, userID string, target StateAlignItem) string {
	if target.Episode <= 0 {
		return ""
	}
	candidates := collectAlignCandidateTitles(target)
	hasProviderID := strings.TrimSpace(target.TMDBID) != "" || strings.TrimSpace(target.IMDBID) != "" || strings.TrimSpace(target.BangumiID) != ""
	if len(candidates) == 0 && !hasProviderID {
		return ""
	}
	wantSeason := target.Season
	if wantSeason <= 0 {
		wantSeason = 1
	}

	queryAndMatch := func(searchTerm string) string {
		q := url.Values{}
		q.Set("Recursive", "true")
		q.Set("IncludeItemTypes", "Episode")
		if searchTerm != "" {
			q.Set("SearchTerm", searchTerm)
		}
		q.Set("Fields", "SeriesName,ParentIndexNumber,IndexNumber,ProviderIds")
		q.Set("Limit", "50")
		endpoint := fmt.Sprintf("%s/Users/%s/Items?%s", baseURL, escapeURLPathSegment(userID), q.Encode())
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return ""
		}
		a.applyHeaders(req)
		resp, err := a.httpClient.Do(req)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return ""
		}
		var page struct {
			Items []struct {
				ID                string            `json:"Id"`
				SeriesName        string            `json:"SeriesName"`
				ParentIndexNumber int               `json:"ParentIndexNumber"`
				IndexNumber       int               `json:"IndexNumber"`
				ProviderIds       map[string]string `json:"ProviderIds"`
			} `json:"Items"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&page); err != nil {
			return ""
		}
		if hasProviderID {
			for _, it := range page.Items {
				s := it.ParentIndexNumber
				if s <= 0 {
					s = 1
				}
				if s == wantSeason && it.IndexNumber == target.Episode && providerIDsMatch(it.ProviderIds, target) {
					return it.ID
				}
			}
		}
		for _, it := range page.Items {
			s := it.ParentIndexNumber
			if s <= 0 {
				s = 1
			}
			if s != wantSeason || it.IndexNumber != target.Episode {
				continue
			}
			seriesName := strings.TrimSpace(it.SeriesName)
			for _, wantTitle := range candidates {
				if strings.EqualFold(seriesName, wantTitle) {
					return it.ID
				}
			}
		}
		return ""
	}

	for _, term := range candidates {
		if id := queryAndMatch(term); id != "" {
			return id
		}
	}
	if hasProviderID {
		if id := queryAndMatch(""); id != "" {
			return id
		}
	}
	_ = strconv.Itoa(target.Episode)
	return ""
}

// RefreshLibrary 向 Emby / Jellyfin 触发一次全库扫描刷新（POST /Library/Refresh）。
func (a *embyLikeAdapter) RefreshLibrary(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.URL), "/")
	if baseURL == "" || strings.TrimSpace(a.cfg.Token) == "" {
		return fmt.Errorf("%s 未配置完整的服务地址或 API Token", a.Name())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/Library/Refresh", nil)
	if err != nil {
		return fmt.Errorf("构造 %s 刷新请求失败: %w", a.Name(), err)
	}
	a.applyHeaders(req)
	client := a.httpClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求 %s 刷新媒体库失败: %s", a.Name(), sanitizeError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s 刷新媒体库返回异常状态码: HTTP %d", a.Name(), resp.StatusCode)
	}
	return nil
}

// TriggerLibraryRefresh 复用现有媒体服务器配置，仅在 Emby/Jellyfin 配置完整时触发刷新。
// 返回 (triggered, err)：若当前适配器未配置或非 Emby/Jellyfin，返回 (false, nil)。
func TriggerLibraryRefresh(ctx context.Context, cfg Config, httpClient *http.Client) (bool, error) {
	adapterType, ok := ParseAdapterType(string(cfg.Adapter))
	if !ok || (adapterType != AdapterEmby && adapterType != AdapterJellyfin) {
		return false, nil
	}
	if strings.TrimSpace(cfg.URL) == "" || strings.TrimSpace(cfg.Token) == "" {
		return false, nil
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	adapter := &embyLikeAdapter{
		kind:       adapterType,
		cfg:        cfg,
		httpClient: httpClient,
	}
	if err := adapter.RefreshLibrary(ctx); err != nil {
		return false, err
	}
	return true, nil
}
