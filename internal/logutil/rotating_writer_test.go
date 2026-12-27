package logutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestRotatingFileWriter_DefaultsAndValidation(t *testing.T) {
	if _, err := NewRotatingFileWriter("", 0, 0); err == nil {
		t.Fatal("expected error for empty log path")
	}

	path := filepath.Join(t.TempDir(), "sub", "ani-go.log")
	w, err := NewRotatingFileWriter(path, 0, 0)
	if err != nil {
		t.Fatalf("NewRotatingFileWriter failed: %v", err)
	}
	defer w.Close()

	if w.maxBytes != DefaultMaxSizeBytes {
		t.Fatalf("maxBytes = %d, want %d", w.maxBytes, DefaultMaxSizeBytes)
	}
	if w.maxBackups != DefaultMaxBackups {
		t.Fatalf("maxBackups = %d, want %d", w.maxBackups, DefaultMaxBackups)
	}
}

func TestRotatingFileWriter_ThresholdRotationAndBackupCleanup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ani-go.log")

	// 每次写入 40 字节，阈值 90 字节，最多保留 5 份备份（.1 ~ .5）
	w, err := NewRotatingFileWriter(path, 90, 5)
	if err != nil {
		t.Fatalf("NewRotatingFileWriter failed: %v", err)
	}
	defer w.Close()

	for i := 0; i < 20; i++ {
		line := fmt.Sprintf("line-%02d-%s\n", i, strings.Repeat("x", 31))
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatalf("Write %d failed: %v", i, err)
		}
	}

	// 主文件必须存在且包含最新行
	mainBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read main log failed: %v", err)
	}
	if !strings.Contains(string(mainBytes), "line-19-") {
		t.Fatalf("expected latest line in active log, got: %q", string(mainBytes))
	}
	if int64(len(mainBytes)) > 90 {
		t.Fatalf("active log size %d exceeded threshold 90", len(mainBytes))
	}

	// .1 ~ .5 必须存在
	for i := 1; i <= 5; i++ {
		backup := fmt.Sprintf("%s.%d", path, i)
		info, statErr := os.Stat(backup)
		if statErr != nil {
			t.Fatalf("expected backup %s to exist: %v", backup, statErr)
		}
		if info.Size() == 0 {
			t.Fatalf("backup %s should not be empty", backup)
		}
	}

	// .6 不得存在（已清理）
	if _, err := os.Stat(fmt.Sprintf("%s.6", path)); !os.IsNotExist(err) {
		t.Fatalf("expected backup .6 to be removed, stat err=%v", err)
	}
}

func TestRotatingFileWriter_ReopenTracksExistingSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ani-go.log")

	if err := os.WriteFile(path, []byte(strings.Repeat("a", 80)), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := NewRotatingFileWriter(path, 100, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// 80 + 30 > 100，应立即轮转
	if _, err := w.Write([]byte(strings.Repeat("b", 30))); err != nil {
		t.Fatal(err)
	}

	gotMain, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotMain) != strings.Repeat("b", 30) {
		t.Fatalf("main file = %q, want 30 b's", string(gotMain))
	}
	gotBak, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBak) != strings.Repeat("a", 80) {
		t.Fatalf("backup .1 = %q, want 80 a's", string(gotBak))
	}
}

func TestRotatingFileWriter_ConcurrentWritesRaceSafe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ani-go.log")

	w, err := NewRotatingFileWriter(path, 256, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	const workers = 12
	const perWorker = 30
	var wg sync.WaitGroup
	wg.Add(workers)
	for g := 0; g < workers; g++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				msg := fmt.Sprintf("worker=%02d seq=%02d payload=%s\n", id, i, strings.Repeat("z", 24))
				if _, err := w.Write([]byte(msg)); err != nil {
					t.Errorf("concurrent write failed: %v", err)
				}
			}
		}(g)
	}
	wg.Wait()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("active log missing after concurrent writes: %v", err)
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("expected rotated backup .1 after concurrent writes: %v", err)
	}
	if _, err := os.Stat(path + ".6"); !os.IsNotExist(err) {
		t.Fatalf("backup .6 should not exist after concurrent writes")
	}
}
