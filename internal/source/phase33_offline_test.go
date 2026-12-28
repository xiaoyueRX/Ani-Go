package source

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type p33StubSource struct {
	name      string
	avail     bool
	rssItems  []core.TorrentItem
	rssErr    error
	histItems []core.TorrentItem
	histErr   error
}

func (s *p33StubSource) Name() string { return s.name }
func (s *p33StubSource) IsAvailable(context.Context) bool {
	return s.avail
}
func (s *p33StubSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return s.rssItems, s.rssErr
}
func (s *p33StubSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return s.histItems, s.histErr
}
func (s *p33StubSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return s.histItems, s.histErr
}

func TestPhase33C_AnimeToshoThirdEOFWapsCooldownAndNoDoubleWarn(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("server does not support hijack")
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
	}))
	defer srv.Close()

	at := NewAnimeToshoSource("animetosho.test")
	at.eofThreshold = 3
	at.retryDelays = nil
	at.cooldownDuration = 2 * time.Minute
	at.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := *r.URL
			u.Scheme = "http"
			u.Host = strings.TrimPrefix(srv.URL, "http://")
			req2 := r.Clone(r.Context())
			req2.URL = &u
			req2.Host = u.Host
			return http.DefaultTransport.RoundTrip(req2)
		}),
	}

	// 1st and 2nd EOFs should NOT be wrapped as ErrSourceInCooldown
	for i := 1; i <= 2; i++ {
		_, err := at.SearchAnime(context.Background(), "TestAnime")
		if err == nil {
			t.Fatalf("attempt %d: expected EOF error", i)
		}
		if errors.Is(err, ErrSourceInCooldown) {
			t.Fatalf("attempt %d: did not expect ErrSourceInCooldown yet: %v", i, err)
		}
	}

	// 3rd EOF triggers cooldown AND wraps ErrSourceInCooldown, so MultiSource does NOT log double warning
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	ms := &MultiSource{sources: []core.Source{at}}
	_, err := ms.SearchAnime(context.Background(), "TestAnime")
	if !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("3rd EOF should wrap ErrSourceInCooldown, got %v", err)
	}
	if !at.IsInCooldown() {
		t.Fatal("expected AnimeTosho to be in cooldown after 3rd EOF")
	}
	logged := logBuf.String()
	if !strings.Contains(logged, "进入冷却") {
		t.Fatalf("expected cooldown log, got %q", logged)
	}
	if strings.Contains(logged, "资源站 [AnimeTosho] 搜索失败") {
		t.Fatalf("did not expect duplicate MultiSource failure warning, got %q", logged)
	}
	if hits.Load() != 3 {
		t.Fatalf("expected 3 hits, got %d", hits.Load())
	}
}

func TestPhase33_ACGRipNyaaAnimeTosho_AvailableAndHistory(t *testing.T) {
	const rssXML = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
<item>
  <title>[Sub] Offline Show - 01 [1080p]</title>
  <link>https://example.test/t/1</link>
  <pubDate>Mon, 28 Dec 2026 00:00:00 +0000</pubDate>
  <enclosure url="https://example.test/1.torrent" length="1048576" type="application/x-bittorrent" />
</item>
</channel></rss>`

	var status atomic.Int32
	status.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := int(status.Load())
		w.WriteHeader(code)
		if r.Method == http.MethodGet && code == http.StatusOK {
			_, _ = w.Write([]byte(rssXML))
		}
	}))
	defer srv.Close()

	rewriteClient := &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := *r.URL
			u.Scheme = "http"
			u.Host = strings.TrimPrefix(srv.URL, "http://")
			req2 := r.Clone(r.Context())
			req2.URL = &u
			req2.Host = u.Host
			return http.DefaultTransport.RoundTrip(req2)
		}),
	}
	errClient := &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("offline")
		}),
	}

	// ACGRIP
	acg := NewACGRIPSource("")
	acg.httpClient = rewriteClient
	if acg.Name() != "ACG.RIP" || !acg.IsAvailable(context.Background()) {
		t.Fatal("expected ACGRIP available")
	}
	items, err := acg.FetchHistory(context.Background(), "", core.Filter{Titles: []string{"Offline Show"}})
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 ACGRIP history item, got %d err=%v", len(items), err)
	}
	status.Store(http.StatusInternalServerError)
	if acg.IsAvailable(context.Background()) {
		t.Fatal("expected ACGRIP unavailable on 500")
	}
	acg.httpClient = errClient
	if acg.IsAvailable(context.Background()) {
		t.Fatal("expected ACGRIP unavailable on error")
	}

	// Nyaa
	status.Store(http.StatusOK)
	nyaa := NewNyaaSource("")
	nyaa.httpClient = rewriteClient
	if nyaa.Name() != "Nyaa" || !nyaa.IsAvailable(context.Background()) {
		t.Fatal("expected Nyaa available")
	}
	items, err = nyaa.FetchHistory(context.Background(), "", core.Filter{Titles: []string{"Offline Show"}})
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 Nyaa history item, got %d err=%v", len(items), err)
	}
	status.Store(http.StatusServiceUnavailable)
	if nyaa.IsAvailable(context.Background()) {
		t.Fatal("expected Nyaa unavailable on 503")
	}
	nyaa.httpClient = errClient
	if nyaa.IsAvailable(context.Background()) {
		t.Fatal("expected Nyaa unavailable on error")
	}

	// AnimeTosho
	status.Store(http.StatusOK)
	at := NewAnimeToshoSource("")
	at.httpClient = rewriteClient
	if !at.IsAvailable(context.Background()) {
		t.Fatal("expected AnimeTosho available")
	}
	items, err = at.FetchHistory(context.Background(), "", core.Filter{Titles: []string{"Offline Show"}})
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 AnimeTosho history item, got %d err=%v", len(items), err)
	}
	// Put AnimeTosho into cooldown -> IsAvailable returns false immediately
	at.mu.Lock()
	at.cooldownUntil = time.Now().Add(time.Minute)
	at.mu.Unlock()
	if at.IsAvailable(context.Background()) {
		t.Fatal("expected AnimeTosho unavailable during cooldown")
	}
	at.mu.Lock()
	at.cooldownUntil = time.Time{}
	at.mu.Unlock()
	at.httpClient = errClient
	if at.IsAvailable(context.Background()) {
		t.Fatal("expected AnimeTosho unavailable on transport error")
	}
}

func TestPhase33_MultiSource_MethodsAndMikanFrom(t *testing.T) {
	s1 := &p33StubSource{
		name:      "Stub1",
		avail:     false,
		rssItems:  []core.TorrentItem{{Title: "R1", URL: "https://ex/r1"}},
		histItems: []core.TorrentItem{{Title: "H1", URL: "https://ex/h1"}},
	}
	s2 := &p33StubSource{
		name:      "Stub2",
		avail:     true,
		histItems: []core.TorrentItem{{Title: "H1-dup", URL: "https://ex/h1"}, {Title: "H2", URL: "https://ex/h2"}},
	}

	ms := &MultiSource{}
	if ms.Name() != "MultiSource" {
		t.Fatalf("unexpected name: %s", ms.Name())
	}
	if ms.IsAvailable(context.Background()) {
		t.Fatal("expected empty MultiSource unavailable")
	}
	if items, err := ms.FetchRSS(context.Background(), "https://ex/rss"); err != nil || items != nil {
		t.Fatalf("expected nil on empty FetchRSS, got %v %v", items, err)
	}

	ms.AddSource(s1)
	if ms.IsAvailable(context.Background()) {
		t.Fatal("expected unavailable when only s1 is down")
	}
	if items, err := ms.FetchRSS(context.Background(), "https://ex/rss"); err != nil || len(items) != 1 {
		t.Fatalf("expected fallback to first source, got %v %v", items, err)
	}

	ms.AddSource(s2)
	if !ms.IsAvailable(context.Background()) {
		t.Fatal("expected available when s2 is up")
	}
	hist, err := ms.FetchHistory(context.Background(), "123", core.Filter{PreferSubgroup: "Sub"})
	if err != nil || len(hist) != 2 {
		t.Fatalf("expected 2 deduped history items, got %d err=%v", len(hist), err)
	}

	// MikanFrom found & nil
	if MikanFrom(nil) != nil {
		t.Fatal("expected nil for nil source")
	}
	if MikanFrom(ms) != nil {
		t.Fatal("expected nil when no MikanSource attached")
	}
	mikan := NewMikanSource("mikan.test", "", nil)
	if MikanFrom(mikan) != mikan {
		t.Fatal("expected direct MikanSource match")
	}
	ms.AddSource(mikan)
	if MikanFrom(ms) != mikan {
		t.Fatal("expected MikanFrom to find MikanSource inside MultiSource")
	}
}

func TestPhase33_LoadCustomPatternsAndHTMLFixtures(t *testing.T) {
	defer func() { _ = SetCustomRegexPatterns(nil) }()

	// Empty settings
	LoadCustomPatternsFromSettings(func(string) (string, bool) { return "", false })

	// Valid custom regex
	LoadCustomPatternsFromSettings(func(key string) (string, bool) {
		if key == "custom_regex_0" {
			return `CustomEp(\d+)`, true
		}
		return "", false
	})

	// Invalid regex tolerance (should log and not panic)
	LoadCustomPatternsFromSettings(func(key string) (string, bool) {
		if key == "custom_regex_0" {
			return `[unclosed`, true
		}
		return "", false
	})

	// parseMikanSeasonHTML
	seasonHTML := `<ul>
		<li>
			<span class="b-lazy" data-src="/images/cover1.jpg"></span>
			<a class="an-text" href="/Home/Bangumi/1001">Frieren Beyond</a>
		</li>
		<li>
			<span class="b-lazy" data-src="https://cdn.test/cover2.jpg"></span>
			<a class="an-text" href="/Home/Bangumi/1002">Other Anime</a>
		</li>
		<li><a class="an-text" href=""></a></li>
	</ul>`
	allSeason := parseMikanSeasonHTML(seasonHTML, "mikan.test", "")
	if len(allSeason) != 2 || allSeason[0].BangumiID != "1001" || allSeason[0].CoverURL != "https://mikan.test/images/cover1.jpg" {
		t.Fatalf("unexpected season parse: %+v", allSeason)
	}
	filteredSeason := parseMikanSeasonHTML(seasonHTML, "mikan.test", "frieren")
	if len(filteredSeason) != 1 || filteredSeason[0].BangumiID != "1001" {
		t.Fatalf("unexpected filtered season parse: %+v", filteredSeason)
	}

	// parseMikanDetailHTML + extractTorrentTable (both data-anchor and a[name] branches)
	detailHTML := `
	<div class="leftbar-item">
		<a class="subgroup-name" data-anchor="#sg1">LoliHouse</a>
	</div>
	<div class="leftbar-item">
		<a class="subgroup-name" data-anchor="#sg-missing">NoTableSub</a>
	</div>
	<div class="leftbar-item">
		<a class="subgroup-name">DirectAnchorSub</a>
		<a name="direct1"></a>
		<table><tbody>
			<tr>
				<td><a href="/Home/Episode/1">[DirectAnchorSub] Show - 01 [1080p]</a><a data-clipboard-text="magnet:?xt=urn:btih:1111"></a></td>
				<td>450.5 MB</td>
				<td>2026/12/28 10:00</td>
				<td><a href="/Download/1.torrent">dl</a></td>
			</tr>
			<tr><td><a href="#">   </a></td></tr>
			<tr>
				<td><a href="/Home/Episode/2">[DirectAnchorSub] Show - 02 [720p CAM]</a><a data-clipboard-text="magnet:?xt=urn:btih:2222"></a></td>
				<td>bad-size</td>
				<td>2026/12/28 11:00</td>
			</tr>
		</tbody></table>
	</div>
	<div id="sg1"></div>
	<div class="episode-table">
		<table><tbody>
			<tr>
				<td><a href="/Home/Episode/3">[LoliHouse] Show - 03 [1080p]</a><a data-clipboard-text="magnet:?xt=urn:btih:3333"></a></td>
				<td>1.2 GB</td>
				<td>2026/12/28 12:00</td>
				<td><a href="/Download/3.torrent">dl</a></td>
			</tr>
		</tbody></table>
	</div>
	<div id="sg-missing"></div>`

	detailItems := parseMikanDetailHTML(detailHTML, core.Filter{
		IncludeKeywords: []string{"1080p"},
		ExcludeKeywords: []string{"CAM"},
	}, "mikan.test")
	if len(detailItems) != 2 {
		t.Fatalf("expected 2 detail items, got %d: %+v", len(detailItems), detailItems)
	}

	// PreferSubgroup & AllowedSubgroups filtering
	onlyLoli := parseMikanDetailHTML(detailHTML, core.Filter{
		PreferSubgroup:   "LoliHouse",
		AllowedSubgroups: []string{"LoliHouse"},
	}, "mikan.test")
	if len(onlyLoli) != 1 || !strings.Contains(onlyLoli[0].Title, "LoliHouse") {
		t.Fatalf("expected 1 LoliHouse item, got %+v", onlyLoli)
	}
	noneAllowed := parseMikanDetailHTML(detailHTML, core.Filter{
		AllowedSubgroups: []string{"NonExistent"},
	}, "mikan.test")
	if len(noneAllowed) != 0 {
		t.Fatalf("expected 0 items when subgroup disallowed, got %d", len(noneAllowed))
	}
}

func TestPhase33_MikanCacheDeleteScheduleAndMirrorLatency(t *testing.T) {
	// boundedTTLCache deleteKey
	c := newBoundedTTLCache[string](4, time.Minute)
	c.set("k1", "v1")
	c.deleteKey("k1")
	if _, ok := c.get("k1"); ok {
		t.Fatal("expected k1 deleted")
	}
	c.deleteKey("missing") // no-op

	// FetchWeekSchedule (explicit + auto-fallback + cache hit)
	const schedHTML = `<div class="sk-bangumi" data-dayofweek="1">
		<ul class="list-inline an-ul">
			<li>
				<span class="b-lazy" data-src="/images/b1.jpg" data-bangumiid="2001"></span>
				<a class="an-text" href="/Home/Bangumi/2001">Monday Show</a>
			</li>
		</ul>
	</div>`
	var reqCount atomic.Int32
	m := NewMikanSource("mikan.test", "", nil)
	m.mirrorDomains = []string{"mirror1.test", "mirror2.test"}
	m.mirrorClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			reqCount.Add(1)
			if r.Method == http.MethodHead {
				if strings.Contains(r.URL.Host, "mirror2") {
					return nil, io.EOF
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(schedHTML)),
			}, nil
		}),
	}
	m.httpClient = m.mirrorClient

	days, err := m.FetchWeekSchedule(context.Background(), 2026, 4)
	if err != nil || len(days) == 0 {
		t.Fatalf("expected week schedule items, got %v err=%v", days, err)
	}
	// Auto season fallback (year=0, season=0)
	daysAuto, err := m.FetchWeekSchedule(context.Background(), 0, 0)
	if err != nil || len(daysAuto) == 0 {
		t.Fatalf("expected auto week schedule items, got %v err=%v", daysAuto, err)
	}

	// TestLatency & BestDomain
	latencies := m.TestLatency(context.Background())
	if len(latencies) != 3 {
		t.Fatalf("expected 3 latency results, got %d: %+v", len(latencies), latencies)
	}
	best := BestDomain([]MirrorLatency{
		{Domain: "bad.test", Latency: 5, OK: false},
		{Domain: "slow.test", Latency: 120, OK: true},
		{Domain: "fast.test", Latency: 25, OK: true},
	}, "fallback.test")
	if best != "fast.test" {
		t.Fatalf("expected fast.test, got %s", best)
	}
	if BestDomain([]MirrorLatency{{Domain: "bad.test", Latency: 5, OK: false}}, "fallback.test") != "fallback.test" {
		t.Fatal("expected fallback when all mirrors failed")
	}
}
