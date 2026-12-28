package wash

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPhase46_VerifyMediaFile_ErrorBranches(t *testing.T) {
	dir := t.TempDir()

	// Empty path
	if _, err := VerifyMediaFile("   ", VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for empty path, got %v", err)
	}

	// Non-video extension
	txt := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(txt, []byte("hello world 123456"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(txt, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for non-video ext, got %v", err)
	}

	// Missing file
	if _, err := VerifyMediaFile(filepath.Join(dir, "missing.mkv"), VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for missing file, got %v", err)
	}

	// Directory instead of regular file
	subDir := filepath.Join(dir, "fake.mkv")
	if err := os.Mkdir(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(subDir, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for directory, got %v", err)
	}

	// Zero-byte file
	empty := filepath.Join(dir, "empty.mkv")
	if err := os.WriteFile(empty, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(empty, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for zero-byte file, got %v", err)
	}

	// Smaller than min threshold
	small := filepath.Join(dir, "small.mkv")
	if err := os.WriteFile(small, []byte{0x1a, 0x45, 0xdf, 0xa3, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(small, VerifyOptions{MinFileSizeBytes: 1024}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for too small file, got %v", err)
	}

	// ExpectedSize mismatch
	if _, err := VerifyMediaFile(small, VerifyOptions{MinFileSizeBytes: 1, ExpectedSize: 999}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for size mismatch, got %v", err)
	}

	// Short header (<12 bytes)
	short := filepath.Join(dir, "short.mkv")
	if err := os.WriteFile(short, []byte{0x1a, 0x45, 0xdf, 0xa3, 1, 2}, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(short, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for short header, got %v", err)
	}

	// All-zero header
	zeros := filepath.Join(dir, "zeros.mkv")
	if err := os.WriteFile(zeros, make([]byte, 32), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(zeros, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for all-zero header, got %v", err)
	}

	// Invalid container magic
	bad := filepath.Join(dir, "bad.mkv")
	if err := os.WriteFile(bad, []byte("not-a-valid-mkv-container-header"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(bad, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for invalid magic, got %v", err)
	}

	// Valid MKV header with tail read (>4096 bytes)
	valid := filepath.Join(dir, "valid.mkv")
	payload := make([]byte, 5000)
	copy(payload, []byte{0x1a, 0x45, 0xdf, 0xa3})
	payload[4999] = 0x42
	if err := os.WriteFile(valid, payload, 0644); err != nil {
		t.Fatal(err)
	}
	info, err := VerifyMediaFile(valid, VerifyOptions{MinFileSizeBytes: 100, ExpectedSize: int64(len(payload))})
	if err != nil {
		t.Fatalf("expected valid mkv to pass, got %v", err)
	}
	if info.Size() != int64(len(payload)) {
		t.Fatalf("unexpected size: %d", info.Size())
	}
}

func TestPhase46_EvaluateUpgrade_And_FileHelpers(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Enabled = false
	oldCand := Candidate{Title: "[GroupA] Show - 01 [720p].mkv"}
	newCand := Candidate{Title: "[GroupA] Show - 01 [1080p][HEVC] v2.mkv"}

	if d := EvaluateUpgrade(cfg, oldCand, newCand); d.ShouldUpgrade {
		t.Fatalf("expected disabled config not to upgrade")
	}

	cfg.Enabled = true
	cfg.MinScoreDelta = 5
	if d := EvaluateUpgrade(cfg, newCand, oldCand); d.ShouldUpgrade || d.ScoreDelta > 0 {
		t.Fatalf("expected downgrade/equal not to upgrade: %+v", d)
	}

	cfg.MinScoreDelta = 9999
	if d := EvaluateUpgrade(cfg, oldCand, newCand); d.ShouldUpgrade {
		t.Fatalf("expected delta below threshold not to upgrade: %+v", d)
	}

	cfg.MinScoreDelta = 1
	cfg.DryRun = true
	if d := EvaluateUpgrade(cfg, oldCand, newCand); !d.ShouldUpgrade || !d.DryRun {
		t.Fatalf("expected dry-run upgrade decision: %+v", d)
	}

	cfg.DryRun = false
	if d := EvaluateUpgrade(cfg, oldCand, newCand); !d.ShouldUpgrade || d.DryRun {
		t.Fatalf("expected live upgrade decision: %+v", d)
	}

	// File helper edge cases
	if fileExists("") || fileExists("   ") {
		t.Fatalf("empty path should not exist")
	}
	if pathsReferSameLocation("", "/tmp/a") || pathsReferSameLocation("/tmp/a", "") {
		t.Fatalf("empty path should not refer to same location")
	}
	if samePhysicalFile("", "/tmp/a") || samePhysicalFile("/tmp/a", "") {
		t.Fatalf("empty path should not be same physical file")
	}
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.mkv")
	if err := os.WriteFile(f1, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if !pathsReferSameLocation(f1, filepath.Join(dir, ".", "a.mkv")) {
		t.Fatalf("cleaned identical path should match")
	}
	if samePhysicalFile(f1, filepath.Join(dir, "nonexistent.mkv")) {
		t.Fatalf("missing file should not match physical file")
	}
}
