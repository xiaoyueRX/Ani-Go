package wash

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func captureStdLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prevOut := log.Writer()
	prevFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})
	return &buf
}

func TestReplacerCoreUpgradeImmediateAndDelayed(t *testing.T) {
	db := setupWashTestDB(t)
	ctx := context.Background()
	tmp := t.TempDir()
	now := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)

	sub := database.Subscription{TitleCN: "Frieren"}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	// 1. Immediate upgrade replaces file and cleans old torrent + backup.
	oldPath := filepath.Join(tmp, "library", "S01E01.mkv")
	newSrc := filepath.Join(tmp, "downloads", "S01E01.v2.mkv")
	writeValidMKV(t, oldPath, "OLD-V1", 4096)
	newBytes := writeValidMKV(t, newSrc, "NEW-V2", 8192)

	oldEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Title:          "Old V1",
		Status:         "organized",
		FinalPath:      oldPath,
		TorrentHash:    "oldhash1",
	}
	newEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Title:          "New V2",
		Status:         "downloaded",
		TorrentHash:    "newhash1",
	}
	if err := db.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&newEp).Error; err != nil {
		t.Fatal(err)
	}

	dl := &stubDownloader{}
	audit, err := ExecuteUpgrade(ctx, UpgradeRequest{
		DB:              db,
		Downloader:      dl,
		Subscription:    sub,
		OldEpisode:      oldEp,
		NewEpisode:      newEp,
		NewSourcePath:   newSrc,
		TargetFinalPath: oldPath,
		ExpectedSize:    int64(len(newBytes)),
		Policy: Config{
			CleanupPolicy:    CleanupPolicyImmediate,
			MinFileSizeBytes: 1024,
		},
		Decision: Decision{Reason: "higher score"},
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("expected immediate upgrade to succeed, got: %v", err)
	}
	if audit.Status != StatusCleaned {
		t.Fatalf("expected status=%s, got %s", StatusCleaned, audit.Status)
	}
	got, err := os.ReadFile(oldPath)
	if err != nil || !bytes.Equal(got, newBytes) {
		t.Fatalf("expected target file to contain new bytes, err=%v", err)
	}
	if hashes := dl.deletedHashes(); len(hashes) != 1 || hashes[0] != "oldhash1" {
		t.Fatalf("expected oldhash1 deleted, got %v", hashes)
	}

	// 2. Immediate upgrade when downloader Delete fails degrades to pending_cleanup instead of rolling back.
	oldPath2 := filepath.Join(tmp, "library", "S01E02.mkv")
	newSrc2 := filepath.Join(tmp, "downloads", "S01E02.v2.mkv")
	writeValidMKV(t, oldPath2, "OLD-V2", 4096)
	newBytes2 := writeValidMKV(t, newSrc2, "NEW-V2B", 8192)
	oldEp2 := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         2,
		Title:          "Old 2",
		Status:         "organized",
		FinalPath:      oldPath2,
		TorrentHash:    "oldhash2",
	}
	if err := db.Create(&oldEp2).Error; err != nil {
		t.Fatal(err)
	}
	failDL := &stubDownloader{deleteErr: errors.New("qb offline")}
	audit2, err := ExecuteUpgrade(ctx, UpgradeRequest{
		DB:              db,
		Downloader:      failDL,
		Subscription:    sub,
		OldEpisode:      oldEp2,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Title: "New 2", TorrentHash: "newhash2"},
		NewSourcePath:   newSrc2,
		TargetFinalPath: oldPath2,
		ExpectedSize:    int64(len(newBytes2)),
		Policy: Config{
			CleanupPolicy:    CleanupPolicyImmediate,
			MinFileSizeBytes: 1024,
		},
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("expected degraded success when only old torrent cleanup fails, got: %v", err)
	}
	if audit2.Status != StatusPendingCleanup {
		t.Fatalf("expected pending_cleanup, got %s", audit2.Status)
	}
	if !strings.Contains(audit2.ErrorMsg, "qb offline") {
		t.Fatalf("expected cleanup error preserved, got %q", audit2.ErrorMsg)
	}
}

func TestReplacerRollbackPreservesOldFileAndLogsOnSyncOrFailure(t *testing.T) {
	db := setupWashTestDB(t)
	ctx := context.Background()
	tmp := t.TempDir()
	now := time.Date(2026, 12, 28, 1, 5, 0, 0, time.UTC)

	sub := database.Subscription{TitleCN: "Dungeon Meshi"}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	// Same-path rollback via PreCommitHook failure.
	oldPath := filepath.Join(tmp, "library", "S01E03.mkv")
	newSrc := filepath.Join(tmp, "downloads", "S01E03.v2.mkv")
	oldBytes := writeValidMKV(t, oldPath, "ORIGINAL-V1", 4096)
	newBytes := writeValidMKV(t, newSrc, "CANDIDATE-V2", 8192)
	oldEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         3,
		Title:          "Old 3",
		Status:         "organized",
		FinalPath:      oldPath,
	}
	if err := db.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}

	audit, err := ExecuteUpgrade(ctx, UpgradeRequest{
		DB:              db,
		Subscription:    sub,
		OldEpisode:      oldEp,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 3, Title: "New 3"},
		NewSourcePath:   newSrc,
		TargetFinalPath: oldPath,
		ExpectedSize:    int64(len(newBytes)),
		Policy:          Config{CleanupPolicy: CleanupPolicyDelayed, CleanupDelayHours: 24, MinFileSizeBytes: 1024},
		PreCommitHook: func(_, _ string) error {
			return errors.New("injected pre-commit failure")
		},
		Now: func() time.Time { return now },
	})
	if err == nil || !strings.Contains(err.Error(), "injected pre-commit failure") {
		t.Fatalf("expected injected failure, got: %v", err)
	}
	if audit == nil || audit.Status != StatusFailed {
		t.Fatalf("expected failed audit, got %+v", audit)
	}
	restored, readErr := os.ReadFile(oldPath)
	if readErr != nil || !bytes.Equal(restored, oldBytes) {
		t.Fatalf("expected old file restored intact, err=%v", readErr)
	}

	// Cross-path failure removes published target file without touching oldPath.
	oldOther := filepath.Join(tmp, "library", "S01E04-old.mkv")
	targetOther := filepath.Join(tmp, "library", "S01E04-new.mkv")
	newSrc4 := filepath.Join(tmp, "downloads", "S01E04.mkv")
	writeValidMKV(t, oldOther, "OLD-4", 4096)
	newBytes4 := writeValidMKV(t, newSrc4, "NEW-4", 8192)
	_, err = ExecuteUpgrade(ctx, UpgradeRequest{
		DB:              db,
		Subscription:    sub,
		OldEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 4, FinalPath: oldOther},
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 4, Title: "New 4"},
		NewSourcePath:   newSrc4,
		TargetFinalPath: targetOther,
		ExpectedSize:    int64(len(newBytes4)),
		Policy:          Config{CleanupPolicy: CleanupPolicyImmediate, MinFileSizeBytes: 1024},
		PreCommitHook: func(_, _ string) error {
			return errors.New("cross-path abort")
		},
		Now: func() time.Time { return now },
	})
	if err == nil {
		t.Fatal("expected error on cross-path abort")
	}
	if fileExists(targetOther) {
		t.Fatalf("expected newly published cross-path target %s to be removed on rollback", targetOther)
	}
	if !fileExists(oldOther) {
		t.Fatalf("expected original file %s to remain untouched", oldOther)
	}
}

func TestReplacerLogsDatabaseErrorsInsteadOfSwallowingSilently(t *testing.T) {
	db := setupWashTestDB(t)
	ctx := context.Background()
	logBuf := captureStdLog(t)

	// Close underlying sql.DB so subsequent audit/episode updates fail and must log warnings.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}

	req := UpgradeRequest{
		DB:           db,
		Subscription: database.Subscription{TitleCN: "LogCheck"},
		OldEpisode:   database.Episode{Season: 1, Number: 5},
		NewEpisode:   database.Episode{Season: 1, Number: 5},
	}
	_, cause := recordFailureAudit(ctx, db, req, NormalizeConfig(Config{}), errors.New("boom"))
	if cause == nil || cause.Error() != "boom" {
		t.Fatalf("expected original cause returned, got %v", cause)
	}
	markWashCandidateFailed(ctx, db, 99, "bad file")

	logs := logBuf.String()
	if !strings.Contains(logs, "写入失败审计记录失败") {
		t.Fatalf("expected explicit log for recordFailureAudit DB failure, got: %s", logs)
	}
	if !strings.Contains(logs, "标记候选剧集失败状态异常") {
		t.Fatalf("expected explicit log for markWashCandidateFailed DB failure, got: %s", logs)
	}
}
