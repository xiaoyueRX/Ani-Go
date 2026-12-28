package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPhase49BackupListAndProtectEdgeCases(t *testing.T) {
	// Missing backup dir returns empty slice without error.
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	m := &BackupManager{backupDir: missingDir}
	list, err := m.ListBackups()
	if err != nil || len(list) != 0 {
		t.Fatalf("expected empty list for missing dir, got %v, err=%v", list, err)
	}
	if err := m.protectExistingBackups(); err != nil {
		t.Fatalf("protectExistingBackups on missing dir should succeed, got %v", err)
	}

	// Dir containing subdir, unrelated file, and valid backup file.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignore"), 0644); err != nil {
		t.Fatal(err)
	}
	validName := "anigo_backup_20261229_050000_1234_config.json"
	validPath := filepath.Join(dir, validName)
	if err := os.WriteFile(validPath, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	m2 := &BackupManager{backupDir: dir}
	files, err := m2.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	if len(files) != 1 || files[0].Name != validName {
		t.Fatalf("unexpected backup list: %+v", files)
	}
	if err := m2.protectExistingBackups(); err != nil {
		t.Fatalf("protectExistingBackups failed: %v", err)
	}
	info, err := os.Stat(validPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 mode, got %o", info.Mode().Perm())
	}

	// Backup dir pointing at a regular file surfaces non-NotExist error.
	asFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(asFile, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	m3 := &BackupManager{backupDir: asFile}
	if _, err := m3.ListBackups(); err == nil {
		t.Fatal("expected error when backupDir is a file")
	}
	if err := m3.protectExistingBackups(); err == nil {
		t.Fatal("expected protectExistingBackups error when backupDir is a file")
	}
}
