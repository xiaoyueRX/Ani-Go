package mediasync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

type phase19AlignAdapter struct {
	watched     []WatchedEpisode
	alignResult StateAlignResult
	alignErr    error
	alignCalls  atomic.Int32
}

func (a *phase19AlignAdapter) Type() AdapterType { return AdapterEmby }
func (a *phase19AlignAdapter) Name() string      { return "phase19-stub" }
func (a *phase19AlignAdapter) TestConnection(context.Context) ConnectionTestResult {
	return ConnectionTestResult{Adapter: AdapterEmby, OK: true}
}
func (a *phase19AlignAdapter) FetchWatchedEpisodes(context.Context) ([]WatchedEpisode, error) {
	return a.watched, nil
}
func (a *phase19AlignAdapter) AlignWatchedState(context.Context, []StateAlignItem) (StateAlignResult, error) {
	a.alignCalls.Add(1)
	return a.alignResult, a.alignErr
}

func TestPhase19_RunSyncBidirectionalAlignBranchesAnd401(t *testing.T) {
	// 1. AlignWatchedState returns Applied < len -> writes warning
	t.Run("partial_apply_warning", func(t *testing.T) {
		db := newTestDB(t)
		sub := database.Subscription{TitleCN: "Frieren", BangumiID: "20001", MetadataProvider: "BGM.tv", MetadataID: "20001", Season: 1}
		if err := db.Create(&sub).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "downloaded"}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "downloaded"}).Error; err != nil {
			t.Fatal(err)
		}
		adapter := &phase19AlignAdapter{
			alignResult: StateAlignResult{Supported: true, Applied: 1, Warnings: []string{"item 2 missing"}},
		}
		bgm := &syncBGMStub{
			hasToken: true,
			episodes: map[string][]metadata.BGMUserEpisode{
				"20001": {
					{EpisodeID: 101, SubjectID: 20001, Type: 0, Ep: 1, Sort: 1, UserStatus: 2},
					{EpisodeID: 102, SubjectID: 20001, Type: 0, Ep: 2, Sort: 2, UserStatus: 2},
				},
			},
		}
		_ = RecordOAuthValidStatus(db, "u", 1)
		rep, err := RunSync(context.Background(), db, Config{Adapter: AdapterEmby, SyncDirection: DirectionBidirectional}, adapter, bgm)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if rep.PulledFromBGM != 2 {
			t.Fatalf("expected PulledFromBGM=2, got %d", rep.PulledFromBGM)
		}
		if rep.AlignedToMedia != 1 {
			t.Fatalf("expected AlignedToMedia=1, got %d", rep.AlignedToMedia)
		}
		if len(rep.Warnings) == 0 {
			t.Fatalf("expected warnings for partial align, got none")
		}
	})

	// 2. AlignWatchedState returns Supported=false
	t.Run("unsupported_align", func(t *testing.T) {
		db := newTestDB(t)
		sub := database.Subscription{TitleCN: "Frieren", BangumiID: "20002", MetadataProvider: "BGM.tv", MetadataID: "20002", Season: 1}
		_ = db.Create(&sub).Error
		_ = db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "downloaded"}).Error
		adapter := &phase19AlignAdapter{
			alignResult: StateAlignResult{Supported: false},
		}
		bgm := &syncBGMStub{
			hasToken: true,
			episodes: map[string][]metadata.BGMUserEpisode{
				"20002": {
					{EpisodeID: 201, SubjectID: 20002, Type: 0, Ep: 1, Sort: 1, UserStatus: 2},
				},
			},
		}
		_ = RecordOAuthValidStatus(db, "u", 1)
		rep, err := RunSync(context.Background(), db, Config{Adapter: AdapterEmby, SyncDirection: DirectionBidirectional}, adapter, bgm)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if rep.AlignedToMedia != 0 {
			t.Fatalf("expected AlignedToMedia=0, got %d", rep.AlignedToMedia)
		}
	})

	// 3. AlignWatchedState returns error -> written to Warnings
	t.Run("align_error_recorded_in_warnings", func(t *testing.T) {
		db := newTestDB(t)
		sub := database.Subscription{TitleCN: "Frieren", BangumiID: "20003", MetadataProvider: "BGM.tv", MetadataID: "20003", Season: 1}
		_ = db.Create(&sub).Error
		_ = db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "downloaded"}).Error
		adapter := &phase19AlignAdapter{
			alignErr: errors.New("media align boom"),
		}
		bgm := &syncBGMStub{
			hasToken: true,
			episodes: map[string][]metadata.BGMUserEpisode{
				"20003": {
					{EpisodeID: 301, SubjectID: 20003, Type: 0, Ep: 1, Sort: 1, UserStatus: 2},
				},
			},
		}
		_ = RecordOAuthValidStatus(db, "u", 1)
		rep, err := RunSync(context.Background(), db, Config{Adapter: AdapterEmby, SyncDirection: DirectionBidirectional}, adapter, bgm)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		found := false
		for _, w := range rep.Warnings {
			if strings.Contains(w, "media align boom") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected warning containing align error, got %v", rep.Warnings)
		}
	})

	// 4. Reverse pull encounters ErrBGMUnauthorized (401) -> marks expired & aborts
	t.Run("reverse_pull_401_aborts", func(t *testing.T) {
		db := newTestDB(t)
		_ = db.Create(&database.Subscription{TitleCN: "SubA", BangumiID: "20004", MetadataProvider: "BGM.tv", MetadataID: "20004", Season: 1}).Error
		_ = db.Create(&database.Subscription{TitleCN: "SubB", BangumiID: "20005", MetadataProvider: "BGM.tv", MetadataID: "20005", Season: 1}).Error
		adapter := &phase19AlignAdapter{}
		bgm := &syncBGMStub{
			hasToken:    true,
			episodesErr: metadata.ErrBGMUnauthorized,
		}
		_ = RecordOAuthValidStatus(db, "u", 1)
		rep, err := RunSync(context.Background(), db, Config{Adapter: AdapterEmby, SyncDirection: DirectionBidirectional}, adapter, bgm)
		if err != nil {
			t.Fatalf("expected graceful abort, got %v", err)
		}
		if rep.BGMTokenStatus != BGMTokenStatusExpired {
			t.Fatalf("expected expired status, got %q", rep.BGMTokenStatus)
		}
		if adapter.alignCalls.Load() != 0 {
			t.Fatalf("expected no align calls after 401")
		}
	})
}

func TestPhase19_HelpersAndListHistoryBounds(t *testing.T) {
	// findBGMEpisodeByNumber skips Type != 0 (SP)
	eps := []metadata.BGMUserEpisode{
		{EpisodeID: 1, Type: 1, Ep: 1, Sort: 1}, // SP
		{EpisodeID: 2, Type: 0, Ep: 1, Sort: 1}, // main
	}
	got, ok := findBGMEpisodeByNumber(eps, 1)
	if !ok || got.EpisodeID != 2 {
		t.Fatalf("expected main episode ID=2, got ok=%v id=%d", ok, got.EpisodeID)
	}
	if sp, ok := findBGMEpisodeByNumber(eps[:1], 1); !ok || sp.EpisodeID != 1 {
		t.Fatalf("expected SP fallback EpisodeID=1, got ok=%v id=%d", ok, sp.EpisodeID)
	}

	// markLocalEpisodeWatched idempotency
	db := newTestDB(t)
	sub := database.Subscription{TitleCN: "Idem", BangumiID: "30001", Season: 1}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "downloaded"}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if !markLocalEpisodeWatched(db, sub.ID, 1, 1, &now) {
		t.Fatal("first markLocalEpisodeWatched should return true")
	}
	if markLocalEpisodeWatched(db, sub.ID, 1, 1, &now) {
		t.Fatal("second markLocalEpisodeWatched on already-watched episode should return false")
	}

	// ListHistory bounds: nil db, limit <= 0, limit > 200
	rows, err := ListHistory(nil, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("expected empty slice for nil db, got %v, %v", rows, err)
	}
	for i := 0; i < 3; i++ {
		recordSyncHistory(db, database.MediaSyncHistory{
			SyncKey:   "k" + string(rune('a'+i)),
			Direction: "push",
			Adapter:   "emby",
			Status:    "synced",
		})
	}
	if r, err := ListHistory(db, 0); err != nil || len(r) != 3 {
		t.Fatalf("expected 3 rows with limit=0 clamp, got len=%d err=%v", len(r), err)
	}
	if r, err := ListHistory(db, 999); err != nil || len(r) != 3 {
		t.Fatalf("expected 3 rows with limit=999 clamp, got len=%d err=%v", len(r), err)
	}
}

func TestPhase19_EmbyResolveUserIDPaginationAndAlign(t *testing.T) {
	// 1. Explicit UserID
	a := NewEmbyAdapter(Config{URL: "http://unused", UserID: "explicit-id"}, &http.Client{}).(*embyLikeAdapter)
	if id, err := a.resolveUserID(context.Background(), "http://unused"); err != nil || id != "explicit-id" {
		t.Fatalf("expected explicit-id, got %q err=%v", id, err)
	}

	// 2. Empty /Users array returns error
	emptySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer emptySrv.Close()
	aEmpty := NewEmbyAdapter(Config{URL: emptySrv.URL, Token: "t"}, emptySrv.Client()).(*embyLikeAdapter)
	if _, err := aEmpty.resolveUserID(context.Background(), emptySrv.URL); err == nil {
		t.Fatal("expected error for empty /Users array")
	}

	// 3. Case-insensitive Username match & fallback to users[0].ID
	usersSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"Id":"u1","Name":"Admin"},{"Id":"u2","Name":"Alice"}]`))
	}))
	defer usersSrv.Close()
	aMatch := NewEmbyAdapter(Config{URL: usersSrv.URL, Token: "t", Username: "aLiCe"}, usersSrv.Client()).(*embyLikeAdapter)
	if id, err := aMatch.resolveUserID(context.Background(), usersSrv.URL); err != nil || id != "u2" {
		t.Fatalf("expected u2, got %q err=%v", id, err)
	}
	aFallback := NewEmbyAdapter(Config{URL: usersSrv.URL, Token: "t", Username: "missing"}, usersSrv.Client()).(*embyLikeAdapter)
	if id, err := aFallback.resolveUserID(context.Background(), usersSrv.URL); err != nil || id != "u1" {
		t.Fatalf("expected fallback u1, got %q err=%v", id, err)
	}

	// 4. Multi-page FetchWatchedEpisodes + AlignWatchedState fallback lookup + partial 500 warning
	var playedCalls atomic.Int32
	fullSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/Users":
			_, _ = w.Write([]byte(`[{"Id":"u1","Name":"Admin"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/Users/u1/Items":
			if r.URL.Query().Get("SearchTerm") != "" {
				// findEpisodeItemID lookup
				_, _ = w.Write([]byte(`{"Items":[{"Id":"found-ep-99","SeriesName":"ShowX","ParentIndexNumber":1,"IndexNumber":2}]}`))
				return
			}
			start := r.URL.Query().Get("StartIndex")
			if start == "0" || start == "" {
				_, _ = w.Write([]byte(`{"TotalRecordCount":2,"Items":[{"Id":"ep1","SeriesName":"ShowA","ParentIndexNumber":1,"IndexNumber":1,"UserData":{"Played":true}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"TotalRecordCount":2,"Items":[{"Id":"ep2","SeriesName":"ShowA","ParentIndexNumber":1,"IndexNumber":2,"UserData":{"Played":true}}]}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/Users/u1/PlayedItems/"):
			n := playedCalls.Add(1)
			if n == 2 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer fullSrv.Close()

	adapter := NewEmbyAdapter(Config{URL: fullSrv.URL, Token: "k", UserID: "u1"}, fullSrv.Client())
	watched, err := adapter.FetchWatchedEpisodes(context.Background())
	if err != nil {
		t.Fatalf("FetchWatchedEpisodes err: %v", err)
	}
	if len(watched) != 2 {
		t.Fatalf("expected 2 watched items across pages, got %d", len(watched))
	}

	res, err := adapter.AlignWatchedState(context.Background(), []StateAlignItem{
		{ExternalID: "direct-ep-1", SeriesTitle: "ShowX", Season: 1, Episode: 1},
		{ExternalID: "", SeriesTitle: "ShowX", Season: 1, Episode: 2},
	})
	if err != nil {
		t.Fatalf("AlignWatchedState err: %v", err)
	}
	if res.Applied != 1 || len(res.Warnings) == 0 {
		t.Fatalf("expected Applied=1 with warning on 500, got %+v", res)
	}

	// 5. Context cancelled exits early
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = adapter.AlignWatchedState(cancelCtx, []StateAlignItem{
		{ExternalID: "direct-ep-1", SeriesTitle: "ShowX", Season: 1, Episode: 1},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestPhase19_FnMediaEnvelopesTimestampsAndSQLiteDSN(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantErr bool
		wantLen int
	}{
		{name: "data_list", body: `{"data":{"list":[{"title":"Show","season":1,"episode":1,"progress":100,"updated_at":1700000000000}]}}`, wantLen: 1},
		{name: "data_items", body: `{"data":{"items":[{"title":"Show","season":1,"episode":2,"progress":100,"updated_at":1700000000}]}}`, wantLen: 1},
		{name: "top_array", body: `[{"title":"Show","season":1,"episode":3,"progress":100,"updated_at":"2026-12-27T12:00:00Z"}]`, wantLen: 1},
		{name: "invalid_json", body: `{bad json`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, err := parseFnMediaPlayListJSON([]byte(tc.body), 85)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error for invalid json")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if len(items) != tc.wantLen {
				t.Fatalf("expected %d items, got %d (%s)", tc.wantLen, len(items), string(mustJSON(items)))
			}
		})
	}

	if parseFlexibleTime("1700000000000") == nil {
		t.Fatal("expected ms timestamp to parse")
	}
	if parseFlexibleTime("1700000000") == nil {
		t.Fatal("expected sec timestamp to parse")
	}
	if parseFlexibleTime("2026-12-27T12:00:00Z") == nil {
		t.Fatal("expected RFC3339 timestamp to parse")
	}

	dsn := buildReadOnlySQLiteDSN("/tmp/my db?v=1.sqlite")
	if !strings.HasPrefix(dsn, "file:") || !strings.Contains(dsn, "mode=ro") {
		t.Fatalf("unexpected DSN: %q", dsn)
	}
	if strings.Contains(dsn, "my db?v=1") {
		t.Fatalf("expected space and '?' to be escaped in DSN, got %q", dsn)
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
