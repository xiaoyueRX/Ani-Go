package wash

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase97A_ExecuteAuditCleanup_DownloaderNilDoesNotFakeCleaned(t *testing.T) {
	db := openWashMemDB(t)
	now := time.Now()
	due := now.Add(-time.Minute)
	audit := database.WashAuditLog{
		Status:         StatusPendingCleanup,
		OldTorrentHash: "1111111111111111111111111111111111111111",
		NewTorrentHash: "2222222222222222222222222222222222222222",
		Reason:         "升级为 1080p",
		CleanupAfter:   &due,
	}
	if err := db.Create(&audit).Error; err != nil {
		t.Fatalf("create audit log: %v", err)
	}

	got, err := executeAuditCleanup(context.Background(), db, nil, &audit, now)
	if err == nil {
		t.Fatal("expected error when downloader is nil and old torrent differs from new torrent")
	}
	if got != nil {
		t.Fatalf("expected nil audit result on skipped cleanup, got %+v", got)
	}
	if !strings.Contains(err.Error(), "下载器未就绪，已跳过旧种子清理") {
		t.Fatalf("unexpected error message: %v", err)
	}

	var stored database.WashAuditLog
	if err := db.First(&stored, audit.ID).Error; err != nil {
		t.Fatalf("reload audit log: %v", err)
	}
	if stored.Status == StatusCleaned {
		t.Fatal("expected audit status NOT to be marked StatusCleaned when downloader is nil")
	}
	if !strings.Contains(stored.Reason, "下载器未就绪，已跳过旧种子清理") {
		t.Fatalf("expected skip note persisted in reason, got %q", stored.Reason)
	}
}
