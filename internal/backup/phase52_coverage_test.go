package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openPhase52BackupDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestPhase52_ScheduleAndReloadEdgeCases(t *testing.T) {
	origDB := database.DB
	t.Cleanup(func() { database.DB = origDB })

	db := openPhase52BackupDB(t)
	database.DB = db

	// 1. scheduleSettings default dailyBackup when cron empty & keepCount <= 0
	dir := t.TempDir()
	m := NewBackupManager(&config.Config{
		Scheduler: config.SchedulerConfig{BackupPath: dir, BackupCron: "", BackupKeepCount: 0},
	})
	spec, keep, err := m.scheduleSettings()
	if err != nil || spec != dailyBackup || keep != 7 {
		t.Fatalf("unexpected default schedule: spec=%q keep=%d err=%v", spec, keep, err)
	}

	// 2. Start + ReloadSchedule with identical spec (early return) + Stop
	if err := m.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer m.Stop()
	// Start again is idempotent
	if err := m.Start(); err != nil {
		t.Fatalf("second Start failed: %v", err)
	}
	if err := m.ReloadSchedule(); err != nil {
		t.Fatalf("ReloadSchedule unchanged failed: %v", err)
	}

	// 3. Start fails when backupDir is a regular file (protectExistingBackups error)
	notDir := filepath.Join(t.TempDir(), "file-not-dir")
	if err := os.WriteFile(notDir, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	mBadDir := NewBackupManager(&config.Config{
		Scheduler: config.SchedulerConfig{BackupPath: notDir},
	})
	if err := mBadDir.Start(); err == nil {
		mBadDir.Stop()
		t.Fatal("expected Start error when backupDir is a regular file")
	}

	// 4. scheduleSettings / Start / ReloadSchedule error when settings table missing
	brokenDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	database.DB = brokenDB
	mBroken := NewBackupManager(&config.Config{
		Scheduler: config.SchedulerConfig{BackupPath: t.TempDir()},
	})
	if _, _, err := mBroken.scheduleSettings(); err == nil {
		t.Fatal("expected scheduleSettings error on missing settings table")
	}
	if err := mBroken.Start(); err == nil {
		mBroken.Stop()
		t.Fatal("expected Start error on missing settings table")
	}
	if err := mBroken.ReloadSchedule(); err == nil {
		t.Fatal("expected ReloadSchedule error on missing settings table")
	}
}

func TestPhase52_IntegrityAndExportErrorBranches(t *testing.T) {
	// 1. integrity.go: digest error branches with malformed episodes JSON
	badToken := rawArchive{
		archiveBody: archiveBody[json.RawMessage, json.RawMessage, json.RawMessage]{
			Timestamp:     "2026-12-29T00:00:00Z",
			Version:       "v0.5.0",
			Settings:      json.RawMessage(`{}`),
			Subscriptions: json.RawMessage(`[]`),
			Episodes:      json.RawMessage(`[invalid`),
		},
	}
	if _, err := badToken.digest(); err == nil {
		t.Fatal("expected digest error on malformed episodes element")
	}
	badSettings := rawArchive{
		archiveBody: archiveBody[json.RawMessage, json.RawMessage, json.RawMessage]{
			Timestamp:     "2026-12-29T00:00:00Z",
			Version:       "v0.5.0",
			Settings:      json.RawMessage(`{broken`),
			Subscriptions: json.RawMessage(`[]`),
			Episodes:      json.RawMessage(`[{"id":1}]`),
		},
	}
	if _, err := badSettings.digest(); err == nil {
		t.Fatal("expected digest error on invalid settings raw JSON")
	}

	// 2. export.go: snapshotWriter.value marshal error
	var buf bytes.Buffer
	sw := &snapshotWriter{file: bufio.NewWriter(&buf), digest: sha256.New()}
	if err := sw.value(make(chan int), "  "); err == nil {
		t.Fatal("expected json.Marshal error for chan value")
	}

	// 3. export.go: writeSnapshot error paths
	m := NewBackupManager(&config.Config{Scheduler: config.SchedulerConfig{BackupPath: t.TempDir()}})

	// 3a. Missing settings table -> tx.Find(&rows) error
	emptyDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.writeSnapshot(emptyDB, &buf, false, time.Now()); err == nil {
		t.Fatal("expected writeSnapshot error when settings table missing")
	}

	// 3b. Corrupted plugin_status JSON -> decodePluginStatus error
	db := openPhase52BackupDB(t)
	if err := db.Create(&database.Setting{Key: pluginStatusKey, Value: "{bad-json"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := m.writeSnapshot(db, &buf, false, time.Now()); err == nil {
		t.Fatal("expected writeSnapshot error on corrupted plugin_status")
	}

	// 3c. Corrupted custom_plugins JSON -> filterBackupPanelCredentials error
	db2 := openPhase52BackupDB(t)
	if err := db2.Create(&database.Setting{Key: customPluginsKey, Value: "{bad-json"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := m.writeSnapshot(db2, &buf, false, time.Now()); err == nil {
		t.Fatal("expected writeSnapshot error on corrupted custom_plugins")
	}

	// 3d. Cancelled context during writeSnapshotRows
	db3 := openPhase52BackupDB(t)
	if err := db3.Create(&database.Subscription{TitleCN: "Test Anime", RSSURL: "https://example.com/rss"}).Error; err != nil {
		t.Fatal(err)
	}
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.writeSnapshot(db3.WithContext(cancelCtx), &buf, true, time.Now()); err == nil {
		t.Fatal("expected writeSnapshot error on cancelled context")
	}
}
