package cloud115

import (
	"testing"
	"time"
)

func TestStrmConfigAutoExportValidation(t *testing.T) {
	def := DefaultStrmConfig()
	if def.AutoExport {
		t.Fatal("default AutoExport must be false")
	}
	if def.AutoExportIntervalMinutes != DefaultAutoExportIntervalMinutes {
		t.Fatalf("got interval %d, want %d", def.AutoExportIntervalMinutes, DefaultAutoExportIntervalMinutes)
	}

	// Reject AutoExport when Enabled is false
	if _, err := NormalizeAndValidateStrmConfig(StrmConfig{
		Enabled:                   false,
		Preset:                    StrmPresetLocalMount,
		BasePrefix:                "/mnt/115",
		AutoExport:                true,
		AutoExportIntervalMinutes: 10,
	}); err == nil {
		t.Fatal("expected error when AutoExport=true and Enabled=false")
	}

	// Clamp interval < 5 to 5
	norm, err := NormalizeAndValidateStrmConfig(StrmConfig{
		Enabled:                   true,
		Preset:                    StrmPresetLocalMount,
		BasePrefix:                "/mnt/115",
		AutoExport:                true,
		AutoExportIntervalMinutes: 2,
		RefreshMediaLibrary:       true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if norm.AutoExportIntervalMinutes != MinAutoExportIntervalMinutes {
		t.Fatalf("expected clamped interval %d, got %d", MinAutoExportIntervalMinutes, norm.AutoExportIntervalMinutes)
	}
	if !norm.RefreshMediaLibrary {
		t.Fatal("expected RefreshMediaLibrary to be preserved")
	}
}

func TestStrmAutoStateDedupAndRetryCap(t *testing.T) {
	now := time.Now().UTC()
	var st StrmAutoState

	task := Task{InfoHash: "ABCDEF", FileID: "dir-1", Name: "Test Show", Status: "completed"}
	pending := Task{InfoHash: "111111", FileID: "dir-2", Name: "Pending", Status: "downloading"}
	noFID := Task{InfoHash: "222222", FileID: "", Name: "NoFID", Status: "completed"}

	if _, ok := ShouldAutoExportTask(st, pending, 3); ok {
		t.Fatal("pending task must not be auto-exported")
	}
	if _, ok := ShouldAutoExportTask(st, noFID, 3); ok {
		t.Fatal("task without file_id must not be auto-exported")
	}
	key, ok := ShouldAutoExportTask(st, task, 3)
	if !ok || key != "abcdef" {
		t.Fatalf("expected key abcdef and ok=true, got %q %v", key, ok)
	}

	// Fail up to retry cap
	st.RecordFailure(task, "err1", now)
	if _, ok := ShouldAutoExportTask(st, task, 3); !ok {
		t.Fatal("expected retry #2 to be allowed")
	}
	st.RecordFailure(task, "err2", now)
	st.RecordFailure(task, "err3", now)
	if _, ok := ShouldAutoExportTask(st, task, 3); ok {
		t.Fatal("expected retry cap to stop further attempts")
	}
	sum := st.Summary(3)
	if sum.FailedTasks != 1 || sum.RetryExhausted != 1 {
		t.Fatalf("unexpected failure summary: %+v", sum)
	}

	// Once marked exported, subsequent checks skip idempotently
	st.RecordExported(task, StrmExportResult{Total: 2, Generated: 2}, now)
	if _, ok := ShouldAutoExportTask(st, task, 3); ok {
		t.Fatal("exported task must be skipped idempotently")
	}
	emptyTask := Task{InfoHash: "333333", FileID: "dir-3", Name: "Empty", Status: "completed"}
	st.RecordExported(emptyTask, StrmExportResult{Total: 0}, now)
	if _, ok := ShouldAutoExportTask(st, emptyTask, 3); ok {
		t.Fatal("empty task must be skipped idempotently")
	}
	sum = st.Summary(3)
	if sum.ExportedTasks != 1 || sum.TotalExported != 1 || sum.FailedTasks != 0 {
		t.Fatalf("unexpected exported summary: %+v", sum)
	}
}
