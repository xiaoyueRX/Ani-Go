package mediasync

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

type stubMediaAdapter struct {
	watched []WatchedEpisode
}

func (a *stubMediaAdapter) Type() AdapterType { return AdapterFnMedia }
func (a *stubMediaAdapter) Name() string      { return "stub-media" }
func (a *stubMediaAdapter) TestConnection(ctx context.Context) ConnectionTestResult {
	return ConnectionTestResult{Adapter: AdapterFnMedia, OK: true}
}
func (a *stubMediaAdapter) FetchWatchedEpisodes(ctx context.Context) ([]WatchedEpisode, error) {
	return a.watched, nil
}
func (a *stubMediaAdapter) AlignWatchedState(ctx context.Context, items []StateAlignItem) (StateAlignResult, error) {
	return StateAlignResult{Supported: false}, nil
}

type syncBGMStub struct {
	hasToken    bool
	episodesErr error
	updateErr   error
	updateCalls atomic.Int32
	episodes    map[string][]metadata.BGMUserEpisode
}

func (s *syncBGMStub) HasUserToken() bool { return s.hasToken }
func (s *syncBGMStub) ValidateToken(ctx context.Context) (metadata.BGMUserProfile, int, error) {
	return metadata.BGMUserProfile{ID: 1, Username: "u"}, 200, nil
}
func (s *syncBGMStub) GetUserSubjectEpisodes(ctx context.Context, subjectID string) ([]metadata.BGMUserEpisode, error) {
	if s.episodesErr != nil {
		return nil, s.episodesErr
	}
	return s.episodes[subjectID], nil
}
func (s *syncBGMStub) EnsureSubjectCollection(ctx context.Context, subjectID string, collectionType int) error {
	return nil
}
func (s *syncBGMStub) UpdateEpisodeCollection(ctx context.Context, episodeID int, statusType int) error {
	s.updateCalls.Add(1)
	return s.updateErr
}

func TestRunSync_401AbortsAndMarksExpired(t *testing.T) {
	db := newTestDB(t)
	sub := database.Subscription{TitleCN: "测试番剧", BangumiID: "10001", Season: 1}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	ep := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatalf("create ep: %v", err)
	}

	adapter := &stubMediaAdapter{
		watched: []WatchedEpisode{
			{SeriesTitle: "测试番剧", BangumiID: "10001", Season: 1, Episode: 1, Watched: true},
			{SeriesTitle: "测试番剧", BangumiID: "10001", Season: 1, Episode: 2, Watched: true},
		},
	}
	bgm := &syncBGMStub{
		hasToken:    true,
		episodesErr: metadata.ErrBGMUnauthorized,
	}

	report, err := RunSync(context.Background(), db, Config{Adapter: AdapterFnMedia, SyncDirection: DirectionPush}, adapter, bgm)
	if err != nil {
		t.Fatalf("expected graceful abort without fatal err, got %v", err)
	}
	if report.BGMTokenStatus != BGMTokenStatusExpired {
		t.Fatalf("expected BGMTokenStatus=expired, got %q", report.BGMTokenStatus)
	}
	if bgm.updateCalls.Load() != 0 {
		t.Fatalf("expected zero update calls after 401, got %d", bgm.updateCalls.Load())
	}
	if LoadBGMTokenStatus(db, true).Status != BGMTokenStatusExpired {
		t.Fatal("expected expired status persisted in DB")
	}
}

func TestRunSync_IdempotentSkip(t *testing.T) {
	db := newTestDB(t)
	sub := database.Subscription{TitleCN: "幂等番剧", BangumiID: "20002", Season: 1}
	_ = db.Create(&sub).Error
	_ = db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1}).Error

	adapter := &stubMediaAdapter{
		watched: []WatchedEpisode{
			{SeriesTitle: "幂等番剧", BangumiID: "20002", Season: 1, Episode: 1, Watched: true},
		},
	}
	bgm := &syncBGMStub{
		hasToken: true,
		episodes: map[string][]metadata.BGMUserEpisode{
			"20002": {{EpisodeID: 9001, Ep: 1, Type: 0, UserStatus: 0}},
		},
	}

	r1, err := RunSync(context.Background(), db, Config{Adapter: AdapterFnMedia, SyncDirection: DirectionPush}, adapter, bgm)
	if err != nil || r1.PushedToBGM != 1 || r1.SkippedDuplicate != 0 {
		t.Fatalf("first run expected pushed=1 skipped=0, got %+v err=%v", r1, err)
	}

	r2, err := RunSync(context.Background(), db, Config{Adapter: AdapterFnMedia, SyncDirection: DirectionPush}, adapter, bgm)
	if err != nil || r2.PushedToBGM != 0 || r2.SkippedDuplicate != 1 {
		t.Fatalf("second run expected pushed=0 skipped=1, got %+v err=%v", r2, err)
	}
	if bgm.updateCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 BGM update call across two runs, got %d", bgm.updateCalls.Load())
	}
}

func TestLocalMatcher_MatchWatched(t *testing.T) {
	sub1 := database.Subscription{TitleCN: "葬送的芙莉莲", MetadataProvider: "BGM.tv", MetadataID: "400602", BangumiID: "400602", TMDBID: "209867", Season: 1}
	sub1.ID = 1
	sub2 := database.Subscription{TitleCN: "迷宫饭", TitleEN: "Delicious in Dungeon", IMDBID: "tt21621494", Season: 1}
	sub2.ID = 2
	subs := []database.Subscription{sub1, sub2}
	ep1 := database.Episode{SubscriptionID: 2, FinalPath: "/anime/DungeonMeshi/S01E01.mkv"}
	ep1.ID = 11
	eps := []database.Episode{ep1}
	m := buildLocalMatcher(subs, eps)

	if sub, ok := m.matchWatched(WatchedEpisode{BangumiID: "400602"}); !ok || sub.ID != 1 {
		t.Fatalf("expected match by BangumiID -> sub 1, got ok=%v id=%d", ok, sub.ID)
	}
	if sub, ok := m.matchWatched(WatchedEpisode{FilePath: "/other/S01E01.mkv"}); !ok || sub.ID != 2 {
		t.Fatalf("expected match by filename -> sub 2, got ok=%v id=%d", ok, sub.ID)
	}
	if sub, ok := m.matchWatched(WatchedEpisode{TMDBID: "209867", Season: 1}); !ok || sub.ID != 1 {
		t.Fatalf("expected match by TMDBID -> sub 1, got ok=%v id=%d", ok, sub.ID)
	}
	if sub, ok := m.matchWatched(WatchedEpisode{SeriesTitle: "Delicious in Dungeon", Season: 1}); !ok || sub.ID != 2 {
		t.Fatalf("expected match by normalized title -> sub 2, got ok=%v id=%d", ok, sub.ID)
	}
	if _, ok := m.matchWatched(WatchedEpisode{SeriesTitle: "Completely Unknown Show"}); ok {
		t.Fatal("expected unknown show not to match")
	}
}
