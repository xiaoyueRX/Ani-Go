package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
)

type p40RewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t p40RewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	return t.base.RoundTrip(clone)
}

type p40FakeOrganizer struct {
	previewFn func(context.Context, string, core.Anime, core.Episode) (organizer.PreviewResult, error)
}

func (f p40FakeOrganizer) Name() string { return "p40" }
func (f p40FakeOrganizer) Organize(context.Context, string, core.Anime, core.Episode) (string, error) {
	return "", nil
}
func (f p40FakeOrganizer) Preview(ctx context.Context, src string, a core.Anime, e core.Episode) (organizer.PreviewResult, error) {
	return f.previewFn(ctx, src, a, e)
}

func TestPhase40_SaveCloud115StrmAutoState(t *testing.T) {
	prevDB := database.DB
	database.DB = nil
	// Nil DB is a safe no-op
	saveCloud115StrmAutoState(cloud115.StrmAutoState{})
	database.DB = prevDB

	dbPath := filepath.Join(t.TempDir(), "sched_p40_strm.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		database.DB = prevDB
	})

	want := cloud115.StrmAutoState{
		TotalExported: 2,
		Records: map[string]cloud115.StrmAutoTaskRecord{
			"hash-1": {ExportedAt: "2026-12-28T00:00:00Z"},
		},
	}
	saveCloud115StrmAutoState(want)
	got := loadCloud115StrmAutoState()
	if got.TotalExported != 2 || got.Records["hash-1"].ExportedAt == "" {
		t.Fatalf("expected persisted state, got %+v", got)
	}

	// Update existing row (OnConflict update branch)
	want.TotalExported = 5
	saveCloud115StrmAutoState(want)
	got = loadCloud115StrmAutoState()
	if got.TotalExported != 5 {
		t.Fatalf("expected updated TotalExported=5, got %d", got.TotalExported)
	}
}

func TestPhase40_LegacyRenameDestination(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "src.mkv")
	dstSame := filepath.Join(dir, "same.mkv")
	dstNew := filepath.Join(dir, "new.mkv")
	data := []byte("fake-video-content-0123456789")
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dstSame, data, 0o644); err != nil {
		t.Fatal(err)
	}

	sub := database.Subscription{TitleCN: "Demo"}
	ep := database.Episode{Number: 1, FinalPath: srcPath}

	// Invalid episode identity
	sNoOrg := &Scheduler{}
	if _, ok := sNoOrg.legacyRenameDestination(context.Background(), database.Episode{Number: 0}, sub, 0); ok {
		t.Fatal("expected false for invalid episode identity")
	}
	// Organizer missing Preview
	if _, ok := sNoOrg.legacyRenameDestination(context.Background(), ep, sub, 1); ok {
		t.Fatal("expected false when organizer has no Preview")
	}

	// Destination does not exist -> true
	sNew := &Scheduler{organizer: p40FakeOrganizer{
		previewFn: func(context.Context, string, core.Anime, core.Episode) (organizer.PreviewResult, error) {
			return organizer.PreviewResult{FinalPath: dstNew}, nil
		},
	}}
	if got, ok := sNew.legacyRenameDestination(context.Background(), ep, sub, 1); !ok || got != dstNew {
		t.Fatalf("expected (%s, true), got (%s, %v)", dstNew, got, ok)
	}

	// Destination exists with identical content -> true
	sSame := &Scheduler{organizer: p40FakeOrganizer{
		previewFn: func(context.Context, string, core.Anime, core.Episode) (organizer.PreviewResult, error) {
			return organizer.PreviewResult{FinalPath: dstSame}, nil
		},
	}}
	if _, ok := sSame.legacyRenameDestination(context.Background(), ep, sub, 1); !ok {
		t.Fatal("expected true for identical existing regular file")
	}
}

func TestPhase40_ExtractMikanMetadataAndAutoCreateSub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Home/Episode/btn":
			_, _ = w.Write([]byte(`<html><body>
				<button class="js-subscribe_bangumi_page" data-bangumiid="3899"></button>
				<div class="bangumi-poster" style="background-image:url('/images/Bangumi/3899.jpg')"></div>
			</body></html>`))
		case "/Home/Episode/fallback":
			_, _ = w.Write([]byte(`<html><body>
				<a href="/Home/Bangumi/4042">Demo</a>
			</body></html>`))
		case "/Home/Episode/empty":
			_, _ = w.Write([]byte(`<html><body><p>no metadata</p></body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	origClient := httpx.Default
	httpx.Default = &http.Client{Transport: p40RewriteTransport{target: target, base: http.DefaultTransport}}
	t.Cleanup(func() { httpx.Default = origClient })

	mikan := source.NewMikanSource("", "mikan.local.test", nil)
	s := &Scheduler{source: mikan}

	// Empty EpisodeURL & nil source
	if id, cov := extractMikanMetadata(context.Background(), s, core.TorrentItem{}); id != "" || cov != "" {
		t.Fatalf("expected empty for blank EpisodeURL, got %q %q", id, cov)
	}
	if id, cov := extractMikanMetadata(context.Background(), &Scheduler{}, core.TorrentItem{EpisodeURL: "https://mikan.local.test/Home/Episode/btn"}); id != "" || cov != "" {
		t.Fatalf("expected empty for nil source, got %q %q", id, cov)
	}

	// Button data-bangumiid + poster
	if id, cov := extractMikanMetadata(context.Background(), s, core.TorrentItem{EpisodeURL: "https://mikan.local.test/Home/Episode/btn"}); id != "3899" || cov == "" {
		t.Fatalf("expected (3899, non-empty cover), got (%q, %q)", id, cov)
	}
	// Fallback href link
	if id, _ := extractMikanMetadata(context.Background(), s, core.TorrentItem{EpisodeURL: "https://mikan.local.test/Home/Episode/fallback"}); id != "4042" {
		t.Fatalf("expected fallback bangumiID=4042, got %q", id)
	}
	// Empty HTML
	if id, _ := extractMikanMetadata(context.Background(), s, core.TorrentItem{EpisodeURL: "https://mikan.local.test/Home/Episode/empty"}); id != "" {
		t.Fatalf("expected empty bangumiID for empty HTML, got %q", id)
	}

	// autoCreateSubscription with DB (existing active and disabled)
	prevDB := database.DB
	dbPath := filepath.Join(t.TempDir(), "sched_p40_autosub.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		database.DB = prevDB
	})

	enabledTrue := true
	enabledFalse := false
	activeSub := database.Subscription{TitleCN: "Active", BangumiID: "3899", MikanID: "3899", Enabled: &enabledTrue}
	disabledSub := database.Subscription{TitleCN: "Disabled", BangumiID: "4042", MikanID: "4042", Enabled: &enabledFalse}
	if err := database.DB.Create(&activeSub).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&disabledSub).Error; err != nil {
		t.Fatal(err)
	}

	gotID, err := autoCreateSubscription(context.Background(), s, core.TorrentItem{
		Title:      "[Sub] Active - 01",
		EpisodeURL: "https://mikan.local.test/Home/Episode/btn",
	})
	if err != nil || gotID != activeSub.ID {
		t.Fatalf("expected existing activeSub ID=%d, got %d err=%v", activeSub.ID, gotID, err)
	}
	if _, err := autoCreateSubscription(context.Background(), s, core.TorrentItem{
		Title:      "[Sub] Disabled - 01",
		EpisodeURL: "https://mikan.local.test/Home/Episode/fallback",
	}); err == nil {
		t.Fatal("expected error when matched subscription is disabled")
	}
}

func TestPhase40_CommitWashUpgradeAndPollWashCleanup(t *testing.T) {
	prevDB := database.DB
	database.DB = nil
	s := &Scheduler{}
	// Nil DB safe paths
	if _, handled, err := s.commitWashUpgrade(context.Background(), database.Episode{WashTargetEpisodeID: 1}, database.Subscription{}, "", core.Anime{}, core.Episode{}); handled || err != nil {
		t.Fatalf("expected unhandled nil error when DB=nil, got handled=%v err=%v", handled, err)
	}
	s.pollWashCleanup(context.Background())
	database.DB = prevDB

	dbPath := filepath.Join(t.TempDir(), "sched_p40_wash.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		database.DB = prevDB
	})

	// Missing WashTargetEpisodeID -> unhandled
	if _, handled, err := s.commitWashUpgrade(context.Background(), database.Episode{WashTargetEpisodeID: 0}, database.Subscription{}, "", core.Anime{}, core.Episode{}); handled || err != nil {
		t.Fatalf("expected unhandled when WashTargetEpisodeID=0, got handled=%v err=%v", handled, err)
	}
	// Non-existent target episode -> unhandled
	if _, handled, err := s.commitWashUpgrade(context.Background(), database.Episode{WashTargetEpisodeID: 99999}, database.Subscription{}, "", core.Anime{}, core.Episode{}); handled || err != nil {
		t.Fatalf("expected unhandled when target episode missing, got handled=%v err=%v", handled, err)
	}

	// pollWashCleanup runs cleanly with no due entries
	s.pollWashCleanup(context.Background())
	// Busy guard branch
	s.pollWashCleanupRunning.Store(true)
	s.pollWashCleanup(context.Background())
	s.pollWashCleanupRunning.Store(false)

	// Dry-Run upgrade branch
	sub := database.Subscription{TitleCN: "Wash Sub", BangumiID: "ws-1"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	wc := wash.DefaultConfig(); wc.Enabled = true; wc.DryRun = true; _, _ = wash.SaveGlobalConfig(database.DB, wc)
	oldEp := database.Episode{SubscriptionID: sub.ID, Number: 1, Status: "organized", OriginalName: "[Old] Ep 1", FinalPath: filepath.Join(t.TempDir(), "ep1.mkv")}
	if err := database.DB.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}
	newEp := database.Episode{SubscriptionID: sub.ID, Number: 1, Status: "downloaded", WashTargetEpisodeID: oldEp.ID, OriginalName: "[New] Ep 1 [1080p]"}
	if err := database.DB.Create(&newEp).Error; err != nil {
		t.Fatal(err)
	}
	// Default wash config is DryRun=true
	_, handled, err := s.commitWashUpgrade(context.Background(), newEp, sub, "", core.Anime{TitleCN: "Wash Sub"}, core.Episode{Season: 1, Number: 1})
	if !handled || err != nil {
		t.Fatalf("expected handled dry-run upgrade without error, got handled=%v err=%v", handled, err)
	}
}
