package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

)

func TestPhase44_RawArchiveDigest_Variants(t *testing.T) {
	a1 := rawArchive{}
	d1, err := a1.digest()
	if err != nil || len(d1) != 64 {
		t.Fatalf("empty episodes digest failed: d=%q err=%v", d1, err)
	}

	a2 := rawArchive{archiveBody: archiveBody[json.RawMessage, json.RawMessage, json.RawMessage]{Episodes: json.RawMessage(`null`)}}
	d2, err := a2.digest()
	if err != nil || len(d2) != 64 {
		t.Fatalf("null episodes digest failed: d=%q err=%v", d2, err)
	}

	a3 := rawArchive{archiveBody: archiveBody[json.RawMessage, json.RawMessage, json.RawMessage]{Episodes: json.RawMessage(`[{"id":1,"number":1},{"id":2,"number":2}]`)}}
	d3, err := a3.digest()
	if err != nil || len(d3) != 64 {
		t.Fatalf("multi-episode digest failed: d=%q err=%v", d3, err)
	}

	a4 := rawArchive{archiveBody: archiveBody[json.RawMessage, json.RawMessage, json.RawMessage]{Episodes: json.RawMessage(`[{bad`)}}
	if _, err := a4.digest(); err == nil {
		t.Fatal("expected error for malformed episodes array")
	}
}

func TestPhase44_ListBackups_IgnoresDirsAndNonBackupFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	valid := "anigo_backup_20260102_030405_config.json"
	if err := os.WriteFile(filepath.Join(dir, valid), []byte(`{"version":"1"}`), 0600); err != nil {
		t.Fatal(err)
	}

	mgr := &BackupManager{backupDir: dir}
	list, err := mgr.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	if len(list) != 1 || list[0].Name != valid {
		t.Fatalf("expected only %s, got %+v", valid, list)
	}
}
