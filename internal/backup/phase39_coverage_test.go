package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
)

func TestPhase39_BackupBoundaryAndErrors(t *testing.T) {
	uErr := &UnrepresentableMemberError{EpisodeID: 42}
	if !strings.Contains(uErr.Error(), "42") {
		t.Fatalf("expected EpisodeID in error message, got %q", uErr.Error())
	}
	if !errors.Is(uErr, ErrInvalidArchive) {
		t.Fatalf("expected Unwrap to match ErrInvalidArchive")
	}

	_ = NewBackupManager(&config.Config{})
	tmp := t.TempDir()
	subDir := filepath.Join(tmp, "backups")
	mgr := NewBackupManager(&config.Config{
		Scheduler: config.SchedulerConfig{
			BackupPath:      subDir,
			BackupKeepCount: 3,
		},
	})
	if mgr == nil {
		t.Fatal("expected non-nil BackupManager")
	}

	if err := os.RemoveAll(subDir); err != nil {
		t.Fatal(err)
	}
	list, err := mgr.ListBackups()
	if err != nil || len(list) != 0 {
		t.Fatalf("expected empty list on missing dir, got len=%d err=%v", len(list), err)
	}

	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(subDir, "notes.txt"), []byte("ignore"), 0644)
	_ = os.MkdirAll(filepath.Join(subDir, "anigo_backup_20261228_120000_full.json"), 0755)
	validName := "anigo_backup_20261228_120001_full.json"
	validPath := filepath.Join(subDir, validName)
	if err := os.WriteFile(validPath, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := mgr.protectExistingBackups(); err != nil {
		t.Fatalf("protectExistingBackups failed: %v", err)
	}
	info, err := os.Stat(validPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 perm, got %o", info.Mode().Perm())
	}

	if gotPath := mgr.GetBackupPath(validName); gotPath != validPath {
		t.Fatalf("expected %q, got %q", validPath, gotPath)
	}
	if got := mgr.GetBackupPath("../evil.json"); got != "" {
		t.Fatalf("expected empty path for traversal, got %q", got)
	}
	if got := mgr.GetBackupPath("anigo_backup_20261228_120099_full.json"); got != "" {
		t.Fatalf("expected empty path for missing backup, got %q", got)
	}

	if err := mgr.DeleteBackup("../evil.json"); err == nil {
		t.Fatal("expected error for invalid name in DeleteBackup")
	}
	if err := mgr.DeleteBackup(validName); err != nil {
		t.Fatalf("expected valid DeleteBackup to succeed, got %v", err)
	}
	if err := mgr.DeleteBackup(validName); err == nil {
		t.Fatal("expected error deleting already removed backup")
	}

	mgr.Stop()
	mgr.ReloadSchedule()
	mgr.Stop()
}
