package wash

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openPhase55WashDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.WashAuditLog{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestPhase55_CancelAuditCleanupBranches(t *testing.T) {
	ctx := context.Background()
	if _, err := CancelAuditCleanup(ctx, nil, 1, ""); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}

	db := openPhase55WashDB(t)
	if _, err := CancelAuditCleanup(ctx, db, 999, ""); !errors.Is(err, ErrAuditNotFound) {
		t.Fatalf("expected ErrAuditNotFound, got %v", err)
	}

	done := database.WashAuditLog{Status: StatusCleaned, Reason: "already cleaned"}
	if err := db.Create(&done).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := CancelAuditCleanup(ctx, db, done.ID, ""); !errors.Is(err, ErrAuditNotPending) {
		t.Fatalf("expected ErrAuditNotPending, got %v", err)
	}

	pending := database.WashAuditLog{Status: StatusPendingCleanup, Reason: "waiting"}
	if err := db.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}
	res, err := CancelAuditCleanup(ctx, db, pending.ID, "   ")
	if err != nil {
		t.Fatalf("expected cancel success, got %v", err)
	}
	if res.Status != StatusUpgraded || !res.CleanupCancelled || res.Reason == "" {
		t.Fatalf("unexpected cancelled audit: %+v", res)
	}
}

func TestPhase55_ExecuteAuditCleanupProtections(t *testing.T) {
	ctx := context.Background()
	db := openPhase55WashDB(t)
	dir := t.TempDir()

	newFile := filepath.Join(dir, "ep1.mkv")
	if err := os.WriteFile(newFile, []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}
	// Hardlink simulates same physical inode -> must NEVER delete.
	hardlink := filepath.Join(dir, "ep1-old.mkv")
	if err := os.Link(newFile, hardlink); err != nil {
		t.Fatal(err)
	}

	audit := database.WashAuditLog{
		Status:         StatusPendingCleanup,
		BackupFilePath: hardlink,
		OldFilePath:    hardlink,
		NewFilePath:    newFile,
		OldTorrentHash: "OLDHASH",
		NewTorrentHash: "NEWHASH",
		Reason:         "upgrade",
	}
	if err := db.Create(&audit).Error; err != nil {
		t.Fatal(err)
	}

	// Active episode sharing old torrent hash prevents torrent deletion.
	sharedEp := database.Episode{
		SubscriptionID: 1,
		Number:         2,
		FinalPath:      filepath.Join(dir, "other.mkv"),
		TorrentHash:    "oldhash",
		Status:         "completed",
	}
	if err := db.Create(&sharedEp).Error; err != nil {
		t.Fatal(err)
	}

	cleaned, err := executeAuditCleanup(ctx, db, nil, &audit, time.Now())
	if err != nil {
		t.Fatalf("executeAuditCleanup failed: %v", err)
	}
	if cleaned.Status != StatusCleaned {
		t.Fatalf("expected cleaned status, got %s", cleaned.Status)
	}
	if !strings.Contains(cleaned.Reason, "同一文件") {
		t.Fatalf("expected same-inode protection note in reason, got %q", cleaned.Reason)
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("new file must still exist: %v", err)
	}
	if _, err := os.Stat(hardlink); err != nil {
		t.Fatalf("same-inode old file must still exist: %v", err)
	}
}

func TestPhase55_CleanupAuditEntryAndStageCopyErrors(t *testing.T) {
	ctx := context.Background()
	db := openPhase55WashDB(t)
	if _, err := CleanupAuditEntry(ctx, nil, nil, 1, time.Now()); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}
	if _, err := CleanupAuditEntry(ctx, db, nil, 999, time.Now()); !errors.Is(err, ErrAuditNotFound) {
		t.Fatalf("expected ErrAuditNotFound, got %v", err)
	}
	// copyFileWithSync missing source -> error
	dir := t.TempDir()
	if err := copyFileWithSync(ctx, filepath.Join(dir, "nope.mkv"), filepath.Join(dir, "dst.mkv")); err == nil {
		t.Fatal("expected error copying missing file")
	}
	// stageMediaFile missing source -> error
	if err := stageMediaFile(ctx, filepath.Join(dir, "nope.mkv"), filepath.Join(dir, "staged.mkv")); err == nil {
		t.Fatal("expected error staging missing file")
	}
	// stageMediaFile valid copy/link
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "staged.mkv")
	if err := os.WriteFile(src, []byte("payload"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := stageMediaFile(ctx, src, dst); err != nil {
		t.Fatalf("expected stage success, got err=%v", err)
	}
}
