package source

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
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
	defaultACGRIPFailureThreshold    = 3
	defaultACGRIPCooldownDuration    = 3 * time.Minute
	defaultACGRIPMaxCooldownDuration = 15 * time.Minute
)

// ACGRIPSource 实现 core.Source 接口，从 ACG.RIP 获取资源

type acgripRSS struct {
	XMLName xml.Name      `xml:"rss"`
	Channel acgripChannel `xml:"channel"`
}

type acgripChannel struct {
	Items []acgripItem `xml:"item"`
}

type acgripItem struct {
	Title     string          `xml:"title"`
	Link      string          `xml:"link"`
	GUID      string          `xml:"guid"`
	PubDate   string          `xml:"pubDate"`
	Enclosure acgripEnclosure `xml:"enclosure"`
}

type acgripEnclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
}

type ACGRIPSource struct {
	httpClient          *http.Client
	domain              string
	mu                  sync.Mutex
	consecutiveFailures int
	cooldownStrikes     int
	cooldownUntil       time.Time
	cooldownSkipped     atomic.Uint64
	windowSkipped       uint64
	failureThreshold    int
	cooldownDuration    time.Duration
	maxCooldownDuration time.Duration
	now                 func() time.Time
}

func NewACGRIPSource(domain string) *ACGRIPSource {
	if domain == "" {
		domain = "acg" + ".rip"
	}
	return &ACGRIPSource{
		httpClient:          httpx.New(30 * time.Second),
		domain:              domain,
		failureThreshold:    defaultACGRIPFailureThreshold,
		cooldownDuration:    defaultACGRIPCooldownDuration,
		maxCooldownDuration: defaultACGRIPMaxCooldownDuration,
		now:                 time.Now,
	}
}

func (a *ACGRIPSource) nowFunc() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *ACGRIPSource) CooldownRemaining() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	rem := a.cooldownUntil.Sub(a.nowFunc())
	if rem <= 0 {
		return 0
	}
	return rem
}

func (a *ACGRIPSource) CooldownSkippedCount() uint64 {
	return a.cooldownSkipped.Load()
}

func (a *ACGRIPSource) ResetCooldown() {
	a.mu.Lock()
	a.consecutiveFailures = 0
	a.cooldownStrikes = 0
	a.cooldownUntil = time.Time{}
	a.windowSkipped = 0
	a.mu.Unlock()
}

func isACGRIPTransientError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "tls handshake timeout") ||
		strings.Contains(msg, "i/o timeout") ||
		strings.Contains(msg, "eof") ||
		strings.Contains(msg, "connection reset by peer") ||
		strings.Contains(msg, "broken pipe")
}

func (a *ACGRIPSource) recordTransientFailure(err error) (enteredCooldown bool, cooldown time.Duration, strikes int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	threshold := a.failureThreshold
	if threshold <= 0 {
		threshold = defaultACGRIPFailureThreshold
	}
	baseDur := a.cooldownDuration
	if baseDur <= 0 {
		baseDur = defaultACGRIPCooldownDuration
	}
	maxDur := a.maxCooldownDuration
	if maxDur <= 0 {
		maxDur = defaultACGRIPMaxCooldownDuration
	}
	a.consecutiveFailures++
	if a.consecutiveFailures < threshold {
		return false, 0, a.cooldownStrikes
	}
	a.consecutiveFailures = 0
	a.cooldownStrikes++
	dur := baseDur << (a.cooldownStrikes - 1)
	if dur > maxDur || dur <= 0 {
		dur = maxDur
	}
	a.cooldownUntil = a.nowFunc().Add(dur)
	a.windowSkipped = 0
	return true, dur, a.cooldownStrikes
}

func (a *ACGRIPSource) recordSuccess() {
	a.mu.Lock()
	prevStrikes := a.cooldownStrikes
	skipped := a.windowSkipped
	a.consecutiveFailures = 0
	a.cooldownStrikes = 0
	a.cooldownUntil = time.Time{}
	a.windowSkipped = 0
	a.mu.Unlock()
	if prevStrikes > 0 {
		log.Printf("✅ ACG.RIP 熔断冷却已恢复（累计跳过 %d 次请求）", skipped)
	}
}

func (a *ACGRIPSource) Name() string { return "ACG.RIP" }

func (a *ACGRIPSource) IsAvailable(ctx context.Context) bool {
	if a.CooldownRemaining() > 0 {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+a.domain, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "Ani-Go/1.0")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 500
}

func (a *ACGRIPSource) FetchRSS(ctx context.Context, rssURL string) ([]core.TorrentItem, error) {
	if rem := a.CooldownRemaining(); rem > 0 {
		a.cooldownSkipped.Add(1)
		a.mu.Lock()
		a.windowSkipped++
		a.mu.Unlock()
		return nil, fmt.Errorf("ACG.RIP 熔断冷却中（剩余 %s）: %w", rem.Round(time.Second), ErrSourceInCooldown)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rssURL, nil)
	if err != nil {
		return nil, fmt.Errorf("ACG.RIP 请求创建失败: %w", err)
	}
	req.Header.Set("User-Agent", "Ani-Go/1.0")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		if isACGRIPTransientError(err) {
			if entered, dur, strikes := a.recordTransientFailure(err); entered {
				log.Printf("⚠️ ACG.RIP 连续网络/TLS 超时或 EOF，已进入熔断冷却 %s（第 %d 轮）: %v", dur, strikes, err)
				return nil, fmt.Errorf("ACG.RIP 请求失败（已进入熔断冷却 %s）: %w", dur, ErrSourceInCooldown)
			}
		}
		return nil, fmt.Errorf("ACG.RIP 请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ACG.RIP 返回状态码 %d", resp.StatusCode)
	}

	items, err := a.parseRSS(resp.Body)
	if err != nil {
		return nil, err
	}
	a.recordSuccess()
	return items, nil
}

func (a *ACGRIPSource) SearchAnime(ctx context.Context, title string) ([]core.TorrentItem, error) {
	query := url.QueryEscape(title)
	rssURL := fmt.Sprintf("https://%s/.xml?term=%s", a.domain, query)
	return a.FetchRSS(ctx, rssURL)
}

func (a *ACGRIPSource) FetchHistory(ctx context.Context, bangumiID string, filter core.Filter) ([]core.TorrentItem, error) {
	return searchHistoryTitles(ctx, filter.Titles, a.SearchAnime)
}

func (a *ACGRIPSource) parseRSS(r io.Reader) ([]core.TorrentItem, error) {
	var rss acgripRSS
	if err := xml.NewDecoder(r).Decode(&rss); err != nil {
		return nil, fmt.Errorf("解析 ACG.RIP RSS 失败: %w", err)
	}

	items := make([]core.TorrentItem, 0, len(rss.Channel.Items))
	for _, item := range rss.Channel.Items {
		pubAt, _ := parsePubDate(item.PubDate)
		result := core.TorrentItem{
			Title:       item.Title,
			Size:        item.Enclosure.Length,
			PublishedAt: pubAt,
			SourceName:  "ACG.RIP",
		}
		setSupplementalLinks(&result, item.Enclosure.URL, item.Link, "")
		items = append(items, result)
	}

	return items, nil
}
