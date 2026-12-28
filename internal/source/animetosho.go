package source

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

const (
	defaultAnimeToshoEOFThreshold        = 3
	defaultAnimeToshoCooldownDuration    = 3 * time.Minute
	defaultAnimeToshoMaxCooldownDuration = 15 * time.Minute
	defaultAnimeToshoLogFoldWindow       = 60 * time.Second
)

var defaultAnimeToshoRetryDelays = []time.Duration{2 * time.Second, 5 * time.Second}

// ErrSourceInCooldown 表示资源站处于 EOF 冷却熔断窗口内，跳过本次请求
var ErrSourceInCooldown = errors.New("source in cooldown")

// AnimeToshoSource 实现 core.Source 接口，从 animetosho.org 获取资源

type animetoshoRSS struct {
	XMLName xml.Name          `xml:"rss"`
	Channel animetoshoChannel `xml:"channel"`
}

type animetoshoChannel struct {
	Items []animetoshoItem `xml:"item"`
}

type animetoshoItem struct {
	Title     string              `xml:"title"`
	Link      string              `xml:"link"`
	GUID      string              `xml:"guid"`
	PubDate   string              `xml:"pubDate"`
	Enclosure animetoshoEnclosure `xml:"enclosure"`
}

type animetoshoEnclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
}

type AnimeToshoSource struct {
	httpClient          *http.Client
	domain              string
	mu                  sync.Mutex
	consecutiveEOFs     int
	cooldownStrikes     int
	cooldownUntil       time.Time
	cooldownSkipped     atomic.Uint64
	windowSkipped       uint64
	roundEOFs           uint64
	eofThreshold        int
	cooldownDuration    time.Duration
	maxCooldownDuration time.Duration
	retryDelays         []time.Duration
	retryJitter         float64
	logFoldWindow       time.Duration
	lastLogAt           time.Time
	suppressedLogs      uint64
	lastLogKey          string
	sleepFn             func(context.Context, time.Duration) error
	now                 func() time.Time
}

func NewAnimeToshoSource(domain string) *AnimeToshoSource {
	if domain == "" {
		domain = "feed.animetosho.org"
	}
	delays := make([]time.Duration, len(defaultAnimeToshoRetryDelays))
	copy(delays, defaultAnimeToshoRetryDelays)
	return &AnimeToshoSource{
		httpClient:          httpx.New(30 * time.Second),
		domain:              domain,
		eofThreshold:        defaultAnimeToshoEOFThreshold,
		cooldownDuration:    defaultAnimeToshoCooldownDuration,
		maxCooldownDuration: defaultAnimeToshoMaxCooldownDuration,
		retryDelays:         delays,
		retryJitter:         0.2,
		logFoldWindow:       defaultAnimeToshoLogFoldWindow,
		sleepFn:             sleepWithContext,
		now:                 time.Now,
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (at *AnimeToshoSource) nowFunc() time.Time {
	if at.now != nil {
		return at.now()
	}
	return time.Now()
}

func (at *AnimeToshoSource) threshold() int {
	if at.eofThreshold <= 0 {
		return defaultAnimeToshoEOFThreshold
	}
	return at.eofThreshold
}

func (at *AnimeToshoSource) cooldown() time.Duration {
	if at.cooldownDuration <= 0 {
		return defaultAnimeToshoCooldownDuration
	}
	return at.cooldownDuration
}

func (at *AnimeToshoSource) maxCooldown() time.Duration {
	base := at.cooldown()
	max := at.maxCooldownDuration
	if max <= 0 {
		max = defaultAnimeToshoMaxCooldownDuration
	}
	if max < base {
		return base
	}
	return max
}

func (at *AnimeToshoSource) backoffDelay(attempt int) time.Duration {
	delays := at.retryDelays
	if len(delays) == 0 || attempt < 0 || attempt >= len(delays) {
		return 0
	}
	base := delays[attempt]
	if base <= 0 {
		return 0
	}
	jitter := at.retryJitter
	if jitter <= 0 {
		return base
	}
	if jitter > 0.5 {
		jitter = 0.5
	}
	factor := 1.0 + (rand.Float64()*2-1)*jitter
	return time.Duration(float64(base) * factor)
}

func (at *AnimeToshoSource) logFolded(key, format string, args ...any) {
	now := at.nowFunc()
	window := at.logFoldWindow
	if window <= 0 {
		window = defaultAnimeToshoLogFoldWindow
	}
	at.mu.Lock()
	if at.lastLogKey == key && !at.lastLogAt.IsZero() && now.Sub(at.lastLogAt) < window {
		at.suppressedLogs++
		at.mu.Unlock()
		return
	}
	suppressed := at.suppressedLogs
	at.lastLogKey = key
	at.lastLogAt = now
	at.suppressedLogs = 0
	at.mu.Unlock()

	msg := fmt.Sprintf(format, args...)
	if suppressed > 0 {
		log.Printf("%s (已折叠 %d 条重复日志)", msg, suppressed)
		return
	}
	log.Print(msg)
}

func (at *AnimeToshoSource) nextCooldownLocked() time.Duration {
	base := at.cooldown()
	max := at.maxCooldown()
	dur := base
	for i := 1; i < at.cooldownStrikes; i++ {
		if dur >= max/2 {
			return max
		}
		dur *= 2
	}
	if dur > max {
		return max
	}
	return dur
}

// CooldownRemaining 返回当前 EOF 熔断冷却剩余时长（未处于冷却则返回 0）
func (at *AnimeToshoSource) CooldownRemaining() time.Duration {
	at.mu.Lock()
	defer at.mu.Unlock()
	if at.cooldownUntil.IsZero() {
		return 0
	}
	rem := at.cooldownUntil.Sub(at.nowFunc())
	if rem <= 0 {
		if at.windowSkipped > 0 {
			log.Printf("ℹ️ [AnimeTosho] EOF 冷却熔断窗口结束，期间共跳过 %d 次请求", at.windowSkipped)
			at.windowSkipped = 0
		}
		at.cooldownUntil = time.Time{}
		return 0
	}
	return rem
}

// CooldownSkippedCount 返回累计因 EOF 冷却熔断被跳过的请求数
func (at *AnimeToshoSource) CooldownSkippedCount() uint64 {
	return at.cooldownSkipped.Load()
}

func (at *AnimeToshoSource) recordCooldownSkip() {
	at.cooldownSkipped.Add(1)
	at.mu.Lock()
	at.windowSkipped++
	at.mu.Unlock()
}

// IsInCooldown 判断当前是否处于连续 EOF 触发的冷却熔断窗口内
func (at *AnimeToshoSource) IsInCooldown() bool {
	return at.CooldownRemaining() > 0
}

func isEOFError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "eof") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "use of closed network connection")
}

func (at *AnimeToshoSource) recordResult(err error) (bool, int, int) {
	at.mu.Lock()
	defer at.mu.Unlock()
	th := at.threshold()
	if err == nil {
		at.consecutiveEOFs = 0
		at.cooldownStrikes = 0
		at.cooldownUntil = time.Time{}
		at.roundEOFs = 0
		return false, 0, th
	}
	if isEOFError(err) {
		now := at.nowFunc()
		if !at.cooldownUntil.IsZero() && now.Before(at.cooldownUntil) {
			return true, at.consecutiveEOFs, th
		}
		at.consecutiveEOFs++
		if at.consecutiveEOFs >= th {
			at.cooldownStrikes++
			dur := at.nextCooldownLocked()
			at.cooldownUntil = now.Add(dur)
			roundEOFs := at.roundEOFs
			at.roundEOFs = 0
			if roundEOFs > 0 {
				log.Printf("⚠️ [AnimeTosho] 连续 %d 次 EOF/断连，进入冷却 %s（第 %d 轮，已折叠 %d 次瞬态 EOF 重试）", at.consecutiveEOFs, dur.Round(time.Second), at.cooldownStrikes, roundEOFs)
			} else {
				log.Printf("⚠️ [AnimeTosho] 连续 %d 次 EOF/断连，进入冷却 %s（第 %d 轮）", at.consecutiveEOFs, dur.Round(time.Second), at.cooldownStrikes)
			}
			return true, at.consecutiveEOFs, th
		}
		return false, at.consecutiveEOFs, th
	}
	return false, 0, th
}

func (at *AnimeToshoSource) Name() string { return "AnimeTosho" }

func (at *AnimeToshoSource) IsAvailable(ctx context.Context) bool {
	if at.IsInCooldown() {
		at.recordCooldownSkip()
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+at.domain, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "Ani-Go/1.0")
	resp, err := at.httpClient.Do(req)
	if err != nil {
		at.recordResult(err)
		return false
	}
	resp.Body.Close()
	at.recordResult(nil)
	return resp.StatusCode < 500
}

func (at *AnimeToshoSource) fetchRSSOnce(ctx context.Context, rssURL string) ([]core.TorrentItem, error, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rssURL, nil)
	if err != nil {
		return nil, fmt.Errorf("AnimeTosho 请求创建失败: %w", err), false
	}
	req.Header.Set("User-Agent", "Ani-Go/1.0")

	resp, err := at.httpClient.Do(req)
	if err != nil {
		return nil, err, isEOFError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("AnimeTosho 返回状态码 %d", resp.StatusCode), false
	}

	items, err := at.parseRSS(resp.Body)
	if err != nil {
		return nil, err, isEOFError(err)
	}
	return items, nil, false
}

func (at *AnimeToshoSource) FetchRSS(ctx context.Context, rssURL string) ([]core.TorrentItem, error) {
	if rem := at.CooldownRemaining(); rem > 0 {
		at.recordCooldownSkip()
		at.logFolded("cooldown", "ℹ️ [AnimeTosho] 处于 EOF 冷却熔断中（剩余 %s），跳过重复查询", rem.Round(time.Second))
		return nil, fmt.Errorf("%w: AnimeTosho 处于 EOF 冷却熔断中（剩余 %s），跳过请求", ErrSourceInCooldown, rem.Round(time.Second))
	}

	sleep := at.sleepFn
	if sleep == nil {
		sleep = sleepWithContext
	}

	maxRetries := len(at.retryDelays)
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		items, err, retryableEOF := at.fetchRSSOnce(ctx, rssURL)
		if err == nil {
			at.recordResult(nil)
			return items, nil
		}
		lastErr = err
		if !retryableEOF {
			return nil, err
		}
		if attempt < maxRetries {
			at.mu.Lock()
			at.roundEOFs++
			at.mu.Unlock()
			delay := at.backoffDelay(attempt)
			at.logFolded("eof-retry", "ℹ️ [AnimeTosho] RSS EOF 退避重试 (%d/%d，等待 %s)", attempt+1, maxRetries, delay.Round(time.Millisecond))
			if serr := sleep(ctx, delay); serr != nil {
				return nil, fmt.Errorf("AnimeTosho 退避等待取消: %w", serr)
			}
			continue
		}
		if entered, eofCount, th := at.recordResult(err); entered {
			return nil, fmt.Errorf("%w: AnimeTosho 请求失败: %v", ErrSourceInCooldown, err)
		} else if eofCount > 0 {
			return nil, fmt.Errorf("AnimeTosho 请求失败 (%d/%d): %w", eofCount, th, err)
		}
		return nil, fmt.Errorf("AnimeTosho 请求失败: %w", err)
	}
	return nil, lastErr
}

func (at *AnimeToshoSource) SearchAnime(ctx context.Context, title string) ([]core.TorrentItem, error) {
	query := url.QueryEscape(title)
	rssURL := fmt.Sprintf("https://%s/rss2?q=%s", at.domain, query)
	return at.FetchRSS(ctx, rssURL)
}

func (at *AnimeToshoSource) FetchHistory(ctx context.Context, bangumiID string, filter core.Filter) ([]core.TorrentItem, error) {
	return searchHistoryTitles(ctx, filter.Titles, at.SearchAnime)
}

func (at *AnimeToshoSource) parseRSS(r io.Reader) ([]core.TorrentItem, error) {
	var rss animetoshoRSS
	if err := xml.NewDecoder(r).Decode(&rss); err != nil {
		return nil, fmt.Errorf("解析 AnimeTosho RSS 失败: %w", err)
	}

	items := make([]core.TorrentItem, 0, len(rss.Channel.Items))
	for _, item := range rss.Channel.Items {
		pubAt, _ := parsePubDate(item.PubDate)
		result := core.TorrentItem{
			Title:       item.Title,
			Size:        item.Enclosure.Length,
			PublishedAt: pubAt,
			SourceName:  "AnimeTosho",
		}
		setSupplementalLinks(&result, item.Enclosure.URL, item.Link, "")
		items = append(items, result)
	}

	return items, nil
}
