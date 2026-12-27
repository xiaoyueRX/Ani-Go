package scheduler

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"gorm.io/gorm/clause"
)

func putPhase23Setting(t *testing.T, key, value string) {
	t.Helper()
	if err := database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&database.Setting{Key: key, Value: value}).Error; err != nil {
		t.Fatalf("put setting %s: %v", key, err)
	}
}

type stubBGMProvider struct {
	name        string
	collections []core.Anime
	err         error
}

func (p *stubBGMProvider) Name() string { return p.name }
func (p *stubBGMProvider) SearchAnime(context.Context, string) ([]core.Anime, error) {
	return nil, nil
}
func (p *stubBGMProvider) GetAnime(context.Context, string) (core.Anime, error) {
	return core.Anime{}, nil
}
func (p *stubBGMProvider) GetEpisodes(context.Context, string, int) ([]core.Episode, error) {
	return nil, nil
}
func (p *stubBGMProvider) GetCollections(context.Context, string) ([]core.Anime, error) {
	if p.err != nil {
		return nil, p.err
	}
	return p.collections, nil
}

type captureEventBus struct {
	mu     sync.Mutex
	events []core.Event
}

func (b *captureEventBus) Publish(e core.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
}
func (b *captureEventBus) Subscribe(string, core.EventHandler) core.SubscriptionID { return 0 }
func (b *captureEventBus) Unsubscribe(string, core.SubscriptionID)                   {}

func TestPollSyncBangumi401AndSuccess(t *testing.T) {
	setupCloud115StrmTestDB(t)

	putPhase23Setting(t, "BGMTV_USERNAME", "tester")

	// 1) 401 error emits EventFaultBGMToken401
	bus := &captureEventBus{}
	s := &Scheduler{
		metadataProvider: &stubBGMProvider{
			name: "BGM.tv",
			err:  errors.New("request failed: HTTP 401 Unauthorized"),
		},
		bus: bus,
	}
	s.pollSyncBangumi(context.Background())

	bus.mu.Lock()
	gotEvents := append([]core.Event(nil), bus.events...)
	bus.mu.Unlock()
	if len(gotEvents) != 1 || gotEvents[0].Type != notify.EventFaultBGMToken401 {
		t.Fatalf("expected 1 BGM 401 event, got %+v", gotEvents)
	}

	// 2) Concurrent guard skips overlapping call
	s.pollSyncBangumiRunning.Store(true)
	s.pollSyncBangumi(context.Background())
	s.pollSyncBangumiRunning.Store(false)

	// 3) Success adds new subscription via autoSubscribe
	s.metadataProvider = &stubBGMProvider{
		name: "BGM.tv",
		collections: []core.Anime{
			{
				ID:       "999001",
				Provider: "BGM.tv",
				TitleCN:  "Phase23 Test Anime",
				Year:     2026,
				Season:   1,
				Type:     "TV",
			},
		},
	}
	s.pollSyncBangumi(context.Background())

	var count int64
	if err := database.DB.Model(&database.Subscription{}).Where("metadata_id = ?", "999001").Count(&count).Error; err != nil {
		t.Fatalf("count sub: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 created subscription, got %d", count)
	}
}

func TestResolveBGMProviderAndIsBGMToken401Status(t *testing.T) {
	setupCloud115StrmTestDB(t)
	putPhase23Setting(t, "BGMTV_USER_TOKEN", "tok-123")
	putPhase23Setting(t, "BGMTV_DOMAIN", "api.example.invalid")
	putPhase23Setting(t, "BGMTV_MIRROR_DOMAINS", "m1.example.invalid, m2.example.invalid")

	// Reuse existing *metadata.BGMTVProvider
	existing := metadata.NewBGMTVProvider("", nil)
	s := &Scheduler{metadataProvider: existing}
	got := s.resolveBGMProvider()
	if got != existing {
		t.Fatal("expected existing BGMTVProvider instance to be reused")
	}

	// Fallback creation when metadataProvider is not BGMTVProvider
	s2 := &Scheduler{metadataProvider: &stubBGMProvider{name: "Other"}}
	if got2 := s2.resolveBGMProvider(); got2 == nil {
		t.Fatal("expected non-nil fallback BGMTVProvider")
	}

	cases := []struct {
		name string
		st   mediasync.BGMTokenStatus
		want bool
	}{
		{"valid", mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusValid}, false},
		{"expired_401", mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: http.StatusUnauthorized}, true},
		{"expired_403", mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: http.StatusForbidden}, true},
		{"expired_msg_401", mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Message: "token 401"}, true},
		{"expired_err_unauth", mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Error: "Unauthorized"}, true},
		{"expired_500", mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: http.StatusInternalServerError, Message: "server down"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isBGMToken401Status(tc.st); got != tc.want {
				t.Fatalf("isBGMToken401Status(%+v) = %v, want %v", tc.st, got, tc.want)
			}
		})
	}
}

func TestSaveAndLoadCloud115StrmAutoStateAndPollGuards(t *testing.T) {
	setupCloud115StrmTestDB(t)

	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC).Format(time.RFC3339)
	st := cloud115.StrmAutoState{
		LastRunAt:     now,
		LastScanned:   7,
		LastExported:  3,
		TotalExported: 12,
		Records: map[string]cloud115.StrmAutoTaskRecord{
			"abc": {Key: "abc", Status: cloud115.AutoRecordStatusExported, Generated: 3},
		},
	}
	saveCloud115StrmAutoState(st)
	loaded := loadCloud115StrmAutoState()
	if loaded.LastRunAt != now || loaded.LastScanned != 7 || loaded.TotalExported != 12 {
		t.Fatalf("unexpected loaded state: %+v", loaded)
	}

	// Overwrite existing setting (OnConflict branch)
	st.TotalExported = 15
	saveCloud115StrmAutoState(st)
	loaded2 := loadCloud115StrmAutoState()
	if loaded2.TotalExported != 15 {
		t.Fatalf("expected updated TotalExported=15, got %d", loaded2.TotalExported)
	}

	// Early return guards in pollCloud115Strm
	s := &Scheduler{}
	s.pollCloud115Strm(context.Background())
}
