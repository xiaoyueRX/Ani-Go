package database

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"
)

func TestEpisodeMatchesFileReservation(t *testing.T) {
	hash := "ABCDEF0123456789ABCDEF0123456789ABCDEF01"
	key := EpisodeFileReservationKey(42, hash, "dir/ep01.mkv")

	ep := Episode{
		SubscriptionID: 42,
		TorrentHash:    hash,
		ReservationKey: &key,
	}
	if !ep.MatchesFileReservation("dir/ep01.mkv") {
		t.Fatal("expected matching reservation key")
	}
	if ep.MatchesFileReservation("dir/ep02.mkv") {
		t.Fatal("expected mismatched path to return false")
	}
	epNoKey := Episode{SubscriptionID: 42, TorrentHash: hash}
	if epNoKey.MatchesFileReservation("dir/ep01.mkv") {
		t.Fatal("expected nil reservation key to return false")
	}
}

func TestEpisodeCanRetryOrganization(t *testing.T) {
	cases := []struct {
		name string
		ep   Episode
		want bool
	}{
		{"wrong status", Episode{Status: "downloaded"}, false},
		{"needs review empty kind", Episode{Status: EpisodeNeedsReview}, true},
		{"episode identity without bound file", Episode{Status: EpisodeNeedsReview, ReviewKind: ReviewEpisodeIdentity}, false},
		{"episode identity with bound file", Episode{
			Status:       EpisodeNeedsReview,
			ReviewKind:   ReviewEpisodeIdentity,
			DownloadRoot: "/downloads",
			SourceFile:   "show/ep01.mkv",
		}, true},
		{"movie selection with escaping path", Episode{
			Status:       EpisodeNeedsReview,
			ReviewKind:   ReviewMovieSelection,
			DownloadRoot: "/downloads",
			SourceFile:   "../escape.mkv",
		}, false},
		{"movie selection with bound file", Episode{
			Status:       EpisodeNeedsReview,
			ReviewKind:   ReviewMovieSelection,
			DownloadRoot: "/downloads",
			SourceFile:   "movie.mkv",
		}, true},
		{"unknown kind", Episode{Status: EpisodeNeedsReview, ReviewKind: "other"}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.ep.CanRetryOrganization(); got != tc.want {
				t.Fatalf("CanRetryOrganization() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEpisodeConfirmationSignature(t *testing.T) {
	root := t.TempDir()
	base := Episode{
		Model:          gorm.Model{ID: 7},
		SubscriptionID: 12,
		TorrentHash:    "0123456789abcdef0123456789abcdef01234567",
		DownloadRoot:   root,
		SourceFile:     "season1/ep01.mkv",
		FileSize:       1024,
		SourceModTime:  1700000000,
		Season:         1,
		Number:         1,
	}

	if sig := base.ConfirmationSignature("invalid"); sig != "" {
		t.Fatalf("expected empty signature for invalid kind, got %q", sig)
	}
	sig1 := base.ConfirmationSignature(ReviewEpisodeIdentity)
	if sig1 == "" {
		t.Fatal("expected non-empty signature")
	}
	sig2 := base.ConfirmationSignature(ReviewMovieSelection)
	if sig2 == "" || sig2 == sig1 {
		t.Fatalf("expected distinct signature for movie selection, got %q", sig2)
	}

	// Legacy empty TorrentHash requires ID > 0, episode_identity kind, and exact FinalPath match
	legacy := Episode{
		Model:          gorm.Model{ID: 9},
		SubscriptionID: 12,
		DownloadRoot:   root,
		SourceFile:     "season1/ep00.mkv",
		FileSize:       2048,
		SourceModTime:  1700000001,
		FinalPath:      filepath.Join(root, "season1/ep00.mkv"),
	}
	if sig := legacy.ConfirmationSignature(ReviewMovieSelection); sig != "" {
		t.Fatalf("expected empty signature for legacy movie selection, got %q", sig)
	}
	if sig := legacy.ConfirmationSignature(ReviewEpisodeIdentity); sig == "" {
		t.Fatal("expected non-empty signature for valid legacy episode identity")
	}
	legacy.FinalPath = filepath.Join(root, "other.mkv")
	if sig := legacy.ConfirmationSignature(ReviewEpisodeIdentity); sig != "" {
		t.Fatalf("expected empty signature when legacy final path mismatches, got %q", sig)
	}
}

func TestSubscriptionBGMSubjectID(t *testing.T) {
	cases := []struct {
		sub  Subscription
		want string
	}{
		{Subscription{MetadataProvider: "BGM.tv", MetadataID: " 12345 "}, "12345"},
		{Subscription{MetadataProvider: "bgm.tv", MetadataID: "678"}, "678"},
		{Subscription{MetadataProvider: "TMDB", MetadataID: "12345"}, ""},
		{Subscription{MetadataProvider: "", MetadataID: "12345"}, ""},
	}
	for _, tc := range cases {
		if got := tc.sub.BGMSubjectID(); got != tc.want {
			t.Fatalf("BGMSubjectID() = %q, want %q", got, tc.want)
		}
	}
}

func TestClearObsoleteTMDBID(t *testing.T) {
	t.Run("no-op when tmdb_id empty", func(t *testing.T) {
		ch := map[string]interface{}{"metadata_provider": "BGM.tv"}
		clearObsoleteTMDBID(Subscription{MetadataProvider: "TMDB", TMDBID: ""}, ch)
		if _, ok := ch["tmdb_id"]; ok {
			t.Fatal("did not expect tmdb_id change")
		}
	})

	t.Run("tmdb provider keeps valid lookup id", func(t *testing.T) {
		ch := map[string]interface{}{"metadata_id": "99"}
		clearObsoleteTMDBID(Subscription{MetadataProvider: "TMDB", MetadataID: "tv/99", TMDBID: "tv/99"}, ch)
		if _, ok := ch["tmdb_id"]; ok {
			t.Fatal("did not expect tmdb_id to be cleared for matching TMDB bare id")
		}
	})

	t.Run("tmdb provider clears conflicting metadata_id", func(t *testing.T) {
		ch := map[string]interface{}{"metadata_id": "tv/100"}
		clearObsoleteTMDBID(Subscription{MetadataProvider: "TMDB", MetadataID: "tv/99", TMDBID: "tv/99"}, ch)
		if val, ok := ch["tmdb_id"]; !ok || val != "" {
			t.Fatalf("expected tmdb_id to be cleared on conflicting TMDB id, got %v (present=%v)", val, ok)
		}
	})

	t.Run("tmdb provider clears when metadata_id explicitly blanked", func(t *testing.T) {
		ch := map[string]interface{}{"metadata_id": "   "}
		clearObsoleteTMDBID(Subscription{MetadataProvider: "TMDB", MetadataID: "tv/99", TMDBID: "tv/99"}, ch)
		if val, ok := ch["tmdb_id"]; !ok || val != "" {
			t.Fatalf("expected tmdb_id to be cleared, got %v (present=%v)", val, ok)
		}
	})

	t.Run("non-tmdb provider switches to another non-tmdb source preserves cross-ref", func(t *testing.T) {
		ch := map[string]interface{}{"metadata_provider": "BGM.tv", "metadata_id": "222"}
		clearObsoleteTMDBID(Subscription{MetadataProvider: "AniList", MetadataID: "111", TMDBID: "tv/55"}, ch)
		if _, ok := ch["tmdb_id"]; ok {
			t.Fatal("did not expect tmdb_id to be cleared when both are non-TMDB")
		}
	})

	t.Run("tmdb switched to empty provider clears tmdb_id", func(t *testing.T) {
		ch := map[string]interface{}{"metadata_provider": "", "metadata_id": ""}
		clearObsoleteTMDBID(Subscription{MetadataProvider: "TMDB", MetadataID: "tv/99", TMDBID: "tv/99"}, ch)
		if val, ok := ch["tmdb_id"]; !ok || val != "" {
			t.Fatalf("expected tmdb_id to be cleared, got %v (present=%v)", val, ok)
		}
	})
}
