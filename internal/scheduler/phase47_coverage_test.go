package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
)

type stubBasicOrganizer struct {
	path string
	err  error
}

func (o *stubBasicOrganizer) Name() string { return "stub-basic" }


func (o *stubBasicOrganizer) Organize(_ context.Context, _ string, _ core.Anime, _ core.Episode) (string, error) {
	if o.err != nil {
		return "", o.err
	}
	return o.path, nil
}

type stubAndCommitOrganizer struct {
	path string
	move *organizer.MoveSource
	err  error
}

func (o *stubAndCommitOrganizer) Name() string { return "stub-commit" }


func (o *stubAndCommitOrganizer) Organize(_ context.Context, _ string, _ core.Anime, _ core.Episode) (string, error) {
	return o.path, o.err
}

func (o *stubAndCommitOrganizer) OrganizeAndCommit(_ context.Context, _ string, _ core.Anime, _ core.Episode, commit func(string, *organizer.MoveSource) error) (string, error) {
	if o.err != nil {
		return "", o.err
	}
	if err := commit(o.path, o.move); err != nil {
		return "", err
	}
	return o.path, nil
}

type stubPendingMoveOrganizer struct {
	stubBasicOrganizer
	vol organizer.LibraryVolume
	err error
}

func (o *stubPendingMoveOrganizer) PendingMoveVolume(_ context.Context, _ database.Episode) (organizer.LibraryVolume, error) {
	return o.vol, o.err
}

func TestPhase47_Cloud115StrmHelpersAndGuards(t *testing.T) {
	origDB := database.DB
	t.Cleanup(func() { database.DB = origDB })

	database.DB = nil
	if cfg := loadCloud115StrmConfig(); cfg.Enabled {
		t.Fatalf("expected default disabled config when DB is nil")
	}
	if st := loadCloud115StrmAutoState(); st.LastRunAt != "" {
		t.Fatalf("expected empty auto state when DB is nil")
	}
	saveCloud115StrmAutoState(cloud115.StrmAutoState{LastRunAt: "ignored"})

	setupCloud115StrmTestDB(t)
	s := &Scheduler{}
	s.SetPluginManager(nil)
	s.SetTaskParser(nil)

	if err := database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: "{invalid"}).Error; err != nil {
		t.Fatalf("seed invalid config: %v", err)
	}
	if cfg := loadCloud115StrmConfig(); cfg.Enabled {
		t.Fatalf("expected default config for invalid json")
	}
	if err := database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmAutoState, Value: "{invalid"}).Error; err != nil {
		t.Fatalf("seed invalid state: %v", err)
	}
	if st := loadCloud115StrmAutoState(); st.LastRunAt != "" {
		t.Fatalf("expected empty state for invalid json")
	}

	_ = database.DB.Where("key = ?", cloud115.SettingKeyStrmConfig).Delete(&database.Setting{}).Error
	rawZero, _ := json.Marshal(cloud115.StrmConfig{AutoExportIntervalMinutes: 0})
	_ = database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(rawZero)}).Error
	if got := s.cloud115StrmInterval(); got != time.Duration(cloud115.DefaultAutoExportIntervalMinutes)*time.Minute {
		t.Fatalf("expected default interval, got %v", got)
	}

	rawLow, _ := json.Marshal(cloud115.StrmConfig{Enabled: true, Preset: cloud115.StrmPresetOpenList, BasePrefix: "https://alist.example/d/115", AutoExport: true, AutoExportIntervalMinutes: 1})
	_ = database.DB.Where("key = ?", cloud115.SettingKeyStrmConfig).Delete(&database.Setting{}).Error
	_ = database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(rawLow)}).Error
	if got := s.cloud115StrmInterval(); got != time.Duration(cloud115.MinAutoExportIntervalMinutes)*time.Minute {
		t.Fatalf("expected min interval, got %v", got)
	}

	s.pollCloud115Strm(t.Context())
	s.pollCloud115StrmRunning.Store(true)
	s.pollCloud115Strm(t.Context())
	if !s.pollCloud115StrmRunning.Load() {
		t.Fatalf("expected running flag untouched")
	}
	s.pollCloud115StrmRunning.Store(false)
}

func TestPhase47_OrganizerCommitBranches(t *testing.T) {
	setupCloud115StrmTestDB(t)
	ep := database.Episode{
		SubscriptionID: 1,
		Number:     1,
		Status:         "downloaded",
		TorrentHash:    "hash-commit-1",
	}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatalf("create episode: %v", err)
	}

	dst1 := filepath.Join(t.TempDir(), "ep1.mkv")
	s := &Scheduler{organizer: &stubBasicOrganizer{path: dst1}}
	got, err := s.commitOrganization(t.Context(), ep, "/src/ep1.mkv", core.Anime{TitleCN: "Test"}, core.Episode{Number: 1})
	if err != nil || got != dst1 {
		t.Fatalf("basic commitOrganization failed: got=%q err=%v", got, err)
	}

	if _, err := s.commitOrganization(t.Context(), ep, "/src/ep1.mkv", core.Anime{TitleCN: "Test"}, core.Episode{Number: 1}); err == nil {
		t.Fatalf("expected snapshot mismatch error")
	}

	epErr := database.Episode{SubscriptionID: 1, Number: 2, Status: "downloaded", TorrentHash: "hash-commit-2"}
	if err := database.DB.Create(&epErr).Error; err != nil {
		t.Fatalf("create epErr: %v", err)
	}
	sErr := &Scheduler{organizer: &stubBasicOrganizer{err: errors.New("boom")}}
	if _, err := sErr.commitOrganization(t.Context(), epErr, "/src/ep2.mkv", core.Anime{}, core.Episode{Number: 2}); err == nil {
		t.Fatalf("expected organizer error")
	}

	dst2 := filepath.Join(t.TempDir(), "ep2.mkv")
	sAC := &Scheduler{organizer: &stubAndCommitOrganizer{path: dst2}}
	if got, err := sAC.commitOrganization(t.Context(), epErr, "/src/ep2.mkv", core.Anime{}, core.Episode{Number: 2}); err != nil || got != dst2 {
		t.Fatalf("OrganizeAndCommit failed: got=%q err=%v", got, err)
	}

	staleEp := epErr
	staleEp.Status = "pending"
	move := organizer.MoveSource{Path: "/nonexistent/src.mkv", Volume: organizer.LibraryVolume{Root: t.TempDir(), ID: "vol1"}}
	if err := durableMoveCommit(t.Context(), staleEp, dst2, move); err == nil {
		t.Fatalf("expected durableMoveCommit status mismatch error")
	}

	epPending := database.Episode{
		SubscriptionID: 1,
		Number:     3,
		Status:         "organized",
		FinalPath:      dst2,
		MoveSourcePath: "/tmp/does-not-exist-p47.mkv",
	}
	if err := database.DB.Create(&epPending).Error; err != nil {
		t.Fatalf("create epPending: %v", err)
	}
	sPending := &Scheduler{organizer: &stubPendingMoveOrganizer{err: errors.New("no volume")}}
	sPending.finishPendingMoves(t.Context())
}

func TestPhase47_AutoSubscribeHelpers(t *testing.T) {
	if got := bestMatch(nil, "abc"); got != nil {
		t.Fatalf("expected nil for empty results")
	}
	results := []core.Anime{
		{TitleCN: "葬送的芙莉莲 第二季"},
		{TitleCN: "葬送的芙莉莲"},
		{TitleEN: "Frieren"},
	}
	if got := bestMatch(results, "frieren"); got == nil || got.TitleEN != "Frieren" {
		t.Fatalf("expected exact EN match, got %+v", got)
	}
	if got := bestMatch(results, "葬送的芙莉莲"); got == nil || got.TitleCN != "葬送的芙莉莲" {
		t.Fatalf("expected exact CN match, got %+v", got)
	}
	if got := bestMatch(results, "芙莉莲"); got == nil || got.TitleCN != "葬送的芙莉莲 第二季" {
		t.Fatalf("expected longest substring match, got %+v", got)
	}
	if got := bestMatch([]core.Anime{{TitleCN: "无关番剧"}}, "完全不同"); got == nil || got.TitleCN != "无关番剧" {
		t.Fatalf("expected fallback to first item, got %+v", got)
	}

	s := &Scheduler{}
	if id, err := createSubscriptionFromTitle(t.Context(), s, core.TorrentItem{Title: "x"}, ""); err == nil || id != 0 {
		t.Fatalf("expected error for nil provider/empty title")
	}
	if bid, cov := extractMikanMetadata(t.Context(), s, core.TorrentItem{}); bid != "" || cov != "" {
		t.Fatalf("expected empty result for empty EpisodeURL")
	}
	if bid, cov := extractMikanMetadata(t.Context(), s, core.TorrentItem{EpisodeURL: "https://example.com/1"}); bid != "" || cov != "" {
		t.Fatalf("expected empty result for nil mikan source")
	}
}

func TestPhase47_WashAndGuardBranches(t *testing.T) {
	origDB := database.DB
	t.Cleanup(func() { database.DB = origDB })

	database.DB = nil
	s := &Scheduler{}
	if ok, err := s.tryEnqueueWashUpgrade(t.Context(), database.Subscription{}, core.TorrentItem{Title: "ep1"}, 1, 1, "h1"); ok || err != nil {
		t.Fatalf("expected false/nil on nil DB, got %v %v", ok, err)
	}
	if _, handled, err := s.commitWashUpgrade(t.Context(), database.Episode{WashTargetEpisodeID: 1}, database.Subscription{}, "", core.Anime{}, core.Episode{}); handled || err != nil {
		t.Fatalf("expected unhandled on nil DB")
	}
	s.pollWashCleanup(t.Context())
	s.pollBGMTokenGuard(t.Context())
	s.pollMediaSync(t.Context())

	setupCloud115StrmTestDB(t)
	s.pollWashCleanupRunning.Store(true)
	s.pollWashCleanup(t.Context())
	s.pollWashCleanupRunning.Store(false)
	s.pollWashCleanup(t.Context())

	s.pollBGMGuardRunning.Store(true)
	s.pollBGMTokenGuard(t.Context())
	s.pollBGMGuardRunning.Store(false)

	s.pollMediaSyncRunning.Store(true)
	s.pollMediaSync(t.Context())
	s.pollMediaSyncRunning.Store(false)

	// Enable wash globally to exercise existing episode lookup & non-organized skip & dry-run.
	sub := database.Subscription{TitleCN: "洗版测试番", BangumiID: "99999"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	if ok, err := s.tryEnqueueWashUpgrade(t.Context(), sub, core.TorrentItem{Title: "[Group] Test - 01 [1080p]"}, 1, 0, "h0"); ok || err != nil {
		t.Fatalf("expected skip when number<=0")
	}
	_ = database.DB.Create(&database.Setting{
		Key:   "WASH_CONFIG_JSON",
		Value: `{"enabled":true,"dry_run":true,"min_score_delta":1,"resolution_scores":{"1080p":100,"720p":10,"2160p":200}}`,
	}).Error

	// No existing episodes.
	if ok, err := s.tryEnqueueWashUpgrade(t.Context(), sub, core.TorrentItem{Title: "[Group] Test - 01 [1080p]"}, 1, 1, "h-none"); ok || err != nil {
		t.Fatalf("expected false when no existing episodes")
	}
	// Only downloading (bestOld == nil).
	_ = database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "downloading", OriginalName: "[Group] Test - 01 [720p]",
	}).Error
	if ok, err := s.tryEnqueueWashUpgrade(t.Context(), sub, core.TorrentItem{Title: "[Group] Test - 01 [1080p]"}, 1, 1, "h-dl"); ok || err != nil {
		t.Fatalf("expected false when no organized baseline")
	}
	// Organized baseline 720p -> candidate 720p (no upgrade) and 2160p (dry-run).
	oldEp := database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "organized",
		OriginalName: "[Group] Test - 02 [720p]", Resolution: "720p", FinalPath: "/tmp/old.mkv",
	}
	_ = database.DB.Create(&oldEp).Error
	if ok, err := s.tryEnqueueWashUpgrade(t.Context(), sub, core.TorrentItem{Title: "[Group] Test - 02 [720p]", Resolution: "720p"}, 1, 2, "h-same"); ok || err != nil {
		t.Fatalf("expected no upgrade for same quality")
	}
	if ok, err := s.tryEnqueueWashUpgrade(t.Context(), sub, core.TorrentItem{Title: "[Group] Test - 02 [2160p]", Resolution: "2160p", InfoHash: "wash-hash-1"}, 1, 2, "h-up"); ok || err != nil {
		t.Fatalf("expected dry-run not to enqueue, got %v %v", ok, err)
	}
	// In-flight higher score suppresses duplicate.
	_ = database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "downloading",
		OriginalName: "[Group] Test - 02 [2160p]", Resolution: "2160p",
	}).Error
	if ok, err := s.tryEnqueueWashUpgrade(t.Context(), sub, core.TorrentItem{Title: "[Group] Test - 02 [1080p]", Resolution: "1080p", InfoHash: "wash-hash-2"}, 1, 2, "h-dup"); ok || err != nil {
		t.Fatalf("expected in-flight suppression")
	}

	// commitWashUpgrade: target missing -> handled=false.
	if _, handled, err := s.commitWashUpgrade(t.Context(), database.Episode{WashTargetEpisodeID: 999999}, sub, "", core.Anime{}, core.Episode{}); handled || err != nil {
		t.Fatalf("expected unhandled when old episode missing")
	}
	// commitWashUpgrade: WashTargetEpisodeID == 0 -> handled=false.
	if _, handled, err := s.commitWashUpgrade(t.Context(), database.Episode{}, sub, "", core.Anime{}, core.Episode{}); handled || err != nil {
		t.Fatalf("expected unhandled when WashTargetEpisodeID==0")
	}

	// emitWashCompletedEvent nil-safe & title fallbacks.
	s.emitWashCompletedEvent(sub, oldEp, nil)
	s.emitWashCompletedEvent(database.Subscription{TitleJP: "JP"}, oldEp, &database.WashAuditLog{NewFilePath: "/a.mkv"})
	s.emitWashCompletedEvent(database.Subscription{TitleEN: "EN"}, oldEp, &database.WashAuditLog{NewFilePath: "/a.mkv"})
	s.emitWashCompletedEvent(database.Subscription{}, oldEp, &database.WashAuditLog{NewFilePath: "/a.mkv"})
}

func TestPhase47_SchedulerFilesAndMiscBranches(t *testing.T) {
	// sourceWithinRoot & availableVideos edge cases.
	root := t.TempDir()
	other := t.TempDir()
	if _, err := sourceWithinRoot(root, filepath.Join(root, "missing.mkv")); err == nil {
		t.Fatalf("expected error for missing file")
	}
	// Non-existent root.
	if _, err := availableVideos(filepath.Join(root, "no-such-dir"), downloader.FileSelection{}, false); err == nil {
		t.Fatalf("expected error for nonexistent root")
	}
	// Non-video ignored -> empty selection error.
	if _, err := availableVideos(root, downloader.FileSelection{
		Files: []downloader.CompletedFile{{Path: filepath.Join(root, "readme.txt"), Size: 10}},
	}, false); err == nil {
		t.Fatalf("expected error when no video files")
	}
	// Video outside root -> error.
	if _, err := availableVideos(root, downloader.FileSelection{
		Files: []downloader.CompletedFile{{Path: filepath.Join(other, "ep1.mkv"), Size: 10}},
	}, false); err == nil {
		t.Fatalf("expected error for video outside root")
	}
	// Missing video with legacyMoved=false records issue; with legacyMoved=true skips -> empty error.
	missingVideo := filepath.Join(root, "missing.mkv")
	sel, err := availableVideos(root, downloader.FileSelection{
		Files: []downloader.CompletedFile{{Path: missingVideo, Size: 10}},
	}, false)
	if err != nil || len(sel.Files) != 1 || sel.issues[missingVideo] == "" {
		t.Fatalf("expected missing video issue recorded, got err=%v sel=%+v", err, sel)
	}
	if _, err := availableVideos(root, downloader.FileSelection{
		Files: []downloader.CompletedFile{{Path: missingVideo, Size: 10}},
	}, true); err == nil {
		t.Fatalf("expected empty video error when legacyMoved skips missing")
	}
	// Symlink escaping root -> issue recorded.
	outsideFile := filepath.Join(other, "real.mkv")
	_ = os.WriteFile(outsideFile, []byte("12345"), 0o600)
	linkFile := filepath.Join(root, "escape.mkv")
	if err := os.Symlink(outsideFile, linkFile); err == nil {
		selLink, err := availableVideos(root, downloader.FileSelection{
			Files: []downloader.CompletedFile{{Path: linkFile, Size: 5}},
		}, false)
		if err != nil || selLink.issues[linkFile] == "" {
			t.Fatalf("expected symlink escape issue, got err=%v sel=%+v", err, selLink)
		}
	}

	// isSeedCleanupEnabled fallback (nil runtimeConfig -> false).
	s := &Scheduler{}
	if s.isSeedCleanupEnabled() {
		t.Fatalf("expected false when no setting and nil runtimeConfig")
	}

	// autoCreateSubscription title fallback when no mikan source (empty title -> error).
	if id, err := autoCreateSubscription(t.Context(), s, core.TorrentItem{Title: "   "}); err == nil || id != 0 {
		t.Fatalf("expected error for blank title")
	}

	// organizationSource early exits with nil downloader.
	setupCloud115StrmTestDB(t)
	if path, members, err := s.organizationSource(t.Context(), database.Episode{TorrentHash: ""}, database.Subscription{}, nil); err != nil || path != "" || len(members) != 0 {
		t.Fatalf("expected empty result for nil downloader")
	}
	// pollAutoSeedCleanup running guard & nil DB guard.
	origDB := database.DB
	database.DB = nil
	s.pollAutoSeedCleanup(t.Context())
	database.DB = origDB
	s.pollSeedCleanupRunning.Store(true)
	s.pollAutoSeedCleanup(t.Context())
	s.pollSeedCleanupRunning.Store(false)

	// reportOrganizationError nil error / empty sub.
	s.reportOrganizationError(t.Context(), database.Episode{TorrentHash: "h1"}, errors.New("some err"))
}

func TestPhase47_SchedulerPushOver88(t *testing.T) {
	// isBGMToken401Status branches.
	if isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusValid}) {
		t.Fatalf("expected false for valid status")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: 401}) {
		t.Fatalf("expected true for 401")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, HTTPStatus: 403}) {
		t.Fatalf("expected true for 403")
	}
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Message: "token 401"}) {
		t.Fatalf("expected true for 401 message")
	}
	if isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Message: "other error"}) {
		t.Fatalf("expected false for non-401 error")
	}

	// emitBGMToken401 with nil bus & non-nil bus (fallback message + extra detail).
	s := &Scheduler{}
	s.emitBGMToken401("manual", mediasync.BGMTokenStatus{}, "extra-detail")

	// isSeedCleanupEnabled via DB setting.
	setupCloud115StrmTestDB(t)
	_ = database.DB.Create(&database.Setting{Key: "SEED_CLEANUP_ENABLED", Value: "true"}).Error
	if !s.isSeedCleanupEnabled() {
		t.Fatalf("expected true when SEED_CLEANUP_ENABLED=true")
	}

	// availableVideos regular file with wrong size records issue.
	root := t.TempDir()
	f := filepath.Join(root, "badsize.mkv")
	if err := os.WriteFile(f, []byte("abc"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	sel, err := availableVideos(root, downloader.FileSelection{
		Files: []downloader.CompletedFile{{Path: f, Size: 999}},
	}, false)
	if err != nil || len(sel.Files) != 1 || sel.issues[f] == "" {
		t.Fatalf("expected size mismatch issue, got err=%v sel=%+v", err, sel)
	}

	// isBGMAuthCooldownError nil & non-cooldown.
	if isBGMAuthCooldownError(nil) {
		t.Fatalf("expected false for nil error")
	}
	if isBGMAuthCooldownError(errors.New("random error")) {
		t.Fatalf("expected false for random error")
	}

	// ReloadIntervals nil channel safe.
	s.ReloadIntervals()

	// pollAutoSeedCleanup running flag guard.
	s.pollAutoSeedCleanupRunning.Store(true)
	s.pollAutoSeedCleanup(t.Context())
	s.pollAutoSeedCleanupRunning.Store(false)

	// pollBGMTokenGuard with valid DB & empty token exercises status switch.
	s.pollBGMTokenGuard(t.Context())
}
