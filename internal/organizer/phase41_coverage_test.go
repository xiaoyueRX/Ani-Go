package organizer

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase41_MediaReaderAndCopyFileAndMakeMediaDir(t *testing.T) {
	dir := t.TempDir()
	// mediaReader normal & canceled
	buf := make([]byte, 8)
	mr := mediaReader{ctx: context.Background(), r: bytes.NewBufferString("hello")}
	n, err := mr.Read(buf)
	if err != nil || string(buf[:n]) != "hello" {
		t.Fatalf("mediaReader normal read failed: n=%d err=%v", n, err)
	}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (mediaReader{ctx: cctx, r: bytes.NewBufferString("abc")}).Read(buf); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// makeMediaDir nested & existing & error when parent is a file
	nested := filepath.Join(dir, "a", "b", "c")
	if err := makeMediaDir(nested); err != nil {
		t.Fatalf("makeMediaDir nested failed: %v", err)
	}
	if err := makeMediaDir(nested); err != nil {
		t.Fatalf("makeMediaDir existing failed: %v", err)
	}
	blocker := filepath.Join(dir, "blocker")
	writeVersion(t, blocker, "x")
	if err := makeMediaDir(filepath.Join(blocker, "child")); err == nil {
		t.Fatal("expected makeMediaDir error when parent is file")
	}

	// copyFile success, missing src, bad dst, canceled ctx
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	writeVersion(t, src, "video-payload-12345")
	if err := copyFile(context.Background(), src, dst); err != nil {
		t.Fatalf("copyFile failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "video-payload-12345" {
		t.Fatalf("copyFile mismatch: %q err=%v", string(got), err)
	}
	if err := copyFile(context.Background(), filepath.Join(dir, "missing.mkv"), dst); err == nil {
		t.Fatal("expected error for missing src")
	}
	if err := copyFile(context.Background(), src, filepath.Join(blocker, "sub.mkv")); err == nil {
		t.Fatal("expected error for invalid dst")
	}
	if err := copyFile(cctx, src, filepath.Join(dir, "canceled.mkv")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled copyFile error, got %v", err)
	}
}

func TestPhase41_MoveSourceCleanupAndInstallMedia(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "lib")
	dl := filepath.Join(dir, "dl")
	if err := makeMediaDir(lib); err != nil {
		t.Fatal(err)
	}
	if err := makeMediaDir(dl); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, filepath.Join(lib, volumeMarker), "vol-p41")
	vol := LibraryVolume{Root: lib, ID: "vol-p41"}

	// 1. Cleanup when source already gone -> nil
	msMissing := MoveSource{Volume: vol, Path: filepath.Join(dl, "gone.mkv"), ModTime: 1}
	if err := msMissing.Cleanup(context.Background(), filepath.Join(lib, "ep.mkv")); err != nil {
		t.Fatalf("expected nil when source missing, got %v", err)
	}

	// 2. Cleanup when source/dst mismatch mtime or content
	src := filepath.Join(dl, "ep1.mkv")
	dst := filepath.Join(lib, "ep1.mkv")
	writeVersion(t, src, "content-AAAA")
	writeVersion(t, dst, "content-BBBB")
	info := repairStat(t, src)
	msBadMtime := MoveSource{Volume: vol, Path: src, ModTime: info.ModTime().UnixNano() + 1}
	if err := msBadMtime.Cleanup(context.Background(), dst); err == nil {
		t.Fatal("expected error on mtime mismatch")
	}
	msDiffContent := MoveSource{Volume: vol, Path: src, ModTime: info.ModTime().UnixNano()}
	if err := msDiffContent.Cleanup(context.Background(), dst); err == nil {
		t.Fatal("expected error on content mismatch")
	}

	// 3. Cleanup same directory entry -> nil
	sameSrc := filepath.Join(lib, "same.mkv")
	writeVersion(t, sameSrc, "same-data")
	sameInfo := repairStat(t, sameSrc)
	if err := (MoveSource{Volume: vol, Path: sameSrc, ModTime: sameInfo.ModTime().UnixNano()}).Cleanup(context.Background(), sameSrc); err != nil {
		t.Fatalf("expected nil on sameDirectoryEntry, got %v", err)
	}

	// 4. Cleanup valid copied file removes source
	dstCopy := filepath.Join(lib, "ep1_copy.mkv")
	writeVersion(t, dstCopy, "content-AAAA")
	if err := (MoveSource{Volume: vol, Path: src, ModTime: info.ModTime().UnixNano()}).Cleanup(context.Background(), dstCopy); err != nil {
		t.Fatalf("valid Cleanup failed: %v", err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("expected source to be removed after Cleanup, err=%v", err)
	}

	// 5. installMedia success, publish failure, canceled context, invalid dir
	src2 := filepath.Join(dl, "ep2.mkv")
	writeVersion(t, src2, "ep2-bytes")
	dst2 := filepath.Join(lib, "ep2.mkv")
	if err := installMedia(context.Background(), src2, dst2, os.Rename); err != nil {
		t.Fatalf("installMedia failed: %v", err)
	}
	if _, err := os.Stat(dst2); err != nil {
		t.Fatalf("expected published dst2: %v", err)
	}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := installMedia(cctx, src2, filepath.Join(lib, "ep2_cancel.mkv"), os.Rename); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled installMedia error, got %v", err)
	}
	if err := installMedia(context.Background(), src2, filepath.Join(dir, "no-such-dir", "ep.mkv"), os.Rename); err == nil {
		t.Fatal("expected installMedia error on nonexistent target dir")
	}
	// Trigger copyFile fallback by using a non-linkable source? Missing src fails both link & copyFile.
	if err := installMedia(context.Background(), filepath.Join(dl, "missing2.mkv"), filepath.Join(lib, "ep3.mkv"), os.Rename); err == nil {
		t.Fatal("expected installMedia error for missing source")
	}
}

func TestPhase41_MediaStageAndReclaim(t *testing.T) {
	dir := t.TempDir()

	// Create stale reclaimable stage
	stale := filepath.Join(dir, stagePrefix+"12345")
	if err := os.Mkdir(stale, 0700); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, filepath.Join(stale, "owner"), stageOwner)
	writeVersion(t, filepath.Join(stale, "media"), "leftover")

	// Create non-reclaimable dirs/files to exercise all guard branches
	badSuffix := filepath.Join(dir, stagePrefix+"abc")
	_ = os.Mkdir(badSuffix, 0700)
	reclaimMediaStage(badSuffix, func(*os.File) bool { return true })

	notADir := filepath.Join(dir, stagePrefix+"999")
	writeVersion(t, notADir, "file")
	reclaimMediaStage(notADir, func(*os.File) bool { return true })

	extraFileStage := filepath.Join(dir, stagePrefix+"222")
	_ = os.Mkdir(extraFileStage, 0700)
	writeVersion(t, filepath.Join(extraFileStage, "owner"), stageOwner)
	writeVersion(t, filepath.Join(extraFileStage, "extra.txt"), "keep")
	reclaimMediaStage(extraFileStage, func(*os.File) bool { return true })
	if _, err := os.Stat(extraFileStage); err != nil {
		t.Fatal("stage with unexpected extra file must not be reclaimed")
	}

	wrongOwnerStage := filepath.Join(dir, stagePrefix+"333")
	_ = os.Mkdir(wrongOwnerStage, 0700)
	writeVersion(t, filepath.Join(wrongOwnerStage, "owner"), strings.Repeat("x", len(stageOwner)))
	reclaimMediaStage(wrongOwnerStage, func(*os.File) bool { return true })
	if _, err := os.Stat(wrongOwnerStage); err != nil {
		t.Fatal("stage with wrong owner bytes must not be reclaimed")
	}

	lockedStage := filepath.Join(dir, stagePrefix+"444")
	_ = os.Mkdir(lockedStage, 0700)
	writeVersion(t, filepath.Join(lockedStage, "owner"), stageOwner)
	reclaimMediaStage(lockedStage, func(*os.File) bool { return false })
	if _, err := os.Stat(lockedStage); err != nil {
		t.Fatal("locked stage must not be reclaimed")
	}

	// newMediaStage automatically reclaims stale stage (12345) and creates+releases new one
	stage, release, err := newMediaStage(dir, func(*os.File) bool { return true })
	if err != nil {
		t.Fatalf("newMediaStage failed: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("expected stale stage to be reclaimed, err=%v", err)
	}
	release()
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatalf("expected stage removed on release, err=%v", err)
	}

	// newMediaStage with tryLock=false still works and cleans up
	stage2, release2, err := newMediaStage(dir, func(*os.File) bool { return false })
	if err != nil {
		t.Fatalf("newMediaStage unlocked failed: %v", err)
	}
	release2()
	if _, err := os.Stat(stage2); !os.IsNotExist(err) {
		t.Fatalf("expected unlocked stage removed on release, err=%v", err)
	}

	if _, _, err := newMediaStage(filepath.Join(dir, "missing"), func(*os.File) bool { return true }); err == nil {
		t.Fatal("expected error for missing parent dir")
	}
}

func TestPhase41_InspectRecordedFileVolumeIdentityAndSidecarDir(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "lib")
	seasonDir := filepath.Join(lib, "Show", "Season 1")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, filepath.Join(lib, volumeMarker), "vol-id-1\r\n")

	// checkIdentity & openSidecarDir
	vol := LibraryVolume{Root: lib, ID: "vol-id-1"}
	held, err := vol.openRoot()
	if err != nil {
		t.Fatalf("openRoot failed: %v", err)
	}
	if err := held.checkIdentity(); err != nil {
		t.Fatalf("checkIdentity with CRLF marker failed: %v", err)
	}
	held.close()

	// Wrong ID & oversized marker & symlink marker
	badVol := LibraryVolume{Root: lib, ID: "other-id"}
	hBad, err := badVol.openRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := hBad.checkIdentity(); err == nil {
		t.Fatal("expected checkIdentity mismatch error")
	}
	hBad.close()

	sidecarTarget := filepath.Join(seasonDir, "S01E01.mkv")
	scRoot, err := vol.openSidecarDir(sidecarTarget)
	if err != nil {
		t.Fatalf("openSidecarDir failed: %v", err)
	}
	scRoot.Close()
	if _, err := vol.openSidecarDir(filepath.Join(dir, "outside.mkv")); err == nil {
		t.Fatal("expected openSidecarDir error for outside target")
	}

	// inspectRecordedFile branches
	osRoot, err := os.OpenRoot(lib)
	if err != nil {
		t.Fatal(err)
	}
	defer osRoot.Close()

	// 1. missing
	if res := inspectRecordedFile(osRoot, filepath.Join("Show", "Season 1", "missing.mkv"), p41Ep(1, 0, "", 0)); res.Status != "missing" {
		t.Fatalf("expected missing, got %+v", res)
	}
	// 2. empty
	emptyPath := filepath.Join(seasonDir, "empty.mkv")
	_ = os.WriteFile(emptyPath, nil, 0644)
	if res := inspectRecordedFile(osRoot, filepath.Join("Show", "Season 1", "empty.mkv"), p41Ep(2, 0, "", 0)); res.Status != "empty" {
		t.Fatalf("expected empty, got %+v", res)
	}
	// 3. present (no SourceModTime / reservation)
	presentPath := filepath.Join(seasonDir, "present.mkv")
	writeVersion(t, presentPath, "123456")
	if res := inspectRecordedFile(osRoot, filepath.Join("Show", "Season 1", "present.mkv"), p41Ep(3, 0, "", 0)); res.Status != "present" {
		t.Fatalf("expected present, got %+v", res)
	}
	// 4. size_matches & size_mismatch
	epMatch := p41Ep(4, 6, "present.mkv", time.Now().UnixNano())
	if res := inspectRecordedFile(osRoot, filepath.Join("Show", "Season 1", "present.mkv"), epMatch); res.Status != "size_matches" {
		t.Fatalf("expected size_matches, got %+v", res)
	}
	epMismatch := p41Ep(5, 99, "present.mkv", time.Now().UnixNano())
	if res := inspectRecordedFile(osRoot, filepath.Join("Show", "Season 1", "present.mkv"), epMismatch); res.Status != "size_mismatch" {
		t.Fatalf("expected size_mismatch, got %+v", res)
	}
	// 5. symlink target -> unverified file_type
	symPath := filepath.Join(seasonDir, "link.mkv")
	if err := os.Symlink(presentPath, symPath); err == nil {
		if res := inspectRecordedFile(osRoot, filepath.Join("Show", "Season 1", "link.mkv"), p41Ep(6, 0, "", 0)); res.Status != "unverified" || res.Reason != "file_type" {
			t.Fatalf("expected unverified/file_type for symlink, got %+v", res)
		}
	}
	// 6. non-dir intermediate -> unverified file_type
	if res := inspectRecordedFile(osRoot, filepath.Join("Show", "Season 1", "present.mkv", "child.mkv"), p41Ep(7, 0, "", 0)); res.Status != "unverified" {
		t.Fatalf("expected unverified for file-as-dir, got %+v", res)
	}

	// RestoreLibraryLink edge errors (canceled ctx, invalid root, outside path)
	rv, rep, rsrc := repairFixture(t)
	rRoot := repairStat(t, rv.Root)
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := rv.RestoreLibraryLink(cctx, rep, rsrc, rRoot); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled RestoreLibraryLink error, got %v", err)
	}
	if err := rv.RestoreLibraryLink(context.Background(), rep, rsrc, nil); err == nil {
		t.Fatal("expected error when expectedRoot is nil")
	}
	badEp := rep
	badEp.FinalPath = filepath.Join(dir, "outside.mkv")
	if err := rv.RestoreLibraryLink(context.Background(), badEp, rsrc, rRoot); err == nil {
		t.Fatal("expected error when FinalPath outside root")
	}
}

func TestPhase41_PreviewVersionAndCompareDestination(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "tv")
	dl := filepath.Join(dir, "dl")
	_ = os.MkdirAll(lib, 0755)
	_ = os.MkdirAll(dl, 0755)

	src := filepath.Join(dl, "ep01.mkv")
	writeVersion(t, src, "source-bytes-v1")
	other := filepath.Join(dl, "other.mkv")
	writeVersion(t, other, "different-bytes")

	// compareDestination: missing, directory (non-regular), equal, different
	exists, eq, err := compareDestination(context.Background(), src, filepath.Join(lib, "nope.mkv"))
	if err != nil || exists || eq {
		t.Fatalf("expected missing, got exists=%v eq=%v err=%v", exists, eq, err)
	}
	exists, eq, err = compareDestination(context.Background(), src, lib)
	if err != nil || !exists || eq {
		t.Fatalf("expected dir non-regular exists=true eq=false, got exists=%v eq=%v err=%v", exists, eq, err)
	}
	exists, eq, err = compareDestination(context.Background(), src, src)
	if err != nil || !exists || !eq {
		t.Fatalf("expected same file equal, got exists=%v eq=%v err=%v", exists, eq, err)
	}
	exists, eq, err = compareDestination(context.Background(), src, other)
	if err != nil || !exists || eq {
		t.Fatalf("expected different file not equal, got exists=%v eq=%v err=%v", exists, eq, err)
	}

	// PreviewVersion: empty key, fresh target, base occupied by different content -> alternate, both occupied -> ErrVersionConflict
	org := New("{title_cn}/Season {season}/{title_cn} S{season:02}E{ep:02}{ext}", "", "", lib, lib, true, nil)
	anime := core.Anime{TitleCN: "Phase41Show", TitleEN: "Phase41Show", Year: 2026, Season: 1, Type: "tv"}
	ep := core.Episode{Season: 1, Number: 1}

	if _, err := org.PreviewVersion(context.Background(), src, anime, ep, ""); err == nil {
		t.Fatal("expected error for empty versionKey")
	}
	plan1, err := org.PreviewVersion(context.Background(), src, anime, ep, "vk-1")
	if err != nil || plan1.Exists {
		t.Fatalf("expected fresh plan, got %+v err=%v", plan1, err)
	}

	// Occupy base with different content -> PreviewVersion picks alternate [v-...]
	_ = os.MkdirAll(filepath.Dir(plan1.FinalPath), 0755)
	writeVersion(t, plan1.FinalPath, "conflict-base")
	plan2, err := org.PreviewVersion(context.Background(), src, anime, ep, "vk-1")
	if err != nil || plan2.Exists || plan2.FinalPath == plan1.FinalPath || !strings.Contains(plan2.FinalPath, "[v-") {
		t.Fatalf("expected alternate version path, got %+v err=%v", plan2, err)
	}

	// Occupy alternate with different content too -> ErrVersionConflict
	writeVersion(t, plan2.FinalPath, "conflict-alt")
	if _, err := org.PreviewVersion(context.Background(), src, anime, ep, "vk-1"); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	// Long UTF-8 filename stem triggers 255-byte trim without exceeding parent dir name limit
	longBase := filepath.Join(lib, strings.Repeat("番", 82)+".mkv")
	writeVersion(t, longBase, "occupy-long-base")
	altLong, _, err := versionTarget(context.Background(), src, longBase, "vk-long")
	if err != nil || len(filepath.Base(altLong)) > 255 {
		t.Fatalf("expected trimmed filename <=255B, got %q (len=%d) err=%v", filepath.Base(altLong), len(filepath.Base(altLong)), err)
	}

	// SameMediaContents & checkIdentity edge branches
	diffSize := filepath.Join(dl, "diffsize.mkv")
	writeVersion(t, diffSize, "short")
	if eq, err := SameMediaContents(context.Background(), src, diffSize); err != nil || eq {
		t.Fatalf("expected different size false, got eq=%v err=%v", eq, err)
	}
	if _, err := SameMediaContents(context.Background(), src, filepath.Join(dl, "missing.mkv")); err == nil {
		t.Fatal("expected error for missing file in SameMediaContents")
	}
	sameSizeDiff := filepath.Join(dl, "samesizediff.mkv")
	writeVersion(t, sameSizeDiff, "SOURCE-BYTES-V2")
	if eq, err := SameMediaContents(context.Background(), src, sameSizeDiff); err != nil || eq {
		t.Fatalf("expected same size different content false, got eq=%v err=%v", eq, err)
	}
	badMarkerLib := filepath.Join(dir, "badmarker")
	_ = os.MkdirAll(filepath.Join(badMarkerLib, volumeMarker), 0755)
	if hbm, err := (LibraryVolume{Root: badMarkerLib, ID: "id1"}).openRoot(); err == nil {
		if err := hbm.checkIdentity(); err == nil {
			t.Fatal("expected checkIdentity error when marker is directory")
		}
		hbm.close()
	}
	noMarkerLib := filepath.Join(dir, "nomarker")
	_ = os.MkdirAll(noMarkerLib, 0755)
	if hnm, err := (LibraryVolume{Root: noMarkerLib, ID: "id1"}).openRoot(); err == nil {
		if err := hnm.checkIdentity(); err == nil {
			t.Fatal("expected checkIdentity error when marker missing")
		}
		hnm.close()
	}
}

func p41Ep(id uint, size int64, src string, mod int64) database.Episode {
	ep := database.Episode{FileSize: size, SourceFile: src, SourceModTime: mod}
	ep.ID = id
	return ep
}


func TestPhase41_CleanupAndRestoreExtraBranches(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "lib")
	dl := filepath.Join(dir, "dl")
	_ = os.MkdirAll(lib, 0755)
	_ = os.MkdirAll(dl, 0755)
	writeVersion(t, filepath.Join(lib, volumeMarker), "vol-extra")
	vol := LibraryVolume{Root: lib, ID: "vol-extra"}

	src := filepath.Join(dl, "s.mkv")
	writeVersion(t, src, "payload-extra")
	info := repairStat(t, src)

	// Cleanup with invalid volume ID
	badVol := LibraryVolume{Root: lib, ID: "wrong-id"}
	if err := (MoveSource{Volume: badVol, Path: src, ModTime: info.ModTime().UnixNano()}).Cleanup(context.Background(), filepath.Join(lib, "dst.mkv")); err == nil {
		t.Fatal("expected Cleanup error on wrong volume ID")
	}

	// Cleanup when dst does not exist
	if err := (MoveSource{Volume: vol, Path: src, ModTime: info.ModTime().UnixNano()}).Cleanup(context.Background(), filepath.Join(lib, "no-dst.mkv")); err == nil {
		t.Fatal("expected Cleanup error on missing dst")
	}

	// Cleanup when src is a symlink
	dst := filepath.Join(lib, "dst.mkv")
	writeVersion(t, dst, "payload-extra")
	symSrc := filepath.Join(dl, "sym.mkv")
	if err := os.Symlink(src, symSrc); err == nil {
		if err := (MoveSource{Volume: vol, Path: symSrc, ModTime: info.ModTime().UnixNano()}).Cleanup(context.Background(), dst); err == nil {
			t.Fatal("expected Cleanup error when src is symlink")
		}
	}

	// RestoreLibraryLink edge checks: non-organized status, missing parent dir, missing source file
	rv, rep, rsrc := repairFixture(t)
	rRoot := repairStat(t, rv.Root)
	notOrg := rep
	notOrg.Status = "downloaded"
	if err := rv.RestoreLibraryLink(context.Background(), notOrg, rsrc, rRoot); err == nil {
		t.Fatal("expected error for non-organized status")
	}
	missingParent := rep
	missingParent.FinalPath = filepath.Join(rv.Root, "MissingSeason", "ep.mkv")
	if err := rv.RestoreLibraryLink(context.Background(), missingParent, rsrc, rRoot); err == nil {
		t.Fatal("expected error for missing parent dir")
	}
	_ = os.Remove(rsrc)
	if err := rv.RestoreLibraryLink(context.Background(), rep, rsrc, rRoot); err == nil {
		t.Fatal("expected error when source file removed")
	}
}
