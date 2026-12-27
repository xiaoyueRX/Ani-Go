package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func normalizeRelPath(raw string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if clean == "" || strings.HasPrefix(clean, "/") || strings.ContainsRune(clean, 0) {
		return ""
	}
	clean = path.Clean(clean)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return ""
	}
	return clean
}

// ensureNoSymlinkEscape 检查 root 到目标相对路径的每一级已存在路径组件，防止通过软链接逃逸到 root 之外。
func ensureNoSymlinkEscape(root, normRel string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("解析根目录失败: %w", err)
	}
	evalRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// 根目录尚未创建，其下不可能存在软链接
			return nil
		}
		return fmt.Errorf("校验根目录软链接失败: %w", err)
	}

	parts := strings.Split(normRel, "/")
	cur := absRoot
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, lstatErr := os.Lstat(cur)
		if lstatErr != nil {
			if errors.Is(lstatErr, os.ErrNotExist) {
				// 后续组件尚未创建，无需继续校验
				return nil
			}
			return fmt.Errorf("检查路径安全失败 (%s): %w", normRel, lstatErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, evalErr := filepath.EvalSymlinks(cur)
			if evalErr != nil {
				return fmt.Errorf("路径包含无效或悬空软链接，已拒绝: %q", normRel)
			}
			rel, relErr := filepath.Rel(evalRoot, resolved)
			if relErr != nil || !filepath.IsLocal(rel) {
				return fmt.Errorf("路径软链接越界逃逸，已拒绝: %q", normRel)
			}
		}
	}
	return nil
}

func safeStagePath(stageRoot, relPath string) (string, error) {
	norm := normalizeRelPath(relPath)
	if norm == "" {
		return "", fmt.Errorf("非法相对路径: %q", relPath)
	}
	nativeRel := filepath.FromSlash(norm)
	if !filepath.IsLocal(nativeRel) {
		return "", fmt.Errorf("路径越界被拒绝: %q", relPath)
	}
	full := filepath.Join(stageRoot, nativeRel)
	relCheck, err := filepath.Rel(stageRoot, full)
	if err != nil || !filepath.IsLocal(relCheck) {
		return "", fmt.Errorf("目标路径超出暂存目录: %q", relPath)
	}
	if err := ensureNoSymlinkEscape(stageRoot, norm); err != nil {
		return "", err
	}
	return full, nil
}

// resolveRemoteRelativePath 结合 remote_dir 与 remoteSavePath 计算暴露目录内的相对路径。
func resolveRemoteRelativePath(remoteDir, remoteSavePath, relPath string) string {
	normRel := normalizeRelPath(relPath)
	cleanBase := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(remoteDir), "\\", "/"), "/")
	cleanSave := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(remoteSavePath), "\\", "/"), "/")
	if cleanBase != "" && cleanSave != "" && cleanSave != cleanBase {
		prefix := cleanBase + "/"
		if strings.HasPrefix(cleanSave, prefix) {
			sub := normalizeRelPath(strings.TrimPrefix(cleanSave, prefix))
			if sub != "" {
				return path.Join(sub, normRel)
			}
		}
	}
	return normRel
}

func buildEscapedRemoteURL(baseURL, remoteRelPath string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil {
		return "", err
	}
	segments := strings.Split(normalizeRelPath(remoteRelPath), "/")
	escaped := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	basePath := strings.TrimRight(parsed.EscapedPath(), "/")
	fullEscaped := basePath
	if len(escaped) > 0 {
		fullEscaped = basePath + "/" + strings.Join(escaped, "/")
	}
	if !strings.HasPrefix(fullEscaped, "/") {
		fullEscaped = "/" + fullEscaped
	}
	u := *parsed
	u.RawPath = fullEscaped
	decoded, err := url.PathUnescape(fullEscaped)
	if err == nil {
		u.Path = decoded
	} else {
		u.Path = fullEscaped
	}
	return u.String(), nil
}

func posixShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func removeTempFileWithLog(tempPath, label string) {
	if err := os.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("⚠️ [RemoteRelay] 清理%s失败 (%s): %v", label, tempPath, err)
	}
}

func writeStreamAtomically(ctx context.Context, src io.Reader, destPath string, limitKBps int, onChunk func(int64)) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return 0, fmt.Errorf("创建本地暂存目录失败: %w", err)
	}
	partPath := destPath + ".anigo-relay.part"
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return 0, fmt.Errorf("创建暂存文件失败: %w", err)
	}
	reader := newRateLimitedReader(ctx, src, limitKBps, onChunk)
	buf := make([]byte, 64*1024)
	written, copyErr := io.CopyBuffer(f, reader, buf)
	var syncErr error
	if copyErr == nil {
		syncErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr != nil {
		removeTempFileWithLog(partPath, "暂存 .part 文件")
		return written, copyErr
	}
	if syncErr != nil {
		removeTempFileWithLog(partPath, "暂存 .part 文件")
		return written, fmt.Errorf("暂存文件刷盘失败: %w", syncErr)
	}
	if closeErr != nil {
		removeTempFileWithLog(partPath, "暂存 .part 文件")
		return written, closeErr
	}
	if err := os.Rename(partPath, destPath); err != nil {
		removeTempFileWithLog(partPath, "暂存 .part 文件")
		return written, fmt.Errorf("暂存文件落盘重命名失败: %w", err)
	}
	return written, nil
}
