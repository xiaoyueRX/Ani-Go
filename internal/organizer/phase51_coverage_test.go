package organizer

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase51LibrarySourceRootBranches(t *testing.T) {
	base := t.TempDir()
	org := New("", "", "", base, "", true, nil)

	if _, ok := org.LibrarySourceRoot("TV", ""); ok {
		t.Fatal("expected empty path to fail")
	}
	if _, ok := org.LibrarySourceRoot("TV", filepath.Join(base, "..", "escape.mkv")); ok {
		t.Fatal("expected traversal path to fail")
	}
	if _, ok := org.LibrarySourceRoot("TV", base); ok {
		t.Fatal("expected base itself to fail")
	}
	outside := filepath.Join(t.TempDir(), "ep01.mkv")
	if err := os.WriteFile(outside, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := org.LibrarySourceRoot("TV", outside); ok {
		t.Fatal("expected outside path to fail")
	}

	missingOrg := New("", "", "", filepath.Join(t.TempDir(), "nonexistent"), "", true, nil)
	if _, ok := missingOrg.LibrarySourceRoot("TV", filepath.Join(missingOrg.tvBasePath, "a.mkv")); ok {
		t.Fatal("expected missing base to fail")
	}

	showDir := filepath.Join(base, "Show", "Season 1")
	if err := os.MkdirAll(showDir, 0o755); err != nil {
		t.Fatal(err)
	}
	emptyFile := filepath.Join(showDir, "empty.mkv")
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := org.LibrarySourceRoot("TV", emptyFile); ok {
		t.Fatal("expected empty file to fail")
	}

	validFile := filepath.Join(showDir, "S01E01.mkv")
	if err := os.WriteFile(validFile, []byte("media-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	symFile := filepath.Join(showDir, "sym.mkv")
	if err := os.Symlink(validFile, symFile); err != nil {
		t.Fatal(err)
	}
	if _, ok := org.LibrarySourceRoot("TV", symFile); ok {
		t.Fatal("expected symlink file to fail")
	}

	symDir := filepath.Join(base, "SymShow")
	if err := os.Symlink(showDir, symDir); err != nil {
		t.Fatal(err)
	}
	if _, ok := org.LibrarySourceRoot("TV", filepath.Join(symDir, "S01E01.mkv")); ok {
		t.Fatal("expected symlink parent dir to fail")
	}

	gotBase, ok := org.LibrarySourceRoot("TV", validFile)
	if !ok || gotBase != base {
		t.Fatalf("expected (%q, true), got (%q, %v)", base, gotBase, ok)
	}
}

func TestPhase51VersionAndPublishBranches(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	org := New("", "", "", base, "", true, nil)
	src := filepath.Join(t.TempDir(), "ep01.mkv")
	if err := os.WriteFile(src, []byte("hello-video"), 0o644); err != nil {
		t.Fatal(err)
	}
	anime := core.Anime{TitleCN: "TestAnime", Type: "TV"}
	ep := core.Episode{Season: 1, Number: 1}

	if _, err := org.OrganizeVersionAndCommit(ctx, src, anime, ep, "", nil); err == nil {
		t.Fatal("expected error for empty versionKey")
	}
	if _, err := org.PreviewVersion(ctx, src, anime, ep, ""); err == nil {
		t.Fatal("expected error for empty versionKey in PreviewVersion")
	}
	if _, _, err := versionTarget(ctx, src, filepath.Join(base, "ep01.mkv"), ""); err == nil {
		t.Fatal("expected error for empty key in versionTarget")
	}

	dirDst := filepath.Join(base, "dir-as-dst")
	if err := os.MkdirAll(dirDst, 0o755); err != nil {
		t.Fatal(err)
	}
	exists, equal, err := compareDestination(ctx, src, dirDst)
	if err != nil || !exists || equal {
		t.Fatalf("expected (true, false, nil) for dir dst, got (%v, %v, %v)", exists, equal, err)
	}

	dstBase := filepath.Join(base, "concurrent.mkv")
	_, err = publishVersion(ctx, src, dstBase, "ver-key-1", func(_, _ string) error {
		return os.ErrExist
	})
	if err == nil {
		t.Fatal("expected concurrent conflict error after 3 attempts")
	}
}

func TestPhase51MoveSourceCleanupAndSameMedia(t *testing.T) {
	ctx := context.Background()
	lib := t.TempDir()
	dl := t.TempDir()

	vol := LibraryVolume{Root: lib, ID: "tv"}
	if err := os.WriteFile(filepath.Join(lib, ".anigo-volume-id"), []byte("tv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(lib, "Show", "ep01.mkv")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("AAAA1111"), 0o644); err != nil {
		t.Fatal(err)
	}

	msMissing := MoveSource{Volume: vol, Path: filepath.Join(dl, "missing.mkv"), ModTime: 1}
	if err := msMissing.Cleanup(ctx, dst); err != nil {
		t.Fatalf("expected nil for missing source, got %v", err)
	}

	src := filepath.Join(dl, "src.mkv")
	if err := os.WriteFile(src, []byte("BBBB2222"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(src)
	if err != nil {
		t.Fatal(err)
	}
	msNoDst := MoveSource{Volume: vol, Path: src, ModTime: info.ModTime().UnixNano()}
	if err := msNoDst.Cleanup(ctx, filepath.Join(lib, "Show", "nope.mkv")); err == nil {
		t.Fatal("expected error for missing dst")
	}

	msDiff := MoveSource{Volume: vol, Path: src, ModTime: info.ModTime().UnixNano()}
	if err := msDiff.Cleanup(ctx, dst); err == nil {
		t.Fatal("expected error for mismatched contents")
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := os.WriteFile(dst, []byte("BBBB2222"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := msDiff.Cleanup(cctx, dst); err == nil {
		t.Fatal("expected error for canceled context")
	}

	if !sameDirectoryEntry(filepath.Join(dl, "no-such-dir", "a.mkv"), dst) {
		t.Fatal("expected sameDirectoryEntry=true when src dir missing")
	}
	if !sameDirectoryEntry(src, filepath.Join(lib, "no-such-dir", "b.mkv")) {
		t.Fatal("expected sameDirectoryEntry=true when dst dir missing")
	}

	if _, err := SameMediaContents(ctx, filepath.Join(dl, "nope.mkv"), dst); err == nil {
		t.Fatal("expected error for missing src")
	}
	if _, err := SameMediaContents(ctx, src, filepath.Join(lib, "nope.mkv")); err == nil {
		t.Fatal("expected error for missing dst")
	}
	if eq, err := SameMediaContents(ctx, dl, dst); err != nil || eq {
		t.Fatalf("expected (false, nil) for dir src, got (%v, %v)", eq, err)
	}
	if _, err := SameMediaContents(cctx, src, dst); err == nil {
		t.Fatal("expected error for canceled ctx in SameMediaContents")
	}

	if err := copyFile(ctx, filepath.Join(dl, "nope.mkv"), filepath.Join(lib, "out.mkv")); err == nil {
		t.Fatal("expected error for missing src in copyFile")
	}
	if err := copyFile(ctx, src, filepath.Join(lib, "no-dir", "out.mkv")); err == nil {
		t.Fatal("expected error for missing dst dir in copyFile")
	}
	if err := copyFile(cctx, src, filepath.Join(lib, "canceled.mkv")); err == nil {
		t.Fatal("expected error for canceled ctx in copyFile")
	}
}

func TestPhase51RestoreLibraryLinkValidation(t *testing.T) {
	ctx := context.Background()
	lib := t.TempDir()
	dl := t.TempDir()
	vol := LibraryVolume{Root: lib, ID: "tv"}
	rootInfo, err := os.Stat(lib)
	if err != nil {
		t.Fatal(err)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := vol.RestoreLibraryLink(cctx, database.Episode{}, "", rootInfo); err == nil {
		t.Fatal("expected error on canceled ctx")
	}

	if err := vol.RestoreLibraryLink(ctx, database.Episode{Status: "pending"}, "", rootInfo); err == nil {
		t.Fatal("expected error for non-organized status")
	}

	srcPath := filepath.Join(dl, "ep01.mkv")
	if err := os.WriteFile(srcPath, []byte("video-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		t.Fatal(err)
	}

	ep := database.Episode{
		Status:        "organized",
		DownloadRoot:  dl,
		SourceFile:    "ep01.mkv",
		FileSize:      srcInfo.Size(),
		SourceModTime: srcInfo.ModTime().UnixNano(),
		FinalPath:     filepath.Join(t.TempDir(), "outside.mkv"),
	}
	if err := vol.RestoreLibraryLink(ctx, ep, srcPath, rootInfo); err == nil {
		t.Fatal("expected error for FinalPath outside library root")
	}

	showDir := filepath.Join(lib, "Show")
	if err := os.MkdirAll(showDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ep.FinalPath = filepath.Join(showDir, "S01E01.mkv")
	if err := vol.RestoreLibraryLink(ctx, ep, srcPath, nil); err == nil {
		t.Fatal("expected error for nil expectedRoot")
	}

	epBadMod := ep
	epBadMod.SourceModTime = time.Now().Add(-time.Hour).UnixNano()
	if err := vol.RestoreLibraryLink(ctx, epBadMod, srcPath, rootInfo); err == nil {
		t.Fatal("expected error for mismatched SourceModTime")
	}
}
