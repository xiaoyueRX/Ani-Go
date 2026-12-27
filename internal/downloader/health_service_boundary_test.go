package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type nonInspectorDownloader struct {
	tasks   []core.DownloadTask
	listErr error
}

func (n *nonInspectorDownloader) Name() string                                        { return "aria2" }
func (n *nonInspectorDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }
func (n *nonInspectorDownloader) List(context.Context) ([]core.DownloadTask, error) {
	return n.tasks, n.listErr
}
func (n *nonInspectorDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (n *nonInspectorDownloader) Delete(context.Context, string, bool) error { return nil }
func (n *nonInspectorDownloader) Pause(context.Context, string) error        { return nil }
func (n *nonInspectorDownloader) Resume(context.Context, string) error       { return nil }
func (n *nonInspectorDownloader) IsAvailable(context.Context) bool           { return n.listErr == nil }

func TestQBittorrentHealthMockServerBoundaries(t *testing.T) {
	openHealthTestDB(t)
	t.Setenv("DISK_MIN_FREE_GB", "5")

	// 1. Session 403 recovery + firewalled + maindata 500 graceful degradation + full stats breakdown
	var verCalls atomic.Int32
	var transferCalls atomic.Int32
	var loginCalls atomic.Int32
	mockQB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			loginCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "sid-mock-1"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			if verCalls.Add(1) == 1 {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("v5.2.0-mock"))
		case "/api/v2/transfer/info":
			if transferCalls.Add(1) == 1 {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"connection_status":"firewalled","dht_nodes":15,"dl_info_speed":1024,"up_info_speed":512}`))
		case "/api/v2/sync/maindata":
			// Malformed/500 maindata must degrade gracefully without failing snapshot
			http.Error(w, "boom", http.StatusInternalServerError)
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"hash": strings.Repeat("1", 40), "name": "err-t", "category": "ani-go", "state": "error", "dlspeed": 0, "upspeed": 0},
				{"hash": strings.Repeat("2", 40), "name": "miss-t", "category": "ani-go", "state": "missingFiles", "dlspeed": 0, "upspeed": 0},
				{"hash": strings.Repeat("3", 40), "name": "stall-dl", "category": "ani-go", "state": "stalledDL", "dlspeed": 0, "upspeed": 0},
				{"hash": strings.Repeat("4", 40), "name": "stall-up", "category": "ani-go", "state": "stalledUP", "dlspeed": 0, "upspeed": 0},
				{"hash": strings.Repeat("5", 40), "name": "chk", "category": "ani-go", "state": "checkingDL", "dlspeed": 0, "upspeed": 0},
				{"hash": strings.Repeat("6", 40), "name": "mov", "category": "ani-go", "state": "moving", "dlspeed": 0, "upspeed": 0},
				{"hash": strings.Repeat("7", 40), "name": "custom", "category": "ani-go", "state": "unknownCustom", "dlspeed": 256, "upspeed": 0},
				{"hash": strings.Repeat("8", 40), "name": "GTA6.Xbox", "category": "", "state": "missingFiles", "dlspeed": 0, "upspeed": 0},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mockQB.Close)

	qb := NewQBittorrent(mockQB.URL, "admin", "pw", "ani-go")
	dyn := NewDynamicDownloader(qb)
	report := InspectQBHealth(context.Background(), dyn, "")

	if !report.Connected || report.Version != "v5.2.0-mock" || report.ConnectionStatus != "firewalled" {
		t.Fatalf("unexpected health report: %+v", report)
	}
	if loginCalls.Load() < 2 {
		t.Fatalf("expected re-login after 403, loginCalls=%d", loginCalls.Load())
	}
	if report.Stats.Total != 7 || report.Stats.Error != 2 || report.Stats.MissingFiles != 1 ||
		report.Stats.Stalled != 1 || report.Stats.StalledUpload != 1 ||
		report.Stats.Checking != 2 || report.Stats.Active != 1 {
		t.Fatalf("unexpected torrent stats: %+v", report.Stats)
	}
	joinedWarnings := strings.Join(report.Warnings, " | ")
	for _, want := range []string{"firewalled", "missingFiles", "客户端错误", "下载停滞"} {
		if !strings.Contains(joinedWarnings, want) {
			t.Fatalf("expected warning containing %q, got %q", want, joinedWarnings)
		}
	}

	// 2. Extended torrent state stats matrix + DISK_MIN_FREE_GB=0 disables warnings
	t.Run("stats_matrix_and_disabled_disk", func(t *testing.T) {
		t.Setenv("DISK_MIN_FREE_GB", "0")
		fd := &fakeHealthDownloader{
			category: "ani-go",
			snap: core.QBTransferSnapshot{
				ConnectionStatus: "connected",
				DHTNodes:         DefaultMinDHTNodes,
			},
			tasks: []core.DownloadTask{
				{Hash: strings.Repeat("1", 40), Status: "allocating", Category: "ani-go"},
				{Hash: strings.Repeat("2", 40), Status: "queuedDL", Category: "ani-go"},
				{Hash: strings.Repeat("3", 40), Status: "checkingDL", Category: "ani-go"},
				{Hash: strings.Repeat("4", 40), Status: "moving", Category: "ani-go"},
				{Hash: strings.Repeat("5", 40), Status: "stalledUP", Category: "ani-go"},
				{Hash: strings.Repeat("6", 40), Status: "forcedUP", Category: "ani-go"},
				{Hash: strings.Repeat("7", 40), Status: "pausedDL", Category: "ani-go"},
				{Hash: strings.Repeat("8", 40), Status: "stoppedUP", Category: "ani-go"},
				{Hash: strings.Repeat("9", 40), Status: "customActive", Category: "ani-go", SpeedDown: 128},
				{Hash: strings.Repeat("a", 40), Status: "customIdle", Category: "ani-go"},
			},
		}
		rep := InspectQBHealth(context.Background(), fd, t.TempDir())
		if rep.Disk.Warning || rep.Disk.Level != "ok" {
			t.Fatalf("DISK_MIN_FREE_GB=0 expected ok/no warning, got %+v", rep.Disk)
		}
		if rep.Stats.Total != 10 || rep.Stats.Downloading != 2 || rep.Stats.Checking != 2 ||
			rep.Stats.Seeding != 2 || rep.Stats.StalledUpload != 1 || rep.Stats.Paused != 2 || rep.Stats.Active != 2 {
			t.Fatalf("unexpected stats matrix: %+v", rep.Stats)
		}
	})

	// 3. transfer/info failure while torrents/info succeeds -> Connected=true, ConnectionStatus=unknown, speeds summed
	degradedQB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "sid-mock-2"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.2.1-mock"))
		case "/api/v2/transfer/info":
			http.Error(w, "transfer down", http.StatusInternalServerError)
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"hash": strings.Repeat("a", 40), "name": "dl1", "category": "ani-go", "state": "downloading", "dlspeed": 300, "upspeed": 50},
				{"hash": strings.Repeat("b", 40), "name": "dl2", "category": "ani-go", "state": "uploading", "dlspeed": 100, "upspeed": 250},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(degradedQB.Close)
	degReport := InspectQBHealth(context.Background(), NewQBittorrent(degradedQB.URL, "admin", "pw", "ani-go"), "")
	if !degReport.Connected || degReport.ConnectionStatus != "unknown" || degReport.DownloadSpeed != 400 || degReport.UploadSpeed != 300 {
		t.Fatalf("unexpected degraded report: %+v", degReport)
	}

	// 4. Disk warning thresholds via qbittorrent free_space_on_disk + negative free bytes ignored
	for _, tc := range []struct {
		name      string
		minGB     string
		freeBytes int64
		wantLevel string
		wantWarn  bool
	}{
		{"critical", "5", 4 * bytesPerGB, "critical", true},
		{"warning_exact_low", "5", 5 * bytesPerGB, "warning", true},
		{"warning_mid", "5", 8 * bytesPerGB, "warning", true},
		{"ok_exact_double", "5", 10 * bytesPerGB, "ok", false},
		{"ok", "5", 12 * bytesPerGB, "ok", false},
		{"disabled", "0", 1 * bytesPerGB, "ok", false},
	} {
		t.Run("disk_"+tc.name, func(t *testing.T) {
			t.Setenv("DISK_MIN_FREE_GB", tc.minGB)
			free := tc.freeBytes
			status := evaluateDiskHealth("", nil, &free)
			if status.Source != "qbittorrent" || status.Level != tc.wantLevel || status.Warning != tc.wantWarn {
				t.Fatalf("disk %s: got %+v want level=%s warn=%v", tc.name, status, tc.wantLevel, tc.wantWarn)
			}
		})
	}
	neg := int64(-42)
	if st := evaluateDiskHealth("", nil, &neg); st.Source != "none" || st.Level != "unknown" {
		t.Fatalf("negative qbFreeBytes expected none/unknown, got %+v", st)
	}

	// 5. Non-QBHealthInspector downloader -> ConnectionStatus=unsupported and sums both speeds
	origDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = origDB })
	ni := &nonInspectorDownloader{
		tasks: []core.DownloadTask{{Hash: strings.Repeat("f", 40), Status: "downloading", SpeedDown: 500, SpeedUp: 300}},
	}
	niReport := InspectQBHealth(context.Background(), ni, "")
	if !niReport.Connected || niReport.ConnectionStatus != "unsupported" || niReport.DownloadSpeed != 500 || niReport.UploadSpeed != 300 {
		t.Fatalf("unexpected non-inspector report: %+v", niReport)
	}
}

func TestOrphanScanAndCleanupBoundaries(t *testing.T) {
	db := openHealthTestDB(t)
	oldTime := time.Now().Add(-3 * time.Hour).UTC()
	recentTime := time.Now().Add(-5 * time.Minute).UTC()

	// 1. Nil downloader / nil db guards
	if _, err := ScanOrphanTorrents(context.Background(), nil, db, core.OrphanScanOptions{}); !errors.Is(err, ErrDownloaderUnavailable) {
		t.Fatalf("expected ErrDownloaderUnavailable, got %v", err)
	}
	if _, err := ScanOrphanTorrents(context.Background(), &nonInspectorDownloader{}, nil, core.OrphanScanOptions{}); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}

	// SHA-256 64-char hash + url: prefixed DB records ignored + manual_status protection
	sha256Hash := strings.Repeat("a1", 32)
	hManual := strings.Repeat("1", 40)
	hExactProtect := strings.Repeat("b", 40)
	hBelowProtect := strings.Repeat("c", 40)
	hTagManaged := strings.Repeat("d", 40)
	hSeeding := strings.Repeat("e", 40)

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
		TorrentHash:    "url:https://example.com/file.mp4",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.DownloadRecord{
		TorrentHash: "url:https://example.com/other.mp4",
		AddedAt:     oldTime,
	}).Error; err != nil {
		t.Fatal(err)
	}

	fd := &fakeHealthDownloader{
		category: "ani-go",
		snap:     core.QBTransferSnapshot{ConnectionStatus: "connected", DHTNodes: 80},
		tasks: []core.DownloadTask{
			{Hash: strings.ToUpper(sha256Hash), Name: "sha256-recent", Status: "stoppedDL", Category: "ani-go", Progress: 0.1, AddedAt: &recentTime},
			{Hash: hManual, Name: "manual-miss", Status: "missingFiles", Category: "ani-go", AddedAt: &oldTime},
			{Hash: hExactProtect, Name: "exact-threshold", Status: "stoppedDL", Category: "ani-go", Progress: 0.85, AddedAt: &oldTime},
			{Hash: hBelowProtect, Name: "below-threshold", Status: "stoppedDL", Category: "ani-go", Progress: 0.84, AddedAt: &oldTime},
			{Hash: hTagManaged, Name: "tag-managed", Status: "stoppedDL", Category: "other", Tags: []string{"anigo-id-42"}, Progress: 0.2, AddedAt: &oldTime},
			{Hash: hSeeding, Name: "seed-orphan", Status: "uploading", Category: "ani-go", Progress: 1.0, AddedAt: &oldTime},
		},
	}

	// 2. Fail-safe GraceMinutes <= 0: 0 and negative values fall back to DefaultOrphanGraceMinutes (20m)
	for _, gm := range []int{0, -10} {
		scan, err := ScanOrphanTorrents(context.Background(), fd, db, core.OrphanScanOptions{GraceMinutes: gm, ProtectProgress: 0.85})
		if err != nil {
			t.Fatal(err)
		}
		byHash := make(map[string]core.OrphanTorrent, len(scan.Orphans))
		for _, o := range scan.Orphans {
			byHash[o.Hash] = o
		}
		if !byHash[sha256Hash].Protected || !strings.Contains(strings.Join(byHash[sha256Hash].ProtectedReasons, ","), "recently_added") {
			t.Fatalf("GraceMinutes=%d must fail-safe and protect recent torrent: %+v", gm, byHash[sha256Hash])
		}
		if !byHash[hManual].Protected || !strings.Contains(strings.Join(byHash[hManual].ProtectedReasons, ","), "manual_episode_status") {
			t.Fatalf("expected manual_episode_status protection even for missingFiles: %+v", byHash[hManual])
		}
		if !byHash[hExactProtect].Protected || !strings.Contains(strings.Join(byHash[hExactProtect].ProtectedReasons, ","), "high_progress") {
			t.Fatalf("progress == protect_progress must be protected: %+v", byHash[hExactProtect])
		}
		if byHash[hBelowProtect].Protected {
			t.Fatalf("progress < protect_progress old managed orphan should be removable: %+v", byHash[hBelowProtect])
		}
		if !byHash[hTagManaged].Managed || byHash[hTagManaged].Protected {
			t.Fatalf("tag anigo-id-* should mark torrent managed & removable when old/low progress: %+v", byHash[hTagManaged])
		}
	}

	// CleanupOrphanTorrents: GraceMinutes=0 falls back to default 20m; negative or invalid ProtectProgress rejected
	zero := 0
	neg := -1
	badZero := 0.0
	badOver := 1.2
	badNaN := math.NaN()
	badInf := math.Inf(1)
	dryRes, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		GraceMinutes: &zero,
		Hashes:       []string{sha256Hash},
	})
	if err != nil || len(dryRes.Skipped) != 1 || dryRes.Skipped[0].Reason != "recently_added" {
		t.Fatalf("GraceMinutes=0 should fall back to default grace period and skip recent torrent, got err=%v res=%+v", err, dryRes)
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

	// 3. Duplicate hashes (case-insensitive) collapse cleanly; batch > MaxOrphanDeleteBatch rejected
	dryRunFalse := false
	tooMany := make([]string, MaxOrphanDeleteBatch+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("%040x", i+1)
	}
	if _, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		DryRun: &dryRunFalse,
		Hashes: tooMany,
	}); !errors.Is(err, ErrInvalidCleanupRequest) {
		t.Fatalf("expected ErrInvalidCleanupRequest for >%d hashes, got %v", MaxOrphanDeleteBatch, err)
	}

	// 4. allow_seeding=true deletes deduplicated low-progress seeding orphan
	fd.tasks[5].Progress = 0.5
	res, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		DryRun:       &dryRunFalse,
		Hashes:       []string{strings.ToUpper(hSeeding), hSeeding},
		AllowSeeding: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Deleted) != 1 || len(fd.deleted) != 1 || fd.deleted[0].hash != hSeeding {
		t.Fatalf("expected single deduplicated seeding delete, res=%+v deleted=%+v", res, fd.deleted)
	}

	// 5. Delete error with embedded credentials is sanitized in Failed item
	fd.delErr = errors.New("POST http://admin:supersecret@qb.local:8080/api/v2/torrents/delete?sid=leak123 failed")
	failRes, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		DryRun: &dryRunFalse,
		Hashes: []string{hBelowProtect},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(failRes.Failed) != 1 {
		t.Fatalf("expected 1 failed item, got %+v", failRes)
	}
	if strings.Contains(failRes.Failed[0].Error, "supersecret") || strings.Contains(failRes.Failed[0].Error, "leak123") {
		t.Fatalf("failed error leaked credentials: %q", failRes.Failed[0].Error)
	}

	// 6. Non-QBHealthInspector downloader still works for orphan scanning
	ni := &nonInspectorDownloader{
		tasks: []core.DownloadTask{{Hash: sha256Hash, Name: "sha256-recent", Status: "stoppedDL", Progress: 0.1, AddedAt: &recentTime}},
	}
	niScan, err := ScanOrphanTorrents(context.Background(), ni, db, core.OrphanScanOptions{})
	if err != nil || niScan.ConnectionStatus != "unsupported" {
		t.Fatalf("non-inspector scan expected unsupported, got err=%v status=%s", err, niScan.ConnectionStatus)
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
