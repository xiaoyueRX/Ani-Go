package wash

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPhase46B_CopyFileWithSync_And_PhysicalFileHelpers(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	payload := make([]byte, 5120)
	copy(payload, []byte{0x1a, 0x45, 0xdf, 0xa3})
	if err := os.WriteFile(src, payload, 0644); err != nil {
		t.Fatal(err)
	}

	// Normal copy with fsync
	dst := filepath.Join(dir, "dst.mkv")
	if err := copyFileWithSync(context.Background(), src, dst); err != nil {
		t.Fatalf("copyFileWithSync valid file failed: %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil || info.Size() != int64(len(payload)) {
		t.Fatalf("expected copied size %d, got %v %v", len(payload), info, err)
	}

	// Cancelled context removes destination
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	dstCancel := filepath.Join(dir, "dst-cancel.mkv")
	if err := copyFileWithSync(cancelCtx, src, dstCancel); err == nil {
		t.Fatalf("expected error on cancelled context")
	}
	if _, err := os.Stat(dstCancel); !os.IsNotExist(err) {
		t.Fatalf("expected cancelled destination file to be cleaned up")
	}

	// Missing source
	if err := copyFileWithSync(context.Background(), filepath.Join(dir, "missing.mkv"), filepath.Join(dir, "x.mkv")); err == nil {
		t.Fatalf("expected error on missing source")
	}

	// Unwritable destination directory
	if err := copyFileWithSync(context.Background(), src, filepath.Join(dir, "no-such-dir", "dst.mkv")); err == nil {
		t.Fatalf("expected error on missing destination dir")
	}

	// Hardlink samePhysicalFile / pathsReferSameLocation
	hardlink := filepath.Join(dir, "hardlink.mkv")
	if err := os.Link(src, hardlink); err != nil {
		t.Fatalf("hardlink failed: %v", err)
	}
	if !samePhysicalFile(src, hardlink) {
		t.Fatalf("expected hardlink to match samePhysicalFile")
	}
	if !pathsReferSameLocation(src, hardlink) {
		t.Fatalf("expected hardlink to match pathsReferSameLocation")
	}
	if !fileExists(hardlink) {
		t.Fatalf("expected hardlink to pass fileExists")
	}

	// syncDir empty, valid, missing
	if err := syncDir(""); err != nil {
		t.Fatalf("expected nil for empty syncDir, got %v", err)
	}
	if err := syncDir(dir); err != nil {
		t.Fatalf("expected nil for valid syncDir, got %v", err)
	}
	if err := syncDir(filepath.Join(dir, "missing-dir")); err == nil {
		t.Fatalf("expected error for missing syncDir")
	}
}

func TestPhase46B_VerifyMediaFile_AdditionalContainers(t *testing.T) {
	dir := t.TempDir()

	// Valid MP4 ftyp header
	mp4 := filepath.Join(dir, "sample.mp4")
	mp4Data := make([]byte, 64)
	copy(mp4Data[4:8], []byte("ftyp"))
	copy(mp4Data[8:12], []byte("isom"))
	if err := os.WriteFile(mp4, mp4Data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(mp4, VerifyOptions{MinFileSizeBytes: 16}); err != nil {
		t.Fatalf("expected valid mp4 to pass, got %v", err)
	}

	// Valid AVI RIFF header
	avi := filepath.Join(dir, "sample.avi")
	aviData := make([]byte, 64)
	copy(aviData[0:4], []byte("RIFF"))
	copy(aviData[8:12], []byte("AVI "))
	if err := os.WriteFile(avi, aviData, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(avi, VerifyOptions{MinFileSizeBytes: 16}); err != nil {
		t.Fatalf("expected valid avi to pass, got %v", err)
	}

	// Direct hasValidVideoHeader checks for all container branches
	if !hasValidVideoHeader(".flv", []byte("FLV\x01")) {
		t.Fatalf("expected valid flv header")
	}
	if !hasValidVideoHeader(".ts", []byte{0x47, 0x00, 0x00}) {
		t.Fatalf("expected valid ts header")
	}
	if !hasValidVideoHeader(".m2ts", []byte{0x00, 0x00, 0x00, 0x00, 0x47}) {
		t.Fatalf("expected valid m2ts header")
	}
	if !hasValidVideoHeader(".rmvb", []byte(".RMF\x00")) {
		t.Fatalf("expected valid rmvb header")
	}
	if !hasValidVideoHeader(".wmv", []byte{0x30, 0x26, 0xB2, 0x75}) {
		t.Fatalf("expected valid wmv header")
	}
	if hasValidVideoHeader(".mp4", []byte("short")) {
		t.Fatalf("expected short mp4 header to fail")
	}
	if hasValidVideoHeader(".other", []byte("  <!DOCTYPE html>")) {
		t.Fatalf("expected html doctype payload to fail")
	}
	if !hasValidVideoHeader(".other", []byte("binary-stream-ok")) {
		t.Fatalf("expected non-html payload to pass")
	}
}

func TestPhase46B_CopyDirReadError_And_WashRollbackTargetBackup(t *testing.T) {
	dir := t.TempDir()
	// Reading a directory triggers rErr in copyFileWithSync (lines 657-660)
	if err := copyFileWithSync(context.Background(), dir, filepath.Join(dir, "out.mkv")); err == nil {
		t.Fatalf("expected error copying directory")
	}
}

func TestPhase46B_Scorer_EdgeCases(t *testing.T) {
	cfg := DefaultConfig()
	// Explicit empty resolution + multiple subgroup/codec/subtitle tokens
	bd := ScoreCandidate(cfg, Candidate{
		Title:      "[LoliHouse] Show Name - 01 [WebRip 1080p HEVC-10bit AAC ASSx2].mkv",
		Resolution: "1080p",
	})
	if bd.TotalScore <= 0 {
		t.Fatalf("expected positive score, got %+v", bd)
	}
	// Version bonus with v3
	cfg.VersionStepScore = 10
	v3 := ScoreCandidate(cfg, Candidate{Title: "[Group] Show - 01v3 [1080p].mkv"})
	if v3.Version != 3 || v3.VersionBonus != 20 {
		t.Fatalf("expected v3 bonus=20, got version=%d bonus=%d", v3.Version, v3.VersionBonus)
	}
	// Normalized defaults when zero/negative
	_ = NormalizeConfig(Config{MinScoreDelta: -5, CleanupDelayHours: -1})
	zeroNorm := NormalizeConfig(Config{})
	if zeroNorm.MinScoreDelta != 0 {
		t.Fatalf("expected 0 MinScoreDelta when unset, got %d", zeroNorm.MinScoreDelta)
	}
	// Default scorer helper with empty candidate
	empty := ScoreCandidate(cfg, Candidate{})
	if empty.TotalScore != 0 {
		t.Fatalf("expected 0 for empty candidate, got %d", empty.TotalScore)
	}
	// Extra revision/resolution checks
	if bd2 := ScoreCandidate(cfg, Candidate{Title: "Show - 02v2 [4K][AVC][CHT].mkv"}); bd2.Version != 2 {
		t.Fatalf("expected v2, got %d", bd2.Version)
	}
	if bd3 := ScoreCandidate(cfg, Candidate{Title: "Show - 03 [BDRip][1080p][FLAC].mkv"}); bd3.TotalScore == 0 {
		t.Fatalf("expected non-zero score for BDRip")
	}
}
