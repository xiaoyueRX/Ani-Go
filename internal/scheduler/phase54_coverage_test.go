package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
	"gorm.io/gorm"
)

func openPhase54TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	orig := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = orig })
	return db
}

type phase54ErrDownloader struct {
	err error
}

func (d *phase54ErrDownloader) Name() string                                        { return "fake" }
func (d *phase54ErrDownloader) Add(context.Context, core.TorrentItem, string) error { return d.err }
func (d *phase54ErrDownloader) List(context.Context) ([]core.DownloadTask, error)   { return nil, d.err }
func (d *phase54ErrDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, d.err
}
func (d *phase54ErrDownloader) Delete(context.Context, string, bool) error { return d.err }
func (d *phase54ErrDownloader) Pause(context.Context, string) error        { return d.err }
func (d *phase54ErrDownloader) Resume(context.Context, string) error       { return d.err }
func (d *phase54ErrDownloader) IsAvailable(context.Context) bool           { return false }

type phase54TestBus struct {
	events []core.Event
}

func (b *phase54TestBus) Publish(ev core.Event) {
	b.events = append(b.events, ev)
}
func (b *phase54TestBus) Subscribe(string, core.EventHandler) core.SubscriptionID { return 0 }
func (b *phase54TestBus) Unsubscribe(string, core.SubscriptionID) {}

func TestPhase54_Cloud115StrmIntervalAndShortCircuits(t *testing.T) {
	orig := database.DB
	database.DB = nil
	s := &Scheduler{}
	s.pollCloud115Strm(context.Background())
	saveCloud115StrmAutoState(cloud115.StrmAutoState{LastError: "noop"})
	if st := loadCloud115StrmAutoState(); st.LastError != "" {
		t.Fatalf("expected empty state on nil DB, got %+v", st)
	}
	database.DB = orig

	db := openPhase54TestDB(t)

	_ = db.Create(&database.Setting{Key: cloud115.SettingKeyStrmAutoState, Value: "{bad-json"}).Error
	if st := loadCloud115StrmAutoState(); st.LastRunAt != "" {
		t.Fatalf("expected reset state on bad JSON, got %+v", st)
	}

	cfg := cloud115.DefaultStrmConfig()
	cfg.AutoExportIntervalMinutes = 0
	raw, _ := json.Marshal(cfg)
	db.Save(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(raw)})
	if got := s.cloud115StrmInterval(); got != time.Duration(cloud115.DefaultAutoExportIntervalMinutes)*time.Minute {
		t.Fatalf("default interval=%v", got)
	}

	cfg.AutoExportIntervalMinutes = 1
	raw, _ = json.Marshal(cfg)
	db.Save(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(raw)})
	if got := s.cloud115StrmInterval(); got != time.Duration(cloud115.MinAutoExportIntervalMinutes)*time.Minute {
		t.Fatalf("clamped interval=%v", got)
	}

	cfg.AutoExportIntervalMinutes = 25
	raw, _ = json.Marshal(cfg)
	db.Save(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(raw)})
	if got := s.cloud115StrmInterval(); got != 25*time.Minute {
		t.Fatalf("configured interval=%v", got)
	}

	s.pollCloud115StrmRunning.Store(true)
	s.pollCloud115Strm(context.Background())
	s.pollCloud115StrmRunning.Store(false)
}

func TestPhase54_PollDownloadsCooldownSkip(t *testing.T) {
	db := openPhase54TestDB(t)
	enabled := true
	sub := database.Subscription{TitleCN: "Test", Enabled: &enabled}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{
		SubscriptionID: sub.ID,
		Title:          "Ep1",
		Status:         "downloading",
		TorrentHash:    "abc123",
	}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	dl := &phase54ErrDownloader{err: downloader.ErrQBListCooldown}
	s := &Scheduler{downloader: dl}
	s.pollDownloads(context.Background())
	if !s.downloadCooldownLogged.Load() {
		t.Fatal("expected downloadCooldownLogged=true after ErrQBListCooldown")
	}
	s.pollDownloads(context.Background())
	if !s.downloadCooldownLogged.Load() {
		t.Fatal("expected downloadCooldownLogged to remain true")
	}
	dl.err = errors.New("boom")
	s.pollDownloads(context.Background())
	if s.downloadCooldownLogged.Load() {
		t.Fatal("expected downloadCooldownLogged=false after non-cooldown error")
	}
}

func TestPhase54_MediaSyncAndCleanupGuards(t *testing.T) {
	orig := database.DB
	database.DB = nil
	s := &Scheduler{}
	s.pollMediaSync(context.Background())
	s.pollAutoSeedCleanup(context.Background())
	s.pollBGMTokenGuard(context.Background())
	database.DB = orig

	db := openPhase54TestDB(t)
	s.pollMediaSync(context.Background())
	s.pollAutoSeedCleanup(context.Background())

	msEnabled := true
	msAdapter := string(mediasync.AdapterEmby)
	msURL := ""
	_, _, _ = mediasync.SaveConfig(db, mediasync.ConfigUpdate{
		SyncEnabled: &msEnabled,
		Adapter:     &msAdapter,
		URL:         &msURL,
	})
	s.pollMediaSyncRunning.Store(true)
	s.pollMediaSync(context.Background())
	s.pollMediaSyncRunning.Store(false)
	s.pollMediaSync(context.Background())

	scEnabled := true
	_, _, _ = seedcleanup.SaveConfig(db, seedcleanup.ConfigUpdate{
		Enabled: &scEnabled,
	})
	s.downloader = &phase54ErrDownloader{err: errors.New("offline")}
	s.pollAutoSeedCleanupRunning.Store(true)
	s.pollAutoSeedCleanup(context.Background())
	s.pollAutoSeedCleanupRunning.Store(false)

	if isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusValid}) {
		t.Fatal("valid status must not be 401")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: http.StatusUnauthorized}) {
		t.Fatal("401 expired status must match")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Error: "unauthorized token"}) {
		t.Fatal("unauthorized error string must match")
	}
	bus := &phase54TestBus{}
	s.bus = bus
	s.emitBGMToken401("scheduled", mediasync.BGMTokenStatus{
		Status:  mediasync.BGMTokenStatusExpired,
		Message: "",
		Error:   "expired",
	}, "extra")
	if len(bus.events) != 1 || bus.events[0].Type != notify.EventFaultBGMToken401 {
		t.Fatalf("expected 1 EventFaultBGMToken401, got %+v", bus.events)
	}
}
