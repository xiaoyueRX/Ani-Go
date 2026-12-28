package scheduler

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
)

type phase47PreviewOrg struct {
	stubBasicOrganizer
	final string
	err   error
}

func (o *phase47PreviewOrg) Preview(context.Context, string, core.Anime, core.Episode) (organizer.PreviewResult, error) {
	if o.err != nil {
		return organizer.PreviewResult{}, o.err
	}
	return organizer.PreviewResult{FinalPath: o.final}, nil
}

func TestPhase47_LegacyRenameAndMetadataID(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	if err := os.WriteFile(src, []byte("same-bytes"), 0o600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	if err := os.WriteFile(dst, []byte("same-bytes"), 0o600); err != nil {
		t.Fatalf("write dst: %v", err)
	}
	nonReg := filepath.Join(dir, "dir.mkv")
	_ = os.Mkdir(nonReg, 0o755)

	sub := database.Subscription{TitleCN: "Test"}
	ep := database.Episode{Number: 1, FinalPath: src}

	// No previewer.
	s := &Scheduler{organizer: &stubBasicOrganizer{}}
	if _, ok := s.legacyRenameDestination(t.Context(), ep, sub, 1); ok {
		t.Fatalf("expected false without previewer")
	}
	// Invalid episode identity.
	if _, ok := s.legacyRenameDestination(t.Context(), database.Episode{Number: 0}, sub, 0); ok {
		t.Fatalf("expected false for invalid episode identity")
	}
	// Preview error.
	s.organizer = &phase47PreviewOrg{err: errors.New("preview fail")}
	if _, ok := s.legacyRenameDestination(t.Context(), ep, sub, 1); ok {
		t.Fatalf("expected false on preview error")
	}
	// Non-existent destination -> allowed.
	missingDst := filepath.Join(dir, "new.mkv")
	s.organizer = &phase47PreviewOrg{final: missingDst}
	if got, ok := s.legacyRenameDestination(t.Context(), ep, sub, 1); !ok || got != missingDst {
		t.Fatalf("expected missing dst allowed, got %q %v", got, ok)
	}
	// Non-regular destination -> disallowed.
	s.organizer = &phase47PreviewOrg{final: nonReg}
	if _, ok := s.legacyRenameDestination(t.Context(), ep, sub, 1); ok {
		t.Fatalf("expected false for directory destination")
	}
	// Identical destination content -> allowed.
	s.organizer = &phase47PreviewOrg{final: dst}
	if got, ok := s.legacyRenameDestination(t.Context(), ep, sub, 1); !ok || got != dst {
		t.Fatalf("expected equal content allowed, got %q %v", got, ok)
	}
	// existingVideo.
	if !existingVideo(src) || existingVideo(nonReg) || existingVideo(missingDst) {
		t.Fatalf("existingVideo returned unexpected result")
	}
	// subscriptionMetadataID with nil provider.
	if got := s.subscriptionMetadataID(database.Subscription{MetadataID: "123"}); got != "" {
		t.Fatalf("expected empty id with nil provider, got %q", got)
	}
}

type phase47StubMD struct {
	name string
}

func (m phase47StubMD) Name() string                                           { return m.name }
func (m phase47StubMD) SearchAnime(context.Context, string) ([]core.Anime, error) { return nil, nil }
func (m phase47StubMD) GetAnime(context.Context, string) (core.Anime, error)    { return core.Anime{}, nil }
func (m phase47StubMD) GetEpisodes(context.Context, string, int) ([]core.Episode, error) { return nil, nil }
func (m phase47StubMD) GetCollections(context.Context, string) ([]core.Anime, error) { return nil, nil }

func TestPhase47_SubscriptionMetadataIDAndTitles(t *testing.T) {
	s := &Scheduler{metadataProvider: phase47StubMD{name: "Bangumi"}}
	if got := s.subscriptionMetadataID(database.Subscription{MetadataProvider: "TMDB", MetadataID: "123"}); got != "" {
		t.Fatalf("expected empty on provider mismatch, got %q", got)
	}
	if got := s.subscriptionMetadataID(database.Subscription{MetadataProvider: "", MetadataID: "123"}); got != "" {
		t.Fatalf("expected empty when MetadataProvider blank and MetadataID set, got %q", got)
	}
	if got := s.subscriptionMetadataID(database.Subscription{MetadataProvider: "Bangumi", MetadataID: " 456 "}); got != "456" {
		t.Fatalf("expected trimmed id 456, got %q", got)
	}
	sTMDB := &Scheduler{metadataProvider: phase47StubMD{name: "TMDB"}}
	if got := sTMDB.subscriptionMetadataID(database.Subscription{MetadataProvider: "TMDB", MetadataID: "movie/789"}); got != "movie/789" && got != "789" {
		t.Fatalf("unexpected tmdb lookup id %q", got)
	}
	if !sameAnimeTitle(database.Subscription{TitleCN: "Frieren"}, core.Anime{TitleEN: "frieren"}) {
		t.Fatalf("expected case-insensitive title match")
	}
	if sameAnimeTitle(database.Subscription{TitleCN: "   "}, core.Anime{TitleCN: "Other"}) {
		t.Fatalf("expected false for blank title")
	}
}

func TestPhase47_RestoreMovedBatchAndRetry(t *testing.T) {
	setupCloud115StrmTestDB(t)
	s := &Scheduler{}
	sub := database.Subscription{TitleCN: "BatchTest"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	// Disabled subscription -> retryEpisode returns nil without claiming.
	ep := database.Episode{SubscriptionID: 99999, Number: 1, Status: "retrying"}
	if err := s.retryEpisode(t.Context(), ep); err != nil {
		t.Fatalf("expected nil on missing sub, got %v", err)
	}
	// mediaName branches.
	if got := mediaName("EP01.MKV"); got != "ep01" {
		t.Fatalf("expected ep01, got %q", got)
	}
	if got := mediaName("readme.txt"); got != "readme.txt" {
		t.Fatalf("expected readme.txt, got %q", got)
	}
	// restoreMovedBatchMember: invalid range (start < 1), totalNumbers with NeedsReview, and two missing numbers.
	p1 := database.Episode{OriginalName: "[Sub] Test [00-00]", FinalPath: "/nonexistent/a.mkv", Season: 1}
	res1 := s.restoreMovedBatchMember(p1, sub, nil)
	if len(res1) != 1 {
		t.Fatalf("expected 1 member, got %d", len(res1))
	}
	p2 := database.Episode{OriginalName: "[Sub] Test [全02话]", FinalPath: "/nonexistent/b.mkv", Season: 1}
	res2 := s.restoreMovedBatchMember(p2, sub, []database.Episode{{Season: 1, Number: 1, Status: database.EpisodeNeedsReview}})
	if len(res2) != 2 {
		t.Fatalf("expected 2 members, got %d", len(res2))
	}
	res3 := s.restoreMovedBatchMember(p2, sub, []database.Episode{})
	if len(res3) != 1 {
		t.Fatalf("expected 1 member when multiple missing, got %d", len(res3))
	}
	p3 := database.Episode{OriginalName: "[Sub] Test [01-03]", FinalPath: "/nonexistent/c.mkv", Season: 1}
	res4 := s.restoreMovedBatchMember(p3, sub, []database.Episode{{Season: 1, Number: 1}, {Season: 1, Number: 2}})
	if len(res4) != 3 {
		t.Fatalf("expected 3 members, got %d", len(res4))
	}
	// Check duplicate/legacy path with unboundHash.
	if !unboundHash("") || !unboundHash("url:abc") || unboundHash("deadbeef") {
		t.Fatalf("unboundHash unexpected result")
	}
}
