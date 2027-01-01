package mediasync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type phase99AMockAdapter struct {
	watched []WatchedEpisode
}

func (a *phase99AMockAdapter) Type() AdapterType { return AdapterEmby }
func (a *phase99AMockAdapter) Name() string      { return "EmbyMock" }
func (a *phase99AMockAdapter) TestConnection(ctx context.Context) ConnectionTestResult {
	return ConnectionTestResult{OK: true}
}
func (a *phase99AMockAdapter) FetchWatchedEpisodes(ctx context.Context) ([]WatchedEpisode, error) {
	return a.watched, nil
}
func (a *phase99AMockAdapter) AlignWatchedState(ctx context.Context, items []StateAlignItem) (StateAlignResult, error) {
	return StateAlignResult{Supported: true}, nil
}

type phase99AMockBGM struct {
	hasToken      bool
	getEpErr      map[string]error
	ensureColErr  error
	ensureColCall int
	updateEpCall  int
}

func (b *phase99AMockBGM) HasUserToken() bool { return b.hasToken }
func (b *phase99AMockBGM) GetUserSubjectEpisodes(ctx context.Context, subjectID string) ([]metadata.BGMUserEpisode, error) {
	if err, ok := b.getEpErr[subjectID]; ok && err != nil {
		return nil, err
	}
	return []metadata.BGMUserEpisode{{EpisodeID: 1001, Ep: 1, Sort: 1, Type: 0, UserStatus: 0}}, nil
}
func (b *phase99AMockBGM) EnsureSubjectCollection(ctx context.Context, subjectID string, status int) error {
	b.ensureColCall++
	return b.ensureColErr
}
func (b *phase99AMockBGM) UpdateEpisodeCollection(ctx context.Context, episodeID int, status int) error {
	b.updateEpCall++
	return nil
}
func (b *phase99AMockBGM) ValidateToken(ctx context.Context) (metadata.BGMUserProfile, int, error) {
	return metadata.BGMUserProfile{Username: "tester"}, 200, nil
}


func openPhase99ATestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}, &database.MediaSyncHistory{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestPhase99A_EnsureSubjectCollection401AbortsAndNon401Warns(t *testing.T) {
	// 1. 401 stops subsequent writes and sets token expired
	db1 := openPhase99ATestDB(t)
	adapter := &phase99AMockAdapter{watched: []WatchedEpisode{
		{SeriesTitle: "Show A", BangumiID: "100", Season: 1, Episode: 1, Watched: true},
		{SeriesTitle: "Show B", BangumiID: "200", Season: 1, Episode: 1, Watched: true},
	}}
	bgm401 := &phase99AMockBGM{hasToken: true, ensureColErr: metadata.ErrBGMUnauthorized}
	cfg := DefaultConfig()
	cfg.Adapter = AdapterEmby
	cfg.SyncDirection = DirectionPush

	rep1, err := RunSync(context.Background(), db1, cfg, adapter, bgm401)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if rep1.BGMTokenStatus != BGMTokenStatusExpired {
		t.Fatalf("expected token expired, got %q", rep1.BGMTokenStatus)
	}
	if bgm401.ensureColCall != 1 || bgm401.updateEpCall != 0 {
		t.Fatalf("expected abort after first 401: ensure=%d update=%d", bgm401.ensureColCall, bgm401.updateEpCall)
	}

	// 2. Non-401 logs warning and does not mark ensuredCollection
	db2 := openPhase99ATestDB(t)
	bgm500 := &phase99AMockBGM{hasToken: true, ensureColErr: errors.New("upstream 502")}
	rep2, err := RunSync(context.Background(), db2, cfg, adapter, bgm500)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	hasWarn := false
	for _, w := range rep2.Warnings {
		if strings.Contains(w, "upstream 502") {
			hasWarn = true
			break
		}
	}
	if !hasWarn {
		t.Fatalf("expected warning for EnsureSubjectCollection non-401 error, got %v", rep2.Warnings)
	}
}

func TestPhase99A_BgmToMediaNon401IncrementsFailedAndWarns(t *testing.T) {
	db := openPhase99ATestDB(t)
	enabled := true
	if err := db.Create(&database.Subscription{TitleCN: "Reverse Show", MetadataProvider: "BGM.tv", MetadataID: "300", Season: 1, Enabled: &enabled}).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	adapter := &phase99AMockAdapter{}
	bgm := &phase99AMockBGM{hasToken: true, getEpErr: map[string]error{"300": errors.New("bgm timeout")}}
	cfg := DefaultConfig()
	cfg.Adapter = AdapterEmby
	cfg.SyncDirection = DirectionBidirectional

	rep, err := RunSync(context.Background(), db, cfg, adapter, bgm)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if rep.FailedCount != 1 {
		t.Fatalf("expected FailedCount=1, got %d", rep.FailedCount)
	}
	if len(rep.Warnings) == 0 || !strings.Contains(rep.Warnings[0], "bgm timeout") {
		t.Fatalf("expected warning mentioning bgm timeout, got %v", rep.Warnings)
	}
}

func TestPhase99A_RecordSyncHistoryReturnsError(t *testing.T) {
	db := openPhase99ATestDB(t)
	if err := db.Migrator().DropTable(&database.MediaSyncHistory{}); err != nil {
		t.Fatalf("drop table: %v", err)
	}
	err := recordSyncHistory(db, database.MediaSyncHistory{SyncKey: "k1", Status: "synced"})
	if err == nil {
		t.Fatalf("expected error when MediaSyncHistory table is missing")
	}
}

func TestPhase99A_ConfigViewEnvOverridden(t *testing.T) {
	t.Setenv(SettingURL, "")
	t.Setenv(SettingToken, "")
	cfg := DefaultConfig()
	view := cfg.ToView(nil)
	raw, _ := json.Marshal(view)
	if !strings.Contains(string(raw), `"env_overridden":[]`) {
		t.Fatalf("expected empty JSON array for env_overridden, got %s", string(raw))
	}

	t.Setenv(SettingURL, "https://media.example.com")
	t.Setenv(SettingToken, "secret-token")
	view2 := cfg.ToView(nil)
	foundURL, foundToken := false, false
	for _, k := range view2.EnvOverridden {
		if k == SettingURL {
			foundURL = true
		}
		if k == SettingToken {
			foundToken = true
		}
	}
	if !foundURL || !foundToken {
		t.Fatalf("expected %s and %s in env_overridden, got %v", SettingURL, SettingToken, view2.EnvOverridden)
	}
}
