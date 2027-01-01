package mediasync

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

// AdapterType 表示外部媒体服务器适配器类型，支持热切换
type AdapterType string

const (
	AdapterDisabled AdapterType = "disabled"
	AdapterFnMedia  AdapterType = "fnmedia"
	AdapterEmby     AdapterType = "emby"
	AdapterJellyfin AdapterType = "jellyfin"
)

// ParseAdapterType 解析并规范化媒体服务器适配器枚举
func ParseAdapterType(raw string) (AdapterType, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "disabled", "none", "off":
		return AdapterDisabled, true
	case "fnmedia", "fnos", "fntv":
		return AdapterFnMedia, true
	case "emby":
		return AdapterEmby, true
	case "jellyfin":
		return AdapterJellyfin, true
	default:
		return "", false
	}
}

// WatchedEpisode 表示媒体服务器或 Bangumi 侧单集观看进度记录
type WatchedEpisode struct {
	SeriesTitle   string     `json:"series_title"`
	OriginalTitle string     `json:"original_title,omitempty"`
	Year          int        `json:"year,omitempty"`
	Season        int        `json:"season"`
	Episode       int        `json:"episode"`
	Watched       bool       `json:"watched"`
	ProgressPct   float64    `json:"progress_pct,omitempty"`
	WatchedAt     *time.Time `json:"watched_at,omitempty"`
	TMDBID        string     `json:"tmdb_id,omitempty"`
	IMDBID        string     `json:"imdb_id,omitempty"`
	BangumiID     string     `json:"bangumi_id,omitempty"`
	FilePath      string     `json:"file_path,omitempty"`
	ExternalID    string     `json:"external_id,omitempty"`
	Source        string     `json:"source"`
}

// ConnectionTestResult 表示媒体服务器连通性测试结果
type ConnectionTestResult struct {
	Adapter    AdapterType `json:"adapter"`
	OK         bool        `json:"ok"`
	Mode       string      `json:"mode,omitempty"` // api | sqlite | disabled
	ServerName string      `json:"server_name,omitempty"`
	Version    string      `json:"version,omitempty"`
	LatencyMS  int64       `json:"latency_ms"`
	Message    string      `json:"message"`
	Error      string      `json:"error,omitempty"`
}

// StateAlignItem 表示需要向媒体服务器对齐/回写的单集观看状态
type StateAlignItem struct {
	SeriesTitle string   `json:"series_title"`
	AltTitles   []string `json:"alt_titles,omitempty"`
	Year        int      `json:"year,omitempty"`
	Season      int      `json:"season"`
	Episode     int      `json:"episode"`
	Watched     bool     `json:"watched"`
	TMDBID      string   `json:"tmdb_id,omitempty"`
	IMDBID      string   `json:"imdb_id,omitempty"`
	BangumiID   string   `json:"bangumi_id,omitempty"`
	ExternalID  string   `json:"external_id,omitempty"`
}

// StateAlignResult 表示双向对齐写回媒体服务器的结果摘要
type StateAlignResult struct {
	Applied        int      `json:"applied"`
	AppliedIndices []int    `json:"applied_indices,omitempty"`
	Skipped        int      `json:"skipped"`
	Supported      bool     `json:"supported"`
	Warnings       []string `json:"warnings,omitempty"`
}

// MediaServerAdapter 开源通用媒体服务器适配器标准接口
type MediaServerAdapter interface {
	Type() AdapterType
	Name() string
	TestConnection(ctx context.Context) ConnectionTestResult
	FetchWatchedEpisodes(ctx context.Context) ([]WatchedEpisode, error)
	AlignWatchedState(ctx context.Context, items []StateAlignItem) (StateAlignResult, error)
}

type disabledAdapter struct{}

func (disabledAdapter) Type() AdapterType { return AdapterDisabled }
func (disabledAdapter) Name() string      { return "Disabled" }
func (disabledAdapter) TestConnection(context.Context) ConnectionTestResult {
	return ConnectionTestResult{
		Adapter: AdapterDisabled,
		OK:      true,
		Mode:    "disabled",
		Message: "媒体服务器同步当前处于停用状态",
	}
}
func (disabledAdapter) FetchWatchedEpisodes(context.Context) ([]WatchedEpisode, error) {
	return []WatchedEpisode{}, nil
}
func (disabledAdapter) AlignWatchedState(_ context.Context, items []StateAlignItem) (StateAlignResult, error) {
	return StateAlignResult{
		Applied:   0,
		Skipped:   len(items),
		Supported: false,
	}, nil
}

// NewAdapter 根据当前热配置构造对应的媒体服务器适配器实例
func NewAdapter(cfg Config, httpClient *http.Client) (MediaServerAdapter, error) {
	if httpClient == nil {
		httpClient = httpx.New(20 * time.Second)
	}
	adapterType, ok := ParseAdapterType(string(cfg.Adapter))
	if !ok {
		return nil, fmt.Errorf("不支持的媒体服务器适配器: %q", cfg.Adapter)
	}
	switch adapterType {
	case AdapterDisabled:
		return disabledAdapter{}, nil
	case AdapterFnMedia:
		return NewFnMediaAdapter(cfg, httpClient), nil
	case AdapterEmby:
		return NewEmbyAdapter(cfg, httpClient), nil
	case AdapterJellyfin:
		return NewJellyfinAdapter(cfg, httpClient), nil
	default:
		return nil, fmt.Errorf("不支持的媒体服务器适配器: %q", cfg.Adapter)
	}
}
