package logutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	// DefaultMaxSizeBytes 单日志文件默认上限：20 MB
	DefaultMaxSizeBytes int64 = 20 * 1024 * 1024
	// DefaultMaxBackups 默认保留历史备份份数（.1 ~ .5）
	DefaultMaxBackups = 5
)

// rotatingFileWriter 线程安全、零外部依赖的滚动日志文件写入器。
// 主文件路径始终保持不变（如 ./data/ani-go.log），轮转时将历史日志依次顺延为 .1 ~ .N。
type rotatingFileWriter struct {
	mu         sync.Mutex
	path       string
	maxBytes   int64
	maxBackups int
	file       *os.File
	size       int64
}

// RotatingFileWriter 导出类型别名，便于调用方与测试持有引用。
type RotatingFileWriter = rotatingFileWriter

// NewRotatingFileWriter 创建并打开指定路径的滚动日志写入器。
// maxBytes <= 0 时回退为 20MB；maxBackups <= 0 时回退为 5 份。
func NewRotatingFileWriter(path string, maxBytes int64, maxBackups int) (*RotatingFileWriter, error) {
	if path == "" {
		return nil, errors.New("log path is empty")
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxSizeBytes
	}
	if maxBackups <= 0 {
		maxBackups = DefaultMaxBackups
	}
	w := &rotatingFileWriter{
		path:       path,
		maxBytes:   maxBytes,
		maxBackups: maxBackups,
	}
	if err := w.openExistingOrNewLocked(); err != nil {
		return nil, err
	}
	return w, nil
}

// Write 实现 io.Writer，超限时先轮转再写入当前主文件。
func (w *rotatingFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		if err := w.openExistingOrNewLocked(); err != nil {
			return 0, err
		}
	}

	if w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}

	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// Close 实现 io.Closer，安全关闭底层文件句柄。
func (w *rotatingFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *rotatingFileWriter) openExistingOrNewLocked() error {
	if err := os.MkdirAll(filepath.Dir(w.path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	var curSize int64
	if info, statErr := f.Stat(); statErr == nil {
		curSize = info.Size()
	}
	w.file = f
	w.size = curSize
	return nil
}

func (w *rotatingFileWriter) rotateLocked() error {
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			return err
		}
		w.file = nil
	}

	oldest := fmt.Sprintf("%s.%d", w.path, w.maxBackups)
	if err := os.Remove(oldest); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	for i := w.maxBackups - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", w.path, i)
		dst := fmt.Sprintf("%s.%d", w.path, i+1)
		if err := os.Rename(src, dst); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	if err := os.Rename(w.path, fmt.Sprintf("%s.1", w.path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	w.file = f
	w.size = 0
	return nil
}
