package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"github.com/xiaoyueRX/Ani-Go/internal/relay"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
	"gorm.io/gorm/clause"
)

type phase31EventBus struct{}

func (b *phase31EventBus) Publish(core.Event) {}
func (b *phase31EventBus) Subscribe(string, core.EventHandler) core.SubscriptionID {
	return 1
}
func (b *phase31EventBus) Unsubscribe(string, core.SubscriptionID) {}

type phase31Cloud115Client struct {
	listErr   error
	tasks     []cloud115.Task
	videos    map[string][]cloud115.CloudFile
	videoErrs map[string]error
}

func (c *phase31Cloud115Client) List(_ context.Context, _ string, page int) (cloud115.TaskPage, error) {
	if c.listErr != nil {
		return cloud115.TaskPage{}, c.listErr
	}
	return cloud115.TaskPage{Page: page, PageCount: 1, Tasks: c.tasks}, nil
}

func (c *phase31Cloud115Client) CollectTaskVideos(_ context.Context, _ string, fileID string) ([]cloud115.CloudFile, error) {
	if err := c.videoErrs[fileID]; err != nil {
		return nil, err
	}
	return c.videos[fileID], nil
}

type phase31QBStub struct {
	tasks   []core.DownloadTask
	listErr error
}

func (d *phase31QBStub) Name() string                                        { return "qBittorrent" }
func (d *phase31QBStub) Add(context.Context, core.TorrentItem, string) error { return nil }
func (d *phase31QBStub) List(context.Context) ([]core.DownloadTask, error) {
	if d.listErr != nil {
		return nil, d.listErr
	}
	return d.tasks, nil
}
func (d *phase31QBStub) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (d *phase31QBStub) Delete(context.Context, string, bool) error { return nil }
func (d *phase31QBStub) Pause(context.Context, string) error        { return nil }
func (d *phase31QBStub) Resume(context.Context, string) error       { return nil }
func (d *phase31QBStub) IsAvailable(context.Context) bool           { return true }

func upsertSetting(t *testing.T, key, val string) {
	t.Helper()
	if err := database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&database.Setting{Key: key, Value: val}).Error; err != nil {
		t.Fatalf("upsert setting %s: %v", key, err)
	}
}

func newPhase31Cloud115Scheduler(t *testing.T, client *phase31Cloud115Client) (*Scheduler, string) {
	t.Helper()
	setupCloud115StrmTestDB(t)
	t.Setenv("CLOUD115_ACCESS_TOKEN", "p31-token")

	bus := &phase31EventBus{}
	mgr := plugin.NewManager(bus)
	t.Cleanup(mgr.StopAll)
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatalf("enable cloud115: %v", err)
	}
	mgr.GetPluginContext(plugin.Cloud115ID).SetService(plugin.Cloud115Service, client)

	outDir := filepath.Join(t.TempDir(), "strm-out")
	tvDir := filepath.Join(t.TempDir(), "tv")
	org := organizer.New(
		"{title_cn}/Season {season}/{title_cn} S{season:02}E{ep:02}{ext}",
		"{title_cn}/{title_cn}{ext}",
		"{title_cn}/Specials/{title_cn} S00E{ep:02}{ext}",
		tvDir, t.TempDir(), true, nil, t.TempDir(),
	)

	s := &Scheduler{
		organizer: org,
		bus:       bus,
	}
	s.SetPluginManager(mgr)
	s.SetTaskParser(parser.NewRegexParser())

	rawCfg, _ := json.Marshal(cloud115.StrmConfig{
		Enabled:                   true,
		Preset:                    cloud115.StrmPresetLocalMount,
		BasePrefix:                "/mnt/115",
		StripPrefix:               "/云下载",
		OutputDir:                 outDir,
		Overwrite:                 true,
		AutoExport:                true,
		AutoExportIntervalMinutes: 10,
		RefreshMediaLibrary:       true,
	})
	upsertSetting(t, cloud115.SettingKeyStrmConfig, string(rawCfg))
	return s, outDir
}

func TestPhase31_PollCloud115StrmExportDedupAndRefreshMutualExclusion(t *testing.T) {
	var refreshFail atomic.Bool
	refreshSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refreshFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("refresh boom"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer refreshSrv.Close()

	client := &phase31Cloud115Client{
		tasks: []cloud115.Task{
			{InfoHash: "hash-ep1", FileID: "fid-1", Name: "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv", Status: "completed"},
			{InfoHash: "hash-empty", FileID: "fid-empty", Name: "Empty Task", Status: "completed"},
			{InfoHash: "hash-err", FileID: "fid-err", Name: "Error Task", Status: "completed"},
		},
		videos: map[string][]cloud115.CloudFile{
			"fid-1": {{
				FileID: "fid-1", Name: "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				PickCode: "pc1", SHA1: "sha1", CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
			}},
			"fid-empty": {},
		},
		videoErrs: map[string]error{
			"fid-err": errors.New("collect failed"),
		},
	}

	s, _ := newPhase31Cloud115Scheduler(t, client)
	upsertSetting(t, mediasync.SettingAdapter, string(mediasync.AdapterJellyfin))
	upsertSetting(t, mediasync.SettingURL, refreshSrv.URL)
	upsertSetting(t, mediasync.SettingToken, "jf-key")
	upsertSetting(t, mediasync.SettingUserID, "u1")

	ctx := context.Background()

	// 1) Fail -> Succeed: first refresh fails
	refreshFail.Store(true)
	s.pollCloud115Strm(ctx)
	st1 := loadCloud115StrmAutoState()
	if st1.LastExported != 1 {
		t.Fatalf("round 1 LastExported=%d, want 1", st1.LastExported)
	}
	if st1.LastRefreshed || st1.LastRefreshError == "" {
		t.Fatalf("round 1 expected LastRefreshed=false & LastRefreshError!='', got refreshed=%v err=%q", st1.LastRefreshed, st1.LastRefreshError)
	}

	// Dedup check: polling again with same tasks exports 0
	s.pollCloud115Strm(ctx)
	stDedup := loadCloud115StrmAutoState()
	if stDedup.LastExported != 0 {
		t.Fatalf("dedup round expected LastExported=0, got %d", stDedup.LastExported)
	}

	// 2) Next task succeeds refresh -> LastRefreshed=true & LastRefreshError=""
	refreshFail.Store(false)
	client.tasks = append(client.tasks, cloud115.Task{
		InfoHash: "hash-ep2", FileID: "fid-2", Name: "[ANi] 葬送的芙莉莲 - 02 [1080P].mkv", Status: "completed",
	})
	client.videos["fid-2"] = []cloud115.CloudFile{{
		FileID: "fid-2", Name: "[ANi] 葬送的芙莉莲 - 02 [1080P].mkv",
		PickCode: "pc2", SHA1: "sha2", CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 02 [1080P].mkv",
	}}
	s.pollCloud115Strm(ctx)
	st2 := loadCloud115StrmAutoState()
	if st2.LastExported != 1 || !st2.LastRefreshed || st2.LastRefreshError != "" {
		t.Fatalf("round 2 fail->succeed expected refreshed=true err='', got refreshed=%v err=%q exported=%d", st2.LastRefreshed, st2.LastRefreshError, st2.LastExported)
	}

	// 3) Succeed -> Fail: third task fails refresh -> LastRefreshed=false & LastRefreshError!=""
	refreshFail.Store(true)
	client.tasks = append(client.tasks, cloud115.Task{
		InfoHash: "hash-ep3", FileID: "fid-3", Name: "[ANi] 葬送的芙莉莲 - 03 [1080P].mkv", Status: "completed",
	})
	client.videos["fid-3"] = []cloud115.CloudFile{{
		FileID: "fid-3", Name: "[ANi] 葬送的芙莉莲 - 03 [1080P].mkv",
		PickCode: "pc3", SHA1: "sha3", CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 03 [1080P].mkv",
	}}
	s.pollCloud115Strm(ctx)
	st3 := loadCloud115StrmAutoState()
	if st3.LastExported != 1 || st3.LastRefreshed || st3.LastRefreshError == "" {
		t.Fatalf("round 3 succeed->fail expected refreshed=false err!='', got refreshed=%v err=%q exported=%d", st3.LastRefreshed, st3.LastRefreshError, st3.LastExported)
	}

	// 4) Unconfigured adapter -> both LastRefreshed=false and LastRefreshError=""
	upsertSetting(t, mediasync.SettingAdapter, string(mediasync.AdapterDisabled))
	client.tasks = append(client.tasks, cloud115.Task{
		InfoHash: "hash-ep4", FileID: "fid-4", Name: "[ANi] 葬送的芙莉莲 - 04 [1080P].mkv", Status: "completed",
	})
	client.videos["fid-4"] = []cloud115.CloudFile{{
		FileID: "fid-4", Name: "[ANi] 葬送的芙莉莲 - 04 [1080P].mkv",
		PickCode: "pc4", SHA1: "sha4", CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 04 [1080P].mkv",
	}}
	s.pollCloud115Strm(ctx)
	st4 := loadCloud115StrmAutoState()
	if st4.LastRefreshed || st4.LastRefreshError != "" {
		t.Fatalf("round 4 disabled adapter expected both cleared, got refreshed=%v err=%q", st4.LastRefreshed, st4.LastRefreshError)
	}

	// 5) List error path & concurrent guard
	client.listErr = errors.New("list upstream down")
	s.pollCloud115Strm(ctx)
	stErr := loadCloud115StrmAutoState()
	if stErr.LastError == "" {
		t.Fatal("expected LastError persisted on List failure")
	}
	s.pollCloud115StrmRunning.Store(true)
	s.pollCloud115Strm(ctx)
	s.pollCloud115StrmRunning.Store(false)
}

func TestPhase31_PollMediaSyncSeedCleanupWashRelayAndDedupHelpers(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ctx := context.Background()
	bus := &phase31EventBus{}

	jfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Items":[]}`))
	}))
	defer jfSrv.Close()

	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer bgmSrv.Close()

	s := &Scheduler{
		cfg: &config.Config{
			Scheduler: config.SchedulerConfig{
				RSSInterval:         time.Hour,
				OrganizerInterval:   time.Hour,
				SupplementInterval:  time.Hour,
				SyncBangumiInterval: time.Hour,
				SeedCleanupInterval: time.Hour,
			},
		},
		source:           &stubSupplementSource{},
		downloader:       &phase31QBStub{},
		bus:              bus,
		metadataProvider: metadata.NewBGMTVProvider("expired-tok", []string{bgmSrv.URL}),
	}

	// pollMediaSync disabled -> enabled -> concurrent guard
	s.pollMediaSync(ctx)
	upsertSetting(t, mediasync.SettingSyncEnabled, "true")
	upsertSetting(t, mediasync.SettingAdapter, string(mediasync.AdapterJellyfin))
	upsertSetting(t, mediasync.SettingURL, jfSrv.URL)
	upsertSetting(t, mediasync.SettingToken, "jf-key")
	upsertSetting(t, mediasync.SettingUserID, "u1")
	upsertSetting(t, "BGMTV_USER_TOKEN", "expired-tok")
	upsertSetting(t, "BGMTV_MIRROR_DOMAINS", bgmSrv.URL)
	s.pollMediaSync(ctx)
	s.pollMediaSyncRunning.Store(true)
	s.pollMediaSync(ctx)
	s.pollMediaSyncRunning.Store(false)

	// pollAutoSeedCleanup disabled -> enabled -> concurrent guard
	s.pollAutoSeedCleanup(ctx)
	upsertSetting(t, seedcleanup.SettingEnabled, "true")
	upsertSetting(t, seedcleanup.SettingDryRun, "true")
	s.pollAutoSeedCleanup(ctx)
	s.pollAutoSeedCleanupRunning.Store(true)
	s.pollAutoSeedCleanup(ctx)
	s.pollAutoSeedCleanupRunning.Store(false)

	// pollWashCleanup with expired WashAuditLog + temp file
	oldFile := filepath.Join(t.TempDir(), "old-ep.mkv")
	if err := os.WriteFile(oldFile, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := database.DB.Create(&database.WashAuditLog{
		SubscriptionID: 1,
		Season:         1,
		EpisodeNumber:  1,
		OldFilePath:    oldFile,
		NewFilePath:    filepath.Join(t.TempDir(), "new-ep.mkv"),
		CleanupPolicy:  "delay",
		Status:         "pending_cleanup",
		CleanupAfter:   &past,
	}).Error; err != nil {
		t.Fatalf("create wash audit: %v", err)
	}
	s.pollWashCleanup(ctx)
	s.pollWashCleanupRunning.Store(true)
	s.pollWashCleanup(ctx)
	s.pollWashCleanupRunning.Store(false)

	// pollRelay, SetRelayManager, TriggerOrganizer, GetBackupManager
	s.pollRelay(ctx)
	rm := relay.NewManager(database.DB, s.downloader, bus)
	s.SetRelayManager(rm)
	s.pollRelay(ctx)
	s.pollRelayRunning.Store(true)
	s.pollRelay(ctx)
	s.pollRelayRunning.Store(false)

	if s.GetBackupManager() != nil {
		t.Fatal("expected nil backup manager")
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	s.TriggerOrganizer(cctx)

	// isDuplicate & episodeGroupExists with DB records
	if isDuplicate("https://example.com/none.torrent") {
		t.Fatal("expected false before insert")
	}
	if err := database.DB.Create(&database.DownloadRecord{
		TorrentURL: "https://example.com/ep1.torrent",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if !isDuplicate("https://example.com/ep1.torrent") {
		t.Fatal("expected true after insert")
	}

	if episodeGroupExists(10, 1, 2, "ANi") {
		t.Fatal("expected false before episode insert")
	}
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: 10,
		Season:         1,
		Number:         2,
		GroupName:      "ANi",
		Status:         "organized",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if !episodeGroupExists(10, 1, 2, "ANi") {
		t.Fatal("expected true for exact group match")
	}
	if episodeGroupExists(10, 1, 2, "LoliHouse") {
		t.Fatal("expected false for different group")
	}

	// isEpisodeExists: empty, 40-char hex hash, non-hex hash
	if isEpisodeExists("  ") {
		t.Fatal("blank hash should be false")
	}
	hexHash := "abcdef0123456789abcdef0123456789abcdef01"
	if isEpisodeExists(hexHash) {
		t.Fatal("missing hex hash should be false")
	}
	_ = database.DB.Create(&database.Episode{
		SubscriptionID: 10, Season: 1, Number: 3, TorrentHash: hexHash, OriginKey: "non-hex-key",
	}).Error
	if !isEpisodeExists(hexHash) || !isEpisodeExists("non-hex-key") {
		t.Fatal("expected isEpisodeExists true for both hex and non-hex")
	}

	// Config & interval helpers + pollBGMTokenGuard + Start(canceled)
	upsertSetting(t, "MIKAN_RSS_URL", "https://mikan.example/rss")
	if got := s.getMikanRSSURL(); got != "https://mikan.example/rss" {
		t.Fatalf("getMikanRSSURL=%q", got)
	}
	upsertSetting(t, "TV_BASE_PATH", "/media/tv")
	if got := s.getTVBasePath(); got != "/media/tv" {
		t.Fatalf("getTVBasePath=%q", got)
	}
	upsertSetting(t, "MIKAN_RSS_MODE", "mikan")
	if got := s.getRSSMode(); got != "mikan" {
		t.Fatalf("getRSSMode=%q", got)
	}
	upsertSetting(t, "SEED_CLEANUP_ENABLED", "true")
	if !s.isSeedCleanupEnabled() {
		t.Fatal("expected isSeedCleanupEnabled=true")
	}
	upsertSetting(t, "SEED_CLEANUP_ENABLED", "false")
	if s.isSeedCleanupEnabled() {
		t.Fatal("expected isSeedCleanupEnabled=false")
	}
	upsertSetting(t, "BGMTV_DOMAIN", bgmSrv.URL)
	s.pollBGMTokenGuard(ctx)
	s.pollBGMGuardRunning.Store(true)
	s.pollBGMTokenGuard(ctx)
	s.pollBGMGuardRunning.Store(false)

	// Invalid media sync adapter error branch
	upsertSetting(t, mediasync.SettingAdapter, "unknown-adapter")
	s.pollMediaSync(ctx)

	// Media sync upstream 500 error branch
	errMediaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errMediaSrv.Close()
	upsertSetting(t, mediasync.SettingAdapter, string(mediasync.AdapterJellyfin))
	upsertSetting(t, mediasync.SettingURL, errMediaSrv.URL)
	s.pollMediaSync(ctx)

	// cloud115StrmInterval default branch (0 minutes) and min-clamp branch (1 minute)
	rawZero, _ := json.Marshal(cloud115.StrmConfig{Enabled: true, AutoExportIntervalMinutes: 0})
	upsertSetting(t, cloud115.SettingKeyStrmConfig, string(rawZero))
	if got := s.cloud115StrmInterval(); got != time.Duration(cloud115.DefaultAutoExportIntervalMinutes)*time.Minute {
		t.Fatalf("default cloud115StrmInterval=%v", got)
	}
	rawSmall, _ := json.Marshal(cloud115.StrmConfig{Enabled: true, Preset: cloud115.StrmPresetOpenList, BasePrefix: "https://alist.example/d/115", AutoExportIntervalMinutes: 1})
	upsertSetting(t, cloud115.SettingKeyStrmConfig, string(rawSmall))
	if got := s.cloud115StrmInterval(); got != time.Duration(cloud115.MinAutoExportIntervalMinutes)*time.Minute {
		t.Fatalf("clamped cloud115StrmInterval=%v", got)
	}

	// Start with already-canceled context exits immediately
	upsertSetting(t, "MIKAN_RSS_URL", "")
	s.Start(cctx)

	// Run StartAsync briefly and trigger ReloadIntervals to cover settingsChanged branch
	runCtx, runCancel := context.WithCancel(context.Background())
	doneCh := s.StartAsync(runCtx)
	time.Sleep(30 * time.Millisecond)
	rawUpdated, _ := json.Marshal(cloud115.StrmConfig{Enabled: true, AutoExportIntervalMinutes: 20})
	upsertSetting(t, cloud115.SettingKeyStrmConfig, string(rawUpdated))
	s.ReloadIntervals()
	time.Sleep(30 * time.Millisecond)
	runCancel()
	<-doneCh
}

func TestPhase31_PollDownloadsFaultsAndTimerDispatch(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ctx := context.Background()

	var events []string
	bus := &phase31EventBusCapture{onEvent: func(ev core.Event) { events = append(events, ev.Type) }}

	addedOld := time.Now().Add(-3 * time.Hour)
	qb := &phase31QBStub{
		tasks: []core.DownloadTask{
			{
				Hash:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				Name:     "Broken Task",
				Status:   "missingFiles",
				Progress: 0.4,
				Size:     102400,
			},
			{
				Hash:      "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
				Name:      "Stalled Task",
				Status:    "stalledDL",
				Progress:  0.1,
				SpeedDown: 0,
				AddedAt:   &addedOld,
				Size:      204800,
			},
		},
	}

	s := &Scheduler{
		cfg: &config.Config{
			Scheduler: config.SchedulerConfig{
				RSSInterval:         15 * time.Millisecond,
				OrganizerInterval:   15 * time.Millisecond,
				SupplementInterval:  15 * time.Millisecond,
				SyncBangumiInterval: 15 * time.Millisecond,
				SeedCleanupInterval: 15 * time.Millisecond,
			},
		},
		source:     &stubSupplementSource{},
		downloader: qb,
		bus:        bus,
	}

	oldTime := time.Now().Add(-20 * time.Minute)
	epNotInQB := database.Episode{
		SubscriptionID: 1, Season: 1, Number: 1, Title: "Missing In QB",
		Status: "downloading", TorrentHash: "cccccccccccccccccccccccccccccccccccccccc",
	}
	epBroken := database.Episode{
		SubscriptionID: 1, Season: 1, Number: 2, Title: "Broken",
		Status: "downloading", TorrentHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	epStalled := database.Episode{
		SubscriptionID: 1, Season: 1, Number: 3, Title: "Stalled",
		Status: "downloading", TorrentHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	for _, ep := range []*database.Episode{&epNotInQB, &epBroken, &epStalled} {
		if err := database.DB.Create(ep).Error; err != nil {
			t.Fatalf("create episode: %v", err)
		}
	}
	// Backdate UpdatedAt for epNotInQB so time.Since(ep.UpdatedAt) > 10m triggers fault.not_in_qb
	database.DB.Model(&epNotInQB).UpdateColumn("updated_at", oldTime)

	s.pollDownloads(ctx)
	if len(events) < 3 {
		t.Fatalf("expected >=3 fault events (not_in_qb + 2 queue_stalled), got %v", events)
	}

	// Concurrent guard & List error branch
	s.pollDownloadsRunning.Store(true)
	s.pollDownloads(ctx)
	s.pollDownloadsRunning.Store(false)
	qb.listErr = errors.New("qb offline")
	s.pollDownloads(ctx)
	qb.listErr = nil

	// emitWashCompletedEvent JP/EN title fallback & group formatting
	subJP := database.Subscription{TitleJP: "葬送のフリーレン"}
	subJP.ID = 2
	audit1 := &database.WashAuditLog{OldScore: 400, NewScore: 900, ScoreDelta: 500, OldGroup: "ANi", NewGroup: "LoliHouse", CleanupPolicy: "delay", NewFilePath: "/tv/ep4.mkv"}
	audit1.ID = 11
	s.emitWashCompletedEvent(subJP, database.Episode{Season: 1, Number: 4}, audit1)

	subEN := database.Subscription{TitleEN: "Frieren"}
	subEN.ID = 3
	audit2 := &database.WashAuditLog{OldScore: 400, NewScore: 900, ScoreDelta: 500, OldGroup: "ANi", NewGroup: "ANi", CleanupPolicy: "immediate", NewFilePath: "/tv/ep5.mkv"}
	audit2.ID = 12
	s.emitWashCompletedEvent(subEN, database.Episode{Season: 1, Number: 5}, audit2)

	// processRSSFeed: duplicate skip, filter reject, personal skip, and classic auto-create
	_ = database.DB.Create(&database.DownloadRecord{TorrentURL: "https://example.com/dup.torrent"}).Error
	enabledTrue := true
	subFiltered := database.Subscription{
		TitleCN:    "葬送的芙莉莲",
		Season:     1,
		Enabled:    &enabledTrue,
		FilterJSON: `{"exclude":["720P"]}`,
	}
	if err := database.DB.Create(&subFiltered).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	rssItems := []core.TorrentItem{
		{Title: "[ANi] 葬送的芙莉莲 - 01 [1080P]", URL: "https://example.com/dup.torrent"},
		{Title: "[ANi] 葬送的芙莉莲 - 02 [720P]", URL: "https://example.com/720.torrent"},
		{Title: "[ANi] 新番测试作品 - 01 [1080P]", URL: "https://example.com/new.torrent", InfoHash: "dddddddddddddddddddddddddddddddddddddddd"},
	}
	s.processRSSFeed(ctx, rssItems, []database.Subscription{subFiltered}, core.RSSModePersonal, true)
	s.processRSSFeed(ctx, []core.TorrentItem{
		{Title: "[ANi] 经典模式新番 - 01 [1080P]", URL: "https://example.com/classic.torrent", InfoHash: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"},
	}, nil, core.RSSModeClassic, true)
	s.pollRSSRunning.Store(true)
	s.pollRSS(ctx)
	s.pollRSSRunning.Store(false)

	// Switch to stateless bus before starting concurrent tickers
	s.bus = &phase31EventBus{}

	// Fire all fast tickers in runTimers
	upsertSetting(t, "SEED_CLEANUP_ENABLED", "true")
	upsertSetting(t, "WASH_CLEANUP_INTERVAL", "15ms")
	upsertSetting(t, mediasync.SettingBGMTokenCheckInterval, "15ms")
	upsertSetting(t, mediasync.SettingSyncInterval, "15ms")
	upsertSetting(t, seedcleanup.SettingInterval, "15ms")
	runCtx, runCancel := context.WithCancel(context.Background())
	doneCh := s.StartAsync(runCtx)
	time.Sleep(60 * time.Millisecond)
	runCancel()
	<-doneCh
}

type phase31EventBusCapture struct {
	onEvent func(core.Event)
}

func (b *phase31EventBusCapture) Publish(ev core.Event) {
	if b.onEvent != nil {
		b.onEvent(ev)
	}
}
func (b *phase31EventBusCapture) Subscribe(string, core.EventHandler) core.SubscriptionID { return 1 }
func (b *phase31EventBusCapture) Unsubscribe(string, core.SubscriptionID)                 {}

type phase31RSSSourceStub struct {
	stubSupplementSource
	items map[string][]core.TorrentItem
	errs  map[string]error
}

func (r *phase31RSSSourceStub) Name() string { return "phase31-rss" }
func (r *phase31RSSSourceStub) IsAvailable(_ context.Context) bool { return true }
func (r *phase31RSSSourceStub) FetchRSS(_ context.Context, url string) ([]core.TorrentItem, error) {
	if err, ok := r.errs[url]; ok {
		return nil, err
	}
	return r.items[url], nil
}
func (r *phase31RSSSourceStub) Search(_ context.Context, _ string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (r *phase31RSSSourceStub) FetchHistory(_ context.Context, _ string, _ core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}

func TestPhase31_ProcessRSSBuildFilterAndWashEdges(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ctx := context.Background()

	// buildFilter: AllowedSubgroups + ExcludedKeywords + FilterJSON + comma-separated SubgroupName
	f1 := buildFilter(database.Subscription{
		TitleCN:          "葬送的芙莉莲",
		SubgroupName:     "ANi, LoliHouse",
		ExcludedKeywords: `["BIG5"]`,
		FilterJSON:       `{"include_keywords":["1080P"],"exclude_keywords":["720P"],"resolution":"1080p"}`,
	})
	if len(f1.AllowedSubgroups) != 2 || len(f1.IncludeKeywords) != 1 || len(f1.ExcludeKeywords) != 2 || f1.Resolution != "1080p" {
		t.Fatalf("unexpected buildFilter result: %+v", f1)
	}
	f2 := buildFilter(database.Subscription{
		TitleCN:          "葬送的芙莉莲",
		AllowedSubgroups: `["Sakurato"]`,
	})
	if len(f2.AllowedSubgroups) != 1 || f2.AllowedSubgroups[0] != "Sakurato" {
		t.Fatalf("unexpected AllowedSubgroups: %+v", f2.AllowedSubgroups)
	}

	sub := database.Subscription{
		TitleCN:          "葬送的芙莉莲",
		TitleJP:          "葬送のフリーレン",
		Season:           1,
		Enabled:          func() *bool { b := true; return &b }(),
		AllowedSubgroups: `["ANi"]`,
		RSSURL:           "https://mikan.example/RSS/Bangumi?bangumiId=1234",
		MikanID:          "1234",
	}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}

	// Pre-seed DownloadRecord so existingURLs dedup skips it
	_ = database.DB.Create(&database.DownloadRecord{
		TorrentURL: "https://mikan.example/dup.torrent",
	}).Error

	var published []string
	bus := &phase31EventBusCapture{onEvent: func(ev core.Event) { published = append(published, ev.Type) }}
	src := &phase31RSSSourceStub{
		items: map[string][]core.TorrentItem{
			"https://mikan.example/RSS/Bangumi?bangumiId=1234": {
				{Title: "[ANi] 葬送的芙莉莲 - 01 [1080P]", URL: "https://mikan.example/dup.torrent", GroupName: "ANi"},
				{Title: "[Other] 葬送的芙莉莲 - 02 [1080P]", URL: "https://mikan.example/filtered.torrent", GroupName: "Other"},
				{Title: "[ANi] 葬送的芙莉莲 - 03 [1080P]", URL: "https://mikan.example/ok.torrent", InfoHash: "1111111111111111111111111111111111111111", GroupName: "ANi", Size: 500000},
			},
			"https://mikan.example/global.xml": {
				{Title: "[ANi] 未订阅番剧 - 01 [1080P]", URL: "https://mikan.example/unmatched1.torrent", GroupName: "ANi"},
				{Title: "[ANi] 另一部未订阅 - 02 [1080P]", URL: "https://mikan.example/unmatched2.torrent", GroupName: "ANi"},
			},
		},
		errs: map[string]error{
			"https://mikan.example/err.xml": errors.New("rss upstream 503"),
		},
	}

	s := &Scheduler{
		cfg:        &config.Config{},
		source:     src,
		downloader: &phase31QBStub{},
		bus:        bus,
	}
	s.SetTaskParser(parser.NewRegexParser())

	// pollRSS with both subscription feed and global feed
	upsertSetting(t, "MIKAN_RSS_URL", "https://mikan.example/global.xml")
	upsertSetting(t, "MIKAN_RSS_MODE", core.RSSModePersonal)
	s.pollRSS(ctx)
	if len(published) == 0 {
		t.Fatal("expected EventDownloadStarted published for matched RSS item")
	}

	// pollRSS fetch error branch
	upsertSetting(t, "MIKAN_RSS_URL", "https://mikan.example/err.xml")
	s.pollRSS(ctx)

	// tryEnqueueWashUpgrade disabled/empty branches
	if ok, err := s.tryEnqueueWashUpgrade(ctx, sub, core.TorrentItem{Title: "x"}, 1, 0, "o1"); ok || err != nil {
		t.Fatalf("number<=0 should return false,nil; got %v,%v", ok, err)
	}
	if ok, err := s.tryEnqueueWashUpgrade(ctx, sub, core.TorrentItem{Title: "x"}, 1, 3, "o2"); ok || err != nil {
		t.Fatalf("disabled wash policy should return false,nil; got %v,%v", ok, err)
	}

	// publishDownloadFailure branch
	s.publishDownloadFailure(core.TorrentItem{Title: "Fail Item", URL: "https://mikan.example/fail.torrent"}, sub.ID, errors.New("qb rejected"))
}
