package downloader

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type plainDownloaderStub struct {
	tasks []core.DownloadTask
}

func (p *plainDownloaderStub) Name() string                                          { return "plain-dl" }
func (p *plainDownloaderStub) Add(context.Context, core.TorrentItem, string) error   { return nil }
func (p *plainDownloaderStub) List(context.Context) ([]core.DownloadTask, error)     { return p.tasks, nil }
func (p *plainDownloaderStub) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (p *plainDownloaderStub) Delete(context.Context, string, bool) error { return nil }
func (p *plainDownloaderStub) Pause(context.Context, string) error        { return nil }
func (p *plainDownloaderStub) Resume(context.Context, string) error       { return nil }
func (p *plainDownloaderStub) IsAvailable(context.Context) bool           { return true }

func TestInspectQBHealth_DiskThresholdsAndStatsMatrix(t *testing.T) {
	openHealthTestDB(t)
	tmpDir := t.TempDir()

	// DISK_MIN_FREE_GB=0 disables disk warnings
	t.Setenv("DISK_MIN_FREE_GB", "0")
	fd := &fakeHealthDownloader{
		category: "ani-go",
		snap: core.QBTransferSnapshot{
			ConnectionStatus: "connected",
			DHTNodes:         DefaultMinDHTNodes,
		},
		tasks: []core.DownloadTask{
			{Hash: strings.Repeat("1", 40), Status: "allocating"},
			{Hash: strings.Repeat("2", 40), Status: "queuedDL"},
			{Hash: strings.Repeat("3", 40), Status: "checkingDL"},
			{Hash: strings.Repeat("4", 40), Status: "moving"},
			{Hash: strings.Repeat("5", 40), Status: "stalledUP"},
			{Hash: strings.Repeat("6", 40), Status: "forcedUP"},
			{Hash: strings.Repeat("7", 40), Status: "pausedDL"},
			{Hash: strings.Repeat("8", 40), Status: "stoppedUP"},
			{Hash: strings.Repeat("9", 40), Status: "customActive", SpeedDown: 128},
			{Hash: strings.Repeat("a", 40), Status: "customIdle"},
		},
	}
	rep := InspectQBHealth(context.Background(), fd, tmpDir)
	if rep.Disk.Warning || rep.Disk.Level != "ok" {
		t.Fatalf("DISK_MIN_FREE_GB=0 expected ok/no warning, got %+v", rep.Disk)
	}
	if rep.Stats.Total != 10 || rep.Stats.Downloading != 2 || rep.Stats.Checking != 2 ||
		rep.Stats.Seeding != 2 || rep.Stats.StalledUpload != 1 || rep.Stats.Paused != 2 || rep.Stats.Active != 2 {
		t.Fatalf("unexpected stats matrix: %+v", rep.Stats)
	}

	// Threshold band checks: critical (<5), warning (5..10), ok (>=10)
	t.Setenv("DISK_MIN_FREE_GB", "5")
	cases := []struct {
		name      string
		freeGB    int64
		wantLevel string
		wantWarn  bool
	}{
		{"critical", 4, "critical", true},
		{"warning_exact_low", 5, "warning", true},
		{"warning_mid", 9, "warning", true},
		{"ok_exact_double", 10, "ok", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			free := tc.freeGB * bytesPerGB
			st := evaluateDiskHealth("", nil, &free)
			if st.Source != "qbittorrent" || st.Level != tc.wantLevel || st.Warning != tc.wantWarn {
				t.Fatalf("%s expected qbittorrent/%s/%v, got %+v", tc.name, tc.wantLevel, tc.wantWarn, st)
			}
		})
	}

	// Negative qbFreeBytes ignored
	neg := int64(-42)
	if st := evaluateDiskHealth("", nil, &neg); st.Source != "none" || st.Level != "unknown" {
		t.Fatalf("negative qbFreeBytes expected none/unknown, got %+v", st)
	}

	// Non-QBHealthInspector downloader reports unsupported status and sums task speeds
	plain := &plainDownloaderStub{
		tasks: []core.DownloadTask{{Hash: strings.Repeat("b", 40), Status: "downloading", SpeedDown: 500, SpeedUp: 300}},
	}
	plainRep := InspectQBHealth(context.Background(), plain, "")
	if !plainRep.Connected || plainRep.ConnectionStatus != "unsupported" || plainRep.DownloadSpeed != 500 || plainRep.UploadSpeed != 300 {
		t.Fatalf("unexpected plain downloader health report: %+v", plainRep)
	}
}

func TestScanAndCleanupOrphanTorrents_EdgeCases(t *testing.T) {
	db := openHealthTestDB(t)
	oldTime := time.Now().Add(-3 * time.Hour).UTC()
	recentTime := time.Now().Add(-2 * time.Minute).UTC()

	// Nil downloader / nil db
	if _, err := ScanOrphanTorrents(context.Background(), nil, db, core.OrphanScanOptions{}); !errors.Is(err, ErrDownloaderUnavailable) {
		t.Fatalf("expected ErrDownloaderUnavailable, got %v", err)
	}
	if _, err := ScanOrphanTorrents(context.Background(), &plainDownloaderStub{}, nil, core.OrphanScanOptions{}); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}

	hManual := strings.Repeat("1", 40)
	hRecent := strings.Repeat("2", 40)
	if err := db.Create(&database.Episode{
		SubscriptionID: 1,
		Number:         1,
		Status:         "downloading",
		ManualStatus:   "locked",
		TorrentHash:    hManual,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.Episode{
		SubscriptionID: 1,
		Number:         2,
		Status:         "downloading",
		TorrentHash:    "url:https://example.com/feed.torrent",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.DownloadRecord{
		TorrentHash: "url:https://example.com/dl.torrent",
		AddedAt:     oldTime,
	}).Error; err != nil {
		t.Fatal(err)
	}

	fd := &fakeHealthDownloader{
		category: "ani-go",
		snap:     core.QBTransferSnapshot{ConnectionStatus: "connected", DHTNodes: 50},
		tasks: []core.DownloadTask{
			{Hash: hManual, Name: "manual-miss", Status: "missingFiles", Category: "ani-go", AddedAt: &oldTime},
			{Hash: hRecent, Name: "recent-orphan", Status: "stoppedDL", Category: "ani-go", Progress: 0.1, AddedAt: &recentTime},
		},
	}

	// manual_status episode is protected
	scan, err := ScanOrphanTorrents(context.Background(), fd, db, core.OrphanScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range scan.Orphans {
		if o.Hash == hManual && (!o.Protected || !strings.Contains(strings.Join(o.ProtectedReasons, ","), "manual_episode_status")) {
			t.Fatalf("expected manual_episode_status protection, got %+v", o)
		}
	}

	// GraceMinutes=0 falls back safely to DefaultOrphanGraceMinutes; negative or invalid ProtectProgress rejected
	zero := 0
	neg := -1
	badZero := 0.0
	badOver := 1.2
	badNaN := math.NaN()
	badInf := math.Inf(1)
	dryRes, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		GraceMinutes: &zero,
		Hashes:       []string{hRecent},
	})
	if err != nil || len(dryRes.Skipped) != 1 || dryRes.Skipped[0].Reason != "recently_added" {
		t.Fatalf("GraceMinutes=0 should fall back to default grace period and skip hRecent, got err=%v res=%+v", err, dryRes)
	}
	for _, req := range []core.OrphanCleanupRequest{
		{GraceMinutes: &neg},
		{ProtectProgress: &badZero},
		{ProtectProgress: &badOver},
		{ProtectProgress: &badNaN},
		{ProtectProgress: &badInf},
	} {
		if _, err := CleanupOrphanTorrents(context.Background(), fd, db, req); !errors.Is(err, ErrInvalidCleanupRequest) {
			t.Fatalf("req=%+v expected ErrInvalidCleanupRequest, got %v", req, err)
		}
	}

	// Non-QBHealthInspector downloader still works for orphan cleanup
	plain := &plainDownloaderStub{
		tasks: []core.DownloadTask{{Hash: hRecent, Name: "recent-orphan", Status: "stoppedDL", Progress: 0.1, AddedAt: &recentTime}},
	}
	plainScan, err := ScanOrphanTorrents(context.Background(), plain, db, core.OrphanScanOptions{})
	if err != nil || plainScan.ConnectionStatus != "unsupported" {
		t.Fatalf("plain downloader scan expected unsupported, got err=%v status=%s", err, plainScan.ConnectionStatus)
	}
}

func TestValidateTorrentHash_ExtendedBoundaries(t *testing.T) {
	sha1 := strings.Repeat("aB", 20)
	if got, err := ValidateTorrentHash("  " + sha1 + "\n"); err != nil || got != strings.ToLower(sha1) {
		t.Fatalf("expected valid normalized SHA-1, got %q err=%v", got, err)
	}
	sha256 := strings.Repeat("Cd", 32)
	if got, err := ValidateTorrentHash(sha256); err != nil || got != strings.ToLower(sha256) {
		t.Fatalf("expected valid normalized SHA-256, got %q err=%v", got, err)
	}
	for _, bad := range []string{
		"",
		strings.Repeat("a", 39),
		strings.Repeat("a", 41),
		strings.Repeat("a", 63),
		strings.Repeat("a", 65),
		strings.Repeat("g", 40),
	} {
		if _, err := ValidateTorrentHash(bad); !errors.Is(err, ErrInvalidCleanupRequest) {
			t.Fatalf("hash %q expected ErrInvalidCleanupRequest, got %v", bad, err)
		}
	}
}
