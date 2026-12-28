package wash

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openPhase42WashDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.WashAuditLog{}, &database.Setting{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestPhase42_SubscriptionOverrideIsEmpty(t *testing.T) {
	var nilOverride *SubscriptionOverride
	if !nilOverride.IsEmpty() {
		t.Fatal("nil override should be empty")
	}
	if !(&SubscriptionOverride{}).IsEmpty() {
		t.Fatal("zero override should be empty")
	}
	enabled := true
	delta := 50
	policy := CleanupPolicyImmediate
	delay := 12
	minSize := int64(1024)
	step := 10
	cases := []*SubscriptionOverride{
		{Enabled: &enabled},
		{DryRun: &enabled},
		{MinScoreDelta: &delta},
		{CleanupPolicy: &policy},
		{CleanupDelayHours: &delay},
		{MinFileSizeBytes: &minSize},
		{VersionStepScore: &step},
		{SubgroupWeights: []WeightedRule{{Name: "A", Score: 1}}},
		{SourceWeights: []WeightedRule{{Name: "B", Score: 1}}},
		{ResolutionWeights: []WeightedRule{{Name: "C", Score: 1}}},
		{CodecWeights: []WeightedRule{{Name: "D", Score: 1}}},
		{SubtitleWeights: []WeightedRule{{Name: "E", Score: 1}}},
	}
	for i, c := range cases {
		if c.IsEmpty() {
			t.Fatalf("case %d should not be empty", i)
		}
	}
}

func TestPhase42_CopyFileWithSyncPaths(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	data := []byte("phase42-wash-copy-content-0123456789")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}

	if err := copyFileWithSync(context.Background(), src, dst); err != nil {
		t.Fatalf("expected copyFileWithSync success, got %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != string(data) {
		t.Fatalf("copied data mismatch: err=%v got=%q", err, string(got))
	}

	// Missing source file
	if err := copyFileWithSync(context.Background(), filepath.Join(dir, "missing.bin"), dst); err == nil {
		t.Fatal("expected error for missing source")
	}

	// Destination is an existing directory -> os.Create fails
	badDst := filepath.Join(dir, "subdir")
	if err := os.Mkdir(badDst, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := copyFileWithSync(context.Background(), src, badDst); err == nil {
		t.Fatal("expected error when dst is a directory")
	}

	// Canceled context cleans up partial destination
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceledDst := filepath.Join(dir, "canceled.bin")
	if err := copyFileWithSync(cancelCtx, src, canceledDst); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if _, err := os.Stat(canceledDst); !os.IsNotExist(err) {
		t.Fatalf("expected canceled dst to be removed, stat err=%v", err)
	}
}

func TestPhase42_ExecuteUpgradeGuardsAndRollback(t *testing.T) {
	db := openPhase42WashDB(t)
	dir := t.TempDir()

	// Nil DB guard
	if _, err := ExecuteUpgrade(context.Background(), UpgradeRequest{}); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}

	sub := database.Subscription{TitleCN: "WashTest"}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}

	// Empty target path records failure audit
	policy := DefaultConfig()
	policy.MinFileSizeBytes = 16
	audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB:           db,
		Subscription: sub,
		Policy:       policy,
		NewEpisode:   database.Episode{Season: 1, Number: 1, Title: "EP01"},
	})
	if err == nil || audit == nil || audit.Status != StatusFailed {
		t.Fatalf("expected failed audit on empty target path, audit=%v err=%v", audit, err)
	}

	// PreCommitHook failure rolls back existing target file without losing it
	existingTarget := filepath.Join(dir, "target.mkv")
	oldBytes := []byte("existing-old-media-bytes-1234567890")
	if err := os.WriteFile(existingTarget, oldBytes, 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}
	newSrc := filepath.Join(dir, "new.mkv")
	newBytes := []byte("new-upgrade-media-bytes-0987654321")
	if err := os.WriteFile(newSrc, newBytes, 0o644); err != nil {
		t.Fatalf("write new src: %v", err)
	}
	now := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	audit, err = ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB:              db,
		Subscription:    sub,
		Policy:          policy,
		OldEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, FinalPath: ""},
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, OriginalName: "New.EP01"},
		NewSourcePath:   newSrc,
		TargetFinalPath: existingTarget,
		Now:             func() time.Time { return now },
		PreCommitHook: func(string, string) error {
			return errors.New("simulated pre-commit failure")
		},
	})
	if err == nil || audit == nil || audit.Status != StatusFailed {
		t.Fatalf("expected failed audit on pre-commit error, audit=%v err=%v", audit, err)
	}
	restored, err := os.ReadFile(existingTarget)
	if err != nil || string(restored) != string(oldBytes) {
		t.Fatalf("expected existing target restored after rollback, err=%v got=%q", err, string(restored))
	}
}
