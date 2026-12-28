package backup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
)

func TestPhase43ArchiveIntegrityAndRollback(t *testing.T) {
	if _, err := parseArchive([]byte("{not-json")); !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("expected ErrInvalidArchive for bad json, got %v", err)
	}
	if _, err := parseArchive([]byte(`{"format_version":9,"sha256":"abc"}`)); !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("expected ErrInvalidArchive for bad format_version, got %v", err)
	}
	fake := strings.Repeat("a", 64)
	if _, err := parseArchive([]byte(`{"format_version":1,"sha256":"` + fake + `","timestamp":"2026-01-01","version":"v1","settings":{},"subscriptions":[]}`)); !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("expected ErrInvalidArchive for checksum mismatch, got %v", err)
	}
	body := archiveBody[json.RawMessage, json.RawMessage, json.RawMessage]{
		Timestamp:     "2026-01-01",
		Version:       "v1",
		Settings:      json.RawMessage(`{}`),
		Subscriptions: json.RawMessage(`[]`),
	}
	d, err := archiveDigest(body)
	if err != nil || len(d) != 64 {
		t.Fatalf("archiveDigest failed: %q %v", d, err)
	}
	if _, err := archiveDigest(make(chan int)); err == nil {
		t.Fatal("expected error for unmarshalable digest input")
	}

	ue := &UnrepresentableMemberError{EpisodeID: 42}
	if ue.Error() == "" || !errors.Is(ue, ErrInvalidArchive) {
		t.Fatalf("unexpected UnrepresentableMemberError: %v", ue)
	}

	if _, err := decodePluginStatus("{bad"); err == nil {
		t.Fatal("expected error for bad plugin status json")
	}
	if _, err := decodePluginStatus(""); err == nil {
		t.Fatal("expected error for empty plugin status")
	}

	dir := t.TempDir()
	mgr := NewBackupManager(&config.Config{Scheduler: config.SchedulerConfig{BackupPath: dir, BackupKeepCount: 1}})
	if got := mgr.GetBackupPath("test.json"); got != "" {
		t.Fatalf("expected empty backup path for invalid name, got %q", got)
	}
	validName := "anigo_backup_20260101_000000_config.json"
	if err := os.WriteFile(filepath.Join(dir, validName), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := mgr.GetBackupPath(validName); filepath.Base(got) != validName {
		t.Fatalf("unexpected valid backup path: %q", got)
	}
	_ = os.Remove(filepath.Join(dir, validName))

	if err := mgr.RestoreBackup(context.Background(), "../escape.json"); err == nil {
		t.Fatal("expected path traversal rejection")
	}
	if err := mgr.RestoreBackup(context.Background(), "nonexistent.json"); err == nil {
		t.Fatal("expected error for nonexistent backup")
	}

	if err := os.WriteFile(filepath.Join(dir, "ani-go-backup-bad.json"), []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.ListBackups(); err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	if err := mgr.RestoreBackup(context.Background(), "ani-go-backup-bad.json"); err == nil {
		t.Fatal("expected error restoring corrupt backup")
	}

	mismatchName := "ani-go-backup-mismatch.json"
	mismatchPayload := `{"format_version":1,"sha256":"` + fake + `","timestamp":"2026-01-01","version":"v1","settings":{},"subscriptions":[]}`
	if err := os.WriteFile(filepath.Join(dir, mismatchName), []byte(mismatchPayload), 0600); err != nil {
		t.Fatal(err)
	}
	if err := mgr.RestoreBackup(context.Background(), mismatchName); err == nil {
		t.Fatal("expected checksum mismatch error")
	}

	if err := mgr.protectExistingBackups(); err != nil {
		t.Fatalf("protectExistingBackups unexpected error: %v", err)
	}
	mgr.cleanOldBackups("ani-go-backup-bad.json")

	if err := mgr.DeleteBackup("../escape.json"); err == nil {
		t.Fatal("expected path traversal rejection on DeleteBackup")
	}
	if err := mgr.DeleteBackup("missing.json"); err == nil {
		t.Fatal("expected error deleting missing backup")
	}
}
