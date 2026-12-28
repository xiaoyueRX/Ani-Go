package scheduler

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
)

func TestPhase42_CommitOrganizationAndDurableMoveMismatch(t *testing.T) {
	db := deliveryTestDB(t)
	origDB := database.DB
	database.DB = db
	defer func() { database.DB = origDB }()

	enabled := true
	disabled := false
	sub := database.Subscription{TitleCN: "Phase42 Sub", Enabled: &enabled}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	ep := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Status:         "downloaded",
	}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatalf("create ep: %v", err)
	}

	// Stale snapshot in commitOrganization
	staleEp := ep
	staleEp.Status = "pending"
	s := &Scheduler{}
	if _, err := s.commitOrganization(context.Background(), staleEp, filepath.Join(t.TempDir(), "a.mkv"), core.Anime{TitleCN: "Phase42 Sub"}, core.Episode{Season: 1, Number: 1}); err == nil {
		t.Fatal("expected stale snapshot error from commitOrganization")
	}

	// Row mismatch in durableMoveCommit
	if err := durableMoveCommit(context.Background(), staleEp, filepath.Join(t.TempDir(), "b.mkv"), organizer.MoveSource{Path: "/tmp/nonexistent"}); err == nil {
		t.Fatal("expected error from durableMoveCommit on mismatched status")
	}

	// TriggerSupplement on disabled subscription returns error
	disabledSub := database.Subscription{TitleCN: "Phase42 Disabled", Enabled: &disabled}
	if err := db.Create(&disabledSub).Error; err != nil {
		t.Fatalf("create disabled sub: %v", err)
	}
	if err := s.TriggerSupplement(context.Background(), disabledSub.ID); err == nil {
		t.Fatal("expected error triggering supplement on disabled subscription")
	}

	// TriggerSupplement on non-existent subscription returns error
	if err := s.TriggerSupplement(context.Background(), 999999); err == nil {
		t.Fatal("expected error triggering supplement on missing subscription")
	}

	// reportOrganizationError & movieExtraSource & volumeDiagnostics.report
	s.reportOrganizationError(context.Background(), ep, organizer.ErrVersionConflict)
	_ = movieExtraSource(sub, "[Sub] Demo NCOP.mkv", ep)
	diag := volumeDiagnostics{
		volumeIssue{volume: organizer.LibraryVolume{Root: "/media"}, reason: "offline"}: {count: 2, title: "Demo"},
	}
	diag.report()
}
