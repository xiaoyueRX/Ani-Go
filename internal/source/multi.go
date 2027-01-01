package source

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

// MultiSource 聚合多个资源站，按优先级依次查询

type MultiSource struct {
	sources         []core.Source
	initSearchSlots sync.Once
	searchSlots     chan struct{}
	cacheMu         sync.Mutex
	cachedNyaa      *NyaaSource
	cachedNyaaKey   string
	cachedACGRIP    *ACGRIPSource
	cachedACGRIPKey string
	cachedTosho     *AnimeToshoSource
	cachedToshoKey  string
	errLogMu        sync.Mutex
	errLogLastAt    map[string]time.Time
	errLogFolded    map[string]uint64
}

func NewMultiSource(sources ...core.Source) *MultiSource {
	filtered := make([]core.Source, 0, len(sources))
	for _, s := range sources {
		if s != nil {
			filtered = append(filtered, s)
		}
	}
	ms := &MultiSource{sources: filtered}
	if len(filtered) > 0 {
		names := make([]string, len(filtered))
		for i, s := range filtered {
			names[i] = s.Name()
		}
		log.Printf("📡 MultiSource 已聚合 %d 个资源站: %v", len(filtered), names)
	}
	return ms
}

func (ms *MultiSource) getActiveSources() []core.Source {
	if database.DB == nil {
		return ms.sources
	}
	var defaults config.SourcesConfig
	var defaultNyaa *NyaaSource
	var defaultACGRIP *ACGRIPSource
	var defaultTosho *AnimeToshoSource
	active := make([]core.Source, 0, len(ms.sources))
	for _, src := range ms.sources {
		switch src := src.(type) {
		case *NyaaSource:
			defaults.Nyaa = config.SourceConfig{Enabled: true, Domain: src.domain}
			defaultNyaa = src
		case *ACGRIPSource:
			defaults.ACGRIP = config.SourceConfig{Enabled: true, Domain: src.domain}
			defaultACGRIP = src
		case *AnimeToshoSource:
			defaults.AnimeTosho = config.SourceConfig{Enabled: true, Domain: src.domain}
			defaultTosho = src
		default:
			active = append(active, src)
		}
	}

	var rows []database.Setting
	keys := []string{"NYAA_ENABLED", "NYAA_DOMAIN", "ACGRIP_ENABLED", "ACGRIP_DOMAIN", "ANIMETOSHO_ENABLED", "ANIMETOSHO_DOMAIN"}
	database.DB.Where("key IN ?", keys).Find(&rows)
	settings := make(map[string]string, len(rows))
	for _, row := range rows {
		settings[row.Key] = row.Value
	}
	defaults.ApplySettings(func(key string) (string, bool) {
		value, ok := settings[key]
		return value, ok
	})

	ms.cacheMu.Lock()
	defer ms.cacheMu.Unlock()

	if defaults.Nyaa.Enabled {
		domain := strings.TrimSpace(defaults.Nyaa.Domain)
		if ms.cachedNyaa == nil || ms.cachedNyaaKey != domain {
			if defaultNyaa != nil && strings.TrimSpace(defaultNyaa.domain) == domain {
				ms.cachedNyaa = defaultNyaa
			} else {
				ms.cachedNyaa = NewNyaaSource(domain)
			}
			ms.cachedNyaaKey = domain
		}
		active = append(active, ms.cachedNyaa)
	}
	if defaults.ACGRIP.Enabled {
		domain := strings.TrimSpace(defaults.ACGRIP.Domain)
		if ms.cachedACGRIP == nil || ms.cachedACGRIPKey != domain {
			if defaultACGRIP != nil && strings.TrimSpace(defaultACGRIP.domain) == domain {
				ms.cachedACGRIP = defaultACGRIP
			} else {
				ms.cachedACGRIP = NewACGRIPSource(domain)
			}
			ms.cachedACGRIPKey = domain
		}
		active = append(active, ms.cachedACGRIP)
	}
	if defaults.AnimeTosho.Enabled {
		domain := strings.TrimSpace(defaults.AnimeTosho.Domain)
		if ms.cachedTosho == nil || ms.cachedToshoKey != domain {
			if defaultTosho != nil && strings.TrimSpace(defaultTosho.domain) == domain {
				ms.cachedTosho = defaultTosho
			} else {
				ms.cachedTosho = NewAnimeToshoSource(domain)
			}
			ms.cachedToshoKey = domain
		}
		active = append(active, ms.cachedTosho)
	}
	return active
}

func (ms *MultiSource) Name() string { return "MultiSource" }

func (ms *MultiSource) IsAvailable(ctx context.Context) bool {
	for _, s := range ms.getActiveSources() {
		if s.IsAvailable(ctx) {
			return true
		}
	}
	return false
}

// AddSource 动态添加资源站
func (ms *MultiSource) AddSource(s core.Source) {
	ms.sources = append(ms.sources, s)
}

// Sources 返回所有当前启用的资源站
func (ms *MultiSource) Sources() []core.Source {
	return ms.getActiveSources()
}

// SourceHealthSnapshot 资源站熔断与跳过计数快照
type SourceHealthSnapshot struct {
	AnimeToshoCooldownActive       bool   `json:"animetosho_cooldown_active"`
	AnimeToshoCooldownRemainingSec int64  `json:"animetosho_cooldown_remaining_sec"`
	AnimeToshoCooldownSkipped      uint64 `json:"animetosho_cooldown_skipped"`
	ACGRIPCooldownActive           bool   `json:"acgrip_cooldown_active,omitempty"`
	ACGRIPCooldownRemainingSec     int64  `json:"acgrip_cooldown_remaining_sec,omitempty"`
	ACGRIPCooldownSkipped          uint64 `json:"acgrip_cooldown_skipped,omitempty"`
}

// AnimeToshoHealth 返回 AnimeTosho 当前熔断状态、剩余冷却秒数与累计跳过请求数
func (ms *MultiSource) AnimeToshoHealth() SourceHealthSnapshot {
	if ms == nil {
		return SourceHealthSnapshot{}
	}
	ms.cacheMu.Lock()
	tosho := ms.cachedTosho
	acg := ms.cachedACGRIP
	ms.cacheMu.Unlock()
	if tosho == nil {
		for _, src := range ms.sources {
			if at, ok := src.(*AnimeToshoSource); ok {
				tosho = at
				break
			}
		}
	}
	if acg == nil {
		for _, src := range ms.sources {
			if a, ok := src.(*ACGRIPSource); ok {
				acg = a
				break
			}
		}
	}
	snap := SourceHealthSnapshot{}
	if tosho != nil {
		rem := tosho.CooldownRemaining()
		var remSec int64
		if rem > 0 {
			remSec = int64(math.Ceil(rem.Seconds()))
			if remSec < 1 {
				remSec = 1
			}
		}
		snap.AnimeToshoCooldownActive = rem > 0
		snap.AnimeToshoCooldownRemainingSec = remSec
		snap.AnimeToshoCooldownSkipped = tosho.CooldownSkippedCount()
	}
	if acg != nil {
		rem := acg.CooldownRemaining()
		var remSec int64
		if rem > 0 {
			remSec = int64(math.Ceil(rem.Seconds()))
			if remSec < 1 {
				remSec = 1
			}
		}
		snap.ACGRIPCooldownActive = rem > 0
		snap.ACGRIPCooldownRemainingSec = remSec
		snap.ACGRIPCooldownSkipped = acg.CooldownSkippedCount()
	}
	return snap
}

func (ms *MultiSource) FetchRSS(ctx context.Context, url string) ([]core.TorrentItem, error) {
	// 一个订阅地址只向其主机发起一次请求，独立 RSS 不依赖站点首页可用性。
	for _, src := range ms.sources {
		if src.Name() == "Mikan" {
			return src.FetchRSS(ctx, url)
		}
	}
	if len(ms.sources) > 0 {
		return ms.sources[0].FetchRSS(ctx, url)
	}
	return nil, nil
}

// SourceWarning 描述多源聚合搜索中单个失败或处于冷却熔断状态的资源站信息。
type SourceWarning struct {
	Source string `json:"source"`
	Status string `json:"status"` // "cooldown" | "timeout" | "error" | "disabled"
	Error  string `json:"error"`
}

// CanonicalSourceKey 将资源站名称或常见别名归一化为标准标识（mikan / nyaa / acgrip / animetosho）。
func CanonicalSourceKey(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mikan":
		return "mikan", true
	case "nyaa":
		return "nyaa", true
	case "acgrip", "acg.rip", "acg-rip", "acg_rip":
		return "acgrip", true
	case "animetosho", "anime-tosho", "anime_tosho", "tosho":
		return "animetosho", true
	default:
		return "", false
	}
}

// ParseSourceFilter 解析查询参数 source（支持单个、逗号分隔或重复参数）。
// 为空或为 "all" 时返回 nil, nil（表示不限制来源）。
func ParseSourceFilter(rawValues ...string) ([]string, error) {
	var tokens []string
	for _, raw := range rawValues {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		for _, part := range strings.Split(trimmed, ",") {
			tokens = append(tokens, strings.TrimSpace(part))
		}
	}
	if len(tokens) == 0 {
		return nil, nil
	}

	seen := make(map[string]struct{}, len(tokens))
	selected := make([]string, 0, len(tokens))
	hasAll := false
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		if strings.EqualFold(tok, "all") {
			hasAll = true
			continue
		}
		canon, ok := CanonicalSourceKey(tok)
		if !ok {
			return nil, fmt.Errorf("无效的 source 参数 %q，可选值: all, mikan, nyaa, acgrip, animetosho", tok)
		}
		if _, dup := seen[canon]; !dup {
			seen[canon] = struct{}{}
			selected = append(selected, canon)
		}
	}
	if hasAll {
		return nil, nil
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("无效的 source 参数，可选值: all, mikan, nyaa, acgrip, animetosho")
	}
	return selected, nil
}

func (ms *MultiSource) SearchAnime(ctx context.Context, title string) ([]core.TorrentItem, error) {
	items, _, err := ms.SearchAnimeWithWarnings(ctx, title)
	return items, err
}

// SearchAnimeWithWarnings 在所有可用资源站上并发执行搜索，并返回失败或熔断冷却中的资源站告警。
func (ms *MultiSource) SearchAnimeWithWarnings(ctx context.Context, title string) ([]core.TorrentItem, []SourceWarning, error) {
	return ms.SearchAnimeFilteredWithWarnings(ctx, title, nil)
}

// SearchAnimeFilteredWithWarnings 支持按标准 source 列表（mikan / nyaa / acgrip / animetosho）精确过滤搜索。
// 若请求的源未启用或未配置，将在 warnings 中返回 status="disabled" 告警，不静默吞错。
func (ms *MultiSource) SearchAnimeFilteredWithWarnings(ctx context.Context, title string, onlySources []string) ([]core.TorrentItem, []SourceWarning, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	active := ms.getActiveSources()
	if len(onlySources) == 0 {
		return ms.searchSourcesWithWarnings(ctx, active, func(s core.Source) ([]core.TorrentItem, error) {
			return s.SearchAnime(ctx, title)
		}, title)
	}

	wanted := make(map[string]struct{}, len(onlySources))
	for _, s := range onlySources {
		if canon, ok := CanonicalSourceKey(s); ok {
			wanted[canon] = struct{}{}
		}
	}
	matched := make([]core.Source, 0, len(wanted))
	foundKeys := make(map[string]struct{}, len(wanted))
	for _, src := range active {
		if canon, ok := CanonicalSourceKey(src.Name()); ok {
			if _, want := wanted[canon]; want {
				matched = append(matched, src)
				foundKeys[canon] = struct{}{}
			}
		}
	}

	var preWarnings []SourceWarning
	for _, s := range onlySources {
		canon, ok := CanonicalSourceKey(s)
		if !ok {
			continue
		}
		if _, found := foundKeys[canon]; !found {
			preWarnings = append(preWarnings, SourceWarning{
				Source: canon,
				Status: "disabled",
				Error:  "资源站未启用或未配置",
			})
		}
	}

	if len(matched) == 0 {
		return []core.TorrentItem{}, preWarnings, nil
	}

	items, warnings, err := ms.searchSourcesWithWarnings(ctx, matched, func(s core.Source) ([]core.TorrentItem, error) {
		return s.SearchAnime(ctx, title)
	}, title)
	if len(preWarnings) > 0 {
		warnings = append(preWarnings, warnings...)
	}
	return items, warnings, err
}

func (ms *MultiSource) FetchHistory(ctx context.Context, bangumiID string, filter core.Filter) ([]core.TorrentItem, error) {
	return ms.searchAll(ctx, func(s core.Source) ([]core.TorrentItem, error) {
		return s.FetchHistory(ctx, bangumiID, filter)
	}, filter.PreferSubgroup)
}

// searchAll 在所有可用资源站上并发执行搜索，合并结果
func (ms *MultiSource) searchAll(ctx context.Context, search func(core.Source) ([]core.TorrentItem, error), query string) ([]core.TorrentItem, error) {
	items, _, err := ms.searchAllWithWarnings(ctx, search, query)
	return items, err
}

// searchAllWithWarnings 并发执行搜索并返回结果与部分源失败/熔断告警。
func (ms *MultiSource) searchAllWithWarnings(ctx context.Context, search func(core.Source) ([]core.TorrentItem, error), query string) ([]core.TorrentItem, []SourceWarning, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return ms.searchSourcesWithWarnings(ctx, ms.getActiveSources(), search, query)
}

func (ms *MultiSource) searchSourcesWithWarnings(ctx context.Context, sources []core.Source, search func(core.Source) ([]core.TorrentItem, error), query string) ([]core.TorrentItem, []SourceWarning, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(sources) == 0 {
		return nil, nil, nil
	}

	type sourceResult struct {
		name  string
		items []core.TorrentItem
		err   error
	}

	// 同一服务的搜索与订阅补全共享额度，一个查询仍能并行访问所有内置来源。
	ms.initSearchSlots.Do(func() { ms.searchSlots = make(chan struct{}, 8) })
	resChan := make(chan sourceResult, len(sources))
	var wg sync.WaitGroup

startSources:
	for _, s := range sources {
		select {
		case ms.searchSlots <- struct{}{}:
		case <-ctx.Done():
			break startSources
		}
		wg.Add(1)
		go func(src core.Source) {
			defer wg.Done()
			defer func() { <-ms.searchSlots }()
			if ctx.Err() != nil {
				return
			}
			items, err := search(src)
			resChan <- sourceResult{name: src.Name(), items: items, err: err}
		}(s)
	}

	wg.Wait()
	close(resChan)

	allItems := make([]core.TorrentItem, 0)
	seen := make(map[string]bool)
	var warnings []SourceWarning
	var lastErr error

	for res := range resChan {
		if res.err != nil {
			if errors.Is(res.err, ErrSourceInCooldown) {
				warnings = append(warnings, SourceWarning{
					Source: res.name,
					Status: "cooldown",
					Error:  res.err.Error(),
				})
				if lastErr == nil {
					lastErr = res.err
				}
				continue
			}
			status := "error"
			if errors.Is(res.err, context.DeadlineExceeded) || errors.Is(res.err, context.Canceled) {
				status = "timeout"
			}
			warnings = append(warnings, SourceWarning{
				Source: res.name,
				Status: status,
				Error:  res.err.Error(),
			})
			ms.logSearchFailure(res.name, res.err)
			lastErr = res.err
			continue
		}

		for _, item := range res.items {
			dedupeKey := item.URL
			if dedupeKey == "" {
				dedupeKey = item.Title
			}
			if seen[dedupeKey] {
				continue
			}
			seen[dedupeKey] = true
			allItems = append(allItems, item)
		}
	}

	if len(allItems) == 0 {
		if err := ctx.Err(); err != nil {
			return nil, warnings, err
		}
		if lastErr != nil {
			return nil, warnings, lastErr
		}
	}
	return allItems, warnings, nil
}

func (ms *MultiSource) logSearchFailure(sourceName string, err error) {
	if err == nil {
		return
	}
	if !isEOFError(err) {
		log.Printf("⚠️  资源站 [%s] 搜索失败: %v", sourceName, err)
		return
	}
	const foldWindow = 60 * time.Second
	now := time.Now()
	ms.errLogMu.Lock()
	if ms.errLogLastAt == nil {
		ms.errLogLastAt = make(map[string]time.Time)
	}
	if ms.errLogFolded == nil {
		ms.errLogFolded = make(map[string]uint64)
	}
	if lastAt, ok := ms.errLogLastAt[sourceName]; ok && now.Sub(lastAt) < foldWindow {
		ms.errLogFolded[sourceName]++
		ms.errLogMu.Unlock()
		return
	}
	folded := ms.errLogFolded[sourceName]
	ms.errLogFolded[sourceName] = 0
	ms.errLogLastAt[sourceName] = now
	ms.errLogMu.Unlock()
	if folded > 0 {
		log.Printf("⚠️  资源站 [%s] 搜索失败: %v (本轮已折叠 %d 次同类 EOF 告警)", sourceName, err, folded)
		return
	}
	log.Printf("⚠️  资源站 [%s] 搜索失败: %v", sourceName, err)
}

// 无站内作品 ID 的源按订阅别名查找，禁止将字幕组或其他站点的 ID 作为作品名。
func searchHistoryTitles(ctx context.Context, titles []string, search func(context.Context, string) ([]core.TorrentItem, error)) ([]core.TorrentItem, error) {
	var lastErr error
	succeeded := false
	seen := make(map[string]bool)
	for _, title := range titles {
		title = strings.TrimSpace(title)
		key := core.NormalizeTitle(title)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items, err := search(ctx, title)
		if err != nil {
			if errors.Is(err, ErrSourceInCooldown) {
				if succeeded {
					return nil, nil
				}
				return nil, err
			}
			lastErr = err
			continue
		}
		succeeded = true
		if len(items) > 0 {
			return items, nil
		}
	}
	if succeeded {
		return nil, nil
	}
	return nil, lastErr
}

// MikanFrom 从聚合源或单一源取得已配置的蜜柑客户端。
func MikanFrom(src core.Source) *MikanSource {
	if m, ok := src.(*MikanSource); ok {
		return m
	}
	if multi, ok := src.(*MultiSource); ok {
		for _, s := range multi.sources {
			if m, ok := s.(*MikanSource); ok {
				return m
			}
		}
	}
	return nil
}
