package scheduler

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase46B_PollOrganizer_GuardsAndEmptyAndMissingSub(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "sched46b.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	s := &Scheduler{}

	// 1. Cancelled context returns immediately
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	s.pollOrganizer(cancelCtx)

	// 2. Already running skips cleanly
	s.pollOrganizerRunning.Store(true)
	s.pollOrganizer(context.Background())
	if !s.pollOrganizerRunning.Load() {
		t.Fatalf("expected pollOrganizerRunning to remain true when skipped")
	}
	s.pollOrganizerRunning.Store(false)

	// 3. Empty DB returns cleanly
	s.pollOrganizer(context.Background())

	// 4. Episode referencing nonexistent subscription increments failureCount and continues safely
	orphan := database.Episode{
		SubscriptionID: 99999,
		Title:          "Orphan Ep",
		Season:         1,
		Number:         1,
		Status:         "completed",
	}
	if err := database.DB.Create(&orphan).Error; err != nil {
		t.Fatal(err)
	}
	s.pollOrganizer(context.Background())

	// 5. Missing source file in renaming state is skipped cleanly
	enabled := true
	sub := database.Subscription{
		TitleCN: "Test Sub 46B",
		Enabled: &enabled,
	}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	renaming := database.Episode{
		SubscriptionID: sub.ID,
		Title:          "Renaming Ep",
		Season:         1,
		Number:         2,
		Status:         "renaming",
		FinalPath:      filepath.Join(t.TempDir(), "nonexistent.mkv"),
	}
	if err := database.DB.Create(&renaming).Error; err != nil {
		t.Fatal(err)
	}
	s.pollOrganizer(context.Background())
}

func TestPhase46B_PollRSS_DBRecordsAndEmptyFeeds(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "rss46b.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	s := &Scheduler{}
	// Empty subscriptions and empty global RSS URL returns cleanly without network access
	s.pollRSS(context.Background())
	if s.pollRSSRunning.Load() {
		t.Fatalf("expected pollRSSRunning to be cleared after run")
	}
}
