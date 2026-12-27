package seedcleanup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase18_PathGuard_BoundariesAndSymlinkEscape(t *testing.T) {
	tmp := t.TempDir()
	dlRoot := filepath.Join(tmp, "downloads")
	siblingEvil := filepath.Join(tmp, "downloads_evil")
	mediaRoot := filepath.Join(tmp, "media")
	for _, d := range []string{dlRoot, siblingEvil, mediaRoot} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}

	// 在 downloads 内创建一个指向受保护 mediaRoot 的符号链接
	symlinkToMedia := filepath.Join(dlRoot, "escape_link")
	if err := os.Symlink(mediaRoot, symlinkToMedia); err != nil {
		t.Fatalf("create symlink failed: %v", err)
	}

	db := newCleanupTestDB(t)
	db.Save(&database.Setting{Key: "TV_BASE_PATH", Value: mediaRoot})
	cfg := Config{
		DownloadRoots: []string{dlRoot},
	}
	guard := BuildPathGuard(db, cfg)

	ep := []database.Episode{{
		FinalPath: filepath.Join(mediaRoot, "Frieren", "S01E01.mkv"),
	}}

	cases := []struct {
		name        string
		task        core.DownloadTask
		deleteFiles bool
		wantCode    string
		wantErr     error
	}{
		{
			name:        "empty path rejected when deleteFiles=true",
			task:        core.DownloadTask{Hash: "h1"},
			deleteFiles: true,
			wantCode:    ReasonPathGuardEmptyPath,
			wantErr:     ErrUnsafeDeletePath,
		},
		{
			name:        "empty path allowed when deleteFiles=false",
			task:        core.DownloadTask{Hash: "h2"},
			deleteFiles: false,
			wantCode:    "",
			wantErr:     nil,
		},
		{
			name:        "filesystem root rejected",
			task:        core.DownloadTask{Hash: "h3", SavePath: "/"},
			deleteFiles: true,
			wantCode:    ReasonPathGuardRootDirectory,
			wantErr:     ErrUnsafeDeletePath,
		},
		{
			name:        "builtin /TV path rejected",
			task:        core.DownloadTask{Hash: "h4", SavePath: "/TV/Show/S01E01.mkv"},
			deleteFiles: true,
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "ancestor dir containing media root rejected",
			task:        core.DownloadTask{Hash: "h5", SavePath: tmp},
			deleteFiles: true,
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "symlink pointing into media root rejected",
			task:        core.DownloadTask{Hash: "h6", SavePath: symlinkToMedia, ContentPath: filepath.Join(symlinkToMedia, "Frieren", "S01E01.mkv")},
			deleteFiles: true,
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "symlink ancestor with non-existent leaf rejected",
			task:        core.DownloadTask{Hash: "h7", SavePath: filepath.Join(symlinkToMedia, "future_dir", "ep02.mkv")},
			deleteFiles: true,
			wantCode:    ReasonPathGuardMediaLibrary,
			wantErr:     ErrMediaLibraryPathRejected,
		},
		{
			name:        "sibling prefix outside download root rejected",
			task:        core.DownloadTask{Hash: "h8", SavePath: filepath.Join(siblingEvil, "ep01.mkv")},
			deleteFiles: true,
			wantCode:    ReasonPathGuardOutsideRoot,
			wantErr:     ErrOutsideDownloadRoot,
		},
		{
			name:        "safe path inside download root allowed",
			task:        core.DownloadTask{Hash: "h9", SavePath: dlRoot, ContentPath: filepath.Join(dlRoot, "safe_ep01.mkv")},
			deleteFiles: true,
			wantCode:    "",
			wantErr:     nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, err := guard.ValidateTorrentForDelete(tc.task, ep, tc.deleteFiles)
			if code != tc.wantCode {
				t.Fatalf("code = %q, want %q (err=%v)", code, tc.wantCode, err)
			}
			if tc.wantErr == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want errors.Is(%v)", err, tc.wantErr)
			}
		})
	}
}

func TestPhase18_Engine_MaxBatchAndThresholdBoundaries(t *testing.T) {
	db := newCleanupTestDB(t)
	tmp := t.TempDir()
	dlDir := filepath.Join(tmp, "downloads")
	mediaDir := filepath.Join(tmp, "media")
	oldTime := time.Now().UTC().Add(-30 * 24 * time.Hour)
	db.Save(&database.Setting{Key: "TV_BASE_PATH", Value: mediaDir})

	// 创建 3 个可清理剧集（其中第 2 个通过 liveWatched 判定已看）+ 1 个未整理剧集
	records := []database.Episode{
		{SubscriptionID: 10, Season: 1, Number: 1, Status: "organized", TorrentHash: "H_OK_1", FinalPath: filepath.Join(mediaDir, "S1", "E01.mkv"), OrganizedAt: &oldTime, Watched: true},
		{SubscriptionID: 10, Season: 1, Number: 2, Status: "organized", TorrentHash: "H_OK_2", FinalPath: filepath.Join(mediaDir, "S1", "E02.mkv"), OrganizedAt: &oldTime, Watched: false},
		{SubscriptionID: 10, Season: 1, Number: 3, Status: "organized", TorrentHash: "H_OK_3", FinalPath: filepath.Join(mediaDir, "S1", "E03.mkv"), OrganizedAt: &oldTime, Watched: true},
		{SubscriptionID: 10, Season: 1, Number: 4, Status: "downloaded", TorrentHash: "H_UNORG", FinalPath: "", Watched: true},
	}
	for i := range records {
		if err := db.Create(&records[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	dl := &stubQBDownloader{
		tasks: []core.DownloadTask{
			{Hash: "H_OK_1", Name: "Ep01", Progress: 1, Status: "uploading", SavePath: dlDir, ContentPath: filepath.Join(dlDir, "1.mkv"), Size: 100, Ratio: 1.5, SeedingTime: 10 * 86400},
			{Hash: "H_OK_2", Name: "Ep02", Progress: 1, Status: "uploading", SavePath: dlDir, ContentPath: filepath.Join(dlDir, "2.mkv"), Size: 200, Ratio: 1.5, SeedingTime: 10 * 86400},
			{Hash: "H_OK_3", Name: "Ep03", Progress: 1, Status: "uploading", SavePath: dlDir, ContentPath: filepath.Join(dlDir, "3.mkv"), Size: 300, Ratio: 1.5, SeedingTime: 10 * 86400},
			{Hash: "H_UNORG", Name: "Ep04", Progress: 1, Status: "uploading", SavePath: dlDir, Size: 400, Ratio: 2.0, SeedingTime: 10 * 86400},
			{Hash: "H_INCOMPLETE", Name: "Ep05", Progress: 0.5, Status: "downloading", SavePath: dlDir},
			{Hash: "H_UNMANAGED", Name: "Ep06", Progress: 1, Status: "uploading", SavePath: dlDir},
		},
	}

	mode := string(ModeWatchedAndSeeded)
	minSeed := 7.0
	maxBatch := 2
	dryFalse := false
	delFiles := true

	report, err := Run(context.Background(), db, dl, RunOptions{
		DryRun: &dryFalse,
		ConfigOverride: &ConfigUpdate{
			Mode:          &mode,
			MinSeedDays:   &minSeed,
			MaxBatch:      &maxBatch,
			DeleteFiles:   &delFiles,
			DownloadRoots: []string{dlDir},
		},
		WatchedProvider: func(ctx context.Context) (map[WatchedEpisodeKey]bool, error) {
			return map[WatchedEpisodeKey]bool{
				{SubscriptionID: 10, Season: 1, Episode: 2}: true,
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if report.DeletedCount != 2 || len(dl.deleted) != 2 {
		t.Fatalf("expected MaxBatch=2 deletions, got deleted=%d (%v)", report.DeletedCount, dl.deleted)
	}
	if report.ReclaimedBytes != 300 {
		t.Fatalf("ReclaimedBytes = %d, want 300", report.ReclaimedBytes)
	}
	if report.SkipReasons["batch_limit_reached"] != 1 {
		t.Fatalf("expected 1 batch_limit_reached skip, got %+v", report.SkipReasons)
	}
	if report.SkipReasons["not_organized"] != 1 || report.SkipReasons["incomplete"] != 1 || report.SkipReasons["unmanaged"] != 1 {
		t.Fatalf("unexpected skip reasons: %+v", report.SkipReasons)
	}

	// 验证 nil DB / nil downloader 防御边界
	if _, err := Run(context.Background(), nil, dl, RunOptions{}); err == nil {
		t.Fatal("expected error for nil db")
	}
	if _, err := Run(context.Background(), db, nil, RunOptions{}); err == nil {
		t.Fatal("expected error for nil downloader")
	}
}
