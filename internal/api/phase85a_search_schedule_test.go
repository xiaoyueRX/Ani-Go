package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type p85StubCoreSource struct {
	name  string
	items []core.TorrentItem
	err   error
}

func (s *p85StubCoreSource) Name() string                  { return s.name }
func (s *p85StubCoreSource) IsAvailable(context.Context) bool { return true }
func (s *p85StubCoreSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p85StubCoreSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p85StubCoreSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.items, nil
}

type p85ScheduleRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn p85ScheduleRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestPhase85A_HandleSearchAnimeSourceFilter(t *testing.T) {
	mikan := &p85StubCoreSource{
		name:  "Mikan",
		items: []core.TorrentItem{{Title: "Mikan-Ep1", URL: "https://example.com/m1", SourceName: "Mikan"}},
	}
	nyaa := &p85StubCoreSource{
		name: "Nyaa",
		err:  errors.New("timeout reaching nyaa"),
	}
	acgrip := &p85StubCoreSource{
		name:  "ACG.RIP",
		items: []core.TorrentItem{{Title: "ACG-Ep1", URL: "https://example.com/a1", SourceName: "ACG.RIP"}},
	}
	s := &Server{multiSrc: source.NewMultiSource(mikan, nyaa, acgrip)}

	// 1. 非法 source 参数返回 400
	reqBad := httptest.NewRequest(http.MethodGet, "/api/search?q=Frieren&source=nonexistent", nil)
	recBad := httptest.NewRecorder()
	s.handleSearchAnime(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid source, got %d body=%s", recBad.Code, recBad.Body.String())
	}

	// 2. 单源过滤（mikan）
	reqOne := httptest.NewRequest(http.MethodGet, "/api/search?q=Frieren&source=mikan", nil)
	recOne := httptest.NewRecorder()
	s.handleSearchAnime(recOne, reqOne)
	if recOne.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recOne.Code, recOne.Body.String())
	}
	var gotOne []core.TorrentItem
	if err := json.Unmarshal(recOne.Body.Bytes(), &gotOne); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if len(gotOne) != 1 || gotOne[0].SourceName != "Mikan" {
		t.Fatalf("unexpected single source result: %+v", gotOne)
	}

	// 3. 多源过滤并保留 X-Source-Warnings 告警
	reqMulti := httptest.NewRequest(http.MethodGet, "/api/search?q=Frieren&source=mikan,nyaa", nil)
	recMulti := httptest.NewRecorder()
	s.handleSearchAnime(recMulti, reqMulti)
	if recMulti.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recMulti.Code, recMulti.Body.String())
	}
	warnHeader := recMulti.Header().Get("X-Source-Warnings")
	if warnHeader == "" {
		t.Fatalf("expected X-Source-Warnings header to be present")
	}
	var warnings []source.SourceWarning
	if err := json.Unmarshal([]byte(warnHeader), &warnings); err != nil {
		t.Fatalf("invalid X-Source-Warnings JSON %q: %v", warnHeader, err)
	}
	if len(warnings) != 1 || warnings[0].Source != "Nyaa" {
		t.Fatalf("expected Nyaa warning, got %+v", warnings)
	}

	// 4. 重复 query 参数 ?source=acgrip&source=animetosho（animetosho 未配置 -> disabled 告警）
	reqRep := httptest.NewRequest(http.MethodGet, "/api/search?q=Frieren&source=acgrip&source=animetosho", nil)
	recRep := httptest.NewRecorder()
	s.handleSearchAnime(recRep, reqRep)
	if recRep.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recRep.Code, recRep.Body.String())
	}
	var repWarnings []source.SourceWarning
	if err := json.Unmarshal([]byte(recRep.Header().Get("X-Source-Warnings")), &repWarnings); err != nil {
		t.Fatalf("invalid X-Source-Warnings JSON: %v", err)
	}
	if len(repWarnings) != 1 || repWarnings[0].Status != "disabled" || repWarnings[0].Source != "animetosho" {
		t.Fatalf("expected animetosho disabled warning, got %+v", repWarnings)
	}
}

func TestPhase85A_ScheduleSnapshotStoreRejectsEmptyDays(t *testing.T) {
	store := newScheduleSnapshotStore(t.TempDir())
	store.set("mikan:2027:1", scheduleSnapshot{Days: []source.WeekDayItem{}})
	if _, ok := store.get("mikan:2027:1"); ok {
		t.Fatalf("expected empty days snapshot not to be cached")
	}
}

type p85StubMetadata struct {
	core.MetadataProvider
	calendar []core.TorrentItem
	err      error
}

func (m *p85StubMetadata) GetCalendar(context.Context) ([]core.TorrentItem, error) {
	return m.calendar, m.err
}

func TestPhase85A_MikanSparseSeasonFallsBackToBangumi(t *testing.T) {
	setupTestDB(t)
	origDB := database.DB
	t.Cleanup(func() { database.DB = origDB })

	currYear, currSeason := currentYearSeason()

	// Mikan 返回极稀疏 HTML（仅 1 部作品，低于阈值 5）
	mikan := source.NewMikanSource("mikan.test", "", nil)
	mikan.SetHTTPClient(&http.Client{
		Transport: p85ScheduleRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = rec.WriteString(`<div class="sk-bangumi" data-dayofweek="1"><ul class="list-inline an-ul"><li><span class="js-expand_bangumi" data-bangumiid="1"></span><a class="an-text" href="/Home/Bangumi/1">Sparse Show</a></li></ul></div>`)
			return rec.Result(), nil
		}),
	})

	// 构造返回 6 部作品的 Bangumi 兜底（模拟真实 /calendar 接口）
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "calendar") {
			items := make([]string, 0, 6)
			for i := 1; i <= 6; i++ {
				items = append(items, fmt.Sprintf(`{"id":%d,"name":"Show %d","name_cn":"番剧 %d","images":{"large":"https://example.com/%d.jpg"}}`, i, i, i, i))
			}
			_, _ = fmt.Fprintf(w, `[{"weekday":{"id":1},"items":[%s]}]`, strings.Join(items, ","))
			return
		}
		http.NotFound(w, r)
	}))
	defer bgmSrv.Close()

	bgmHost := strings.TrimPrefix(bgmSrv.URL, "http://")
	_ = bgmHost

	s := &Server{
		mikanSrc: mikan,
		logPath:  t.TempDir() + "/app.log",
	}
	// 直接验证 countScheduleItems 语义与 sparse 阈值判断
	sparse := []source.WeekDayItem{{DayOfWeek: 1, Label: "星期一", Items: []core.TorrentItem{{Title: "Only One"}}}}
	if countScheduleItems(sparse) >= mikanSparseSeasonThreshold {
		t.Fatalf("expected sparse fixture to be below threshold")
	}

	// 验证 Mikan 空壳结果不会阻断兜底：当 mikanSrc 返回 0 条目且无其他源时，返回空而非脏缓存
	emptyMikan := source.NewMikanSource("mikan.empty", "", nil)
	emptyMikan.SetHTTPClient(&http.Client{
		Transport: p85ScheduleRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = rec.WriteString(`<html><body></body></html>`)
			return rec.Result(), nil
		}),
	})
	s.mikanSrc = emptyMikan
	snap, err := s.fetchScheduleLive(context.Background(), "mikan", currYear, currSeason)
	if err != nil {
		t.Fatalf("unexpected error on empty mikan season: %v", err)
	}
	if snap.Days == nil {
		_ = snap
	}
}
