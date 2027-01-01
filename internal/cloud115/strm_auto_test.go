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

func TestStrmAutoStateFileIDAliasDedup(t *testing.T) {
	now := time.Now().UTC()
	var st StrmAutoState

	// 1. 仅 file_id 手动导出 -> 后台 List 带 info_hash + 同 file_id 不应重复导出
	manualOnlyFID := Task{InfoHash: "", FileID: "fid-901", Name: "Manual Show", Status: "completed"}
	st.RecordExported(manualOnlyFID, StrmExportResult{Total: 1, Generated: 1}, now)
	if _, ok := st.Records["fid:fid-901"]; !ok {
		t.Fatalf("expected manual export recorded under fid:fid-901, got %+v", st.Records)
	}
	listedWithHash := Task{InfoHash: "ABC901", FileID: "fid-901", Name: "Manual Show", Status: "completed"}
	if key, ok := ShouldAutoExportTask(st, listedWithHash, 3); ok {
		t.Fatalf("expected background poll to skip task already exported via file_id alias, got key=%q ok=%v", key, ok)
	}

	// 2. 仅 file_id 记录失败 -> 后续带 info_hash 重试时应继承 Retries 并迁移键，Summary 不重复计数
	failOnlyFID := Task{InfoHash: "", FileID: "fid-902", Name: "Retry Show", Status: "completed"}
	st.RecordFailure(failOnlyFID, "first error", now)
	retryWithHash := Task{InfoHash: "ABC902", FileID: "fid-902", Name: "Retry Show", Status: "completed"}
	st.RecordFailure(retryWithHash, "second error", now)
	if _, exists := st.Records["fid:fid-902"]; exists {
		t.Fatalf("expected legacy fid:fid-902 alias removed after migrating to info_hash key, got %+v", st.Records)
	}
	rec, exists := st.Records["abc902"]
	if !exists || rec.Retries != 2 {
		t.Fatalf("expected migrated record abc902 with Retries=2, got exists=%v rec=%+v", exists, rec)
	}
	st.RecordExported(retryWithHash, StrmExportResult{Total: 1, Generated: 1}, now)
	sum := st.Summary(3)
	if sum.ExportedTasks != 2 || sum.FailedTasks != 0 || sum.TotalExported != 2 {
		t.Fatalf("unexpected summary after alias migration: %+v", sum)
	}

	// 3. 反向：已有 info_hash 记录 -> 仅传 file_id 查询也应幂等跳过
	onlyFIDAgain := Task{InfoHash: "", FileID: "fid-902", Name: "Retry Show", Status: "completed"}
	if _, ok := ShouldAutoExportTask(st, onlyFIDAgain, 3); ok {
		t.Fatal("expected only-file_id check to match existing info_hash record and skip")
	}
}
