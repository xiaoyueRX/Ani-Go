package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type phase87aRoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase87aRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPhase87A_HandleMikanGroups_MikanIDAnd404(t *testing.T) {
	const detailHTML = `
<html><body>
  <div class="bangumi-title">Test Anime</div>
  <div class="leftbar-item">
    <a class="subgroup-name" data-anchor="#202">LoliHouse</a>
  </div>
  <div id="202">
    <a class="mikan-rss" href="/RSS/Bangumi?bangumiId=3141&amp;subgroupid=202">RSS</a>
  </div>
</body></html>`

	const homepageHTML = `
<html><body>
  <div class="sk-bangumi" data-dayofweek="0">
    <a class="an-text" href="/Home/Bangumi/100">Home Anime</a>
  </div>
</body></html>`

	mikan := source.NewMikanSource("mikan-test.example", "", nil)
	mikan.SetHTTPClient(&http.Client{
		Transport: phase87aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			body := homepageHTML
			if strings.HasSuffix(r.URL.Path, "/3141") {
				body = detailHTML
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}),
	})

	srv := &Server{mikanSrc: mikan}

	// 1. mikan_id query param works
	req := httptest.NewRequest(http.MethodGet, "/api/mikan/groups?mikan_id=3141", nil)
	rec := httptest.NewRecorder()
	srv.handleMikanGroups(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for mikan_id=3141, got %d: %s", rec.Code, rec.Body.String())
	}
	var groups []source.SubgroupInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &groups); err != nil {
		t.Fatalf("unmarshal groups failed: %v", err)
	}
	if len(groups) != 1 || groups[0].Name != "LoliHouse" {
		t.Fatalf("unexpected groups for mikan_id=3141: %+v", groups)
	}

	// 2. bangumi_id backward-compat still works
	reqCompat := httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=3141", nil)
	recCompat := httptest.NewRecorder()
	srv.handleMikanGroups(recCompat, reqCompat)
	if recCompat.Code != http.StatusOK {
		t.Fatalf("expected 200 for bangumi_id=3141, got %d", recCompat.Code)
	}

	// 3. Invalid ID (homepage HTML) returns HTTP 404 JSON with Mikan ID hint
	req404 := httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=400602", nil)
	rec404 := httptest.NewRecorder()
	srv.handleMikanGroups(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for homepage fallback ID, got %d: %s", rec404.Code, rec404.Body.String())
	}
	var errBody errorResponse
	if err := json.Unmarshal(rec404.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("expected JSON error body for 404, got: %s", rec404.Body.String())
	}
	if !strings.Contains(errBody.Error, "Mikan") {
		t.Fatalf("expected 404 error to mention Mikan ID, got: %q", errBody.Error)
	}

	// 4. Missing both params returns 400
	req400 := httptest.NewRequest(http.MethodGet, "/api/mikan/groups", nil)
	rec400 := httptest.NewRecorder()
	srv.handleMikanGroups(rec400, req400)
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when missing params, got %d", rec400.Code)
	}
}

func TestPhase87A_NormalizeScheduleSnapshotFillsYucSourceAndSunday(t *testing.T) {
	snap := scheduleSnapshot{
		FallbackSource: "yuc",
		Days: []source.WeekDayItem{
			{
				DayOfWeek: 0,
				Label:     "0",
				Items: []core.TorrentItem{
					{Title: "Yuc Show", SourceName: ""},
				},
			},
		},
	}
	normalizeScheduleSnapshot(&snap, "mikan")
	if snap.Days[0].DayOfWeek != 7 || snap.Days[0].Label != "星期日" {
		t.Fatalf("expected normalized Sunday (7, 星期日), got (%d, %q)", snap.Days[0].DayOfWeek, snap.Days[0].Label)
	}
	if snap.Days[0].Items[0].SourceName != "Yuc" {
		t.Fatalf("expected empty Yuc item source filled as \"Yuc\", got %q", snap.Days[0].Items[0].SourceName)
	}
}
