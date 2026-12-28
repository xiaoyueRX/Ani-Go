package source

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type rewriteHostTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt *rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.URL.Scheme = rt.target.Scheme
	cloned.URL.Host = rt.target.Host
	return rt.base.RoundTrip(cloned)
}

func newTestMikanWithServer(t *testing.T, handler http.HandlerFunc) (*MikanSource, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	targetURL, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &rewriteHostTransport{
			target: targetURL,
			base:   srv.Client().Transport,
		},
	}
	src := NewMikanSource("mikan.test.local", "", nil)
	src.httpClient = client
	src.mirrorClient = client
	return src, srv
}

func TestPhase26MikanURLHelpersAndDomain(t *testing.T) {
	if got := BuildMikanRSSURL("  https://mikanani.me/RSS/Bangumi?bangumiId=123  "); got != "https://mikanani.me/RSS/Bangumi?bangumiId=123" {
		t.Fatalf("unexpected BuildMikanRSSURL: %q", got)
	}
	if got := cleanSearchTitle("葬送的芙莉莲 第二季"); got != "葬送的芙莉莲" {
		t.Fatalf("unexpected cleanSearchTitle: %q", got)
	}
	if got := cleanSearchTitle("Frieren Season 2"); got != "Frieren" {
		t.Fatalf("unexpected cleanSearchTitle english: %q", got)
	}
	if getSeason(time.January) != 1 || getSeason(time.April) != 2 || getSeason(time.July) != 3 || getSeason(time.October) != 4 {
		t.Fatal("getSeason mapping mismatch")
	}
	if seasonToMikanStr(1) != "冬" || seasonToMikanStr(2) != "春" || seasonToMikanStr(3) != "夏" || seasonToMikanStr(4) != "秋" || seasonToMikanStr(99) != "冬" {
		t.Fatal("seasonToMikanStr mapping mismatch")
	}

	src := NewMikanSource("mikan.one", "", nil)
	if src.Name() != "Mikan" || src.GetDomain() != "mikan.one" {
		t.Fatalf("unexpected initial domain/name: %s %s", src.Name(), src.GetDomain())
	}
	src.SetDomain("mikan.two")
	if src.GetDomain() != "mikan.two" {
		t.Fatalf("SetDomain did not update domain: %s", src.GetDomain())
	}
}

func TestPhase26MikanSubgroupsCacheAndSearch(t *testing.T) {
	ResetMikanCacheStats()
	var subgroupHits atomic.Int32
	var scheduleHits atomic.Int32
	var searchHits atomic.Int32

	detailHTML := `<html><body>
		<div class="leftbar-item">
			<a class="subgroup-name" data-anchor="#202">LoliHouse</a>
		</div>
		<div id="202">
			<a class="mikan-rss" href="/RSS/Bangumi?bangumiId=3456&subgroupid=202">RSS</a>
		</div>
		<div class="episode-table">
			<table><tbody>
				<tr>
					<td><a href="/Home/Episode/0123456789abcdef0123456789abcdef01234567">[LoliHouse] Test Anime - 01 [1080p]</a><a data-clipboard-text="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"></a></td>
					<td><a href="/Download/2026/ep01.torrent">DL</a></td>
					<td>512 MB</td>
					<td>2026/04/01 12:00</td>
				</tr>
			</tbody></table>
		</div>
		<div class="bangumi-info">
			<a href="https://bgm.tv/subject/400602">Bangumi</a>
			<p>放送开始：2026-04-01</p>
			<p>总集数：12</p>
		</div>
	</body></html>`

	scheduleHTML := `<html><body>
		<div class="sk-bangumi" data-dayofweek="1">
			<ul><li>
				<span class="b-lazy" data-src="/images/Bangumi/1.jpg?width=400"></span>
				<div class="an-info-group">
					<a class="an-text" href="/Home/Bangumi/3456">Test Anime</a>
					<span class="date-text">2026/04/01</span>
				</div>
			</li></ul>
		</div>
	</body></html>`

	searchHTML := `<html><body>
		<ul class="list-inline an-ul">
			<li>
				<a href="/Home/Bangumi/3456">
					<span class="b-lazy" data-src="/images/Bangumi/1.jpg"></span>
					<div class="an-text" title="Test Anime">Test Anime</div>
				</a>
			</li>
		</ul>
	</body></html>`

	src, _ := newTestMikanWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/Home/Bangumi/3456"):
			subgroupHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(detailHTML))
		case strings.HasPrefix(r.URL.Path, "/Home/BangumiCoverFlowByDayOfWeek"):
			scheduleHits.Add(1)
			w.WriteHeader(http.StatusOK)
			if r.URL.Query().Get("year") == "2099" {
				_, _ = w.Write([]byte(`<html><body>empty</body></html>`))
				return
			}
			_, _ = w.Write([]byte(scheduleHTML))
		case strings.HasPrefix(r.URL.Path, "/Home/Search"):
			searchHits.Add(1)
			w.WriteHeader(http.StatusOK)
			if strings.Contains(r.URL.RawQuery, "Season") {
				_, _ = w.Write([]byte(`<html><body>no match</body></html>`))
				return
			}
			_, _ = w.Write([]byte(searchHTML))
		default:
			w.WriteHeader(http.StatusOK)
		}
	})

	ctx := context.Background()
	if !src.IsAvailable(ctx) {
		t.Fatal("expected IsAvailable true")
	}

	// FetchSubgroups + ResolveFirstRSSURL + 缓存命中
	rssURL, err := src.ResolveFirstRSSURL(ctx, "3456")
	if err != nil {
		t.Fatalf("ResolveFirstRSSURL failed: %v", err)
	}
	if !strings.Contains(rssURL, "subgroupid=202") {
		t.Fatalf("unexpected rssURL: %s", rssURL)
	}
	groups2, err := src.FetchSubgroups(ctx, "3456")
	if err != nil || len(groups2) != 1 || groups2[0].Name != "LoliHouse" {
		t.Fatalf("FetchSubgroups cache read failed: %+v, err=%v", groups2, err)
	}
	if subgroupHits.Load() != 1 {
		t.Fatalf("expected subgroup cache hit (1 HTTP call), got %d", subgroupHits.Load())
	}

	// FetchWeekSchedule + 缓存命中 + 空季度
	days, err := src.FetchWeekSchedule(ctx, 2026, 2)
	if err != nil || len(days) != 1 || len(days[0].Items) != 1 || days[0].Items[0].BangumiID != "3456" {
		t.Fatalf("FetchWeekSchedule unexpected: %+v err=%v", days, err)
	}
	_, err = src.FetchWeekSchedule(ctx, 2026, 2)
	if err != nil || scheduleHits.Load() != 1 {
		t.Fatalf("expected schedule cache hit (1 HTTP call), got %d, err=%v", scheduleHits.Load(), err)
	}
	emptyDays, err := src.FetchWeekSchedule(ctx, 2099, 1)
	if err != nil || len(emptyDays) != 0 {
		t.Fatalf("expected empty schedule for 2099, got %+v err=%v", emptyDays, err)
	}

	// SearchAnime（含季数剥离回退 + 缓存命中）
	items, err := src.SearchAnime(ctx, "Test Anime Season 2")
	if err != nil || len(items) != 1 {
		t.Fatalf("SearchAnime fallback failed: %+v err=%v", items, err)
	}
	beforeHits := searchHits.Load()
	itemsCached, err := src.SearchAnime(ctx, "Test Anime Season 2")
	if err != nil || len(itemsCached) != 1 || searchHits.Load() != beforeHits {
		t.Fatalf("SearchAnime cache hit expected: len=%d hits=%d->%d err=%v", len(itemsCached), beforeHits, searchHits.Load(), err)
	}

	// GetAnimeInfo
	info, err := src.GetAnimeInfo(ctx, "3456")
	if err != nil || info.SubjectID != "400602" || info.Year != 2026 || info.TotalEpisodes != 12 {
		t.Fatalf("GetAnimeInfo unexpected: %+v err=%v", info, err)
	}
	if _, err := src.GetAnimeInfo(ctx, ""); err == nil {
		t.Fatal("expected error for empty bangumiID in GetAnimeInfo")
	}

	// FetchHistory + 验证汇总日志（无逐字幕组刷屏）
	if emptyHist, err := src.FetchHistory(ctx, "   ", core.Filter{}); err != nil || emptyHist != nil {
		t.Fatalf("expected nil for empty bangumiID FetchHistory: %+v err=%v", emptyHist, err)
	}
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	hist, err := src.FetchHistory(ctx, "3456", core.Filter{})
	log.SetOutput(origOut)
	if err != nil || len(hist) != 1 {
		t.Fatalf("FetchHistory unexpected: %+v err=%v", hist, err)
	}
	logStr := logBuf.String()
	if !strings.Contains(logStr, "详情页解析汇总: 命中字幕组=1, 提取种子=1") {
		t.Fatalf("expected single summary log line, got: %s", logStr)
	}
	if strings.Contains(logStr, "尝试解析字幕组") || strings.Contains(logStr, "找到 table") {
		t.Fatalf("unexpected per-subgroup spam log: %s", logStr)
	}

	stats := GetMikanCacheStats()
	if stats.Hits == 0 || stats.EntryCount == 0 {
		t.Fatalf("expected non-zero cache stats, got %+v", stats)
	}
}

func TestPhase26YucWikiSeasonPathAndParse(t *testing.T) {
	y := NewYucWikiSource()
	if y.Name() != "YucWiki" || !y.IsAvailable(context.Background()) {
		t.Fatal("unexpected YucWiki basic metadata")
	}
	if _, err := y.FetchRSS(context.Background(), "http://example.com"); err == nil {
		t.Fatal("expected FetchRSS unsupported error")
	}
	if _, err := y.SearchAnime(context.Background(), "test"); err == nil {
		t.Fatal("expected SearchAnime unsupported error")
	}
	if _, err := y.FetchHistory(context.Background(), "1", core.Filter{}); err == nil {
		t.Fatal("expected FetchHistory unsupported error")
	}

	cases := []struct {
		year, season int
		want         string
	}{
		{2023, 1, "/202301.htm"},
		{2023, 4, "/202310.htm"},
		{2024, 2, "/202404/"},
		{2026, 3, "/202607/"},
		{2026, 99, "/202601/"},
	}
	for _, tc := range cases {
		if got := y.seasonPath(tc.year, tc.season); got != tc.want {
			t.Fatalf("seasonPath(%d,%d) = %q, want %q", tc.year, tc.season, got, tc.want)
		}
	}
	if got := y.seasonPath(0, 0); !strings.HasPrefix(got, "/") {
		t.Fatalf("seasonPath(0,0) unexpected: %q", got)
	}

	sampleHTML := `<html><body>
		<div><table><tr><td class="date2">周一</td></tr></table></div>
		<div class="div_date"><img data-src="//img.yuc.wiki/cover1.jpg?size=small"></div>
		<div><table><tr><td class="date_title">星辰变<br>第二季</td><td class="date_title_">全12话</td></tr></table></div>
		<div class="div_date"><img src="http://img.yuc.wiki/d06ad4b201012067db7d59c9dedfadeb6da75cf3.jpg"></div>
		<div><table><tr><td class="date_title">占位番剧</td></tr></table></div>
		<div><table><tr><td class="date2">周日</td></tr></table></div>
		<div class="div_date"><img src="http://img.yuc.wiki/sunday.jpg?w=300"></div>
		<div><table><tr><td class="date_title">周日番</td></tr></table></div>
		<div><table><tr><td class="date2">网络放送 & 其他</td></tr></table></div>
		<div><table><tr><td class="date_title">剧场版测试</td></tr></table></div>
	</body></html>`

	days, err := y.ParseYucWikiForTest(sampleHTML)
	if err != nil {
		t.Fatalf("ParseYucWikiForTest failed: %v", err)
	}
	if len(days) != 7 {
		t.Fatalf("expected 7 days, got %d", len(days))
	}
	// 周一应含 2 部番剧（全12话的已完结封面归一化 + 占位图回退 /placeholder.jpg）
	mon := days[0]
	if len(mon.Items) < 2 {
		t.Fatalf("expected monday items >= 2, got %+v", mon.Items)
	}
	if mon.Items[0].Title != "星辰变 第二季" || mon.Items[0].CoverURL != "https://img.yuc.wiki/cover1.jpg" || mon.Items[0].TotalEpisodes != 12 || !mon.Items[0].IsFinished {
		t.Fatalf("unexpected monday[0]: %+v", mon.Items[0])
	}
	// 周日
	sun := days[6]
	if len(sun.Items) != 1 || sun.Items[0].CoverURL != "https://img.yuc.wiki/sunday.jpg" {
		t.Fatalf("unexpected sunday items: %+v", sun.Items)
	}

	// FetchWeekSchedule + 缓存命中 + FetchSPItems
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/202501/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(sampleHTML))
	}))
	defer srv.Close()

	y.baseURL = srv.URL
	y.httpClient = srv.Client()

	gotDays, err := y.FetchWeekSchedule(context.Background(), 2026, 2)
	if err != nil || len(gotDays) != 7 {
		t.Fatalf("FetchWeekSchedule failed: %v", err)
	}
	_, err = y.FetchWeekSchedule(context.Background(), 2026, 2)
	if err != nil || hits.Load() != 1 {
		t.Fatalf("expected YucWiki schedule cache hit, hits=%d err=%v", hits.Load(), err)
	}
	if _, err := y.FetchWeekSchedule(context.Background(), 2025, 1); err == nil {
		t.Fatal("expected error for 404 schedule")
	}

	sp, err := y.FetchSPItems(context.Background(), 2026, 2)
	if err != nil || len(sp) != 1 || sp[0].Title != "剧场版测试" {
		t.Fatalf("FetchSPItems unexpected: %+v err=%v", sp, err)
	}
}
