package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase46C_SupplementGuardsAndSync(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "supp46c.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	s := &Scheduler{}

	// 1. Canceled context exits immediately
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	s.pollSupplement(cCtx)

	// 2. Running flag skips cleanly
	s.pollSupplementRunning.Store(true)
	s.pollSupplement(context.Background())
	if !s.pollSupplementRunning.Load() {
		t.Fatal("expected pollSupplementRunning to stay true when skipped")
	}
	s.pollSupplementRunning.Store(false)

	// 3. Empty DB returns cleanly
	s.pollSupplement(context.Background())

	// 4. All subscriptions complete -> no targets
	enabled := true
	disabled := false
	fullSub := database.Subscription{
		TitleCN:         "Full Sub",
		Enabled:         &enabled,
		TotalEpisodes:   1,
		CurrentEpisodes: 0, // mismatch triggers SyncEpisodeProgress
		Completed:       false,
	}
	if err := database.DB.Create(&fullSub).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: fullSub.ID,
		Season:         1,
		Number:         1,
		Status:         "organized",
		OrganizedAt:    &now,
		FinalPath:      filepath.Join(t.TempDir(), "ep01.mkv"),
	}).Error; err != nil {
		t.Fatal(err)
	}
	s.pollSupplement(context.Background())

	// 5. TriggerSupplement edge cases
	disabledSub := database.Subscription{
		TitleCN: "Disabled Sub",
		Enabled: &disabled,
	}
	if err := database.DB.Create(&disabledSub).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.TriggerSupplement(context.Background(), disabledSub.ID); err == nil {
		t.Fatal("expected error for disabled subscription")
	}
	if err := s.TriggerSupplement(context.Background(), 999999); err == nil {
		t.Fatal("expected error for missing subscription")
	}
	if err := s.TriggerSupplement(cCtx, fullSub.ID); err == nil {
		t.Fatal("expected error for canceled context")
	}
}

func TestPhase46C_ResetWithJitter_And_RuntimeHelpers(t *testing.T) {
	tk := time.NewTicker(time.Hour)
	defer tk.Stop()
	resetWithJitter(tk, 30*time.Second)

	cfg := &config.Config{}
	cfg.Organizer.TVBasePath = "/tmp/tv-46c"
	cfg.Mikan.RSSMode = core.RSSModeClassic
	cfg.Scheduler.SeedCleanupEnabled = true
	s := &Scheduler{
		mikanRSSURL: "http://127.0.0.1:1/rss.xml",
	}
	s.cfg = cfg

	if got := s.getTVBasePath(); got != "/tmp/tv-46c" {
		t.Fatalf("unexpected TVBasePath: %q", got)
	}
	if got := s.getRSSMode(); got != core.RSSModeClassic {
		t.Fatalf("unexpected RSSMode: %q", got)
	}
	if !s.isSeedCleanupEnabled() {
		t.Fatal("expected SeedCleanupEnabled=true")
	}
	if got := s.getMikanRSSURL(); got != "http://127.0.0.1:1/rss.xml" {
		t.Fatalf("unexpected MikanRSSURL: %q", got)
	}
}

func TestPhase46C_PollRSS_LocalServer_PersonalModeAndGuard(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "rss46c.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	rssXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Test</title>
<item><title>[TestGroup] Unknown Show - 01 [1080p]</title><link>http://127.0.0.1/item1</link>
<enclosure url="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567" type="application/x-bittorrent" /></item>
<item><title>[TestGroup] Unknown Show - 02 [1080p]</title><link>http://127.0.0.1/item2</link>
<enclosure url="magnet:?xt=urn:btih:fedcba9876543210fedcba9876543210fedcba98" type="application/x-bittorrent" /></item>
</channel></rss>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(rssXML))
	}))
	defer srv.Close()

	cfg := &config.Config{}
	cfg.Mikan.RSSMode = core.RSSModePersonal
	s := &Scheduler{
		mikanRSSURL: srv.URL,
		cfg:         cfg,
		source:      &stubSupplementSource{},
	}

	// Already running guard
	s.pollRSSRunning.Store(true)
	s.pollRSS(context.Background())
	if !s.pollRSSRunning.Load() {
		t.Fatal("expected pollRSSRunning to remain true when skipped")
	}
	s.pollRSSRunning.Store(false)

	// Personal mode skips unmatched items cleanly
	s.pollRSS(context.Background())
}

func TestPhase46C_VolumeDiagnosticsAndReviewMark(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "vol46c.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	d := make(volumeDiagnostics)
	volErr := organizer.VolumeUnavailableError{Volume: organizer.LibraryVolume{Root: "/tmp/lib"}}
	ep1 := database.Episode{Title: "Ep 1"}
	ep2 := database.Episode{Title: "Ep 2"}
	if d.collect(ep1, errOrganizationReview) {
		t.Fatal("non-VolumeUnavailableError should not be collected")
	}
	_ = volErr
	d[volumeIssue{volume: organizer.LibraryVolume{Root: "/tmp/lib"}, reason: "offline"}] = volumeDiagnostic{count: 2, title: ep1.Title}
	d[volumeIssue{volume: organizer.LibraryVolume{Root: "/tmp/lib2"}, reason: "offline"}] = volumeDiagnostic{count: 1, title: ep2.Title}
	d.report()

	enabled := true
	sub := database.Subscription{TitleCN: "Review Sub", Enabled: &enabled}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{SubscriptionID: sub.ID, Title: "Review Ep", Season: 1, Number: 1, Status: "downloaded"}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{}
	s.reportOrganizationError(context.Background(), ep, errOrganizationReview)

	var reloaded database.Episode
	if err := database.DB.First(&reloaded, ep.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.ReviewReason == "" {
		t.Fatal("expected ReviewReason to be populated")
	}
}

type phase46CStubDL struct {
	status core.DownloadTask
	err    error
}

func (d *phase46CStubDL) Add(context.Context, core.TorrentItem, string) error              { return nil }
func (d *phase46CStubDL) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return d.status, d.err
}
func (d *phase46CStubDL) List(context.Context) ([]core.DownloadTask, error) { return nil, nil }
func (d *phase46CStubDL) Delete(context.Context, string, bool) error        { return nil }
func (d *phase46CStubDL) Name() string                                        { return "stub46c" }
func (d *phase46CStubDL) Pause(context.Context, string) error                 { return nil }
func (d *phase46CStubDL) Resume(context.Context, string) error                { return nil }
func (d *phase46CStubDL) IsAvailable(context.Context) bool                    { return true }

func TestPhase46C_AutoCreateSubscription_And_OrgSource(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "auto46c.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><button class="js-subscribe_bangumi_page" data-bangumiid="9988"></button><div class="bangumi-poster" style="background-image:url('/img/p.jpg')"></div></body></html>`))
	}))
	defer srv.Close()

	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	origClient := httpx.Default
	httpx.Default = &http.Client{Transport: p40RewriteTransport{target: target, base: http.DefaultTransport}}
	defer func() { httpx.Default = origClient }()

	s := &Scheduler{source: source.NewMikanSource("mikanime.tv", "", nil)}
	item := core.TorrentItem{
		Title:      "[Group] Test Auto Sub - 01 [1080p]",
		EpisodeURL: "https://mikanime.tv/Home/Episode/abc123",
	}

	// First call creates subscription
	id1, err := autoCreateSubscription(context.Background(), s, item)
	if err != nil || id1 == 0 {
		t.Fatalf("expected autoCreateSubscription to succeed, id=%d err=%v", id1, err)
	}
	// Second call reuses existing enabled subscription
	id2, err := autoCreateSubscription(context.Background(), s, item)
	if err != nil || id2 != id1 {
		t.Fatalf("expected reuse of id=%d, got id=%d err=%v", id1, id2, err)
	}
	// Disabling subscription makes subsequent autoCreateSubscription fail
	if err := database.DB.Model(&database.Subscription{}).Where("id = ?", id1).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := autoCreateSubscription(context.Background(), s, item); err == nil {
		t.Fatal("expected error for disabled existing subscription")
	}

	// organizationSource branches
	enabled := true
	sub := database.Subscription{TitleCN: "Org Sub", Enabled: &enabled}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	// 1. nil downloader
	if path, _, err := s.organizationSource(context.Background(), database.Episode{TorrentHash: "0123456789abcdef0123456789abcdef01234567"}, sub, nil); err != nil || path != "" {
		t.Fatalf("expected empty nil result, path=%q err=%v", path, err)
	}
	// 2. GetStatus error
	errDL := &phase46CStubDL{err: errOrganizationReview}
	if _, _, err := s.organizationSource(context.Background(), database.Episode{TorrentHash: "0123456789abcdef0123456789abcdef01234567"}, sub, errDL); err == nil {
		t.Fatal("expected error from GetStatus")
	}
	// 3. Incomplete task
	incDL := &phase46CStubDL{status: core.DownloadTask{Status: "downloading", Progress: 0.5}}
	if path, _, err := s.organizationSource(context.Background(), database.Episode{TorrentHash: "0123456789abcdef0123456789abcdef01234567"}, sub, incDL); err != nil || path != "" {
		t.Fatalf("expected empty result for incomplete task, path=%q err=%v", path, err)
	}
	// 4. Complete task with empty ContentPath and non-local SourceFile
	dir := t.TempDir()
	compDL := &phase46CStubDL{status: core.DownloadTask{Status: "completed", Progress: 1, SavePath: dir, Name: "show"}}
	if _, _, err := s.organizationSource(context.Background(), database.Episode{
		TorrentHash: "0123456789abcdef0123456789abcdef01234567",
		SourceFile:  "../escape.mkv",
	}, sub, compDL); err == nil {
		t.Fatal("expected review error for non-local SourceFile")
	}
}
