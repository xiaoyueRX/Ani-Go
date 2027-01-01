package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase97B_HandleDownloadBackupSecurityHeaders(t *testing.T) {
	setupPhase86ADB(t)
	mgr := backup.NewBackupManager(&config.Config{Scheduler: config.SchedulerConfig{BackupPath: t.TempDir()}})
	if err := mgr.CreateBackup(context.Background(), false); err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	list, err := mgr.ListBackups()
	if err != nil || len(list) == 0 {
		t.Fatalf("ListBackups: %v len=%d", err, len(list))
	}

	srv := &Server{backupManager: mgr}
	req := httptest.NewRequest(http.MethodGet, "/api/backup/download/"+list[0].Name, nil)
	req.SetPathValue("name", list[0].Name)
	rec := httptest.NewRecorder()
	srv.handleDownloadBackup(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestPhase97B_HandleRestoreBackupHotReloadsRuntimeInstances(t *testing.T) {
	setupPhase86ADB(t)
	// Seed settings that will be captured in the backup
	for k, v := range map[string]string{
		"DOWNLOADER_TYPE":      "transmission",
		"TR_HOST":              "http://tr-backup.example:9091",
		"MIKAN_DOMAIN":         "mikan-backup.example",
		"BGMTV_DOMAIN":         "api-backup.bgm.example",
		"BGMTV_MIRROR_DOMAINS": "mirror-backup.bgm.example",
		"BGMTV_USER_TOKEN":     "bgm-token-from-backup",
	} {
		if err := database.DB.Save(&database.Setting{Key: k, Value: v}).Error; err != nil {
			t.Fatalf("seed setting %s: %v", k, err)
		}
	}

	mgr := backup.NewBackupManager(&config.Config{Scheduler: config.SchedulerConfig{BackupPath: t.TempDir()}})
	if err := mgr.CreateBackup(context.Background(), false); err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	list, err := mgr.ListBackups()
	if err != nil || len(list) == 0 {
		t.Fatalf("ListBackups: %v len=%d", err, len(list))
	}

	// Mutate DB settings away from the backup
	for k, v := range map[string]string{
		"DOWNLOADER_TYPE":  "qbittorrent",
		"MIKAN_DOMAIN":     "mikan-live.example",
		"BGMTV_DOMAIN":     "api-live.bgm.example",
		"BGMTV_USER_TOKEN": "bgm-token-live",
	} {
		if err := database.DB.Save(&database.Setting{Key: k, Value: v}).Error; err != nil {
			t.Fatalf("mutate setting %s: %v", k, err)
		}
	}

	dyn := downloader.NewDynamicDownloader(downloader.NewQBittorrent("http://127.0.0.1:8080", "u", "p", "ani-go"))
	mikan := source.NewMikanSource("mikan-live.example", "", nil)
	bgm := metadata.NewBGMTVProvider("bgm-token-live", []string{"api-live.bgm.example"})

	srv := &Server{
		backupManager: mgr,
		downloader:    dyn,
		mikanSrc:      mikan,
		md:            bgm,
	}

	body, _ := json.Marshal(map[string]string{"name": list[0].Name})
	req := httptest.NewRequest(http.MethodPost, "/api/backup/restore", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	srv.handleRestoreBackup(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status = %d, body=%s", rec.Code, rec.Body.String())
	}

	if got := dyn.GetCurrent().Name(); got != "Transmission" {
		t.Fatalf("expected downloader swapped to Transmission, got %q", got)
	}
	if got := mikan.GetDomain(); got != "mikan-backup.example" {
		t.Fatalf("expected mikan domain reloaded to mikan-backup.example, got %q", got)
	}
	mirrors := bgm.MirrorDomains()
	foundBackupMirror := false
	for _, m := range mirrors {
		if strings.Contains(m, "api-backup.bgm.example") {
			foundBackupMirror = true
		}
	}
	if !foundBackupMirror {
		t.Fatalf("expected bgm mirrors to include api-backup.bgm.example, got %v", mirrors)
	}
}

func TestPhase97B_HandleEventStreamDelegatesCORSToMiddleware(t *testing.T) {
	setupPhase86ADB(t)
	if err := auth.InitSecret(); err != nil {
		t.Fatalf("InitSecret: %v", err)
	}
	user := database.User{Username: "sse-user", PasswordHash: "x", TokenVersion: 1}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	tok, err := auth.GenerateToken(user.Username, user.TokenVersion)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // disconnect immediately after headers & initial frame

	srv := NewTestServerForPhase97B()
	req := httptest.NewRequest(http.MethodGet, "/api/events/stream?token="+tok, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	srv.handleEventStream(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected handleEventStream not to set Access-Control-Allow-Origin directly, got %q", got)
	}
}

func NewTestServerForPhase97B() *Server {
	return &Server{eventBus: newTrackingEventBus()}
}

func TestPhase97B_CacheStatsUsesEndToEndParserMisses(t *testing.T) {
	setupPhase86ADB(t)
	parser.ResetCacheStats()
	t.Cleanup(parser.ResetCacheStats)

	// Persist a record in DB so L1 misses but DB hits.
	if err := parser.SaveCachedTitleResult("[ANi] Hit L2 - 01.mp4", "Hit L2", 1, 1, "ANi", "1080p", 0.95, "regex"); err != nil {
		t.Fatalf("SaveCachedTitleResult: %v", err)
	}
	parser.InvalidateTitleParseCache()
	_, _ = parser.LookupTitleParseCache("[ANi] Hit L2 - 01.mp4") // L1 miss (+1 misses)
	_, ok := parser.GetCachedTitleResultAfterL1Miss("[ANi] Hit L2 - 01.mp4")
	if !ok {
		t.Fatal("expected L2 DB cache hit")
	}

	// Simulate an additional L2 miss on a brand-new title
	_, _ = parser.LookupTitleParseCache("[ANi] Miss Both - 02.mp4") // L1 miss (+1 misses)
	_, _ = parser.GetCachedTitleResultAfterL1Miss("[ANi] Miss Both - 02.mp4")

	srv := &Server{}
	resp := srv.buildCacheStatsResponse()
	pStats := parser.GetCacheStats()
	if resp.Parser.Misses != pStats.Misses {
		t.Fatalf("expected resp.Parser.Misses=%d to equal pStats.Misses=%d", resp.Parser.Misses, pStats.Misses)
	}
	if resp.Parser.L1Misses == 0 || resp.Parser.DBHits == 0 {
		t.Fatalf("expected non-zero L1Misses and DBHits, got %+v", resp.Parser)
	}
}
