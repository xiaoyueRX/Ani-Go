package scheduler

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

func TestPhase47_SchedulerCoverageBoost(t *testing.T) {
	// 1. saveCloud115StrmAutoState nil DB branch
	origDB := database.DB
	database.DB = nil
	saveCloud115StrmAutoState(cloud115.StrmAutoState{})
	database.DB = origDB

	// Setup isolated DB
	setupCloud115StrmTestDB(t)
	db := database.DB

	// 2. saveCloud115StrmAutoState persist + load round-trip
	saveCloud115StrmAutoState(cloud115.StrmAutoState{
		TotalExported: 2,
		LastScanned:   5,
	})
	loaded := loadCloud115StrmAutoState()
	if loaded.TotalExported != 2 || loaded.LastScanned != 5 {
		t.Fatalf("expected persisted strm state, got %+v", loaded)
	}

	// 3. ReloadIntervals nil run / active run / full channel
	s := &Scheduler{}
	s.ReloadIntervals()
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.run = &schedulerRun{ctx: runCtx, settingsChanged: make(chan struct{}, 1)}
	s.ReloadIntervals()
	s.ReloadIntervals() // hits default branch (already queued)
	cancel()
	s.ReloadIntervals() // hits ctx.Err() != nil branch

	// 4. isBGMAuthCooldownError branches
	if isBGMAuthCooldownError(nil) {
		t.Fatal("nil must not be cooldown error")
	}
	if !isBGMAuthCooldownError(metadata.ErrBGMAuthCooldown) {
		t.Fatal("ErrBGMAuthCooldown must match")
	}
	if !isBGMAuthCooldownError(errors.New("上游鉴权冷却中")) {
		t.Fatal("substring 冷却中 must match")
	}

	// 5. emitBGMToken401 nil bus + default message + extra detail + non-zero status
	s.emitBGMToken401("test_nil_bus", mediasync.BGMTokenStatus{}, "")
	bus := &captureEventBus{}
	s.bus = bus
	s.emitBGMToken401("test_default", mediasync.BGMTokenStatus{}, "token expired upstream")
	s.emitBGMToken401("test_custom", mediasync.BGMTokenStatus{
		HTTPStatus: http.StatusForbidden,
		Message:    "自定义失效提示",
		Error:      "403 forbidden",
		Username:   "u47",
	}, "")
	bus.mu.Lock()
	evCount := len(bus.events)
	firstMsg, _ := bus.events[0].Payload["message"].(string)
	secondStatus, _ := bus.events[1].Payload["http_status"].(int)
	bus.mu.Unlock()
	if evCount != 2 || bus.events[0].Type != notify.EventFaultBGMToken401 {
		t.Fatalf("expected 2 EventFaultBGMToken401 events, got %d", evCount)
	}
	if !strings.Contains(firstMsg, "token expired upstream") || secondStatus != http.StatusForbidden {
		t.Fatalf("unexpected event payload: msg=%q status=%d", firstMsg, secondStatus)
	}

	// 6. pollAutoSeedCleanup early returns (nil downloader, disabled config, already running)
	s.pollAutoSeedCleanup(context.Background())
	s.downloader = downloader.NewQBittorrent("http://127.0.0.1:1", "u", "p", "Ani-Go")
	s.pollAutoSeedCleanup(context.Background())
	putPhase23Setting(t, "AUTO_SEED_CLEANUP_ENABLED", "true")
	s.pollAutoSeedCleanupRunning.Store(true)
	s.pollAutoSeedCleanup(context.Background())
	s.pollAutoSeedCleanupRunning.Store(false)

	// 7. isSeedCleanupEnabled branches
	putPhase23Setting(t, "SEED_CLEANUP_ENABLED", "true")
	_ = s.isSeedCleanupEnabled()
	putPhase23Setting(t, "SEED_CLEANUP_ENABLED", "false")
	_ = s.isSeedCleanupEnabled()

	// 8. reportOrganizationError with errOrganizationReview marks episode for review
	en := true
	sub := database.Subscription{TitleCN: "P47 整理测试", Enabled: &en}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Title:          "第1话",
		Status:         "downloaded",
		TorrentHash:    "p47hash1",
	}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}
	s.reportOrganizationError(context.Background(), ep, errors.New("generic io error"))
	s.reportOrganizationError(context.Background(), ep, errOrganizationReview)
	var afterEp database.Episode
	if err := db.First(&afterEp, ep.ID).Error; err != nil {
		t.Fatal(err)
	}
	if afterEp.Status != database.EpisodeNeedsReview {
		t.Fatalf("expected EpisodeNeedsReview, got %s", afterEp.Status)
	}

	// 9. bindMeasuredMember mismatch hash + path escape
	tmpDir := t.TempDir()
	if _, err := bindMeasuredMember(context.Background(), ep, core.DownloadTask{
		Hash:     "other-hash",
		SavePath: tmpDir,
	}, downloader.CompletedFile{Path: filepath.Join(tmpDir, "a.mkv")}); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for mismatched hash, got %v", err)
	}
	if _, err := bindMeasuredMember(context.Background(), ep, core.DownloadTask{
		Hash:     "p47hash1",
		SavePath: tmpDir,
	}, downloader.CompletedFile{Path: filepath.Join(tmpDir, "..", "escape.mkv")}); !errors.Is(err, errOrganizationReview) {
		t.Fatalf("expected errOrganizationReview for path escape, got %v", err)
	}
}
