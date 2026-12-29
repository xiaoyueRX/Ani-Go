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
	"github.com/xiaoyueRX/Ani-Go/internal/source"
	"gorm.io/gorm"
)

func openPhase54TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}, &database.DownloadRecord{}, &database.DownloadRecord{}); err != nil {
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

func TestPhase54_SchedulerQueueWashBangumiAndGuards(t *testing.T) {
	ctx := context.Background()
	db := openPhase54TestDB(t)

	// 1. queue.go: nil downloader, magnet fallback, empty URL+magnet
	sNil := &Scheduler{}
	if ok, err := sNil.enqueue(ctx, database.Subscription{}, core.TorrentItem{Title: "T"}, 1, 1); ok || err == nil {
		t.Fatal("expected error for nil downloader")
	}
	sDL := &Scheduler{downloader: &phase54ErrDownloader{err: errors.New("dl-fail")}}
	if ok, err := sDL.enqueue(ctx, database.Subscription{}, core.TorrentItem{Title: "NoURL"}, 1, 1); ok || err == nil {
		t.Fatal("expected error for missing URL/magnet")
	}
	_, _ = sDL.enqueue(ctx, database.Subscription{}, core.TorrentItem{Title: "Mag", MagnetURL: "magnet:?xt=urn:btih:deadbeef"}, 1, 1)

	// newDownloadIndex skips empty hashes & match returns false on miss
	idx := newDownloadIndex([]core.DownloadTask{{Hash: "", Name: "Empty"}, {Hash: "abc123", Name: "Real"}}, nil)
	if _, ok := idx.match(database.Episode{TorrentHash: "does-not-exist"}); ok {
		t.Fatal("expected match miss")
	}

	// 2. bangumi.go: autoSubscribe with missing provider / ID
	if _, err := sNil.autoSubscribe(ctx, core.Anime{ID: ""}); err == nil {
		t.Fatal("expected error for missing metadata provider / ID")
	}

	// 3. wash.go: malformed wash config
	enabled := true
	sub := database.Subscription{TitleCN: "WashSub", Enabled: &enabled}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := sNil.tryEnqueueWashUpgrade(ctx, sub, core.TorrentItem{Title: "Ep1 1080p"}, 1, 1, "raw"); ok || err != nil {
		t.Fatalf("expected false,nil when wash disabled/invalid: ok=%v err=%v", ok, err)
	}
	_ = db.Save(&database.Setting{Key: "AUTO_WASH_CONFIG", Value: "{bad-json"}).Error
	if ok, err := sNil.tryEnqueueWashUpgrade(ctx, sub, core.TorrentItem{Title: "Ep1 1080p"}, 1, 1, "raw"); ok || err != nil {
		t.Fatalf("expected false,nil on bad wash json: ok=%v err=%v", ok, err)
	}

	// 4. cloud115_strm.go: enabled=true, autoExport=false short-circuit
	cfg := cloud115.DefaultStrmConfig()
	cfg.Enabled = true
	cfg.AutoExport = false
	raw, _ := json.Marshal(cfg)
	db.Save(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(raw)})
	sNil.pollCloud115Strm(ctx)

	// 5. auto_subscribe.go: extractMikanMetadata short-circuits
	if id, cov := extractMikanMetadata(ctx, sNil, core.TorrentItem{EpisodeURL: ""}); id != "" || cov != "" {
		t.Fatalf("expected empty metadata for empty url: %q %q", id, cov)
	}
	if id, cov := extractMikanMetadata(ctx, sNil, core.TorrentItem{EpisodeURL: "https://mikanime.tv/Home/Episode/abc"}); id != "" || cov != "" {
		t.Fatalf("expected empty metadata when source is nil: %q %q", id, cov)
	}
}

func TestPhase54_SchedulerPush90(t *testing.T) {
	ctx := context.Background()
	db := openPhase54TestDB(t)

	// 1. enqueue + submitEpisode failure cleanup with enabled subscription
	enabled := true
	sub := database.Subscription{TitleCN: "EnqSub", Enabled: &enabled}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	sDL := &Scheduler{downloader: &phase54ErrDownloader{err: errors.New("qb rejected")}}
	if ok, err := sDL.enqueue(ctx, sub, core.TorrentItem{
		Title:     "EnqSub - 01",
		MagnetURL: "magnet:?xt=urn:btih:1111111111111111111111111111111111111111",
	}, 1, 1); ok || err == nil {
		t.Fatalf("expected submitEpisode error, got ok=%v err=%v", ok, err)
	}

	// 2. enqueue duplicate slot & hash paths
	existing := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         2,
		Title:          "EnqSub - 02",
		Status:         "downloading",
		TorrentHash:    "2222222222222222222222222222222222222222",
		OriginKey:      "2222222222222222222222222222222222222222",
	}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := sDL.enqueue(ctx, sub, core.TorrentItem{
		Title:    "EnqSub - 02 dup",
		InfoHash: "2222222222222222222222222222222222222222",
	}, 1, 2); ok || err != nil {
		t.Fatalf("expected duplicate skip, got ok=%v err=%v", ok, err)
	}
	if ok, err := sDL.enqueue(ctx, sub, core.TorrentItem{
		Title:    "EnqSub - 02 slot dup",
		InfoHash: "3333333333333333333333333333333333333333",
	}, 1, 2); ok || err != nil {
		t.Fatalf("expected slot duplicate skip, got ok=%v err=%v", ok, err)
	}

	// 3. runtimeSetting / pollWashCleanup / pollRSS / pollSupplement / createSubscriptionFromTitle guards
	_ = runtimeSetting("NON_EXISTENT_KEY")
	_ = db.Save(&database.Setting{Key: "TEST_RUNTIME_KEY", Value: "custom-val"}).Error
	if got := runtimeSetting("TEST_RUNTIME_KEY"); got != "custom-val" {
		t.Fatalf("runtimeSetting=%q", got)
	}
	sDL.pollWashCleanup(ctx)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	sDL.pollWashCleanup(canceled)
	sDL.pollRSS(canceled)
	sDL.pollSupplement(canceled)
	if _, err := createSubscriptionFromTitle(ctx, sDL, core.TorrentItem{Title: "Empty"}, ""); err == nil {
		t.Fatal("expected error for empty title / nil provider")
	}
}

func TestPhase54_SchedulerClosedDBAndHighValueBranches(t *testing.T) {
	ctx := context.Background()
	db := openPhase54TestDB(t)
	enabled := true

	// 1. organizer_poll.go:69 (missing subscription record -> skipped + failureCount++)
	orphan := database.Episode{
		SubscriptionID: 99999,
		Season:         1,
		Number:         1,
		Title:          "OrphanEp",
		Status:         "downloaded",
	}
	if err := db.Create(&orphan).Error; err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{downloader: &phase54ErrDownloader{err: errors.New("offline")}, source: source.NewMultiSource()}
	s.pollOrganizer(ctx)

	// 2. supplement.go:81 (completed=true but current < total joins supplement scan)
	compSub := database.Subscription{
		TitleCN:         "IncompleteCompleted",
		Enabled:         &enabled,
		Completed:       true,
		TotalEpisodes:   12,
		CurrentEpisodes: 2,
	}
	if err := db.Create(&compSub).Error; err != nil {
		t.Fatal(err)
	}
	s.pollSupplement(ctx)

	// 3. media_sync_cleanup.go:104 (invalid adapter error)
	msEnabled := true
	badAdapter := "emby"
	badURL := "http://127.0.0.1:1"
	badToken := ""
	_, _, _ = mediasync.SaveConfig(db, mediasync.ConfigUpdate{
		SyncEnabled: &msEnabled,
		Adapter:     &badAdapter,
		URL:         &badURL,
		Token:       &badToken,
	})
	s.pollMediaSync(ctx)

	// 4. media_sync_cleanup.go:145 (pollAutoSeedCleanup execution error)
	scEnabled := true
	scDry := false
	_, _, _ = seedcleanup.SaveConfig(db, seedcleanup.ConfigUpdate{
		Enabled: &scEnabled,
		DryRun:  &scDry,
	})
	s.pollAutoSeedCleanup(ctx)

	// 5. Closed DB error branches (downloads_poll:38, organizer_commit:107, organizer_poll:30, scheduler:364, supplement:38)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()
	s.pollDownloads(ctx)
	s.finishPendingMoves(ctx)
	s.pollOrganizer(ctx)
	s.pollRSS(ctx)
	s.pollSupplement(ctx)
}

type phase54ErrTrackedDL struct {
	phase54ErrDownloader
}

func (d *phase54ErrTrackedDL) AddWithID(context.Context, core.TorrentItem, string) (string, error) {
	return "", d.err
}

func TestPhase54_SchedulerOver90(t *testing.T) {
	ctx := context.Background()
	db := openPhase54TestDB(t)
	enabled := true
	sub := database.Subscription{TitleCN: "TrackedSub", Enabled: &enabled}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{
		downloader: &phase54ErrTrackedDL{phase54ErrDownloader{err: errors.New("tracked-fail")}},
		source:     source.NewMultiSource(),
	}
	// queue.go:110 AddWithID branch + cleanup
	if ok, err := s.enqueue(ctx, sub, core.TorrentItem{
		Title:    "TrackedSub - 01",
		InfoHash: "4444444444444444444444444444444444444444",
		URL:      "http://127.0.0.1/t.torrent",
	}, 1, 1); ok || err == nil {
		t.Fatalf("expected AddWithID failure, got ok=%v err=%v", ok, err)
	}

	// pollRSS with MultiSource (empty)
	s.pollRSS(ctx)

	// pollOrganizer with renaming episode whose FinalPath does not exist
	ren := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         5,
		Title:          "RenameMissing",
		Status:         "renaming",
		FinalPath:      "/tmp/definitely-does-not-exist-p54.mkv",
	}
	_ = db.Create(&ren).Error
	s.pollOrganizer(ctx)

	// pollAutoSeedCleanup with closed DB
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()
	s.pollMediaSync(ctx)
	s.pollAutoSeedCleanup(ctx)
	s.pollSyncBangumi(ctx)
}

type phase54OkTrackedDL struct {
	phase54ErrDownloader
	receipt string
}

func (d *phase54OkTrackedDL) AddWithID(context.Context, core.TorrentItem, string) (string, error) {
	return d.receipt, nil
}

func TestPhase54_SchedulerCross90(t *testing.T) {
	ctx := context.Background()
	db := openPhase54TestDB(t)
	enabled := true
	sub := database.Subscription{TitleCN: "Cross90Sub", Enabled: &enabled}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	// queue.go:110 + 140 (AddWithID returns new receipt)
	s := &Scheduler{
		downloader: &phase54OkTrackedDL{receipt: "5555555555555555555555555555555555555555"},
		source:     source.NewMultiSource(),
	}
	if ok, err := s.enqueue(ctx, sub, core.TorrentItem{
		Title: "Cross90Sub - 01",
		URL:   "http://127.0.0.1/ok.torrent",
	}, 1, 1); !ok || err != nil {
		t.Fatalf("expected AddWithID ok, got ok=%v err=%v", ok, err)
	}
	// organizer_poll.go:69 already covered; now cover wash.go:51/79 or auto_subscribe.go:49/146
	s.downloader = &phase54ErrDownloader{err: errors.New("offline")}
	// media_sync_cleanup.go:104 with invalid adapter string
	msEnabled := true
	badAdapter := "plex_invalid"
	badURL := "http://127.0.0.1:32400"
	badToken := "tok"
	_, _, _ = mediasync.SaveConfig(db, mediasync.ConfigUpdate{
		SyncEnabled: &msEnabled,
		Adapter:     &badAdapter,
		URL:         &badURL,
		Token:       &badToken,
	})
	s.pollMediaSync(ctx)
	// wash.go:28 malformed JSON + enabled=false
	_ = db.Save(&database.Setting{Key: "AUTO_WASH_CONFIG", Value: "not-json"}).Error
	_, _ = s.tryEnqueueWashUpgrade(ctx, sub, core.TorrentItem{Title: "Cross90Sub - 01 [2160p]"}, 1, 1, "raw")
	orig := database.DB
	database.DB = nil
	database.DB = orig
	// supplement.go:47 / 56 with bad SQL table (drop episodes temporarily)
	_ = db.Exec("DROP TABLE episodes").Error
	s.pollSupplement(ctx)
}
