package mediasync

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	reSeasonEpisode = regexp.MustCompile(`(?i)S(\d{1,2})[\s._-]*E(\d{1,4})`)
	reEpisodeOnly   = regexp.MustCompile(`(?i)(?:EP|E|\x{7b2c})\s*(\d{1,4})(?:\s*\x{96c6})?`)
)

// FnMediaAdapter 飞牛影视（fnmedia）适配器
// 开源通用设计：优先走可配置服务地址 + 凭据/Token 的标准 HTTP API，可选支持只读 SQLite 路径兜底。
type FnMediaAdapter struct {
	cfg        Config
	httpClient *http.Client

	mu          sync.Mutex
	cachedToken string
}

// NewFnMediaAdapter 创建飞牛影视适配器实例
func NewFnMediaAdapter(cfg Config, httpClient *http.Client) *FnMediaAdapter {
	return &FnMediaAdapter{
		cfg:         cfg,
		httpClient:  httpClient,
		cachedToken: strings.TrimSpace(cfg.Token),
	}
}

func (a *FnMediaAdapter) Type() AdapterType { return AdapterFnMedia }
func (a *FnMediaAdapter) Name() string      { return "飞牛影视 (fnmedia)" }

func (a *FnMediaAdapter) threshold() float64 {
	if a.cfg.WatchedThreshold >= 1 && a.cfg.WatchedThreshold <= 100 {
		return a.cfg.WatchedThreshold
	}
	return DefaultWatchedThreshold
}

// TestConnection 测试飞牛影视连通性（优先 HTTP API，失败且配置了 SQLite 路径时回退验证只读库）
func (a *FnMediaAdapter) TestConnection(ctx context.Context) ConnectionTestResult {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.URL), "/")
	sqlitePath := strings.TrimSpace(a.cfg.SQLitePath)

	if baseURL == "" && sqlitePath == "" {
		return ConnectionTestResult{
			Adapter: AdapterFnMedia,
			OK:      false,
			Mode:    "api",
			Message: "请配置飞牛影视服务地址（HTTP API）或只读 SQLite 兜底路径",
			Error:   "未配置服务地址或数据库路径",
		}
	}

	var apiErr error
	if baseURL != "" {
		res, err := a.testAPIConnection(ctx, baseURL)
		if err == nil && res.OK {
			return res
		}
		if err != nil {
			apiErr = err
		} else if res.Error != "" {
			apiErr = fmt.Errorf("%s", res.Error)
		}
		if sqlitePath == "" {
			if res.Adapter == "" {
				res.Adapter = AdapterFnMedia
				res.Mode = "api"
			}
			if res.Error == "" && apiErr != nil {
				res.Error = sanitizeError(apiErr)
			}
			if res.Message == "" {
				res.Message = "飞牛影视 HTTP API 连接失败"
			}
			return res
		}
	}

	// 只读 SQLite 兜底探测
	start := time.Now()
	count, err := a.probeReadOnlySQLite(ctx, sqlitePath)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		msg := "飞牛影视只读 SQLite 探测失败"
		if apiErr != nil {
			msg = fmt.Sprintf("HTTP API 不可用 (%s)，且只读 SQLite 兜底失败", sanitizeError(apiErr))
		}
		return ConnectionTestResult{
			Adapter:   AdapterFnMedia,
			OK:        false,
			Mode:      "sqlite",
			LatencyMS: latency,
			Message:   msg,
			Error:     sanitizeError(err),
		}
	}
	msg := fmt.Sprintf("已通过只读 SQLite 兜底连接，检测到 %d 条已看记录", count)
	if apiErr != nil {
		msg = fmt.Sprintf("HTTP API 不可用 (%s)，已自动回退只读 SQLite（检测到 %d 条已看记录）", sanitizeError(apiErr), count)
	}
	return ConnectionTestResult{
		Adapter:    AdapterFnMedia,
		OK:         true,
		Mode:       "sqlite",
		ServerName: "fnmedia (Read-Only SQLite)",
		LatencyMS:  latency,
		Message:    msg,
	}
}

func (a *FnMediaAdapter) ensureToken(ctx context.Context, baseURL string) (string, error) {
	a.mu.Lock()
	tok := a.cachedToken
	a.mu.Unlock()
	if tok != "" {
		return tok, nil
	}
	if strings.TrimSpace(a.cfg.Username) == "" || strings.TrimSpace(a.cfg.Password) == "" {
		return "", nil
	}

	payload, _ := json.Marshal(map[string]string{
		"username": strings.TrimSpace(a.cfg.Username),
		"password": a.cfg.Password,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v/api/v1/login", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Ani-Go/1.0")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", fmt.Errorf("飞牛影视登录认证失败 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("飞牛影视登录返回异常状态码: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Code        int    `json:"code"`
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		Message     string `json:"msg"`
		Data        struct {
			Token       string `json:"token"`
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("解析飞牛影视登录响应失败: %w", err)
	}
	tok = firstNonEmpty(body.Data.Token, body.Data.AccessToken, body.Token, body.AccessToken)
	if tok == "" {
		return "", fmt.Errorf("飞牛影视登录未返回有效令牌")
	}
	a.mu.Lock()
	a.cachedToken = tok
	a.mu.Unlock()
	return tok, nil
}

func (a *FnMediaAdapter) applyAuth(req *http.Request, token string) {
	req.Header.Set("User-Agent", "Ani-Go/1.0")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Token", token)
	}
}

func (a *FnMediaAdapter) testAPIConnection(ctx context.Context, baseURL string) (ConnectionTestResult, error) {
	start := time.Now()
	token, err := a.ensureToken(ctx, baseURL)
	if err != nil {
		return ConnectionTestResult{
			Adapter:   AdapterFnMedia,
			OK:        false,
			Mode:      "api",
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   "飞牛影视认证失败",
			Error:     sanitizeError(err),
		}, err
	}

	probePaths := []string{"/v/api/v1/sys/info", "/v/api/v1/server/info", "/v/api/v1/user/info"}
	var lastErr error
	for _, path := range probePaths {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
		if err != nil {
			lastErr = err
			continue
		}
		a.applyAuth(req, token)
		resp, err := a.httpClient.Do(req)
		if err != nil {
			lastErr = err
			break
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			err := fmt.Errorf("飞牛影视认证失败 (HTTP %d)", resp.StatusCode)
			return ConnectionTestResult{
				Adapter:   AdapterFnMedia,
				OK:        false,
				Mode:      "api",
				LatencyMS: time.Since(start).Milliseconds(),
				Message:   "飞牛影视 Token 或凭据无效",
				Error:     err.Error(),
			}, err
		}
		if resp.StatusCode == http.StatusNotFound {
			lastErr = fmt.Errorf("HTTP 404 (%s)", path)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}

		name, ver := extractFnServerInfo(raw)
		return ConnectionTestResult{
			Adapter:    AdapterFnMedia,
			OK:         true,
			Mode:       "api",
			ServerName: firstNonEmpty(name, "fnmedia"),
			Version:    ver,
			LatencyMS:  time.Since(start).Milliseconds(),
			Message:    "飞牛影视 HTTP API 连接成功",
		}, nil
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("无可用探测接口")
	}
	return ConnectionTestResult{
		Adapter:   AdapterFnMedia,
		OK:        false,
		Mode:      "api",
		LatencyMS: time.Since(start).Milliseconds(),
		Message:   "飞牛影视 HTTP API 不可达",
		Error:     sanitizeError(lastErr),
	}, lastErr
}

func extractFnServerInfo(raw []byte) (name, version string) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return "", ""
	}
	data := root
	if nested, ok := root["data"].(map[string]any); ok {
		data = nested
	}
	name = firstNonEmpty(
		asString(data["server_name"]),
		asString(data["name"]),
		asString(data["app_name"]),
		asString(data["hostname"]),
		asString(root["server_name"]),
	)
	version = firstNonEmpty(
		asString(data["version"]),
		asString(data["app_version"]),
		asString(root["version"]),
	)
	return name, version
}

// FetchWatchedEpisodes 获取飞牛影视已观看剧集列表（优先 HTTP API，失败时按配置自动回退只读 SQLite）
func (a *FnMediaAdapter) FetchWatchedEpisodes(ctx context.Context) ([]WatchedEpisode, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.URL), "/")
	sqlitePath := strings.TrimSpace(a.cfg.SQLitePath)

	if baseURL == "" && sqlitePath == "" {
		return nil, fmt.Errorf("飞牛影视未配置服务地址或只读 SQLite 路径")
	}

	var apiErr error
	if baseURL != "" {
		eps, err := a.fetchWatchedViaAPI(ctx, baseURL)
		if err == nil {
			return eps, nil
		}
		apiErr = err
		if sqlitePath == "" {
			return nil, fmt.Errorf("飞牛影视 HTTP API 拉取观看记录失败: %w", err)
		}
		log.Printf("⚠️ [mediasync/fnmedia] HTTP API 拉取失败 (%v)，回退只读 SQLite 兜底: %s", sanitizeError(err), sqlitePath)
	}

	eps, err := a.fetchWatchedViaSQLite(ctx, sqlitePath)
	if err != nil {
		if apiErr != nil {
			return nil, fmt.Errorf("飞牛影视 HTTP API (%v) 与只读 SQLite 兜底 (%v) 均失败", sanitizeError(apiErr), err)
		}
		return nil, err
	}
	return eps, nil
}

func (a *FnMediaAdapter) fetchWatchedViaAPI(ctx context.Context, baseURL string) ([]WatchedEpisode, error) {
	token, err := a.ensureToken(ctx, baseURL)
	if err != nil {
		return nil, err
	}

	endpoints := []string{
		"/v/api/v1/play/list?page=1&page_size=200",
		"/v/api/v1/user/played?limit=200",
		"/v/api/v1/watch/history?limit=200",
	}
	var lastErr error
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+ep, nil)
		if err != nil {
			lastErr = err
			continue
		}
		a.applyAuth(req, token)
		resp, err := a.httpClient.Do(req)
		if err != nil {
			lastErr = err
			break
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("认证失败 (HTTP %d)", resp.StatusCode)
		}
		if resp.StatusCode == http.StatusNotFound {
			lastErr = fmt.Errorf("HTTP 404 (%s)", ep)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		items, err := parseFnMediaPlayListJSON(raw, a.threshold())
		if err != nil {
			lastErr = err
			continue
		}
		return items, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("未找到兼容的观看历史接口")
	}
	return nil, lastErr
}

func parseFnMediaPlayListJSON(raw []byte, threshold float64) ([]WatchedEpisode, error) {
	// 支持三种开源/社区常见响应壳：{code, data: {list: []}}, {data: []}, [...]
	var list []map[string]any
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []WatchedEpisode{}, nil
	}
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("解析飞牛播放列表数组失败: %w", err)
		}
	} else {
		var envelope map[string]any
		if err := json.Unmarshal(trimmed, &envelope); err != nil {
			return nil, fmt.Errorf("解析飞牛播放列表响应失败: %w", err)
		}
		if code, ok := asFloat(envelope["code"]); ok && int(code) != 0 && int(code) != 200 {
			return nil, fmt.Errorf("飞牛接口返回业务错误 code=%d msg=%s", int(code), asString(envelope["msg"]))
		}
		list = extractItemSlice(envelope)
	}

	out := make([]WatchedEpisode, 0, len(list))
	for _, row := range list {
		item, ok := normalizeFnMediaRecord(row, threshold, "fnmedia_api")
		if ok {
			out = append(out, item)
		}
	}
	return out, nil
}

func extractItemSlice(envelope map[string]any) []map[string]any {
	candidates := []any{envelope["list"], envelope["items"], envelope["records"]}
	if data, ok := envelope["data"]; ok {
		candidates = append([]any{data}, candidates...)
		if dm, ok := data.(map[string]any); ok {
			candidates = append([]any{dm["list"], dm["items"], dm["records"], dm["data"]}, candidates...)
		}
	}
	for _, cand := range candidates {
		arr, ok := cand.([]any)
		if !ok {
			continue
		}
		out := make([]map[string]any, 0, len(arr))
		for _, elem := range arr {
			if m, ok := elem.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

func normalizeFnMediaRecord(row map[string]any, threshold float64, source string) (WatchedEpisode, bool) {
	seriesTitle := firstNonEmpty(
		asString(row["series_title"]),
		asString(row["tv_title"]),
		asString(row["parent_title"]),
		asString(row["show_title"]),
		asString(row["series_name"]),
		asString(row["title"]),
		asString(row["name"]),
	)
	originalTitle := firstNonEmpty(
		asString(row["original_title"]),
		asString(row["origin_title"]),
	)
	filePath := firstNonEmpty(
		asString(row["file_path"]),
		asString(row["path"]),
		asString(row["media_path"]),
	)
	season := int(firstPositiveFloat(row["season"], row["season_number"], row["parent_index_number"]))
	episode := int(firstPositiveFloat(row["episode"], row["episode_number"], row["index_number"], row["ep"]))
	if episode <= 0 {
		s, e := parseSeasonEpisodeFromText(firstNonEmpty(filePath, asString(row["episode_title"]), asString(row["title"]), asString(row["name"])))
		if season <= 0 && s > 0 {
			season = s
		}
		if e > 0 {
			episode = e
		}
	}
	if season <= 0 {
		season = 1
	}
	if episode <= 0 {
		return WatchedEpisode{}, false
	}

	// 计算观看完成状态
	watched := asBool(row["watched"]) || asBool(row["is_watched"]) || asBool(row["played"]) || asBool(row["is_played"])
	progressPct, hasPct := asFloat(row["progress_pct"])
	if !hasPct {
		if p, ok := asFloat(row["progress"]); ok {
			if p > 0 && p <= 1 {
				progressPct = p * 100
			} else {
				progressPct = p
			}
			hasPct = true
		}
	}
	if !hasPct {
		pos := firstPositiveFloat(row["ts"], row["position"], row["played_seconds"], row["watch_time"])
		dur := firstPositiveFloat(row["duration"], row["total_duration"], row["runtime"])
		if pos > 0 && dur > 0 {
			progressPct = (pos / dur) * 100
			hasPct = true
		}
	}
	if progressPct > 100 {
		progressPct = 100
	}
	if !watched && progressPct >= threshold {
		watched = true
	}
	if !watched {
		return WatchedEpisode{}, false
	}

	year := int(firstPositiveFloat(row["year"], row["production_year"]))
	watchedAt := parseFlexibleTime(firstNonEmpty(
		asString(row["watched_at"]),
		asString(row["last_played_at"]),
		asString(row["updated_at"]),
		asString(row["update_time"]),
	))
	if watchedAt == nil {
		if ts := firstPositiveFloat(row["watched_at"], row["updated_at"], row["update_time"], row["last_play_time"]); ts > 0 {
			sec := int64(ts)
			if sec > 1e12 {
				sec = sec / 1000
			}
			t := time.Unix(sec, 0).UTC()
			watchedAt = &t
		}
	}

	return WatchedEpisode{
		SeriesTitle:   strings.TrimSpace(seriesTitle),
		OriginalTitle: strings.TrimSpace(originalTitle),
		Year:          year,
		Season:        season,
		Episode:       episode,
		Watched:       true,
		ProgressPct:   progressPct,
		WatchedAt:     watchedAt,
		TMDBID:        firstNonEmpty(asString(row["tmdb_id"]), asString(row["tmdb"])),
		IMDBID:        firstNonEmpty(asString(row["imdb_id"]), asString(row["imdb"])),
		BangumiID:     firstNonEmpty(asString(row["bangumi_id"]), asString(row["bgm_id"])),
		FilePath:      filePath,
		ExternalID:    firstNonEmpty(asString(row["item_guid"]), asString(row["guid"]), asString(row["id"])),
		Source:        source,
	}, true
}

// AlignWatchedState 将 Bangumi 已看进度反向对齐到飞牛影视（仅 HTTP API 模式支持；只读 SQLite 模式下安全跳过）
func (a *FnMediaAdapter) AlignWatchedState(ctx context.Context, items []StateAlignItem) (StateAlignResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.URL), "/")
	if baseURL == "" {
		return StateAlignResult{
			Applied:   0,
			Skipped:   len(items),
			Supported: false,
			Warnings:  []string{"飞牛影视当前运行在只读 SQLite 兜底模式，已跳过反向写入"},
		}, nil
	}
	if len(items) == 0 {
		return StateAlignResult{Supported: true}, nil
	}

	token, err := a.ensureToken(ctx, baseURL)
	if err != nil {
		return StateAlignResult{
			Skipped:   len(items),
			Supported: false,
			Warnings:  []string{"飞牛影视反向对齐认证失败: " + sanitizeError(err)},
		}, nil
	}

	res := StateAlignResult{Supported: true}
	for idx, it := range items {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		payload, _ := json.Marshal(map[string]any{
			"item_guid":    it.ExternalID,
			"series_title": it.SeriesTitle,
			"season":       it.Season,
			"episode":      it.Episode,
			"watched":      it.Watched,
			"tmdb_id":      it.TMDBID,
			"bangumi_id":   it.BangumiID,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v/api/v1/play/record", bytes.NewReader(payload))
		if err != nil {
			res.Skipped++
			continue
		}
		a.applyAuth(req, token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := a.httpClient.Do(req)
		if err != nil {
			res.Skipped++
			res.Warnings = append(res.Warnings, "飞牛影视反向同步请求失败: "+sanitizeError(err))
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
			res.Supported = false
			res.Skipped += len(items) - res.Applied
			res.Warnings = append(res.Warnings, fmt.Sprintf("当前飞牛影视服务端不支持播放状态回写接口 (HTTP %d)，已跳过反向写入", resp.StatusCode))
			break
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			res.Applied++
			res.AppliedIndices = append(res.AppliedIndices, idx)
		} else {
			res.Skipped++
			res.Warnings = append(res.Warnings, fmt.Sprintf("飞牛影视反向写入返回 HTTP %d (%s S%02dE%02d)", resp.StatusCode, it.SeriesTitle, it.Season, it.Episode))
		}
	}
	return res, nil
}

// ============================================================
// 只读 SQLite 兜底查询实现（严禁任何写操作）
// ============================================================

func buildReadOnlySQLiteDSN(path string) string {
	clean := filepath.ToSlash(filepath.Clean(path))
	// 遵循 SQLite URI 规范进行最小化转义，避免问号或井号截断只读参数
	escaped := strings.ReplaceAll(clean, "?", "%3F")
	escaped = strings.ReplaceAll(escaped, "#", "%23")
	return "file:" + escaped + "?mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(3000)"
}

func openReadOnlySQLite(path string) (*sql.DB, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return nil, fmt.Errorf("未配置只读 SQLite 路径")
	}
	info, err := os.Stat(clean)
	if err != nil {
		return nil, fmt.Errorf("无法访问 SQLite 文件: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("SQLite 路径不能是目录")
	}

	gdb, err := gorm.Open(sqlite.Open(buildReadOnlySQLiteDSN(clean)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("只读打开 SQLite 失败: %w", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	if _, err := sqlDB.Exec("PRAGMA query_only = ON"); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("启用 SQLite 只读保护失败: %w", err)
	}
	return sqlDB, nil
}

func (a *FnMediaAdapter) probeReadOnlySQLite(ctx context.Context, path string) (int, error) {
	eps, err := a.fetchWatchedViaSQLite(ctx, path)
	if err != nil {
		return 0, err
	}
	return len(eps), nil
}

func (a *FnMediaAdapter) fetchWatchedViaSQLite(ctx context.Context, path string) ([]WatchedEpisode, error) {
	db, err := openReadOnlySQLite(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	tables, err := listSQLiteTables(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("读取 SQLite 表结构失败: %w", err)
	}
	if len(tables) == 0 {
		return nil, fmt.Errorf("SQLite 数据库为空，未找到播放记录表")
	}

	// 优先尝试标准化关联表结构（如 item_user_play + item / media_item / video）
	if eps, matched, err := a.queryJoinedFnMediaTables(ctx, db, tables); matched {
		return eps, err
	}

	// 其次尝试扁平观看记录表（watched_episodes / play_history / watch_history / item_user_play 等）
	if eps, matched, err := a.queryFlatFnMediaTable(ctx, db, tables); matched {
		return eps, err
	}

	return nil, fmt.Errorf("未在只读 SQLite 中识别到兼容的飞牛影视观看记录表")
}

func listSQLiteTables(ctx context.Context, db *sql.DB) (map[string]map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil && strings.TrimSpace(name) != "" {
			names = append(names, name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	out := make(map[string]map[string]bool, len(names))
	for _, name := range names {
		cols, err := listTableColumns(ctx, db, name)
		if err == nil && len(cols) > 0 {
			out[name] = cols
		}
	}
	return out, nil
}

func listTableColumns(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	quoted := quoteSQLiteIdent(table)
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+quoted+")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err == nil {
			cols[strings.ToLower(strings.TrimSpace(name))] = true
		}
	}
	return cols, rows.Err()
}

func quoteSQLiteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func findTable(tables map[string]map[string]bool, candidates ...string) (string, map[string]bool, bool) {
	for _, cand := range candidates {
		for name, cols := range tables {
			if strings.EqualFold(name, cand) {
				return name, cols, true
			}
		}
	}
	return "", nil, false
}

func pickColumn(cols map[string]bool, candidates ...string) string {
	for _, c := range candidates {
		if cols[strings.ToLower(c)] {
			return c
		}
	}
	return ""
}

func (a *FnMediaAdapter) queryJoinedFnMediaTables(ctx context.Context, db *sql.DB, tables map[string]map[string]bool) ([]WatchedEpisode, bool, error) {
	playTable, playCols, okPlay := findTable(tables, "item_user_play", "play_history", "watch_history", "user_play_record", "play_records")
	itemTable, itemCols, okItem := findTable(tables, "item", "media_item", "video", "episodes", "episode")
	if !okPlay || !okItem || strings.EqualFold(playTable, itemTable) {
		return nil, false, nil
	}

	playKey := pickColumn(playCols, "item_guid", "media_guid", "item_id", "video_id", "episode_id")
	itemKey := pickColumn(itemCols, "guid", "item_guid", "id")
	if playKey == "" || itemKey == "" {
		return nil, false, nil
	}

	parentKey := pickColumn(itemCols, "parent_guid", "series_guid", "parent_id", "series_id", "tv_id")
	seriesTable, seriesCols, okSeries := findTable(tables, "series", "tv_show", "tv_series")

	selectExpr := func(alias string, cols map[string]bool, cands ...string) string {
		if c := pickColumn(cols, cands...); c != "" {
			return alias + "." + quoteSQLiteIdent(c)
		}
		return "''"
	}
	selectNumExpr := func(alias string, cols map[string]bool, cands ...string) string {
		if c := pickColumn(cols, cands...); c != "" {
			return "COALESCE(" + alias + "." + quoteSQLiteIdent(c) + ", 0)"
		}
		return "0"
	}

	joinClause := fmt.Sprintf("FROM %s p INNER JOIN %s i ON p.%s = i.%s",
		quoteSQLiteIdent(playTable), quoteSQLiteIdent(itemTable), quoteSQLiteIdent(playKey), quoteSQLiteIdent(itemKey))

	seriesTitleExpr := selectExpr("i", itemCols, "series_title", "tv_title", "parent_title", "show_title", "title", "name")
	seriesOriginalExpr := selectExpr("i", itemCols, "original_title", "origin_title")
	if parentKey != "" {
		if okSeries {
			sk := pickColumn(seriesCols, "guid", "id")
			if sk != "" {
				joinClause += fmt.Sprintf(" LEFT JOIN %s s ON i.%s = s.%s",
					quoteSQLiteIdent(seriesTable), quoteSQLiteIdent(parentKey), quoteSQLiteIdent(sk))
				if st := pickColumn(seriesCols, "title", "name", "series_title"); st != "" {
					seriesTitleExpr = fmt.Sprintf("COALESCE(NULLIF(s.%s, ''), %s)", quoteSQLiteIdent(st), seriesTitleExpr)
				}
				if so := pickColumn(seriesCols, "original_title", "origin_title"); so != "" {
					seriesOriginalExpr = fmt.Sprintf("COALESCE(NULLIF(s.%s, ''), %s)", quoteSQLiteIdent(so), seriesOriginalExpr)
				}
			}
		} else {
			joinClause += fmt.Sprintf(" LEFT JOIN %s s ON i.%s = s.%s",
				quoteSQLiteIdent(itemTable), quoteSQLiteIdent(parentKey), quoteSQLiteIdent(itemKey))
			if st := pickColumn(itemCols, "title", "name"); st != "" {
				seriesTitleExpr = fmt.Sprintf("COALESCE(NULLIF(s.%s, ''), %s)", quoteSQLiteIdent(st), seriesTitleExpr)
			}
		}
	}

	query := fmt.Sprintf(`SELECT
		%s AS series_title,
		%s AS original_title,
		%s AS item_title,
		%s AS season,
		%s AS episode,
		%s AS watched,
		%s AS progress,
		%s AS ts,
		%s AS duration,
		%s AS year,
		%s AS tmdb_id,
		%s AS imdb_id,
		%s AS bangumi_id,
		%s AS file_path,
		%s AS watched_at,
		%s AS ext_id
	%s`,
		seriesTitleExpr,
		seriesOriginalExpr,
		selectExpr("i", itemCols, "title", "name", "episode_title"),
		selectNumExpr("i", itemCols, "season_number", "season", "parent_index_number"),
		selectNumExpr("i", itemCols, "episode_number", "episode", "index_number", "ep"),
		selectNumExpr("p", playCols, "watched", "is_watched", "played", "is_played"),
		selectNumExpr("p", playCols, "progress_pct", "progress"),
		selectNumExpr("p", playCols, "ts", "position", "played_seconds", "watch_time"),
		coalesceNumExpr(selectNumExpr("p", playCols, "duration", "total_duration"), selectNumExpr("i", itemCols, "duration", "runtime")),
		selectNumExpr("i", itemCols, "year", "production_year"),
		selectExpr("i", itemCols, "tmdb_id", "tmdb"),
		selectExpr("i", itemCols, "imdb_id", "imdb"),
		selectExpr("i", itemCols, "bangumi_id", "bgm_id"),
		selectExpr("i", itemCols, "file_path", "path", "media_path"),
		selectExpr("p", playCols, "watched_at", "last_played_at", "updated_at", "update_time"),
		selectExpr("i", itemCols, "guid", "item_guid", "id"),
		joinClause,
	)

	eps, err := a.scanSQLiteWatchedRows(ctx, db, query)
	return eps, true, err
}

func coalesceNumExpr(a, b string) string {
	if a == "0" {
		return b
	}
	if b == "0" {
		return a
	}
	return fmt.Sprintf("CASE WHEN %s > 0 THEN %s ELSE %s END", a, a, b)
}

func (a *FnMediaAdapter) queryFlatFnMediaTable(ctx context.Context, db *sql.DB, tables map[string]map[string]bool) ([]WatchedEpisode, bool, error) {
	candidates := []string{"watched_episodes", "play_history", "watch_history", "item_user_play", "play_records", "media_progress"}
	var table string
	var cols map[string]bool
	var found bool
	if t, c, ok := findTable(tables, candidates...); ok {
		table, cols, found = t, c, true
	} else {
		// 扫描包含剧集/播放进度列的任意表
		for name, c := range tables {
			hasWatch := pickColumn(c, "watched", "is_watched", "played", "progress", "progress_pct", "ts", "position") != ""
			hasTitle := pickColumn(c, "series_title", "tv_title", "title", "name", "file_path", "path") != ""
			if hasWatch && hasTitle {
				table, cols, found = name, c, true
				break
			}
		}
	}
	if !found {
		return nil, false, nil
	}

	sel := func(cands ...string) string {
		if c := pickColumn(cols, cands...); c != "" {
			return quoteSQLiteIdent(c)
		}
		return "''"
	}
	selNum := func(cands ...string) string {
		if c := pickColumn(cols, cands...); c != "" {
			return "COALESCE(" + quoteSQLiteIdent(c) + ", 0)"
		}
		return "0"
	}

	query := fmt.Sprintf(`SELECT
		%s AS series_title,
		%s AS original_title,
		%s AS item_title,
		%s AS season,
		%s AS episode,
		%s AS watched,
		%s AS progress,
		%s AS ts,
		%s AS duration,
		%s AS year,
		%s AS tmdb_id,
		%s AS imdb_id,
		%s AS bangumi_id,
		%s AS file_path,
		%s AS watched_at,
		%s AS ext_id
	FROM %s`,
		sel("series_title", "tv_title", "parent_title", "show_title", "title", "name"),
		sel("original_title", "origin_title"),
		sel("episode_title", "title", "name"),
		selNum("season", "season_number", "parent_index_number"),
		selNum("episode", "episode_number", "index_number", "ep"),
		selNum("watched", "is_watched", "played", "is_played"),
		selNum("progress_pct", "progress"),
		selNum("ts", "position", "played_seconds", "watch_time"),
		selNum("duration", "total_duration", "runtime"),
		selNum("year", "production_year"),
		sel("tmdb_id", "tmdb"),
		sel("imdb_id", "imdb"),
		sel("bangumi_id", "bgm_id"),
		sel("file_path", "path", "media_path"),
		sel("watched_at", "last_played_at", "updated_at", "update_time"),
		sel("item_guid", "guid", "id"),
		quoteSQLiteIdent(table),
	)

	eps, err := a.scanSQLiteWatchedRows(ctx, db, query)
	return eps, true, err
}

func (a *FnMediaAdapter) scanSQLiteWatchedRows(ctx context.Context, db *sql.DB, query string) ([]WatchedEpisode, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("查询只读 SQLite 观看记录失败: %w", err)
	}
	defer rows.Close()

	threshold := a.threshold()
	var results []WatchedEpisode
	for rows.Next() {
		var (
			seriesTitle, origTitle, itemTitle sql.NullString
			season, episode, watchedFlag      sql.NullFloat64
			progress, ts, duration, year      sql.NullFloat64
			tmdbID, imdbID, bgmID, filePath   sql.NullString
			watchedAtRaw, extID               sql.NullString
		)
		if err := rows.Scan(
			&seriesTitle, &origTitle, &itemTitle,
			&season, &episode, &watchedFlag,
			&progress, &ts, &duration, &year,
			&tmdbID, &imdbID, &bgmID, &filePath,
			&watchedAtRaw, &extID,
		); err != nil {
			return nil, fmt.Errorf("扫描只读 SQLite 行失败: %w", err)
		}

		row := map[string]any{
			"series_title":   seriesTitle.String,
			"original_title": origTitle.String,
			"episode_title":  itemTitle.String,
			"season":         season.Float64,
			"episode":        episode.Float64,
			"watched":        watchedFlag.Float64 >= 1,
			"ts":             ts.Float64,
			"duration":       duration.Float64,
			"year":           year.Float64,
			"tmdb_id":        tmdbID.String,
			"imdb_id":        imdbID.String,
			"bangumi_id":     bgmID.String,
			"file_path":      filePath.String,
			"watched_at":     watchedAtRaw.String,
			"item_guid":      extID.String,
		}
		if progress.Float64 > 0 {
			row["progress"] = progress.Float64
		}
		if item, ok := normalizeFnMediaRecord(row, threshold, "fnmedia_sqlite"); ok {
			results = append(results, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// ============================================================
// 通用解析辅助函数
// ============================================================

func parseSeasonEpisodeFromText(text string) (int, int) {
	if m := reSeasonEpisode.FindStringSubmatch(text); len(m) == 3 {
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		return s, e
	}
	if m := reEpisodeOnly.FindStringSubmatch(text); len(m) == 2 {
		e, _ := strconv.Atoi(m[1])
		return 1, e
	}
	return 0, 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func asString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func firstPositiveFloat(vals ...any) float64 {
	for _, v := range vals {
		if f, ok := asFloat(v); ok && f > 0 {
			return f
		}
	}
	return 0
}

func asBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x >= 1
	case int:
		return x >= 1
	case int64:
		return x >= 1
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "1" || s == "yes"
	default:
		return false
	}
}

func parseFlexibleTime(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n > 1e12 {
			n = n / 1000
		}
		t := time.Unix(n, 0).UTC()
		return &t
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

// escapeURLPathSegment 安全编码路径片段
func escapeURLPathSegment(s string) string {
	return url.PathEscape(strings.TrimSpace(s))
}
