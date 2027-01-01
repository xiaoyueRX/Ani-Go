package mediasync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

type partialAlignStubAdapter struct {
	calls     int
	lastItems []StateAlignItem
}

func (a *partialAlignStubAdapter) Type() AdapterType { return AdapterEmby }
func (a *partialAlignStubAdapter) Name() string      { return "partial-emby" }
func (a *partialAlignStubAdapter) TestConnection(context.Context) ConnectionTestResult {
	return ConnectionTestResult{Adapter: AdapterEmby, OK: true}
}
func (a *partialAlignStubAdapter) FetchWatchedEpisodes(context.Context) ([]WatchedEpisode, error) {
	return nil, nil
}
func (a *partialAlignStubAdapter) AlignWatchedState(_ context.Context, items []StateAlignItem) (StateAlignResult, error) {
	a.calls++
	a.lastItems = append([]StateAlignItem(nil), items...)
	if a.calls == 1 {
		return StateAlignResult{
			Supported:      true,
			Applied:        2,
			AppliedIndices: []int{1, 2},
			Skipped:        1,
			Warnings:       []string{"E1 failed"},
		}, nil
	}
	var allIdx []int
	for i := range items {
		allIdx = append(allIdx, i)
	}
	return StateAlignResult{
		Supported:      true,
		Applied:        len(items),
		AppliedIndices: allIdx,
	}, nil
}

func TestPhase96A_PartialAlignHistoryRecordsOnlySucceeded(t *testing.T) {
	db := newTestDB(t)
	sub := database.Subscription{
		TitleCN:   "芙莉莲",
		TitleJP:   "葬送のフリーレン",
		TitleEN:   "Frieren",
		Season:    1,
		MetadataProvider: "BGM.tv",
		MetadataID:       "400602",
		BangumiID:        "400602",
		TMDBID:    "209867",
	}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	adapter := &partialAlignStubAdapter{}
	bgm := &syncBGMStub{
		hasToken: true,
		episodes: map[string][]metadata.BGMUserEpisode{
			"400602": {
				{EpisodeID: 101, SubjectID: 400602, Ep: 1, Sort: 1, UserStatus: 2},
				{EpisodeID: 102, SubjectID: 400602, Ep: 2, Sort: 2, UserStatus: 2},
				{EpisodeID: 103, SubjectID: 400602, Ep: 3, Sort: 3, UserStatus: 2},
			},
		},
	}
	cfg := Config{Adapter: AdapterEmby, SyncDirection: DirectionBidirectional}
	report1, err := RunSync(context.Background(), db, cfg, adapter, bgm)
	if err != nil {
		t.Fatalf("first RunSync err: %v", err)
	}
	if report1.AlignedToMedia != 2 {
		t.Fatalf("expected AlignedToMedia=2, got %d", report1.AlignedToMedia)
	}
	if len(adapter.lastItems) != 3 || len(adapter.lastItems[0].AltTitles) != 3 {
		t.Fatalf("expected AltTitles populated on StateAlignItem, got %+v", adapter.lastItems)
	}
	var rows []database.MediaSyncHistory
	if err := db.Where("direction = ?", "bgm_to_media").Order("episode ASC").Find(&rows).Error; err != nil {
		t.Fatalf("query history: %v", err)
	}
	if len(rows) != 2 || rows[0].Episode != 2 || rows[1].Episode != 3 {
		t.Fatalf("expected only E2 and E3 recorded in history, got %+v", rows)
	}

	report2, err := RunSync(context.Background(), db, cfg, adapter, bgm)
	if err != nil {
		t.Fatalf("second RunSync err: %v", err)
	}
	if len(adapter.lastItems) != 1 || adapter.lastItems[0].Episode != 1 {
		t.Fatalf("expected retry to only include E1, got %+v", adapter.lastItems)
	}
	if report2.AlignedToMedia != 1 {
		t.Fatalf("expected AlignedToMedia=1 on retry, got %d", report2.AlignedToMedia)
	}
}

func TestPhase96A_EmbyFindEpisodeAltTitleAndProviderID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "u1"}})
		case r.URL.Path == "/Users/u1/Items":
			term := r.URL.Query().Get("SearchTerm")
			switch term {
			case "Frieren":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"Id": "ep-en-1", "SeriesName": "Frieren", "ParentIndexNumber": 1, "IndexNumber": 1},
					},
				})
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{
							"Id":                "ep-pid-2",
							"SeriesName":        "Completely Localized Name",
							"ParentIndexNumber": 1,
							"IndexNumber":       2,
							"ProviderIds":       map[string]string{"Tmdb": "209867"},
						},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{}})
			}
		case strings.HasPrefix(r.URL.Path, "/Users/u1/PlayedItems/"):
			id := strings.TrimPrefix(r.URL.Path, "/Users/u1/PlayedItems/")
			if id == "ep-fail-0" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ad := NewEmbyAdapter(Config{Adapter: AdapterEmby, URL: srv.URL, Token: "tok", UserID: "u1"}, srv.Client())
	res, err := ad.AlignWatchedState(context.Background(), []StateAlignItem{
		{ExternalID: "ep-fail-0", SeriesTitle: "Fail", Season: 1, Episode: 1},
		{SeriesTitle: "芙莉莲", AltTitles: []string{"芙莉莲", "Frieren"}, Season: 1, Episode: 1},
		{SeriesTitle: "不存在译名", TMDBID: "209867", Season: 1, Episode: 2},
	})
	if err != nil {
		t.Fatalf("AlignWatchedState err: %v", err)
	}
	if res.Applied != 2 || res.Skipped != 1 {
		t.Fatalf("expected Applied=2 Skipped=1, got %+v", res)
	}
	if len(res.AppliedIndices) != 2 || res.AppliedIndices[0] != 1 || res.AppliedIndices[1] != 2 {
		t.Fatalf("expected AppliedIndices=[1 2], got %+v", res.AppliedIndices)
	}
}
