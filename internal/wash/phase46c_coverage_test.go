package wash

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPhase46C_CopyFileWithSync_Paths(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	if err := os.WriteFile(src, []byte("hello world video payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Normal copy
	if err := copyFileWithSync(context.Background(), src, dst); err != nil {
		t.Fatalf("expected copy to succeed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "hello world video payload" {
		t.Fatalf("unexpected copied content: %q err=%v", string(got), err)
	}

	// Missing source
	if err := copyFileWithSync(context.Background(), filepath.Join(dir, "missing.mkv"), filepath.Join(dir, "out.mkv")); err == nil {
		t.Fatal("expected error for missing source")
	}

	// Destination is an existing directory
	badDst := filepath.Join(dir, "adir")
	if err := os.Mkdir(badDst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyFileWithSync(context.Background(), src, badDst); err == nil {
		t.Fatal("expected error when dst is directory")
	}

	// Canceled context removes partial dst
	cancelDst := filepath.Join(dir, "cancel.mkv")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyFileWithSync(ctx, src, cancelDst); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if _, err := os.Lstat(cancelDst); !os.IsNotExist(err) {
		t.Fatalf("expected partial dst to be removed, stat err=%v", err)
	}
}

func TestPhase46C_FileAndPathHelpers(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.mkv")
	b := filepath.Join(dir, "b.mkv")
	if err := os.WriteFile(a, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Fatal(err)
	}

	if fileExists("") || fileExists("   ") {
		t.Fatal("empty path should not exist")
	}
	if !fileExists(a) {
		t.Fatal("regular file should exist")
	}
	if fileExists(dir) {
		t.Fatal("directory should not be reported as regular file")
	}

	if pathsReferSameLocation("", a) || pathsReferSameLocation(a, " ") {
		t.Fatal("empty paths should not refer to same location")
	}
	if !pathsReferSameLocation(a, filepath.Join(dir, ".", "a.mkv")) {
		t.Fatal("cleaned same path should match")
	}
	if !samePhysicalFile(a, b) {
		t.Fatal("hardlinked files should share physical inode")
	}
	if samePhysicalFile("", a) || samePhysicalFile(a, filepath.Join(dir, "missing.mkv")) {
		t.Fatal("invalid paths should not match physical file")
	}
}

func TestPhase46C_VerifyMediaFile_EdgeErrors(t *testing.T) {
	dir := t.TempDir()

	// Empty path
	if _, err := VerifyMediaFile("   ", VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for empty path, got %v", err)
	}

	// Unsupported extension
	txt := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(txt, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(txt, VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for txt extension, got %v", err)
	}

	// Directory with .mkv suffix
	mkvDir := filepath.Join(dir, "dir.mkv")
	if err := os.Mkdir(mkvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(mkvDir, VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for dir, got %v", err)
	}

	// Zero-byte file
	zero := filepath.Join(dir, "zero.mkv")
	if err := os.WriteFile(zero, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(zero, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for zero-byte file, got %v", err)
	}

	// Short header (<12 bytes)
	short := filepath.Join(dir, "short.mkv")
	if err := os.WriteFile(short, []byte{0x1A, 0x45, 0xDF, 0xA3, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(short, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for short header, got %v", err)
	}

	// All-zero header
	allZero := filepath.Join(dir, "allzero.mkv")
	if err := os.WriteFile(allZero, make([]byte, 32), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(allZero, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for all-zero header, got %v", err)
	}

	// Expected size mismatch
	mkv := filepath.Join(dir, "valid.mkv")
	data := make([]byte, 64)
	copy(data, []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x86, 0x81, 0x01, 0x42, 0xF7, 0x81})
	if err := os.WriteFile(mkv, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(mkv, VerifyOptions{MinFileSizeBytes: 1, ExpectedSize: 128}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for size mismatch, got %v", err)
	}
}

func TestPhase46C_ScorerAndVerifyEdges(t *testing.T) {
	if containsToken("hello world", "   ") {
		t.Fatal("blank token should return false")
	}
	if !containsToken("测试简繁内封", "简繁") {
		t.Fatal("non-ASCII token should match substring")
	}
	if got := extractRevision("Anime - 01 v0 [1080p]"); got != 1 {
		t.Fatalf("expected revision 1 for v0, got %d", got)
	}
	if got := extractRevision("Anime - 01 v3 [1080p]"); got != 3 {
		t.Fatalf("expected revision 3 for v3, got %d", got)
	}
	if _, ok := matchRule(WeightedRule{Aliases: []string{"", "nonexistent"}}, "sample title"); ok {
		t.Fatal("expected empty/nonexistent aliases not to match")
	}

	// VerifyMediaFile with MinFileSizeBytes <= 0 exercises default threshold branch
	dir := t.TempDir()
	tiny := filepath.Join(dir, "tiny.mkv")
	if err := os.WriteFile(tiny, []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x86, 0x81, 0x01, 0x42, 0xF7, 0x81}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(tiny, VerifyOptions{MinFileSizeBytes: 0}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected default threshold rejection for tiny file, got %v", err)
	}
}
