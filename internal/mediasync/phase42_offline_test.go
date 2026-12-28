package mediasync

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"gorm.io/gorm"
)

type p42BGMClient struct {
	hasToken bool
	profile  metadata.BGMUserProfile
	status   int
	err      error
}

func (c *p42BGMClient) HasUserToken() bool { return c.hasToken }
func (c *p42BGMClient) ValidateToken(context.Context) (metadata.BGMUserProfile, int, error) {
	return c.profile, c.status, c.err
}
func (c *p42BGMClient) GetUserSubjectEpisodes(context.Context, string) ([]metadata.BGMUserEpisode, error) {
	return nil, nil
}
func (c *p42BGMClient) EnsureSubjectCollection(context.Context, string, int) error {
	return nil
}
func (c *p42BGMClient) UpdateEpisodeCollection(context.Context, int, int) error {
	return nil
}

func openP42MediaSyncDB(t *testing.T) *gorm.DB {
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

func TestPhase42_ConfigAndTokenGuardBranches(t *testing.T) {
	// nil DB guards
	if got := readSetting(nil, "P42_MISSING_ENV_KEY"); got != "" {
		t.Fatalf("expected empty from readSetting(nil), got %q", got)
	}
	if got := readDBSetting(nil, "P42_MISSING_KEY"); got != "" {
		t.Fatalf("expected empty from readDBSetting(nil), got %q", got)
	}
	if err := SaveBGMTokenStatus(nil, BGMTokenStatus{Status: BGMTokenStatusValid}); err != nil {
		t.Fatalf("expected nil err from SaveBGMTokenStatus(nil), got %v", err)
	}

	// env precedence in readSetting
	t.Setenv("P42_TEST_ENV_KEY", "  from-env  ")
	if got := readSetting(nil, "P42_TEST_ENV_KEY"); got != "from-env" {
		t.Fatalf("expected env value, got %q", got)
	}

	db := openP42MediaSyncDB(t)

	// Unconfigured error returned by ValidateToken
	st := CheckBGMToken(nil, db, &p42BGMClient{hasToken: true, err: metadata.ErrBGMTokenUnconfigured}, "")
	if st.Status != BGMTokenStatusUnconfigured || st.Trigger != "manual" {
		t.Fatalf("expected unconfigured/manual, got %+v", st)
	}

	// Deadline exceeded keeps existing valid status instead of marking expired
	if err := RecordOAuthValidStatus(db, "demo", 42); err != nil {
		t.Fatalf("RecordOAuthValidStatus: %v", err)
	}
	st = CheckBGMToken(context.Background(), db, &p42BGMClient{hasToken: true, err: context.DeadlineExceeded}, "cron")
	if st.Status != BGMTokenStatusValid {
		t.Fatalf("expected valid status preserved on timeout, got %+v", st)
	}

	// 5xx keeps previous status
	st = CheckBGMToken(context.Background(), db, &p42BGMClient{hasToken: true, status: http.StatusBadGateway, err: errors.New("upstream 502")}, "cron")
	if st.Status != BGMTokenStatusValid {
		t.Fatalf("expected valid status preserved on 502, got %+v", st)
	}

	// Forbidden marks expired
	st = CheckBGMToken(context.Background(), db, &p42BGMClient{hasToken: true, status: http.StatusForbidden, err: errors.New("forbidden")}, "cron")
	if st.Status != BGMTokenStatusExpired {
		t.Fatalf("expected expired status on 403, got %+v", st)
	}

	// SaveConfig nil DB guard + valid update
	if _, _, err := SaveConfig(nil, ConfigUpdate{}); err == nil {
		t.Fatal("expected error from SaveConfig(nil)")
	}
	adapter := string(AdapterJellyfin)
	rawURL := "http://jellyfin.test"
	syncEnabled := true
	if _, _, err := SaveConfig(db, ConfigUpdate{
		Adapter:     &adapter,
		URL:         &rawURL,
		SyncEnabled: &syncEnabled,
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	cfg := LoadConfig(db)
	if cfg.Adapter != AdapterJellyfin || cfg.URL != "http://jellyfin.test" || !cfg.SyncEnabled {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}
}
