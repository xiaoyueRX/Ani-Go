package organizer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase54_SameMediaContentsAndCopyFile(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.mkv")
	b := filepath.Join(dir, "b.mkv")
	c := filepath.Join(dir, "c.mkv")
	d := filepath.Join(dir, "d.mkv")

	if err := os.WriteFile(a, []byte("hello-world"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("hello-world"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c, []byte("hello-DIFF!"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d, []byte("short"), 0644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if ok, err := SameMediaContents(ctx, a, b); err != nil || !ok {
		t.Fatalf("expected equal: ok=%v err=%v", ok, err)
	}
	if ok, err := SameMediaContents(ctx, a, a); err != nil || !ok {
		t.Fatalf("expected same file equal: ok=%v err=%v", ok, err)
	}
	if ok, err := SameMediaContents(ctx, a, c); err != nil || ok {
		t.Fatalf("expected content mismatch: ok=%v err=%v", ok, err)
	}
	if ok, err := SameMediaContents(ctx, a, d); err != nil || ok {
		t.Fatalf("expected size mismatch: ok=%v err=%v", ok, err)
	}
	if _, err := SameMediaContents(ctx, filepath.Join(dir, "missing"), b); err == nil {
		t.Fatal("expected error for missing src")
	}
	if _, err := SameMediaContents(ctx, a, filepath.Join(dir, "missing")); err == nil {
		t.Fatal("expected error for missing dst")
	}
	if ok, err := SameMediaContents(ctx, dir, a); err != nil || ok {
		t.Fatalf("expected false for directory: ok=%v err=%v", ok, err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := SameMediaContents(canceled, a, b); err == nil {
		t.Fatal("expected canceled error")
	}

	dstCopy := filepath.Join(dir, "copy.mkv")
	if err := copyFile(ctx, a, dstCopy); err != nil {
		t.Fatalf("copyFile: %v", err)
	}
	if err := copyFile(canceled, a, filepath.Join(dir, "copy2.mkv")); err == nil {
		t.Fatal("expected canceled copyFile error")
	}
	if err := copyFile(ctx, filepath.Join(dir, "missing"), filepath.Join(dir, "copy3.mkv")); err == nil {
		t.Fatal("expected missing src copyFile error")
	}
}

func TestPhase54_MoveSourceCleanupBranches(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	if err := os.WriteFile(src, []byte("payload-123"), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	// 1. missing source returns nil
	missing := MoveSource{Path: filepath.Join(dir, "nope.mkv"), ModTime: info.ModTime().UnixNano()}
	if err := missing.Cleanup(ctx, dst); err != nil {
		t.Fatalf("missing source should return nil, got %v", err)
	}

	// 2. same path (sameDirectoryEntry) returns nil without deleting
	same := MoveSource{Path: src, ModTime: info.ModTime().UnixNano()}
	if err := same.Cleanup(ctx, src); err != nil {
		t.Fatalf("same path should return nil, got %v", err)
	}

	// 3. modtime mismatch returns error and keeps src
	badMod := MoveSource{Path: src, ModTime: info.ModTime().UnixNano() + 1}
	if err := os.WriteFile(dst, []byte("payload-123"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := badMod.Cleanup(ctx, dst); err == nil {
		t.Fatal("expected error for modtime mismatch")
	}

	// 4. content mismatch returns error and keeps src
	if err := os.WriteFile(dst, []byte("payload-XXX"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := same.Cleanup(ctx, dst); err == nil {
		t.Fatal("expected error for content mismatch")
	}

	// 5. canceled context before removal
	if err := os.WriteFile(dst, []byte("payload-123"), 0644); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := same.Cleanup(canceled, dst); err == nil {
		t.Fatal("expected canceled error")
	}

	// 6. unavailable volume returns VolumeUnavailableError
	badVol := MoveSource{Volume: LibraryVolume{Root: filepath.Join(dir, "no-vol"), ID: "vid"}, Path: src, ModTime: info.ModTime().UnixNano()}
	if err := badVol.Cleanup(ctx, dst); err == nil {
		t.Fatal("expected volume unavailable error")
	}
}

func TestPhase54_RestoreLibraryLinkErrors(t *testing.T) {
	ctx := context.Background()
	lib := t.TempDir()
	dl := t.TempDir()
	if err := os.MkdirAll(filepath.Join(lib, "Show", "Season 1"), 0755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dl, "ep1.mkv")
	if err := os.WriteFile(src, []byte("video-bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(lib, "Show", "Season 1", "S01E01.mkv")
	libInfo, err := os.Stat(lib)
	if err != nil {
		t.Fatal(err)
	}

	v := LibraryVolume{Root: lib}

	// canceled context
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := v.RestoreLibraryLink(canceled, database.Episode{}, src, libInfo); err == nil {
		t.Fatal("expected canceled error")
	}

	// unbound/invalid episode
	if err := v.RestoreLibraryLink(ctx, database.Episode{Status: "pending"}, src, libInfo); err == nil {
		t.Fatal("expected invalid episode error")
	}

	ep := database.Episode{
		Status:        "organized",
		SourceFile:    "ep1.mkv",
		DownloadRoot:  dl,
		FinalPath:     dst,
		FileSize:      info.Size(),
		SourceModTime: info.ModTime().UnixNano(),
	}

	// expectedRoot nil
	if err := v.RestoreLibraryLink(ctx, ep, src, nil); err == nil {
		t.Fatal("expected nil expectedRoot error")
	}

	// size mismatch
	badSize := ep
	badSize.FileSize = info.Size() + 10
	if err := v.RestoreLibraryLink(ctx, badSize, src, libInfo); err == nil {
		t.Fatal("expected size mismatch error")
	}

	// volume root unavailable
	badVol := LibraryVolume{Root: filepath.Join(lib, "missing-root")}
	if err := badVol.RestoreLibraryLink(ctx, ep, src, libInfo); err == nil {
		t.Fatal("expected volume unavailable error")
	}
}

func TestPhase54_VolumeHelpers(t *testing.T) {
	dir := t.TempDir()
	// empty root
	if _, err := (LibraryVolume{}).openRoot(); err == nil {
		t.Fatal("expected empty root error")
	}
	// invalid id (newline / too long)
	if _, err := (LibraryVolume{Root: dir, ID: "bad\nid"}).openRoot(); err == nil {
		t.Fatal("expected newline id error")
	}
	if _, err := (LibraryVolume{Root: dir, ID: strings.Repeat("x", maxVolumeIDBytes+1)}).openRoot(); err == nil {
		t.Fatal("expected oversized id error")
	}

	// marker mismatch in checkIdentity
	marker := filepath.Join(dir, volumeMarker)
	if err := os.WriteFile(marker, []byte("wrong-id\n"), 0644); err != nil {
		t.Fatal(err)
	}
	v := LibraryVolume{Root: dir, ID: "expected-id"}
	if _, err := v.openSidecarDir(filepath.Join(dir, "ep1.nfo")); err == nil {
		t.Fatal("expected marker mismatch error")
	}

	// valid marker allows openSidecarDir
	if err := os.WriteFile(marker, []byte("expected-id\n"), 0644); err != nil {
		t.Fatal(err)
	}
	sidecar, err := v.openSidecarDir(filepath.Join(dir, "ep1.nfo"))
	if err != nil {
		t.Fatalf("openSidecarDir: %v", err)
	}
	_ = sidecar.Close()

	// marker is symlink -> checkIdentity rejects
	_ = os.Remove(marker)
	target := filepath.Join(dir, "real-id")
	_ = os.WriteFile(target, []byte("expected-id\n"), 0644)
	if err := os.Symlink(target, marker); err == nil {
		if _, err := v.openSidecarDir(filepath.Join(dir, "ep1.nfo")); err == nil {
			t.Fatal("expected symlink marker rejection")
		}
	}

	// PendingMoveVolume when no VOLUME_ID env is set
	t.Setenv("TV_VOLUME_ID", "")
	t.Setenv("MOVIE_VOLUME_ID", "")
	t.Setenv("OVA_VOLUME_ID", "")
	o := &TVOrganizer{}
	if vol, err := o.PendingMoveVolume(context.Background(), database.Episode{}); err != nil || vol.Root != "" {
		t.Fatalf("expected empty volume when env unset, got %+v err=%v", vol, err)
	}
}
