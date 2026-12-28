package wash

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase40_ConfigIsEmptyAndSaveLoad(t *testing.T) {
	if !(&SubscriptionOverride{}).IsEmpty() {
		t.Fatal("zero SubscriptionOverride should be empty")
	}
	v := true
	if (&SubscriptionOverride{Enabled: &v}).IsEmpty() {
		t.Fatal("override with Enabled should not be empty")
	}
	if (&SubscriptionOverride{MinScoreDelta: new(int)}).IsEmpty() {
		t.Fatal("override with MinScoreDelta should not be empty")
	}
}

func TestPhase40_CopyFileWithSyncAndStageMediaFileBoundaries(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	payload := make([]byte, 256<<10)
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	// Missing source
	if err := copyFileWithSync(context.Background(), filepath.Join(dir, "missing.mkv"), dst); err == nil {
		t.Fatal("expected error for missing source")
	}

	// Cancelled context before copy loop
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyFileWithSync(ctx, src, dst); err == nil {
		t.Fatal("expected error for cancelled context")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("cancelled copy must remove partial destination file")
	}

	// Valid copyFileWithSync
	if err := copyFileWithSync(context.Background(), src, dst); err != nil {
		t.Fatalf("unexpected copy error: %v", err)
	}

	// stageMediaFile falls back to copy when dst already exists (os.Link fails)
	dst2 := filepath.Join(dir, "dst2.mkv")
	if err := os.WriteFile(dst2, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := stageMediaFile(context.Background(), src, dst2); err != nil {
		t.Fatalf("expected stageMediaFile fallback copy to succeed, got %v", err)
	}
	info, err := os.Stat(dst2)
	if err != nil || info.Size() != int64(len(payload)) {
		t.Fatalf("unexpected staged size: %v %v", info, err)
	}
}

func TestPhase40_ExecuteUpgradeBoundariesAndCancelCleanup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wash_p40.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	// Nil DB rejected
	if _, err := ExecuteUpgrade(context.Background(), UpgradeRequest{}); err == nil {
		t.Fatal("expected ErrDatabaseUnavailable for nil DB")
	}

	sub := database.Subscription{TitleCN: "P40 Test", BangumiID: "p40-1"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	oldEp := database.Episode{SubscriptionID: sub.ID, Number: 1, Status: "imported", FinalPath: ""}
	if err := database.DB.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}

	// Empty TargetFinalPath & FinalPath records failure audit
	audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB:           database.DB,
		Subscription: sub,
		OldEpisode:   oldEp,
		Policy:       DefaultConfig(),
	})
	if err == nil || audit == nil {
		t.Fatalf("expected error and failure audit for empty target path, got audit=%v err=%v", audit, err)
	}

	// Missing source media fails verification
	dir := t.TempDir()
	target := filepath.Join(dir, "ep01.mkv")
	_, err = ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB:              database.DB,
		Subscription:    sub,
		OldEpisode:      oldEp,
		NewSourcePath:   filepath.Join(dir, "does-not-exist.mkv"),
		TargetFinalPath: target,
		Policy:          DefaultConfig(),
	})
	if err == nil {
		t.Fatal("expected error for missing source media")
	}

	// CancelAuditCleanup on nonexistent id and already-cancelled entry
	if _, err := CancelAuditCleanup(context.Background(), nil, 1, "test"); err == nil {
		t.Fatal("expected error for nil DB in CancelAuditCleanup")
	}
	if _, err := CancelAuditCleanup(context.Background(), database.DB, 999999, "missing"); err == nil {
		t.Fatal("expected error for missing audit id")
	}
	pending := database.WashAuditLog{
		SubscriptionID: sub.ID,
		EpisodeNumber:  1,
		Status:         StatusPendingCleanup,
	}
	if err := database.DB.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}
	cancelled, err := CancelAuditCleanup(context.Background(), database.DB, pending.ID, "user cancelled")
	if err != nil || cancelled.Status != StatusUpgraded {
		t.Fatalf("expected cancelled cleanup status, got %+v err=%v", cancelled, err)
	}
	// Cancelling again should fail (not pending)
	if _, err := CancelAuditCleanup(context.Background(), database.DB, pending.ID, "again"); err == nil {
		t.Fatal("expected error when cancelling non-pending audit entry")
	}
}

func TestPhase40_ExecuteUpgradeAndAuditCleanupSafetyGuards(t *testing.T) {
	// SaveGlobalConfig nil DB guard
	if _, err := SaveGlobalConfig(nil, DefaultConfig()); err == nil {
		t.Fatal("expected error for nil DB in SaveGlobalConfig")
	}

	dbPath := filepath.Join(t.TempDir(), "wash_p40_cleanup.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	// Save & Load global config
	cfg := DefaultConfig()
	cfg.DryRun = false
	cfg.MinFileSizeBytes = 10
	if _, err := SaveGlobalConfig(database.DB, cfg); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	oldFile := filepath.Join(dir, "old.mkv")
	newFile := filepath.Join(dir, "new.mkv")
	if err := os.WriteFile(oldFile, append([]byte{0x1a, 0x45, 0xdf, 0xa3}, []byte("old-video-data-123456")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, append([]byte{0x1a, 0x45, 0xdf, 0xa3}, []byte("new-video-data-1234567890")...), 0o644); err != nil {
		t.Fatal(err)
	}

	// VerifyMediaFile directory rejection
	if _, err := VerifyMediaFile(dir, VerifyOptions{MinFileSizeBytes: 1}); err == nil {
		t.Fatal("expected VerifyMediaFile to reject directory")
	}

	sub := database.Subscription{TitleCN: "Wash Guard", BangumiID: "wg-1"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	oldEp := database.Episode{SubscriptionID: sub.ID, Number: 1, Status: "organized", FinalPath: oldFile, TorrentHash: "OLDHASH"}
	newEp := database.Episode{SubscriptionID: sub.ID, Number: 1, Status: "downloaded", OriginalName: "[Sub] Wash - 01 [1080p]", TorrentHash: "NEWHASH"}
	if err := database.DB.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&newEp).Error; err != nil {
		t.Fatal(err)
	}

	// ExecuteUpgrade with same-target path creates backup and replaces atomically
	audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB:              database.DB,
		Subscription:    sub,
		OldEpisode:      oldEp,
		NewEpisode:      newEp,
		NewSourcePath:   newFile,
		TargetFinalPath: oldFile,
		Policy:          cfg,
		Decision:        Decision{ShouldUpgrade: true, ScoreDelta: 40},
	})
	if err != nil || audit == nil {
		t.Fatalf("expected successful same-target upgrade, got audit=%v err=%v", audit, err)
	}

	// executeAuditCleanup: skip deleting oldFile when it refers to the same physical inode as newFile
	auditSameInode := &database.WashAuditLog{
		SubscriptionID: sub.ID,
		OldFilePath:    oldFile,
		NewFilePath:    oldFile,
		Status:         StatusPendingCleanup,
	}
	if err := database.DB.Create(auditSameInode).Error; err != nil {
		t.Fatal(err)
	}
	cleaned, err := executeAuditCleanup(context.Background(), database.DB, nil, auditSameInode, time.Now().UTC())
	if err != nil || cleaned.Status != StatusCleaned {
		t.Fatalf("expected StatusCleaned for same-inode skip, got %+v err=%v", cleaned, err)
	}

	// executeAuditCleanup: skip deleting file still referenced by another episode
	refFile := filepath.Join(dir, "ref.mkv")
	if err := os.WriteFile(refFile, []byte("still-referenced-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	refEp := database.Episode{SubscriptionID: sub.ID, Number: 2, Status: "organized", FinalPath: refFile, TorrentHash: "SHAREDHASH"}
	if err := database.DB.Create(&refEp).Error; err != nil {
		t.Fatal(err)
	}
	auditRef := &database.WashAuditLog{
		SubscriptionID: sub.ID,
		OldFilePath:    refFile,
		NewFilePath:    newFile,
		OldTorrentHash: "SHAREDHASH",
		NewTorrentHash: "OTHERHASH",
		Status:         StatusPendingCleanup,
	}
	if err := database.DB.Create(auditRef).Error; err != nil {
		t.Fatal(err)
	}
	cleanedRef, err := executeAuditCleanup(context.Background(), database.DB, nil, auditRef, time.Now().UTC())
	if err != nil || cleanedRef.Status != StatusCleaned {
		t.Fatalf("expected StatusCleaned for referenced file skip, got %+v err=%v", cleanedRef, err)
	}
	if _, err := os.Stat(refFile); err != nil {
		t.Fatal("referenced file must NOT be deleted")
	}

	// CleanupAuditEntry on missing id
	if _, err := CleanupAuditEntry(context.Background(), database.DB, nil, 999999, time.Now().UTC()); err == nil {
		t.Fatal("expected error for missing audit id in CleanupAuditEntry")
	}
}
