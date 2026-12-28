package organizer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

type stubEventBus struct {
	events []core.Event
}

func (b *stubEventBus) Publish(ev core.Event) {
	b.events = append(b.events, ev)
}

func (b *stubEventBus) Subscribe(string, core.EventHandler) core.SubscriptionID { return 0 }
func (b *stubEventBus) Unsubscribe(string, core.SubscriptionID) {}

type stubBusProvider struct {
	bus core.EventBus
}

func (p stubBusProvider) GetBus() core.EventBus { return p.bus }

func setupPhase32OrganizerDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() {
		database.DB = prev
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func TestPhase32_NewNamePublishOrganizedEventAndOpenSidecarDir(t *testing.T) {
	tvRoot := t.TempDir()
	movieRoot := t.TempDir()
	ovaRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(tvRoot, volumeMarker), []byte("vol-tv-p32\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TV_VOLUME_ID", "vol-tv-p32")
	t.Setenv("MOVIE_VOLUME_ID", "")
	t.Setenv("OVA_VOLUME_ID", "")

	// Direct EventBus + custom OVA path
	bus1 := &stubEventBus{}
	org1 := New("{title_cn}/Season {season}/{title_en} S{season:02}E{ep:02}{ext}", "", "", tvRoot, movieRoot, true, bus1, ovaRoot)
	if org1.Name() != "TVOrganizer" {
		t.Fatalf("Name() = %q, want TVOrganizer", org1.Name())
	}
	if org1.ovaBasePath != ovaRoot {
		t.Fatalf("ovaBasePath = %q, want %q", org1.ovaBasePath, ovaRoot)
	}

	// Provider implementing GetBus()
	bus2 := &stubEventBus{}
	org2 := New("{title_cn}/Season {season}/{title_en} S{season:02}E{ep:02}{ext}", "", "", tvRoot, movieRoot, true, stubBusProvider{bus: bus2})
	if org2.eventBus != bus2 {
		t.Fatal("expected New to extract EventBus from GetBus() provider")
	}

	// Create source media file and organize it
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "demo.mkv")
	if err := os.WriteFile(srcFile, []byte("video-payload-p32"), 0600); err != nil {
		t.Fatal(err)
	}

	anime := core.Anime{TitleCN: "测试番剧", TitleEN: "DemoAnime", Type: "TV", Year: 2026}
	ep := core.Episode{Season: 1, Number: 3}
	dst, err := org1.Organize(context.Background(), srcFile, anime, ep)
	if err != nil {
		t.Fatalf("Organize failed: %v", err)
	}

	if len(bus1.events) != 1 || bus1.events[0].Type != core.EventFileOrganized {
		t.Fatalf("expected 1 EventFileOrganized, got %+v", bus1.events)
	}
	ev := bus1.events[0]
	if ev.OpenLibraryDir == nil {
		t.Fatal("expected OpenLibraryDir callback on EventFileOrganized")
	}
	sidecarRoot, err := ev.OpenLibraryDir(dst)
	if err != nil {
		t.Fatalf("OpenLibraryDir(%q) failed: %v", dst, err)
	}
	defer sidecarRoot.Close()
	if _, err := sidecarRoot.Stat(filepath.Base(dst)); err != nil {
		t.Fatalf("expected organized file inside sidecar root: %v", err)
	}

	// openSidecarDir error path: target outside volume root
	outsidePath := filepath.Join(t.TempDir(), "escape.mkv")
	if _, err := ev.OpenLibraryDir(outsidePath); err == nil {
		t.Fatal("expected openSidecarDir to reject path outside volume root")
	}
}

func TestPhase32_PendingMoveVolumeAllBranches(t *testing.T) {
	db := setupPhase32OrganizerDB(t)
	tvRoot := t.TempDir()
	movieRoot := t.TempDir()
	ovaRoot := t.TempDir()
	org := New("", "", "", tvRoot, movieRoot, false, nil, ovaRoot)

	// 1. No volume IDs configured -> fast empty return
	t.Setenv("TV_VOLUME_ID", "")
	t.Setenv("MOVIE_VOLUME_ID", "")
	t.Setenv("OVA_VOLUME_ID", "")
	vol, err := org.PendingMoveVolume(context.Background(), database.Episode{SubscriptionID: 999})
	if err != nil || vol != (LibraryVolume{}) {
		t.Fatalf("expected empty LibraryVolume when no volume IDs set, got vol=%+v err=%v", vol, err)
	}

	// Enable volume IDs
	t.Setenv("TV_VOLUME_ID", "tv-vol-1")
	t.Setenv("MOVIE_VOLUME_ID", "movie-vol-1")

	// 2. Missing subscription -> error
	if _, err := org.PendingMoveVolume(context.Background(), database.Episode{SubscriptionID: 404}); err == nil {
		t.Fatal("expected error when subscription does not exist")
	}

	// 3. 'other' anime_type with empty MoveVolumeRoot -> error
	subOther := database.Subscription{TitleCN: "未知分类", AnimeType: "unknown_kind"}
	if err := db.Create(&subOther).Error; err != nil {
		t.Fatal(err)
	}
	_, err = org.PendingMoveVolume(context.Background(), database.Episode{
		SubscriptionID: subOther.ID,
		FinalPath:      filepath.Join(tvRoot, "other.mkv"),
	})
	if err == nil || !strings.Contains(err.Error(), "无法确认历史移动记录的媒体分类") {
		t.Fatalf("expected other anime_type error, got %v", err)
	}

	// 4. Path escape outside subscription's library root -> error
	subTV := database.Subscription{TitleCN: "正常TV", AnimeType: "TV"}
	if err := db.Create(&subTV).Error; err != nil {
		t.Fatal(err)
	}
	_, err = org.PendingMoveVolume(context.Background(), database.Episode{
		SubscriptionID: subTV.ID,
		FinalPath:      filepath.Join(movieRoot, "wrong-root.mkv"),
	})
	if err == nil || !strings.Contains(err.Error(), "不在该订阅当前的媒体库内") {
		t.Fatalf("expected path escape error, got %v", err)
	}

	// 5. Normal TV subscription -> returns expected LibraryVolume
	gotVol, err := org.PendingMoveVolume(context.Background(), database.Episode{
		SubscriptionID: subTV.ID,
		FinalPath:      filepath.Join(tvRoot, "正常TV", "S01E01.mkv"),
	})
	if err != nil {
		t.Fatalf("expected valid TV LibraryVolume, got err=%v", err)
	}
	wantTVAbs, _ := filepath.Abs(tvRoot)
	if gotVol.Root != wantTVAbs || gotVol.ID != "tv-vol-1" {
		t.Fatalf("gotVol=%+v, want Root=%q ID=tv-vol-1", gotVol, wantTVAbs)
	}

	// 6. Normal Movie subscription
	subMovie := database.Subscription{TitleCN: "电影", AnimeType: "Movie"}
	if err := db.Create(&subMovie).Error; err != nil {
		t.Fatal(err)
	}
	gotMovieVol, err := org.PendingMoveVolume(context.Background(), database.Episode{
		SubscriptionID: subMovie.ID,
		FinalPath:      filepath.Join(movieRoot, "电影 (2026)", "movie.mkv"),
	})
	if err != nil {
		t.Fatalf("expected valid Movie LibraryVolume, got err=%v", err)
	}
	wantMovieAbs, _ := filepath.Abs(movieRoot)
	if gotMovieVol.Root != wantMovieAbs || gotMovieVol.ID != "movie-vol-1" {
		t.Fatalf("gotMovieVol=%+v, want Root=%q ID=movie-vol-1", gotMovieVol, wantMovieAbs)
	}
}

func TestPhase32_SelectTemplateAndHardLinkDBOverrides(t *testing.T) {
	db := setupPhase32OrganizerDB(t)
	orgEmpty := New("", "", "", "/tv", "/movie", false, nil)

	// Fallbacks when DB has no overrides and organizer templates are empty
	if tpl, _ := orgEmpty.selectTemplate(core.Anime{Type: "Movie"}); tpl != fallbackMovieTemplate {
		t.Fatalf("movie fallback = %q, want %q", tpl, fallbackMovieTemplate)
	}
	if tpl, _ := orgEmpty.selectTemplate(core.Anime{Type: "TV"}); tpl != fallbackTVTemplate {
		t.Fatalf("tv fallback = %q, want %q", tpl, fallbackTVTemplate)
	}
	if tpl, _ := orgEmpty.selectTemplate(core.Anime{Type: "OVA"}); tpl != fallbackSpecialTemplate {
		t.Fatalf("other/ova fallback = %q, want %q", tpl, fallbackSpecialTemplate)
	}
	if orgEmpty.isHardLinkEnabled() {
		t.Fatal("expected isHardLinkEnabled() == false by default")
	}

	// Write DB overrides
	settings := []database.Setting{
		{Key: "MOVIE_TEMPLATE", Value: "{title_cn}/custom_movie{ext}"},
		{Key: "TV_TEMPLATE", Value: "{title_cn}/custom_tv_E{ep:02}{ext}"},
		{Key: "OTHER_TEMPLATE", Value: "{title_cn}/custom_other{ext}"},
		{Key: "USE_HARDLINK", Value: "true"},
	}
	for _, st := range settings {
		if err := db.Create(&st).Error; err != nil {
			t.Fatal(err)
		}
	}

	if tpl, auto := orgEmpty.selectTemplate(core.Anime{Type: "Movie"}); tpl != "{title_cn}/custom_movie{ext}" || auto {
		t.Fatalf("DB MOVIE_TEMPLATE override failed: tpl=%q auto=%v", tpl, auto)
	}
	if tpl, auto := orgEmpty.selectTemplate(core.Anime{Type: "TV"}); tpl != "{title_cn}/custom_tv_E{ep:02}{ext}" || auto {
		t.Fatalf("DB TV_TEMPLATE override failed: tpl=%q auto=%v", tpl, auto)
	}
	if tpl, auto := orgEmpty.selectTemplate(core.Anime{Type: "OVA"}); tpl != "{title_cn}/custom_other{ext}" || auto {
		t.Fatalf("DB OTHER_TEMPLATE override failed: tpl=%q auto=%v", tpl, auto)
	}
	if !orgEmpty.isHardLinkEnabled() {
		t.Fatal("expected USE_HARDLINK=true DB override")
	}

	// Update USE_HARDLINK to "false"
	db.Model(&database.Setting{}).Where("key = ?", "USE_HARDLINK").Update("value", "false")
	orgDefaultTrue := New("", "", "", "/tv", "/movie", true, nil)
	if orgDefaultTrue.isHardLinkEnabled() {
		t.Fatal("expected USE_HARDLINK=false DB override to turn off hardlink")
	}
}

func TestPhase32_VolumeIdentityInstallAndEdgePaths(t *testing.T) {
	// openRoot edge cases
	if _, err := (LibraryVolume{Root: "", ID: "v1"}).openRoot(); err == nil {
		t.Fatal("expected error for empty root")
	}
	if _, err := (LibraryVolume{Root: t.TempDir(), ID: "line1\nline2"}).openRoot(); err == nil {
		t.Fatal("expected error for multiline volume ID")
	}
	if _, err := (LibraryVolume{Root: filepath.Join(t.TempDir(), "missing"), ID: "v1"}).openRoot(); err == nil {
		t.Fatal("expected error for missing root directory")
	}

	// checkIdentity edge cases
	dir := t.TempDir()
	hNoID, err := (LibraryVolume{Root: dir, ID: ""}).openRoot()
	if err != nil {
		t.Fatalf("openRoot with empty ID failed: %v", err)
	}
	if err := hNoID.checkIdentity(); err != nil {
		t.Fatalf("checkIdentity with empty ID should pass: %v", err)
	}
	hNoID.close()

	// Missing marker file
	hMissing, err := (LibraryVolume{Root: dir, ID: "expected-id"}).openRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := hMissing.checkIdentity(); err == nil {
		t.Fatal("expected error when volumeMarker is missing")
	}
	// Marker is a directory (not regular file)
	markerPath := filepath.Join(dir, volumeMarker)
	if err := os.Mkdir(markerPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := hMissing.checkIdentity(); err == nil {
		t.Fatal("expected error when volumeMarker is a directory")
	}
	_ = os.Remove(markerPath)
	// Marker content mismatch
	if err := os.WriteFile(markerPath, []byte("wrong-id\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := hMissing.checkIdentity(); err == nil {
		t.Fatal("expected error when volumeMarker content mismatches")
	}
	hMissing.close()

	// Organize edge paths: canceled context, missing source, 0-byte source, OrganizeVersionAndCommit empty key
	org := New("{title_cn}/S{season:02}E{ep:02}{ext}", "", "", t.TempDir(), t.TempDir(), true, nil)
	anime := core.Anime{TitleCN: "边界测试", TitleEN: "Edge", Type: "TV", Year: 2026}
	ep := core.Episode{Season: 1, Number: 1}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := org.Organize(canceledCtx, filepath.Join(t.TempDir(), "a.mkv"), anime, ep); err == nil {
		t.Fatal("expected error for canceled context")
	}
	if _, err := org.Organize(context.Background(), filepath.Join(t.TempDir(), "missing.mkv"), anime, ep); err == nil {
		t.Fatal("expected error for missing source file")
	}
	emptyFile := filepath.Join(t.TempDir(), "empty.mkv")
	if err := os.WriteFile(emptyFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := org.Organize(context.Background(), emptyFile, anime, ep); err == nil {
		t.Fatal("expected error for empty source file")
	}
	if _, err := org.OrganizeVersionAndCommit(context.Background(), emptyFile, anime, ep, "", nil); err == nil {
		t.Fatal("expected error for empty versionKey")
	}

	// firstTitle & resolveVar & SameMediaContents & MoveSource.Cleanup edge paths
	if got := firstTitle("", "   "); got != "" {
		t.Fatalf("firstTitle empty = %q, want empty", got)
	}
	if got := resolveVar("nonexistent_var", org.buildVarValues(anime, ep)); got != "{nonexistent_var}" {
		t.Fatalf("resolveVar unknown = %q, want {nonexistent_var}", got)
	}

	f1 := filepath.Join(t.TempDir(), "f1.mkv")
	f2 := filepath.Join(t.TempDir(), "f2.mkv")
	f3 := filepath.Join(t.TempDir(), "f3.mkv")
	_ = os.WriteFile(f1, []byte("abcdef"), 0600)
	_ = os.WriteFile(f2, []byte("abcdeg"), 0600)
	_ = os.WriteFile(f3, []byte("short"), 0600)
	if same, err := SameMediaContents(context.Background(), f1, f2); err != nil || same {
		t.Fatalf("expected different same-size files to return false, got same=%v err=%v", same, err)
	}
	if same, err := SameMediaContents(context.Background(), f1, f3); err != nil || same {
		t.Fatalf("expected different-size files to return false, got same=%v err=%v", same, err)
	}
	if _, err := SameMediaContents(canceledCtx, f1, f2); err == nil {
		t.Fatal("expected canceled context error in SameMediaContents")
	}
	if _, err := SameMediaContents(context.Background(), f1, filepath.Join(t.TempDir(), "nope.mkv")); err == nil {
		t.Fatal("expected error for missing file in SameMediaContents")
	}

	// MoveSource.Cleanup: empty path / missing source
	if err := (&MoveSource{}).Cleanup(context.Background(), f1); err != nil {
		t.Fatalf("empty Path MoveSource.Cleanup should be nil, got %v", err)
	}
	if err := (&MoveSource{Path: filepath.Join(t.TempDir(), "gone.mkv")}).Cleanup(context.Background(), f1); err != nil {
		t.Fatalf("missing source MoveSource.Cleanup should be nil, got %v", err)
	}
}

func TestPhase32_PreviewBatchVersionAndRestoreVolume(t *testing.T) {
	db := setupPhase32OrganizerDB(t)
	tvRoot := t.TempDir()
	movieRoot := t.TempDir()
	ovaRoot := t.TempDir()
	org := New("{title_cn}/Season {season}/{title_en} S{season:02}E{ep:02}{ext}", "", "", tvRoot, movieRoot, false, nil, ovaRoot)

	// PreviewBatch covering TV + Movie + OVA
	items := []PreviewItem{
		{FilePath: "/tmp/a.mkv", Anime: core.Anime{TitleCN: "甲", TitleEN: "A", Type: "TV", Year: 2026}, Episode: core.Episode{Season: 1, Number: 1}},
		{FilePath: "/tmp/b.mkv", Anime: core.Anime{TitleCN: "乙", TitleEN: "B", Type: "Movie", Year: 2026}, Episode: core.Episode{Season: 1, Number: 1}},
		{FilePath: "/tmp/c.mkv", Anime: core.Anime{TitleCN: "丙", TitleEN: "C", Type: "OVA", Year: 2026}, Episode: core.Episode{Season: 0, Number: 1}},
	}
	plans, err := org.PreviewBatch(context.Background(), items)
	if err != nil || len(plans) != 3 {
		t.Fatalf("PreviewBatch failed: len=%d err=%v", len(plans), err)
	}

	// PreviewVersion + OrganizeVersionAndCommit normal path + duplicate version
	srcDir := t.TempDir()
	src1 := filepath.Join(srcDir, "v1.mkv")
	src2 := filepath.Join(srcDir, "v2.mkv")
	if err := os.WriteFile(src1, []byte("version-one-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src2, []byte("version-two-different-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	anime := core.Anime{TitleCN: "多版本", TitleEN: "MultiVer", Type: "TV", Year: 2026}
	ep := core.Episode{Season: 1, Number: 2}
	if _, err := org.PreviewVersion(context.Background(), src1, anime, ep, "hash1"); err != nil {
		t.Fatalf("PreviewVersion failed: %v", err)
	}
	dst1, err := org.OrganizeVersionAndCommit(context.Background(), src1, anime, ep, "hash1", func(string, *MoveSource) error { return nil })
	if err != nil {
		t.Fatalf("OrganizeVersionAndCommit v1 failed: %v", err)
	}
	dst2, err := org.OrganizeVersionAndCommit(context.Background(), src2, anime, ep, "hash2", func(string, *MoveSource) error { return nil })
	if err != nil || dst2 == dst1 {
		t.Fatalf("OrganizeVersionAndCommit v2 failed: dst1=%q dst2=%q err=%v", dst1, dst2, err)
	}

	// RestoreVolume with DB overrides for TV_PATH, MOVIE_PATH, OVA_PATH
	customTV := t.TempDir()
	customMovie := t.TempDir()
	customOVA := t.TempDir()
	for _, st := range []database.Setting{
		{Key: "TV_BASE_PATH", Value: customTV},
		{Key: "MOVIE_BASE_PATH", Value: customMovie},
		{Key: "OVA_BASE_PATH", Value: customOVA},
	} {
		if err := db.Create(&st).Error; err != nil {
			t.Fatal(err)
		}
	}
	if vol, err := org.RestoreVolume("TV", db); err != nil || vol.Root != customTV {
		t.Fatalf("RestoreVolume TV = %+v err=%v", vol, err)
	}
	if vol, err := org.RestoreVolume("Movie", db); err != nil || vol.Root != customMovie {
		t.Fatalf("RestoreVolume Movie = %+v err=%v", vol, err)
	}
	if vol, err := org.RestoreVolume("OVA", db); err != nil || vol.Root != customOVA {
		t.Fatalf("RestoreVolume OVA = %+v err=%v", vol, err)
	}

	// MoveSource.Cleanup when source file modtime changed (refuses to delete modified source)
	modSrc := filepath.Join(t.TempDir(), "mod.mkv")
	modDst := filepath.Join(t.TempDir(), "mod_dst.mkv")
	_ = os.WriteFile(modSrc, []byte("same-bytes"), 0600)
	_ = os.WriteFile(modDst, []byte("same-bytes"), 0600)
	if err := (&MoveSource{Path: modSrc, ModTime: 1}).Cleanup(context.Background(), modDst); err == nil {
		t.Fatal("expected error when modtime mismatches")
	}
	if _, err := os.Stat(modSrc); err != nil {
		t.Fatal("expected modified source file to be preserved")
	}
}

func TestPhase32_RestoreVolumeFallbacksAndRestoreLinkGuards(t *testing.T) {
	orgFallback := New("", "", "", "", "", false, nil)
	if vol, err := orgFallback.RestoreVolume("TV", nil); err != nil || vol.Root == "" {
		t.Fatalf("RestoreVolume TV fallback failed: %+v %v", vol, err)
	}
	if vol, err := orgFallback.RestoreVolume("Movie", nil); err != nil || vol.Root == "" {
		t.Fatalf("RestoreVolume Movie fallback failed: %+v %v", vol, err)
	}
	if vol, err := orgFallback.RestoreVolume("OVA", nil); err != nil || vol.Root == "" {
		t.Fatalf("RestoreVolume OVA fallback failed: %+v %v", vol, err)
	}

	// RestoreLibraryLink canceled ctx & invalid episode guard
	v := LibraryVolume{Root: t.TempDir()}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := v.RestoreLibraryLink(cctx, database.Episode{}, "/tmp/a.mkv", nil); err == nil {
		t.Fatal("expected canceled context error")
	}
	if err := v.RestoreLibraryLink(context.Background(), database.Episode{Status: "downloading"}, "/tmp/a.mkv", nil); err == nil {
		t.Fatal("expected guard error for non-organized episode")
	}

	// VerifyLibraryFiles with empty root and missing file
	emptyOrg := New("", "", "", t.TempDir(), t.TempDir(), false, nil)
	epCheck := database.Episode{Status: "organized", FinalPath: filepath.Join(emptyOrg.tvBasePath, "missing.mkv"), FileSize: 100}
	epCheck.ID = 1
	reports, _, err := emptyOrg.VerifyLibraryFiles(context.Background(), "TV", []database.Episode{epCheck})
	if err != nil || len(reports) != 1 || reports[0].Status != "missing" {
		t.Fatalf("unexpected VerifyLibraryFiles reports: %+v err=%v", reports, err)
	}
}

func TestPhase32_MoveCleanupSuccessAndVerifyStates(t *testing.T) {
	// MoveSource.Cleanup normal success (matching modtime & content) removes source
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	if err := os.WriteFile(src, []byte("identical-content"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("identical-content"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&MoveSource{Path: src, ModTime: info.ModTime().UnixNano()}).Cleanup(context.Background(), dst); err != nil {
		t.Fatalf("Cleanup normal success failed: %v", err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("expected src to be deleted after Cleanup, err=%v", err)
	}

	// VerifyLibraryFiles covering empty (0-byte), ok, and unverified paths
	libRoot := t.TempDir()
	zeroFile := filepath.Join(libRoot, "zero.mkv")
	okFile := filepath.Join(libRoot, "ok.mkv")
	_ = os.WriteFile(zeroFile, nil, 0600)
	_ = os.WriteFile(okFile, []byte("valid-video"), 0600)
	org := New("", "", "", libRoot, t.TempDir(), false, nil)
	epZero := database.Episode{Status: "organized", FinalPath: zeroFile, FileSize: 0}
	epZero.ID = 2
	epOK := database.Episode{Status: "organized", FinalPath: okFile, FileSize: 11}
	epOK.ID = 3
	epEsc := database.Episode{Status: "organized", FinalPath: filepath.Join(t.TempDir(), "outside.mkv"), FileSize: 10}
	epEsc.ID = 4
	reports, _, err := org.VerifyLibraryFiles(context.Background(), "TV", []database.Episode{epZero, epOK, epEsc})
	if err != nil || len(reports) != 3 {
		t.Fatalf("VerifyLibraryFiles unexpected: len=%d err=%v", len(reports), err)
	}

	// copyFile error when source missing & sameDirectoryEntry edge cases
	if err := copyFile(context.Background(), filepath.Join(dir, "no-such.mkv"), filepath.Join(dir, "out.mkv")); err == nil {
		t.Fatal("expected copyFile error for missing source")
	}
	if sameDirectoryEntry(dst, okFile) {
		t.Fatal("expected sameDirectoryEntry false for distinct paths")
	}
	if !sameDirectoryEntry(dst, dst) {
		t.Fatal("expected sameDirectoryEntry true for identical file")
	}
}

func TestPhase32_CheckRootSymlinkAndLibrarySourceRoot(t *testing.T) {
	// checkRoot rejects symlink subdirectory under volume root
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(rootDir, volumeMarker), []byte("v-sym"), 0600)
	symPath := filepath.Join(rootDir, "linked-sub")
	if err := os.Symlink(outsideDir, symPath); err == nil {
		if _, err := (LibraryVolume{Root: rootDir, ID: "v-sym"}).hold(filepath.Join(symPath, "ep.mkv")); err == nil {
			t.Fatal("expected hold/checkRoot to reject symlink subdirectory")
		}
	}

	// makeMediaDir error when parent is a regular file
	fileBlocker := filepath.Join(t.TempDir(), "blocker")
	_ = os.WriteFile(fileBlocker, []byte("x"), 0600)
	if err := makeMediaDir(filepath.Join(fileBlocker, "sub")); err == nil {
		t.Fatal("expected makeMediaDir error when parent is a file")
	}
	if err := syncMediaDir(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
		t.Fatal("expected syncMediaDir error for nonexistent dir")
	}
}

func TestPhase32_MoveModeAndInstallBranches(t *testing.T) {
	tvRoot := t.TempDir()
	movieRoot := t.TempDir()
	ovaRoot := t.TempDir()
	orgMove := New("{title_cn}/Season {season}/{title_en} S{season:02}E{ep:02}{ext}", "{title_cn} ({year})/{title_en}{ext}", "{title_cn}/Specials/{title_en} S00E{ep:02}{ext}", tvRoot, movieRoot, false, nil, ovaRoot)

	// Move mode Organize (triggers MoveSource + Cleanup)
	srcDir := t.TempDir()
	srcTV := filepath.Join(srcDir, "tv.mkv")
	srcMovie := filepath.Join(srcDir, "movie.mkv")
	srcOVA := filepath.Join(srcDir, "ova.mkv")
	_ = os.WriteFile(srcTV, []byte("tv-content-12345"), 0600)
	_ = os.WriteFile(srcMovie, []byte("movie-content-12345"), 0600)
	_ = os.WriteFile(srcOVA, []byte("ova-content-12345"), 0600)

	dstTV, err := orgMove.Organize(context.Background(), srcTV, core.Anime{TitleCN: "移动番", TitleEN: "MoveTV", Type: "TV", Year: 2026}, core.Episode{Season: 1, Number: 1})
	if err != nil {
		t.Fatalf("Organize move TV failed: %v", err)
	}
	if _, err := os.Stat(dstTV); err != nil {
		t.Fatalf("expected dstTV to exist: %v", err)
	}
	if _, err := os.Stat(srcTV); !os.IsNotExist(err) {
		t.Fatalf("expected srcTV removed in move mode, err=%v", err)
	}

	if _, err := orgMove.Organize(context.Background(), srcMovie, core.Anime{TitleCN: "移动电影", TitleEN: "MoveMovie", Type: "Movie", Year: 2026}, core.Episode{Season: 1, Number: 1}); err != nil {
		t.Fatalf("Organize move Movie failed: %v", err)
	}
	if _, err := orgMove.Organize(context.Background(), srcOVA, core.Anime{TitleCN: "移动OVA", TitleEN: "MoveOVA", Type: "OVA", Year: 2026}, core.Episode{Season: 0, Number: 1}); err != nil {
		t.Fatalf("Organize move OVA failed: %v", err)
	}

	// Re-organizing the already organized file onto itself (sameDirectoryEntry fast-path)
	if _, err := orgMove.Organize(context.Background(), dstTV, core.Anime{TitleCN: "移动番", TitleEN: "MoveTV", Type: "TV", Year: 2026}, core.Episode{Season: 1, Number: 1}); err != nil {
		t.Fatalf("Organize same file failed: %v", err)
	}

	// Hardlink Organize when destination already exists with different content (replaces via stage)
	orgHL := New("{title_cn}/Season {season}/{title_en} S{season:02}E{ep:02}{ext}", "", "", tvRoot, movieRoot, true, nil, ovaRoot)
	srcNew := filepath.Join(srcDir, "tv_v2.mkv")
	_ = os.WriteFile(srcNew, []byte("tv-content-updated-99999"), 0600)
	if _, err := orgHL.Organize(context.Background(), srcNew, core.Anime{TitleCN: "移动番", TitleEN: "MoveTV", Type: "TV", Year: 2026}, core.Episode{Season: 1, Number: 1}); err != nil {
		t.Fatalf("Organize hardlink overwrite failed: %v", err)
	}
}


func TestPhase32_CommitFailAndListedMediaName(t *testing.T) {
	tvRoot := t.TempDir()
	movieRoot := t.TempDir()
	orgMove := New("{title_cn}/Season {season}/{title_en} S{season:02}E{ep:02}{ext}", "", "", tvRoot, movieRoot, false, nil)
	if listedMediaName(nil, "demo.mkv") != "" {
		t.Fatal("expected listedMediaName false on empty entries")
	}
	if err := checkPathEscape(tvRoot, filepath.Join(movieRoot, "escape.mkv")); err == nil {
		t.Fatal("expected checkPathEscape error")
	}
	srcKeep := filepath.Join(t.TempDir(), "keep.mkv")
	_ = os.WriteFile(srcKeep, []byte("keep-bytes"), 0600)
	_, err := orgMove.OrganizeAndCommit(context.Background(), srcKeep, core.Anime{TitleCN: "提交失败", TitleEN: "CommitFail", Type: "TV", Year: 2026}, core.Episode{Season: 1, Number: 9}, func(string, *MoveSource) error {
		return os.ErrPermission
	})
	if err == nil {
		t.Fatal("expected OrganizeAndCommit to return commit error")
	}
	if _, statErr := os.Stat(srcKeep); statErr != nil {
		t.Fatalf("expected source file kept on commit error: %v", statErr)
	}
}

func TestPhase32_PreviewErrorAndCompareDestination(t *testing.T) {
	tvRoot := t.TempDir()
	orgBad := New("../../escape/{title_cn}{ext}", "", "", tvRoot, tvRoot, false, nil)
	if _, err := orgBad.Preview(context.Background(), "/tmp/a.mkv", core.Anime{TitleCN: "逃逸", Type: "TV"}, core.Episode{Season: 1, Number: 1}); err == nil {
		t.Fatal("expected Preview error for escaping template")
	}
	plans, err := orgBad.PreviewBatch(context.Background(), []PreviewItem{
		{FilePath: "/tmp/a.mkv", Anime: core.Anime{TitleCN: "逃逸", Type: "TV"}, Episode: core.Episode{Season: 1, Number: 1}},
	})
	if err != nil || len(plans) != 1 || plans[0].Error == "" {
		t.Fatalf("expected PreviewBatch to record item error, got %+v err=%v", plans, err)
	}
	// compareDestination with non-existent dst and same-content dst
	f := filepath.Join(t.TempDir(), "x.mkv")
	_ = os.WriteFile(f, []byte("hello"), 0600)
	if _, _, err := compareDestination(context.Background(), f, filepath.Join(t.TempDir(), "missing.mkv")); err != nil {
		t.Fatalf("compareDestination missing dst should not error: %v", err)
	}
	if _, same, err := compareDestination(context.Background(), f, f); err != nil || !same {
		t.Fatalf("compareDestination same file: same=%v err=%v", same, err)
	}
}
