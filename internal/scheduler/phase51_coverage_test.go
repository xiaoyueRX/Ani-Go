package scheduler

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase51VolumeDiagnosticsAndReportError(t *testing.T) {
	setupCloud115StrmTestDB(t)
	s := &Scheduler{}

	diag := volumeDiagnostics{}
	ep1 := database.Episode{Title: "Ep 1"}
	ep2 := database.Episode{Title: "Ep 2"}

	if diag.collect(ep1, errors.New("regular error")) {
		t.Fatal("expected non-VolumeUnavailableError to return false")
	}
	diag[volumeIssue{volume: organizer.LibraryVolume{Root: "/tv", ID: "tv"}, reason: "unmounted"}] = volumeDiagnostic{count: 2, title: ep1.Title}
	diag[volumeIssue{volume: organizer.LibraryVolume{Root: "/movie", ID: "movie"}, reason: "unmounted"}] = volumeDiagnostic{count: 1, title: ep2.Title}
	diag.report()

	sub := database.Subscription{TitleCN: "DiagTest"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{SubscriptionID: sub.ID, Title: "Ep 1", Status: "downloaded"}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}
	s.reportOrganizationError(context.Background(), ep, errors.New("transient io error"))
	s.reportOrganizationError(context.Background(), ep, errOrganizationReview)
}

func TestPhase51BoundIdentityProblemBranches(t *testing.T) {
	tvSub := database.Subscription{TitleCN: "TestTV", AnimeType: "TV"}
	movieSub := database.Subscription{TitleCN: "TestMovie", AnimeType: "Movie"}

	epConfirmed := database.Episode{
		ConfirmedIdentity: "stale-token",
		Season:            1,
		Number:            1,
		SourceFile:        "S01E01.mkv",
	}
	if kind, reason := boundIdentityProblem(epConfirmed, tvSub, 100, 1000); kind != database.ReviewEpisodeIdentity || reason == "" {
		t.Fatalf("expected episode identity mismatch, got (%q, %q)", kind, reason)
	}
	if kind, reason := boundIdentityProblem(epConfirmed, movieSub, 100, 1000); kind != database.ReviewMovieSelection || reason == "" {
		t.Fatalf("expected movie selection mismatch, got (%q, %q)", kind, reason)
	}

	epReview := database.Episode{ReviewKind: database.ReviewEpisodeIdentity}
	if kind, reason := boundIdentityProblem(epReview, tvSub, 100, 1000); kind != database.ReviewEpisodeIdentity || reason == "" {
		t.Fatalf("expected pending review kind, got (%q, %q)", kind, reason)
	}

	epInvalid := database.Episode{Season: -1, Number: 0, SourceFile: "foo.mkv"}
	if kind, reason := boundIdentityProblem(epInvalid, tvSub, 100, 1000); kind != database.ReviewEpisodeIdentity || reason == "" {
		t.Fatalf("expected invalid episode identity, got (%q, %q)", kind, reason)
	}

	epConflict := database.Episode{Season: 1, Number: 2, SourceFile: "Show S02E05.mkv"}
	if kind, reason := boundIdentityProblem(epConflict, tvSub, 100, 1000); kind != database.ReviewEpisodeIdentity || reason == "" {
		t.Fatalf("expected explicit season conflict, got (%q, %q)", kind, reason)
	}

	epDrift := database.Episode{Season: 1, Number: 1, SourceFile: "Show S01E01.mkv", SourceModTime: 1000, FileSize: 500}
	if kind, reason := boundIdentityProblem(epDrift, tvSub, 600, 2000); kind != "" || reason == "" {
		t.Fatalf("expected source drift reason, got (%q, %q)", kind, reason)
	}

	if kind, reason := boundIdentityProblem(epDrift, tvSub, 500, 1000); kind != "" || reason != "" {
		t.Fatalf("expected clean match, got (%q, %q)", kind, reason)
	}
}

func TestPhase51BindMeasuredMemberErrors(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ctx := context.Background()
	sub := database.Subscription{TitleCN: "BindTest"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	hash := "0123456789abcdef0123456789abcdef01234567"
	ep := database.Episode{SubscriptionID: sub.ID, Title: "Ep1", TorrentHash: hash, Status: "downloaded"}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := bindMeasuredMember(ctx, ep, core.DownloadTask{Hash: "ffffffffffffffffffffffffffffffffffffffff", SavePath: "/dl"}, downloader.CompletedFile{Path: "/dl/a.mkv"}); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for mismatched hash, got %v", err)
	}

	if _, err := bindMeasuredMember(ctx, ep, core.DownloadTask{Hash: hash, SavePath: "/dl/sub"}, downloader.CompletedFile{Path: "/other/a.mkv"}); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for outside path, got %v", err)
	}

	dup := database.Episode{
		SubscriptionID: sub.ID,
		Title:          "Ep2",
		TorrentHash:    hash,
		SourceFile:     "a.mkv",
		ReservationKey: func() *string { v := database.EpisodeFileReservationKey(sub.ID, hash, "a.mkv"); return &v }(),
		Status:         "organized",
	}
	if err := database.DB.Create(&dup).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := bindMeasuredMember(ctx, ep, core.DownloadTask{Hash: hash, SavePath: "/dl"}, downloader.CompletedFile{Path: filepath.Join("/dl", "a.mkv"), Size: 100, ModTime: 200}); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for duplicate reservation, got %v", err)
	}
}

func TestPhase51Cloud115StrmConfigAndGuards(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })

	cfg := loadCloud115StrmConfig()
	if cfg.AutoExportIntervalMinutes <= 0 {
		t.Fatal("expected default interval with nil DB")
	}
	st := loadCloud115StrmAutoState()
	if st.LastScanned != 0 {
		t.Fatal("expected zero state with nil DB")
	}
	saveCloud115StrmAutoState(st)

	s := &Scheduler{}
	s.pollCloud115Strm(context.Background())

	setupCloud115StrmTestDB(t)
	if err := database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: "{bad-json"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmAutoState, Value: "{bad-json"}).Error; err != nil {
		t.Fatal(err)
	}
	_ = loadCloud115StrmConfig()
	_ = loadCloud115StrmAutoState()

	if err := database.DB.Model(&database.Setting{}).Where("key = ?", cloud115.SettingKeyStrmConfig).
		Update("value", `{"enabled":true,"preset":"openlist","base_prefix":"https://alist.example/d/115","auto_export":true,"auto_export_interval_minutes":1}`).Error; err != nil {
		t.Fatal(err)
	}
	if d := s.cloud115StrmInterval(); d != time.Duration(cloud115.MinAutoExportIntervalMinutes)*time.Minute {
		t.Fatalf("expected clamped min interval, got %v", d)
	}

	saveCloud115StrmAutoState(cloud115.StrmAutoState{LastScanned: 7})
	if got := loadCloud115StrmAutoState(); got.LastScanned != 7 {
		t.Fatalf("expected LastScanned=7, got %d", got.LastScanned)
	}
}

type phase51StubDownloader struct {
	core.Downloader
	task core.DownloadTask
	err  error
}

func (d phase51StubDownloader) GetStatus(_ context.Context, _ string) (core.DownloadTask, error) {
	return d.task, d.err
}

func TestPhase51OrganizationSourceGuards(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ctx := context.Background()
	s := &Scheduler{}
	sub := database.Subscription{TitleCN: "SrcGuard", AnimeType: "TV"}
	hash := "1111111111111111111111111111111111111111"

	// nil downloader & unbound hash
	if path, members, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash}, sub, nil); err != nil || path != "" || members != nil {
		t.Fatalf("expected empty nil for nil dl, got %q %v %v", path, members, err)
	}
	if path, members, err := s.organizationSource(ctx, database.Episode{TorrentHash: ""}, sub, phase51StubDownloader{}); err != nil || path != "" || members != nil {
		t.Fatalf("expected empty nil for unbound hash, got %q %v %v", path, members, err)
	}

	// GetStatus error
	if _, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash}, sub, phase51StubDownloader{err: errors.New("rpc down")}); err == nil {
		t.Fatal("expected GetStatus error")
	}

	// Incomplete task
	if path, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash}, sub, phase51StubDownloader{task: core.DownloadTask{Hash: hash, Status: "downloading", Progress: 0.5}}); err != nil || path != "" {
		t.Fatalf("expected nil for incomplete task, got %q %v", path, err)
	}

	// Completed task with empty ContentPath & Name
	if path, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash}, sub, phase51StubDownloader{task: core.DownloadTask{Hash: hash, Status: "completed", Progress: 1}}); err != nil || path != "" {
		t.Fatalf("expected nil for empty content path, got %q %v", path, err)
	}

	// Completed task pointing to directory with non-local SourceFile
	dir := t.TempDir()
	dlDir := phase51StubDownloader{task: core.DownloadTask{Hash: hash, Status: "completed", Progress: 1, SavePath: dir, ContentPath: dir}}
	if _, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash, SourceFile: "../escape.mkv"}, sub, dlDir); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for non-local SourceFile, got %v", err)
	}

	// Directory without batch flag
	if _, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash, Season: 1, Number: 1}, sub, dlDir); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for non-batch dir, got %v", err)
	}

	// Movie subscription with dir & bound SourceFile (unconfirmed) -> holdBoundMember
	movieSub := database.Subscription{TitleCN: "GuardMovie", AnimeType: "Movie"}
	if err := database.DB.Create(&movieSub).Error; err != nil {
		t.Fatal(err)
	}
	mEp := database.Episode{SubscriptionID: movieSub.ID, TorrentHash: hash, SourceFile: "movie.mkv", Status: "downloaded"}
	if err := database.DB.Create(&mEp).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.organizationSource(ctx, mEp, movieSub, dlDir); err != nil {
		t.Fatalf("expected holdBoundMember nil err, got %v", err)
	}

	// Non-video file
	txt := filepath.Join(dir, "readme.txt")
	if err := os.WriteFile(txt, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	dlTxt := phase51StubDownloader{task: core.DownloadTask{Hash: hash, Status: "completed", Progress: 1, SavePath: dir, ContentPath: txt}}
	if _, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash, Season: 1, Number: 1}, sub, dlTxt); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for non-video, got %v", err)
	}

	// Valid video file with mismatched SourceFile vs matching SourceFile
	vid := filepath.Join(dir, "Show S01E01.mkv")
	if err := os.WriteFile(vid, []byte("video-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	dlVid := phase51StubDownloader{task: core.DownloadTask{Hash: hash, Status: "completed", Progress: 1, SavePath: dir, ContentPath: vid}}
	if _, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash, Season: 1, Number: 1, SourceFile: "other.mkv"}, sub, dlVid); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for mismatched SourceFile, got %v", err)
	}
	gotPath, _, err := s.organizationSource(ctx, database.Episode{TorrentHash: hash, Season: 1, Number: 1, SourceFile: "Show S01E01.mkv"}, sub, dlVid)
	if err != nil || gotPath != vid {
		t.Fatalf("expected (%q, nil), got (%q, %v)", vid, gotPath, err)
	}

	// movieExtraSource fallback to Title
	if !movieExtraSource(movieSub, "NCOP.mkv", database.Episode{Title: "PV"}) {
		t.Fatal("expected movieExtraSource true for NCOP/PV")
	}
}


type phase51SeedCleanupStub struct {
	core.Downloader
	tasks   []core.DownloadTask
	listErr error
	deleted []string
}

func (d *phase51SeedCleanupStub) List(_ context.Context) ([]core.DownloadTask, error) {
	if d.listErr != nil {
		return nil, d.listErr
	}
	return d.tasks, nil
}

func (d *phase51SeedCleanupStub) Delete(_ context.Context, hash string, _ bool) error {
	d.deleted = append(d.deleted, hash)
	return nil
}

func TestPhase51PollSeedCleanupBranches(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ctx := context.Background()

	// 1. nil downloader guard
	(&Scheduler{}).pollSeedCleanup(ctx)

	// 2. re-entrancy guard
	sBusy := &Scheduler{downloader: &phase51SeedCleanupStub{}}
	sBusy.pollSeedCleanupRunning.Store(true)
	sBusy.pollSeedCleanup(ctx)

	// 3. list error branch + custom SEED_CLEANUP_MIN_RATIO setting
	if err := database.DB.Create(&database.Setting{Key: "SEED_CLEANUP_MIN_RATIO", Value: "0.5"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Setting{Key: "SEED_CLEANUP_MIN_SEED_TIME", Value: "1s"}).Error; err != nil {
		t.Fatal(err)
	}
	sErr := &Scheduler{downloader: &phase51SeedCleanupStub{listErr: errors.New("qb offline")}}
	sErr.pollSeedCleanup(ctx)

	// 4. full canDelete filter branches: unmanaged hash, unorganized ep, organized ep
	sub := database.Subscription{TitleCN: "SeedCleanShow"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	hashUnorg := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashOrg := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hashUnmanaged := "cccccccccccccccccccccccccccccccccccccccc"
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID,
		Title:          "Unorg",
		TorrentHash:    hashUnorg,
		Status:         "downloaded",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID,
		Title:          "Org",
		TorrentHash:    hashOrg,
		Status:         "organized",
		FinalPath:      "/tv/SeedCleanShow/Season 01/S01E01.mkv",
		OrganizedAt:    &now,
	}).Error; err != nil {
		t.Fatal(err)
	}

	dl := &phase51SeedCleanupStub{
		tasks: []core.DownloadTask{
			{Hash: hashUnmanaged, Name: "unmanaged", Status: "seeding", Progress: 1.0, Ratio: 2.0, SeedingTime: 999999},
			{Hash: hashUnorg, Name: "unorg", Status: "seeding", Progress: 1.0, Ratio: 2.0, SeedingTime: 999999},
			{Hash: hashOrg, Name: "org", Status: "seeding", Progress: 1.0, Ratio: 2.0, SeedingTime: 999999},
		},
	}
	sOK := &Scheduler{downloader: dl}
	sOK.pollSeedCleanup(ctx)
	if len(dl.deleted) != 1 || dl.deleted[0] != hashOrg {
		t.Fatalf("expected only organized hash %s to be deleted, got %v", hashOrg, dl.deleted)
	}
}

type phase51MikanCatalog struct {
	searchErr error
	results   []core.TorrentItem
	info      map[string]*source.MikanAnimeInfo
}

func (c phase51MikanCatalog) SearchAnime(_ context.Context, _ string) ([]core.TorrentItem, error) {
	return c.results, c.searchErr
}

func (c phase51MikanCatalog) GetAnimeInfo(_ context.Context, id string) (*source.MikanAnimeInfo, error) {
	return c.info[id], nil
}

type phase51SeedCleanerDL struct {
	core.Downloader
	tasks   []core.DownloadTask
	listErr error
	deleted []string
}

func (d *phase51SeedCleanerDL) List(_ context.Context) ([]core.DownloadTask, error) {
	return d.tasks, d.listErr
}

func (d *phase51SeedCleanerDL) Delete(_ context.Context, hash string, _ bool) error {
	d.deleted = append(d.deleted, hash)
	return nil
}

func TestPhase51LookupMikanDisambiguationAndSeedCleanup(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ctx := context.Background()

	sub := database.Subscription{TitleCN: "Frieren", TitleEN: "Frieren"}
	if got := lookupMikanID(ctx, phase51MikanCatalog{searchErr: errors.New("timeout")}, sub); got != "" {
		t.Fatalf("expected empty on search error, got %q", got)
	}

	ambig := phase51MikanCatalog{
		results: []core.TorrentItem{
			{BangumiID: "bad", Title: "Frieren"},
			{BangumiID: "101", Title: "Frieren"},
			{BangumiID: "102", Title: "Frieren"},
		},
	}
	if got := lookupMikanID(ctx, ambig, sub); got != "" {
		t.Fatalf("expected empty on ambiguous match, got %q", got)
	}

	subWithBGM := database.Subscription{TitleCN: "Frieren", MetadataProvider: "BGM.tv", MetadataID: "9999"}
	ambig.info = map[string]*source.MikanAnimeInfo{
		"101": {SubjectID: "1111"},
		"102": {SubjectID: "9999"},
	}
	if got := lookupMikanID(ctx, ambig, subWithBGM); got != "102" {
		t.Fatalf("expected 102 via subject disambiguation, got %q", got)
	}

	uniq := phase51MikanCatalog{results: []core.TorrentItem{{BangumiID: "205", Title: "Frieren"}}}
	if got := lookupMikanID(ctx, uniq, sub); got != "205" {
		t.Fatalf("expected 205, got %q", got)
	}

	const key = "PHASE51_TEST_DISAMBIG_KEY"
	if got := disambiguationSetting(key); got != "" {
		t.Fatalf("expected empty setting, got %q", got)
	}
	if err := database.DB.Create(&database.Setting{Key: key, Value: " from-db "}).Error; err != nil {
		t.Fatal(err)
	}
	if got := disambiguationSetting(key); got != "from-db" {
		t.Fatalf("expected from-db, got %q", got)
	}
	t.Setenv(key, " from-env ")
	if got := disambiguationSetting(key); got != "from-env" {
		t.Fatalf("expected from-env, got %q", got)
	}

	s := &Scheduler{}
	s.pollSeedCleanup(ctx)

	now := time.Now()
	s.downloader = &phase51SeedCleanerDL{listErr: errors.New("offline")}
	s.pollSeedCleanupRunning.Store(true)
	s.pollSeedCleanup(ctx)
	s.pollSeedCleanupRunning.Store(false)
	s.pollSeedCleanup(ctx)

	if err := database.DB.Create(&database.Setting{Key: "SEED_CLEANUP_MIN_RATIO", Value: "1.5"}).Error; err != nil {
		t.Fatal(err)
	}
	subRow := database.Subscription{TitleCN: "SeedShow"}
	if err := database.DB.Create(&subRow).Error; err != nil {
		t.Fatal(err)
	}
	hashOK := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashNotOrg := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: subRow.ID, Title: "Ep1", TorrentHash: hashOK,
		Status: "organized", FinalPath: "/tv/SeedShow/S01E01.mkv", OrganizedAt: &now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: subRow.ID, Title: "Ep2", TorrentHash: hashNotOrg,
		Status: "downloaded",
	}).Error; err != nil {
		t.Fatal(err)
	}

	dl := &phase51SeedCleanerDL{
		tasks: []core.DownloadTask{
			{Hash: "", Status: "seeding", Progress: 1, Ratio: 3.0, SeedingTime: int64((72 * time.Hour).Seconds())},
			{Hash: "cccccccccccccccccccccccccccccccccccccccc", Status: "seeding", Progress: 1, Ratio: 3.0, SeedingTime: int64((72 * time.Hour).Seconds())},
			{Hash: hashNotOrg, Status: "seeding", Progress: 1, Ratio: 3.0, SeedingTime: int64((72 * time.Hour).Seconds())},
			{Hash: hashOK, Status: "seeding", Progress: 1, Ratio: 3.0, SeedingTime: int64((72 * time.Hour).Seconds())},
		},
	}
	s.downloader = dl
	s.pollSeedCleanup(ctx)
	if len(dl.deleted) != 1 || dl.deleted[0] != hashOK {
		t.Fatalf("expected only %s deleted, got %v", hashOK, dl.deleted)
	}
}


func TestPhase51WashCleanupAndCommitGuards(t *testing.T) {
	ctx := context.Background()
	s := &Scheduler{}

	// pollWashCleanup nil DB guard
	origDB := database.DB
	database.DB = nil
	s.pollWashCleanup(ctx)
	database.DB = origDB

	setupCloud115StrmTestDB(t)

	// pollWashCleanup re-entrancy guard & normal empty run
	s.pollWashCleanupRunning.Store(true)
	s.pollWashCleanup(ctx)
	s.pollWashCleanupRunning.Store(false)
	s.pollWashCleanup(ctx)

	// commitWashUpgrade: zero target ID & missing old episode
	if p, handled, err := s.commitWashUpgrade(ctx, database.Episode{}, database.Subscription{}, "", core.Anime{}, core.Episode{}); err != nil || handled || p != "" {
		t.Fatalf("expected no-op for zero WashTargetEpisodeID, got %q %v %v", p, handled, err)
	}
	if p, handled, err := s.commitWashUpgrade(ctx, database.Episode{WashTargetEpisodeID: 99999}, database.Subscription{}, "", core.Anime{}, core.Episode{}); err != nil || handled || p != "" {
		t.Fatalf("expected no-op for missing old episode, got %q %v %v", p, handled, err)
	}
}
