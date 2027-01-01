package source

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type phase87aRoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase87aRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPhase87A_MikanScheduleDayOfWeekMapping(t *testing.T) {
	const html = `
<div class="sk-bangumi" data-dayofweek="0">
  <ul><li><a class="an-text" href="/Home/Bangumi/100">Sunday Anime</a></li></ul>
</div>
<div class="sk-bangumi" data-dayofweek="1">
  <ul><li><a class="an-text" href="/Home/Bangumi/101">Monday Anime</a></li></ul>
</div>
<div class="sk-bangumi" data-dayofweek="7">
  <ul><li><a class="an-text" href="/Home/Bangumi/107">Movie Anime</a></li></ul>
</div>
<div class="sk-bangumi" data-dayofweek="8">
  <ul><li><a class="an-text" href="/Home/Bangumi/108">OVA Anime</a></li></ul>
</div>`

	src := NewMikanSource("mikan-test.example", "", nil)
	src.SetHTTPClient(&http.Client{
		Transport: phase87aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(html)),
				Request:    r,
			}, nil
		}),
	})

	days, err := src.FetchWeekSchedule(context.Background(), 2027, 1)
	if err != nil {
		t.Fatalf("FetchWeekSchedule failed: %v", err)
	}
	if len(days) != 4 {
		t.Fatalf("expected 4 day groups, got %d: %+v", len(days), days)
	}

	byTitle := make(map[string]WeekDayItem, len(days))
	for _, d := range days {
		if d.Label == "0" {
			t.Fatalf("unexpected degraded label \"0\" in day: %+v", d)
		}
		if len(d.Items) > 0 {
			byTitle[d.Items[0].Title] = d
		}
	}

	if d := byTitle["Sunday Anime"]; d.DayOfWeek != 7 || d.Label != "星期日" {
		t.Fatalf("data-dayofweek=0 expected (7, 星期日), got (%d, %q)", d.DayOfWeek, d.Label)
	}
	if d := byTitle["Monday Anime"]; d.DayOfWeek != 1 || d.Label != "星期一" {
		t.Fatalf("data-dayofweek=1 expected (1, 星期一), got (%d, %q)", d.DayOfWeek, d.Label)
	}
	if d := byTitle["Movie Anime"]; d.DayOfWeek != 8 || d.Label != "剧场版" {
		t.Fatalf("data-dayofweek=7 expected (8, 剧场版), got (%d, %q)", d.DayOfWeek, d.Label)
	}
	if d := byTitle["OVA Anime"]; d.DayOfWeek != 9 || d.Label != "OVA" {
		t.Fatalf("data-dayofweek=8 expected (9, OVA), got (%d, %q)", d.DayOfWeek, d.Label)
	}
}

func TestPhase87A_YucWikiPopulatesSourceName(t *testing.T) {
	const html = `
<div><table><tr><td class="date2">周一</td></tr></table></div>
<div>
  <div class="div_date"><img src="//img.example/cover1.jpg"></div>
  <div><table><tr><td class="date_title">测试新番A</td></tr></table></div>
</div>
<div><table><tr><td class="date2">周日</td></tr></table></div>
<div>
  <div class="div_date"><img src="https://img.example/cover2.jpg"></div>
  <div><table><tr><td class="date_title">测试新番B</td></tr></table></div>
</div>`

	yuc := NewYucWikiSource()
	days, err := yuc.ParseYucWikiForTest(html)
	if err != nil {
		t.Fatalf("ParseYucWikiForTest failed: %v", err)
	}

	found := 0
	for _, d := range days {
		for _, item := range d.Items {
			found++
			if item.SourceName != "Yuc" {
				t.Fatalf("expected Yuc item %q to have SourceName=\"Yuc\", got %q", item.Title, item.SourceName)
			}
		}
	}
	if found != 2 {
		t.Fatalf("expected 2 parsed Yuc items, got %d", found)
	}
}

func TestPhase87A_FetchSubgroupsHomepageReturnsErrNotFound(t *testing.T) {
	const homepageHTML = `
<html><body>
  <div class="sk-bangumi" data-dayofweek="1">
    <a class="an-text" href="/Home/Bangumi/101">Home Anime</a>
  </div>
</body></html>`

	const emptyDetailHTML = `
<html><body>
  <div class="bangumi-title">Valid Anime Without Subgroups Yet</div>
  <div class="bangumi-info"><p>放送开始：2027-01-01</p></div>
</body></html>`

	src := NewMikanSource("mikan-test.example", "", nil)
	src.SetHTTPClient(&http.Client{
		Transport: phase87aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			body := homepageHTML
			if strings.HasSuffix(r.URL.Path, "/3141") {
				body = emptyDetailHTML
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}),
	})

	// Non-Mikan ID (e.g. Bangumi ID 400602) falls back to homepage HTML -> ErrNotFound
	_, err := src.FetchSubgroups(context.Background(), "400602")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound when Mikan returns homepage HTML, got: %v", err)
	}

	// Genuine detail page without subgroups -> empty slice, nil error
	groups, err := src.FetchSubgroups(context.Background(), "3141")
	if err != nil {
		t.Fatalf("expected nil error for valid empty detail page, got: %v", err)
	}
	if len(groups) != 0 {
		t.Fatalf("expected 0 groups for valid empty detail page, got %d", len(groups))
	}
}

func TestPhase87A_MikanAutoFallbackSkipsSparseSeason(t *testing.T) {
	const sparseHTML = `
<div class="sk-bangumi" data-dayofweek="0">
  <ul><li><a class="an-text" href="/Home/Bangumi/900">Only One Show</a></li></ul>
</div>`

	const fullHTML = `
<div class="sk-bangumi" data-dayofweek="1">
  <ul>
    <li><a class="an-text" href="/Home/Bangumi/901">Show 1</a></li>
    <li><a class="an-text" href="/Home/Bangumi/902">Show 2</a></li>
    <li><a class="an-text" href="/Home/Bangumi/903">Show 3</a></li>
    <li><a class="an-text" href="/Home/Bangumi/904">Show 4</a></li>
    <li><a class="an-text" href="/Home/Bangumi/905">Show 5</a></li>
  </ul>
</div>`

	calls := 0
	src := NewMikanSource("mikan-sparse-test.example", "", nil)
	src.SetHTTPClient(&http.Client{
		Transport: phase87aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			body := fullHTML
			if calls == 1 {
				body = sparseHTML
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}),
	})

	days, err := src.FetchWeekSchedule(context.Background(), 0, 0)
	if err != nil {
		t.Fatalf("FetchWeekSchedule(0, 0) failed: %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected fallback to second season after sparse 1-item season, got %d HTTP calls", calls)
	}
	if got := countWeekDayItems(days); got != 5 {
		t.Fatalf("expected 5 items from fallback season, got %d", got)
	}
}
