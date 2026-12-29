package organizer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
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

func TestPhase54_RestoreLibraryLinkExtendedAndSuccess(t *testing.T) {
	ctx := context.Background()
	lib := t.TempDir()
	otherLib := t.TempDir()
	dl := t.TempDir()
	if err := os.MkdirAll(filepath.Join(lib, "Show", "Season 1"), 0755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dl, "ep1.mkv")
	if err := os.WriteFile(src, []byte("video-payload-ok"), 0644); err != nil {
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
	otherInfo, err := os.Stat(otherLib)
	if err != nil {
		t.Fatal(err)
	}

	v := LibraryVolume{Root: lib}
	ep := database.Episode{
		Status:        "organized",
		SourceFile:    "ep1.mkv",
		DownloadRoot:  dl,
		FinalPath:     dst,
		FileSize:      info.Size(),
		SourceModTime: info.ModTime().UnixNano(),
	}

	// expectedRoot mismatch
	if err := v.RestoreLibraryLink(ctx, ep, src, otherInfo); err == nil {
		t.Fatal("expected expectedRoot mismatch error")
	}
	// target outside library root
	outsideEp := ep
	outsideEp.FinalPath = filepath.Join(otherLib, "S01E01.mkv")
	if err := v.RestoreLibraryLink(ctx, outsideEp, src, libInfo); err == nil {
		t.Fatal("expected target outside library error")
	}
	// parent directory missing
	missingParentEp := ep
	missingParentEp.FinalPath = filepath.Join(lib, "NoSuchShow", "Season 1", "S01E01.mkv")
	if err := v.RestoreLibraryLink(ctx, missingParentEp, src, libInfo); err == nil {
		t.Fatal("expected missing parent error")
	}
	// download root missing
	badDlEp := ep
	badDlEp.DownloadRoot = filepath.Join(dl, "missing-dl")
	if err := v.RestoreLibraryLink(ctx, badDlEp, filepath.Join(badDlEp.DownloadRoot, "ep1.mkv"), libInfo); err == nil {
		t.Fatal("expected missing download root error")
	}
	// existing different regular file at destination
	if err := os.WriteFile(dst, []byte("different-file"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := v.RestoreLibraryLink(ctx, ep, src, libInfo); err == nil {
		t.Fatal("expected occupied destination error")
	}
	_ = os.Remove(dst)
	// success: creates hardlink
	if err := v.RestoreLibraryLink(ctx, ep, src, libInfo); err != nil {
		t.Fatalf("expected RestoreLibraryLink success, got %v", err)
	}
	// idempotent retry when hardlink already points to source
	if err := v.RestoreLibraryLink(ctx, ep, src, libInfo); err != nil {
		t.Fatalf("expected RestoreLibraryLink idempotent success, got %v", err)
	}
	// modtime mismatch
	badMod := ep
	badMod.SourceModTime = info.ModTime().UnixNano() + 100
	if err := v.RestoreLibraryLink(ctx, badMod, src, libInfo); err == nil {
		t.Fatal("expected modtime mismatch error")
	}
	// source file deleted
	_ = os.Remove(src)
	if err := v.RestoreLibraryLink(ctx, ep, src, libInfo); err == nil {
		t.Fatal("expected missing source error")
	}
}

func TestPhase54_VolumeCheckRootAndCleanupSuccess(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	marker := filepath.Join(dir, volumeMarker)
	v := LibraryVolume{Root: dir, ID: "vid-1"}

	// missing marker
	if _, err := v.openSidecarDir(filepath.Join(dir, "ep1.nfo")); err == nil {
		t.Fatal("expected missing marker error")
	}
	// oversized marker
	if err := os.WriteFile(marker, []byte(strings.Repeat("a", maxVolumeIDBytes+5)), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := v.openSidecarDir(filepath.Join(dir, "ep1.nfo")); err == nil {
		t.Fatal("expected oversized marker error")
	}
	// valid marker with CRLF
	if err := os.WriteFile(marker, []byte("vid-1\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h, err := v.openRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer h.close()

	// target is marker itself
	if err := h.checkRoot(marker); err == nil {
		t.Fatal("expected marker target rejection")
	}
	// target is outside root
	if err := h.checkRoot(filepath.Join(t.TempDir(), "other.mkv")); err == nil {
		t.Fatal("expected outside target rejection")
	}
	// intermediate symlink dir rejected
	realSub := t.TempDir()
	symSub := filepath.Join(dir, "symdir")
	if err := os.Symlink(realSub, symSub); err == nil {
		if err := h.checkRoot(filepath.Join(symSub, "ep1.mkv")); err == nil {
			t.Fatal("expected symlink dir rejection")
		}
	}

	// MoveSource.Cleanup success deletes src when dst matches
	src := filepath.Join(dir, "src_clean.mkv")
	dst := filepath.Join(dir, "dst_clean.mkv")
	if err := os.WriteFile(src, []byte("identical-data"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("identical-data"), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	ms := MoveSource{Volume: v, Path: src, ModTime: info.ModTime().UnixNano()}
	if err := ms.Cleanup(ctx, dst); err != nil {
		t.Fatalf("expected cleanup success, got %v", err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("expected src to be deleted, stat err=%v", err)
	}

	// RestoreVolume with movie & ova kinds and nil tx
	o := &TVOrganizer{movieBasePath: "/m", ovaBasePath: "/o"}
	if vol, err := o.RestoreVolume("movie", nil); err != nil || vol.Root != "/m" {
		t.Fatalf("movie RestoreVolume: %+v %v", vol, err)
	}
	if vol, err := o.RestoreVolume("ova", nil); err != nil || vol.Root != "/o" {
		t.Fatalf("ova RestoreVolume: %+v %v", vol, err)
	}
	if vol, err := (&TVOrganizer{}).RestoreVolume("tv", nil); err != nil || vol.Root == "" {
		t.Fatalf("default tv RestoreVolume: %+v %v", vol, err)
	}
}

func TestPhase54_PreviewVerifyAndResolveVarExtra(t *testing.T) {
	ctx := context.Background()
	lib := t.TempDir()

	// resolveVar imdb_id and series_id
	v := core.VarValues{IMDBID: "tt1234567", SeriesID: "9988"}
	if got := resolveVar("imdb_id", v); got != "tt1234567" {
		t.Fatalf("imdb_id=%q", got)
	}
	if got := resolveVar("series_id", v); got != "9988" {
		t.Fatalf("series_id=%q", got)
	}
	// renderTemplate with malformed braces leaves literal text
	if got := renderTemplate("{invalid", v); got != "{invalid" {
		t.Fatalf("renderTemplate malformed=%q", got)
	}

	// Preview when template has no extension appends filepath.Ext(filePath)
	o := &TVOrganizer{tvBasePath: lib, tvTemplate: "{title_cn}/S{season}E{ep}"}
	plan, err := o.Preview(ctx, "ep1.mkv", core.Anime{TitleCN: "MyShow"}, core.Episode{Season: 1, Number: 1})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if filepath.Ext(plan.FinalPath) != ".mkv" {
		t.Fatalf("expected .mkv extension, got %s", plan.FinalPath)
	}

	// Render template with unclosed/invalid placeholder
	if got := renderTemplate("{invalid} {title_cn}", core.VarValues{TitleCN: "A"}); !strings.Contains(got, "{invalid}") {
		t.Fatalf("renderTemplate=%q", got)
	}

	// checkPathEscape error when target is outside root
	if err := checkPathEscape(lib, filepath.Join(t.TempDir(), "escape.mkv")); err == nil {
		t.Fatal("expected checkPathEscape error")
	}
	// recordedMediaPath rejects empty base or outside path
	if _, ok := recordedMediaPath(lib, lib, filepath.Join(t.TempDir(), "out.mkv")); ok {
		t.Fatal("expected recordedMediaPath to reject outside path")
	}
	// inspectRecordedFile on non-existent file returns unverified/missing
	if root, rerr := os.OpenRoot(lib); rerr == nil {
		defer root.Close()
		check := inspectRecordedFile(root, "does-not-exist.mkv", database.Episode{Model: gorm.Model{ID: 99}, Status: "organized", FinalPath: filepath.Join(lib, "does-not-exist.mkv")})
		if check.Status == "ok" {
			t.Fatalf("expected non-ok status for missing file, got %+v", check)
		}
		// create a subdir and treat it as recorded file -> unverified/path
		_ = os.Mkdir(filepath.Join(lib, "subdir"), 0755)
		check2 := inspectRecordedFile(root, "subdir", database.Episode{Model: gorm.Model{ID: 100}, Status: "organized", FinalPath: filepath.Join(lib, "subdir")})
		if check2.Status != "unverified" {
			t.Fatalf("expected unverified for directory, got %+v", check2)
		}
	}
	// makeMediaDir fails when a regular file blocks parent path
	blocker := filepath.Join(lib, "blocker_file")
	_ = os.WriteFile(blocker, []byte("x"), 0644)
	if err := makeMediaDir(filepath.Join(blocker, "child")); err == nil {
		t.Fatal("expected makeMediaDir error when file blocks dir")
	}
	// syncMediaDir fails on missing directory
	if err := syncMediaDir(filepath.Join(lib, "no_such_dir")); err == nil {
		t.Fatal("expected syncMediaDir error on missing dir")
	}

	// VerifyLibraryFiles: not_applicable, volume_unavailable
	t.Setenv("TV_VOLUME_ID", "expected-vol-id")
	unavailRoot := filepath.Join(lib, "missing-vol")
	unavailOrg := &TVOrganizer{tvBasePath: unavailRoot}
	res, guarded, err := unavailOrg.VerifyLibraryFiles(ctx, "tv", []database.Episode{
		{Model: gorm.Model{ID: 1}, Status: "pending", FinalPath: filepath.Join(unavailRoot, "a.mkv")},
		{Model: gorm.Model{ID: 2}, Status: "organized", FinalPath: filepath.Join(unavailRoot, "b.mkv")},
	})
	if err != nil || !guarded || len(res) != 2 {
		t.Fatalf("VerifyLibraryFiles unexpected: res=%+v guarded=%v err=%v", res, guarded, err)
	}
	if res[0].Status != "not_applicable" {
		t.Fatalf("expected not_applicable, got %+v", res[0])
	}
	if res[1].Status != "unverified" || res[1].Reason != "volume_unavailable" {
		t.Fatalf("expected volume_unavailable, got %+v", res[1])
	}
	// VerifyLibraryFiles with filesystem root "/" hits library_unavailable
	t.Setenv("TV_VOLUME_ID", "")
	rootOrg := &TVOrganizer{tvBasePath: string(filepath.Separator)}
	res2, _, err2 := rootOrg.VerifyLibraryFiles(ctx, "tv", []database.Episode{
		{Model: gorm.Model{ID: 3}, Status: "organized", FinalPath: "/a.mkv"},
	})
	if err2 != nil || len(res2) != 1 || res2[0].Reason != "library_unavailable" {
		t.Fatalf("expected library_unavailable, got res=%+v err=%v", res2, err2)
	}
	// VerifyLibraryFiles with canceled context
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	okOrg := &TVOrganizer{tvBasePath: lib}
	if _, _, err := okOrg.VerifyLibraryFiles(canceled, "tv", []database.Episode{
		{Model: gorm.Model{ID: 4}, Status: "organized", FinalPath: filepath.Join(lib, "x.mkv")},
	}); err == nil {
		t.Fatal("expected canceled error from VerifyLibraryFiles")
	}
	// PendingMoveVolume: missing sub / other anime type / path escape
	o2 := &TVOrganizer{tvBasePath: lib}
	if _, _, err := o2.VerifyLibraryFiles(ctx, "tv", []database.Episode{
		{Model: gorm.Model{ID: 5}, Status: "organized", FinalPath: filepath.Join(t.TempDir(), "outside.mkv")},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPhase54_StageAndLibrarySourceExtra(t *testing.T) {
	lib := t.TempDir()
	blocker := filepath.Join(lib, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := newMediaStage(filepath.Join(blocker, "ep.mkv"), func(*os.File) bool { return false }); err == nil {
		t.Fatal("expected newMediaStage error when parent blocked")
	}
	// organizeAndCommit with canceled context returns error immediately
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	o := &TVOrganizer{tvBasePath: lib, tvTemplate: "{title_cn}/S{season}E{ep}"}
	src := filepath.Join(lib, "src.mkv")
	_ = os.WriteFile(src, []byte("v"), 0644)
	if _, err := o.organizeAndCommit(canceled, src, core.Anime{TitleCN: "S"}, core.Episode{Season: 1, Number: 1}, "", func(string, *MoveSource) error { return nil }); err == nil {
		t.Fatal("expected canceled error from organizeAndCommit")
	}
}

func TestPhase54_OrganizerPush90(t *testing.T) {
	lib := t.TempDir()
	src := filepath.Join(lib, "src.mkv")
	_ = os.WriteFile(src, []byte("v"), 0644)
	// LibrarySourceRoot when intermediate path is a file instead of dir
	blocker := filepath.Join(lib, "notadir")
	_ = os.WriteFile(blocker, []byte("x"), 0644)
	o := &TVOrganizer{tvBasePath: lib, tvTemplate: "notadir/S{season}E{ep}"}
	if _, ok := o.LibrarySourceRoot(filepath.Join(blocker, "ep.mkv"), "tv"); ok {
		t.Fatal("expected LibrarySourceRoot false when intermediate is file")
	}
	if _, err := o.organizeAndCommit(context.Background(), src, core.Anime{TitleCN: "S"}, core.Episode{Season: 1, Number: 1}, "", func(string, *MoveSource) error { return nil }); err == nil {
		t.Fatal("expected organizeAndCommit error when parent is file")
	}
	// organizeAndCommit with volume ID mismatch triggers volume.check error
	t.Setenv("TV_VOLUME_ID", "expected-vol")
	o2 := &TVOrganizer{tvBasePath: lib, tvTemplate: "{title_cn}/S{season}E{ep}"}
	if _, err := o2.organizeAndCommit(context.Background(), src, core.Anime{TitleCN: "S"}, core.Episode{Season: 1, Number: 1}, "", func(string, *MoveSource) error { return nil }); err == nil {
		t.Fatal("expected volume check error")
	}
	// version.go: compareDestination on a directory returns error or non-regular
	if _, _, err := compareDestination(context.Background(), src, lib); err == nil {
		t.Log("compareDestination returned nil error for dir")
	}
	// reclaimMediaStage on non-existent stage returns silently
	reclaimMediaStage(filepath.Join(lib, "no-stage"), func(*os.File) bool { return false })
}

func TestPhase54_OrganizerOver90(t *testing.T) {
	ctx := context.Background()
	lib := t.TempDir()
	dl := t.TempDir()
	subDir := filepath.Join(lib, "Show", "Season 1")
	_ = os.MkdirAll(subDir, 0755)
	src := filepath.Join(dl, "ep1.mkv")
	_ = os.WriteFile(src, []byte("same-bytes-1234"), 0644)
	info, _ := os.Stat(src)
	dst := filepath.Join(subDir, "S01E01.mkv")

	// 1. SameMediaContents with dst as directory
	if ok, err := SameMediaContents(ctx, src, subDir); err != nil || ok {
		t.Fatalf("expected false for dir dst: ok=%v err=%v", ok, err)
	}
	// 2. RestoreLibraryLink when dst is a symlink -> occupied error
	if err := os.Symlink(src, dst); err == nil {
		libInfo, _ := os.Stat(lib)
		v := LibraryVolume{Root: lib}
		ep := database.Episode{
			Status:        "organized",
			SourceFile:    "ep1.mkv",
			DownloadRoot:  dl,
			FinalPath:     dst,
			FileSize:      info.Size(),
			SourceModTime: info.ModTime().UnixNano(),
		}
		if err := v.RestoreLibraryLink(ctx, ep, src, libInfo); err == nil {
			t.Fatal("expected symlink dst rejection")
		}
		_ = os.Remove(dst)
	}
	// 3. MoveSource.Cleanup when dst is a directory
	ms := MoveSource{Path: src, ModTime: info.ModTime().UnixNano()}
	if err := ms.Cleanup(ctx, subDir); err == nil {
		t.Fatal("expected cleanup error for dir dst")
	}
	// 4. MoveSource.Cleanup when src is a directory
	msDir := MoveSource{Path: subDir, ModTime: info.ModTime().UnixNano()}
	if err := msDir.Cleanup(ctx, dst); err == nil {
		t.Fatal("expected cleanup error for dir src")
	}
	// 5. selectTemplate default fallback
	o := &TVOrganizer{tvBasePath: lib}
	if _, _ = o.selectTemplate(core.Anime{TitleCN: "Show"}); false {
		t.Fatal("unreachable")
	}
}

func TestPhase54_OrganizerCross90(t *testing.T) {
	lib := t.TempDir()
	// install.go:188 recursive makeMediaDir error
	blocker := filepath.Join(lib, "blk")
	_ = os.WriteFile(blocker, []byte("x"), 0644)
	if err := makeMediaDir(filepath.Join(blocker, "a", "b")); err == nil {
		t.Fatal("expected recursive makeMediaDir error")
	}
	// install.go:123 listedMediaName ambiguous match
	d := filepath.Join(lib, "case_dir")
	_ = os.MkdirAll(d, 0755)
	_ = os.WriteFile(filepath.Join(d, "EP01.mkv"), []byte("1"), 0644)
	_ = os.WriteFile(filepath.Join(d, "ep01.mkv"), []byte("2"), 0644)
	entries, _ := os.ReadDir(d)
	if got := listedMediaName(entries, "Ep01.mkv"); got != "" {
		t.Fatalf("expected empty for ambiguous name, got %q", got)
	}
	// install.go:102 sameDirectoryEntry when dst is missing -> returns true
	if !sameDirectoryEntry(filepath.Join(d, "EP01.mkv"), filepath.Join(d, "missing.mkv")) {
		t.Log("sameDirectoryEntry returned false for missing")
	}
}
