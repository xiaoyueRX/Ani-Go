//go:build !windows

package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPhase64RestoreExecutable(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "anigo.old")
	targetPath := filepath.Join(dir, "anigo")

	if err := os.WriteFile(oldPath, []byte("old-bin"), 0o755); err != nil {
		t.Fatalf("write old binary: %v", err)
	}
	if err := os.WriteFile(targetPath, []byte("new-bin"), 0o755); err != nil {
		t.Fatalf("write target binary: %v", err)
	}

	if err := restoreExecutable(oldPath, targetPath); err != nil {
		t.Fatalf("restoreExecutable failed: %v", err)
	}
	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("read restored target: %v", err)
	}
	if string(got) != "old-bin" {
		t.Fatalf("restored content = %q, want %q", got, "old-bin")
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expected oldPath to be removed after rename")
	}
	if err := restoreExecutable(filepath.Join(dir, "missing"), targetPath); err == nil {
		t.Fatalf("expected error restoring missing source")
	}
}
