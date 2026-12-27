package wash

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

var ErrMediaVerifyFailed = errors.New("新版媒体文件校验未通过")

// VerifyOptions 控制新版视频文件校验条件。
type VerifyOptions struct {
	ExpectedSize     int64
	MinFileSizeBytes int64
}

// VerifyMediaFile 在触发任何旧版替换或清理前，验证新版文件存在、非空、体积达标且具备可读的合法媒体容器头。
func VerifyMediaFile(path string, opts VerifyOptions) (os.FileInfo, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("%w: 文件路径为空", ErrMediaVerifyFailed)
	}
	if !core.IsVideoFile(path) {
		return nil, fmt.Errorf("%w: 非支持的视频扩展名: %s", ErrMediaVerifyFailed, filepath.Ext(path))
	}

	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("%w: 文件不存在或不可访问: %v", ErrMediaVerifyFailed, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: 目标不是常规文件 (%s)", ErrMediaVerifyFailed, info.Mode().Type())
	}

	minBytes := opts.MinFileSizeBytes
	if minBytes <= 0 {
		minBytes = DefaultMinFileSizeBytes
	}
	if info.Size() <= 0 {
		return nil, fmt.Errorf("%w: 文件体积为 0 字节", ErrMediaVerifyFailed)
	}
	if info.Size() < minBytes {
		return nil, fmt.Errorf("%w: 文件体积 %d 字节小于最低阈值 %d 字节", ErrMediaVerifyFailed, info.Size(), minBytes)
	}
	if opts.ExpectedSize > 0 && info.Size() != opts.ExpectedSize {
		return nil, fmt.Errorf("%w: 文件体积 %d 与期望大小 %d 不一致", ErrMediaVerifyFailed, info.Size(), opts.ExpectedSize)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%w: 无法打开文件读取: %v", ErrMediaVerifyFailed, err)
	}
	defer f.Close()

	headBuf := make([]byte, 4096)
	n, err := io.ReadFull(f, headBuf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("%w: 读取文件头部失败: %v", ErrMediaVerifyFailed, err)
	}
	head := headBuf[:n]
	if len(head) < 12 {
		return nil, fmt.Errorf("%w: 文件头部字节不足 (%d)", ErrMediaVerifyFailed, len(head))
	}
	if isAllZero(head) {
		return nil, fmt.Errorf("%w: 文件头部全为零字节，可能未写入完成", ErrMediaVerifyFailed)
	}
	if !hasValidVideoHeader(strings.ToLower(filepath.Ext(path)), head) {
		return nil, fmt.Errorf("%w: 文件头魔数与视频容器格式 %s 不匹配", ErrMediaVerifyFailed, filepath.Ext(path))
	}

	// 读取文件尾部以确认底层磁盘块可读（防截断/坏块）。
	if info.Size() > int64(len(head)) {
		tailLen := int64(4096)
		if info.Size() < tailLen {
			tailLen = info.Size()
		}
		tailBuf := make([]byte, tailLen)
		if _, err := f.ReadAt(tailBuf, info.Size()-tailLen); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: 读取文件尾部失败: %v", ErrMediaVerifyFailed, err)
		}
	}

	return info, nil
}

func isAllZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

func hasValidVideoHeader(ext string, head []byte) bool {
	switch ext {
	case ".mkv", ".webm":
		// EBML Magic: 0x1A 0x45 0xDF 0xA3
		return len(head) >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3
	case ".mp4", ".m4v", ".mov":
		// ISO Base Media File Format: box type at offset 4
		if len(head) < 8 {
			return false
		}
		box := string(head[4:8])
		return box == "ftyp" || box == "moov" || box == "mdat" || box == "wide" || box == "free"
	case ".avi":
		return len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("AVI "))
	case ".ts":
		return len(head) >= 1 && head[0] == 0x47
	case ".m2ts":
		return (len(head) >= 5 && head[4] == 0x47) || (len(head) >= 1 && head[0] == 0x47)
	case ".flv":
		return len(head) >= 3 && bytes.Equal(head[0:3], []byte("FLV"))
	case ".rmvb", ".rm":
		return len(head) >= 4 && bytes.Equal(head[0:4], []byte(".RMF"))
	case ".wmv", ".asf":
		return len(head) >= 4 && head[0] == 0x30 && head[1] == 0x26 && head[2] == 0xB2 && head[3] == 0x75
	default:
		// 其他受支持扩展名至少不能是纯 HTML/XML 错误页。
		trimmed := bytes.TrimSpace(head)
		if bytes.HasPrefix(bytes.ToLower(trimmed), []byte("<!doctype")) || bytes.HasPrefix(bytes.ToLower(trimmed), []byte("<html")) {
			return false
		}
		return true
	}
}
