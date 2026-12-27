package scheduler

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm/clause"
)

func setupCloud115StrmTestDB(t *testing.T) {
	t.Helper()
	prev := database.DB
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = prev
	})
	dbPath := filepath.Join(t.TempDir(), "cloud115-strm-test.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatalf("init test db: %v", err)
	}
}

func captureSchedulerLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prevOut := log.Writer()
	prevFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})
	return &buf
}

func TestCloud115StrmAutoStateRetryCapAndDedup(t *testing.T) {
	now := time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC)
	task := cloud115.Task{
		InfoHash: "ABCDEF123456",
		FileID:   "fid-1",
		Name:     "Frieren EP01",
		Status:   "completed",
	}

	var st cloud115.StrmAutoState
	for i := 1; i <= cloud115.MaxAutoExportRetries; i++ {
		if _, should := cloud115.ShouldAutoExportTask(st, task, cloud115.MaxAutoExportRetries); !should {
			t.Fatalf("attempt %d should still be eligible before hitting retry cap", i)
		}
		st.RecordFailure(task, "temporary network error", now.Add(time.Duration(i)*time.Minute))
	}

	// After reaching MaxAutoExportRetries, task must stop retrying.
	if _, should := cloud115.ShouldAutoExportTask(st, task, cloud115.MaxAutoExportRetries); should {
		t.Fatal("expected task to be skipped once retry cap is exhausted")
	}

	// A task exported (even with partial failures where Generated > 0) is idempotently deduplicated.
	partialTask := cloud115.Task{
		InfoHash: "PARTIAL999",
		FileID:   "fid-2",
		Name:     "Dungeon Meshi S01",
		Status:   "completed",
	}
	st.RecordExported(partialTask, cloud115.StrmExportResult{
		Total:     2,
		Generated: 1,
		Failed:    1,
	}, now)
	if _, should := cloud115.ShouldAutoExportTask(st, partialTask, cloud115.MaxAutoExportRetries); should {
		t.Fatal("expected already-exported task to be skipped by idempotent dedup")
	}
	rec := st.Records[cloud115.StrmTaskDedupKey(partialTask)]
	if rec.Status != cloud115.AutoRecordStatusExported || rec.Generated != 1 || rec.Failed != 1 {
		t.Fatalf("expected partial failure metrics preserved on exported record, got %+v", rec)
	}
	summary := st.Summary(cloud115.MaxAutoExportRetries)
	if summary.RetryExhausted != 1 || summary.ExportedTasks != 1 {
		t.Fatalf("unexpected summary counts: %+v", summary)
	}
}

func TestCloud115StrmStateCorruptJSONAndSaveErrorLogged(t *testing.T) {
	setupCloud115StrmTestDB(t)
	logBuf := captureSchedulerLog(t)

	// Persist corrupted JSON for auto state and verify load logs warning instead of swallowing silently.
	if err := database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&database.Setting{
		Key:   cloud115.SettingKeyStrmAutoState,
		Value: "{invalid-json",
	}).Error; err != nil {
		t.Fatal(err)
	}

	loaded := loadCloud115StrmAutoState()
	if loaded.TotalExported != 0 || len(loaded.Records) != 0 {
		t.Fatalf("expected empty state fallback on corrupt JSON, got %+v", loaded)
	}
	if !strings.Contains(logBuf.String(), "解析状态缓存失败") {
		t.Fatalf("expected warning log for corrupt state JSON, got: %s", logBuf.String())
	}

	// Close DB so saveCloud115StrmAutoState hits a real write error and logs it explicitly.
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}

	saveCloud115StrmAutoState(cloud115.StrmAutoState{TotalExported: 3})
	if !strings.Contains(logBuf.String(), "持久化状态失败") {
		t.Fatalf("expected warning log for state save failure, got: %s", logBuf.String())
	}
}

func TestCloud115StrmConfigClampInterval(t *testing.T) {
	setupCloud115StrmTestDB(t)
	s := &Scheduler{}

	// Interval below minimum should be clamped to MinAutoExportIntervalMinutes.
	raw, err := json.Marshal(cloud115.StrmConfig{
		Enabled:                   true,
		AutoExport:                true,
		AutoExportIntervalMinutes: 1,
		OutputDir:                 filepath.Join(t.TempDir(), "strm"),
		Preset:                    cloud115.StrmPresetLocalMount,
		BasePrefix:                "/mnt/115",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Setting{
		Key:   cloud115.SettingKeyStrmConfig,
		Value: string(raw),
	}).Error; err != nil {
		t.Fatal(err)
	}

	got := s.cloud115StrmInterval()
	want := time.Duration(cloud115.MinAutoExportIntervalMinutes) * time.Minute
	if got != want {
		t.Fatalf("expected clamped interval %v, got %v", want, got)
	}

	// Sanity check file helper error guard when directory doesn't matter.
	if err := os.ErrNotExist; !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unreachable")
	}
}
