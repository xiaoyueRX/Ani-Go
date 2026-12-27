package seedcleanup

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

var (
	// ErrMediaLibraryPathRejected 表示目标种子路径落入受保护的媒体库目录，路径校验层硬拒绝删除
	ErrMediaLibraryPathRejected = errors.New("目标路径位于受保护的媒体库目录，硬拒绝删除")
	// ErrOutsideDownloadRoot 表示目标种子路径不在允许的下载根目录白名单内
	ErrOutsideDownloadRoot = errors.New("目标路径不在允许的下载目录范围内")
	// ErrUnsafeDeletePath 表示目标删除路径为空或指向根目录等高危路径
	ErrUnsafeDeletePath = errors.New("目标删除路径无效或指向危险根目录")
)

const (
	ReasonPathGuardMediaLibrary   = "path_guard_media_library"
	ReasonPathGuardOutsideRoot    = "path_guard_outside_download_root"
	ReasonPathGuardEmptyPath      = "path_guard_empty_path"
	ReasonPathGuardRootDirectory  = "path_guard_root_directory"
	ReasonPathGuardFinalPathMatch = "path_guard_final_path_overlap"
)

// PathGuard 实现清旧种路径防线：硬拒绝任何位于 /TV 等媒体库硬链目录的删除目标
type PathGuard struct {
	MediaRoots    []string
	DownloadRoots []string
}

// BuildPathGuard 汇总内置 /TV 防线、系统媒体库目录、订阅自定义目录与用户额外保护路径
func BuildPathGuard(db *gorm.DB, cfg Config, extraMediaRoots ...string) PathGuard {
	mediaSet := make(map[string]struct{})
	addMedia := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		for _, v := range expandPathVariants(p) {
			if v != "" && !isFilesystemRoot(v) {
				mediaSet[v] = struct{}{}
			}
		}
	}

	// 内置强保护：/TV 媒体库根目录（即使尚未在设置页显式配置也硬拒绝）
	addMedia("/TV")
	addMedia("/tv")

	// 系统整理器媒体库目录（来自环境变量或设置表）
	for _, key := range []string{"TV_BASE_PATH", "MOVIE_BASE_PATH", "OVA_BASE_PATH"} {
		addMedia(readSetting(db, key))
	}

	// 用户额外声明的受保护媒体库目录
	for _, p := range cfg.MediaRoots {
		addMedia(p)
	}
	for _, p := range extraMediaRoots {
		addMedia(p)
	}

	// 收集所有订阅的 CustomPath
	if db != nil && db.Migrator().HasTable(&database.Subscription{}) {
		var customPaths []string
		db.Model(&database.Subscription{}).Where("custom_path <> ''").Pluck("custom_path", &customPaths)
		for _, cp := range customPaths {
			addMedia(cp)
		}
	}

	mediaRoots := make([]string, 0, len(mediaSet))
	for p := range mediaSet {
		mediaRoots = append(mediaRoots, p)
	}

	dlSet := make(map[string]struct{})
	for _, p := range cfg.DownloadRoots {
		for _, v := range expandPathVariants(p) {
			if v != "" && !isFilesystemRoot(v) {
				dlSet[v] = struct{}{}
			}
		}
	}
	dlRoots := make([]string, 0, len(dlSet))
	for p := range dlSet {
		dlRoots = append(dlRoots, p)
	}

	return PathGuard{
		MediaRoots:    mediaRoots,
		DownloadRoots: dlRoots,
	}
}

// ValidateTorrentForDelete 严格校验待删种子的 SavePath / ContentPath 与关联剧集 FinalPath
// 任何指向 /TV 或其他媒体库目录、或其祖先目录、或符号链接穿透到媒体库的目标均硬拒绝。
func (g PathGuard) ValidateTorrentForDelete(task core.DownloadTask, episodes []database.Episode, deleteFiles bool) (string, error) {
	savePath := strings.TrimSpace(task.SavePath)
	contentPath := strings.TrimSpace(task.ContentPath)

	targets := make([]string, 0, 2)
	if savePath != "" {
		targets = append(targets, savePath)
	}
	if contentPath != "" {
		targets = append(targets, contentPath)
	}

	if deleteFiles && len(targets) == 0 {
		return ReasonPathGuardEmptyPath, fmt.Errorf("%w: 启用 deleteFiles=true 时种子缺少 SavePath/ContentPath", ErrUnsafeDeletePath)
	}

	// 汇总当前任务关联剧集的媒体库落盘路径（FinalPath 及其父目录）
	episodeFinalPaths := make([]string, 0, len(episodes))
	for _, ep := range episodes {
		if fp := strings.TrimSpace(ep.FinalPath); fp != "" {
			episodeFinalPaths = append(episodeFinalPaths, fp)
		}
	}

	for _, rawTarget := range targets {
		variants := expandPathVariants(rawTarget)
		for _, v := range variants {
			if isFilesystemRoot(v) {
				return ReasonPathGuardRootDirectory, fmt.Errorf("%w: 禁止以根目录 %q 作为删除目标", ErrUnsafeDeletePath, rawTarget)
			}

			// 1. 严禁与任何媒体库根目录重合、落入其内或包含它（含 /TV 大小写兼容防线）
			for _, mediaRoot := range g.MediaRoots {
				if pathsOverlap(v, mediaRoot) || isCanonicalTVPath(v) {
					return ReasonPathGuardMediaLibrary, fmt.Errorf("%w: 路径 %q 与受保护媒体库 %q 冲突", ErrMediaLibraryPathRejected, rawTarget, mediaRoot)
				}
			}
			if isCanonicalTVPath(v) {
				return ReasonPathGuardMediaLibrary, fmt.Errorf("%w: 路径 %q 位于受保护 /TV 媒体库目录下", ErrMediaLibraryPathRejected, rawTarget)
			}

			// 2. 严禁删除路径与任何剧集 FinalPath 重合或包含 FinalPath
			for _, fp := range episodeFinalPaths {
				for _, fpVar := range expandPathVariants(fp) {
					if fpVar == "" || isFilesystemRoot(fpVar) {
						continue
					}
					if sameNormalizedPath(v, fpVar) || isSubPathOrSame(fpVar, v) {
						return ReasonPathGuardFinalPathMatch, fmt.Errorf("%w: 路径 %q 覆盖或命中媒体库文件 %q", ErrMediaLibraryPathRejected, rawTarget, fp)
					}
					fpDir := normalizePath(filepath.Dir(fpVar))
					if fpDir != "" && !isFilesystemRoot(fpDir) && sameNormalizedPath(v, fpDir) {
						return ReasonPathGuardFinalPathMatch, fmt.Errorf("%w: 路径 %q 与媒体库剧集目录 %q 相同", ErrMediaLibraryPathRejected, rawTarget, fpDir)
					}
				}
			}
		}

		// 3. 若配置了下载根目录白名单，所有删除目标必须严格位于允许的下载根目录下
		if len(g.DownloadRoots) > 0 {
			allowed := false
			for _, v := range variants {
				for _, dlRoot := range g.DownloadRoots {
					if isSubPathOrSame(v, dlRoot) {
						allowed = true
						break
					}
				}
				if allowed {
					break
				}
			}
			if !allowed {
				return ReasonPathGuardOutsideRoot, fmt.Errorf("%w: 路径 %q 不在允许的下载根目录内", ErrOutsideDownloadRoot, rawTarget)
			}
		}
	}

	return "", nil
}

func normalizePath(p string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\\", "/")
	clean := filepath.ToSlash(filepath.Clean(s))
	return clean
}

// expandPathVariants 返回路径的归一化形式及符号链接解析后的真实路径，防止软链绕过防线
func expandPathVariants(raw string) []string {
	norm := normalizePath(raw)
	if norm == "" {
		return nil
	}
	out := []string{norm}
	if abs, err := filepath.Abs(raw); err == nil {
		absNorm := normalizePath(abs)
		if absNorm != "" && absNorm != norm {
			out = append(out, absNorm)
		}
		if resolved := resolveSymlinksBestEffort(abs); resolved != "" {
			resNorm := normalizePath(resolved)
			if resNorm != "" && !containsString(out, resNorm) {
				out = append(out, resNorm)
			}
		}
	}
	if resolved := resolveSymlinksBestEffort(raw); resolved != "" {
		resNorm := normalizePath(resolved)
		if resNorm != "" && !containsString(out, resNorm) {
			out = append(out, resNorm)
		}
	}
	return out
}

// resolveSymlinksBestEffort 即使目标叶节点尚不存在，也会沿最长已存在祖先目录解析软链
func resolveSymlinksBestEffort(path string) string {
	clean := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	cur := clean
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Join(parts...)
		}
	}
	return ""
}

func isFilesystemRoot(norm string) bool {
	if norm == "" || norm == "." || norm == "/" {
		return true
	}
	// Windows 盘符根路径如 C:/ 或 C:
	if len(norm) == 2 && norm[1] == ':' {
		return true
	}
	if len(norm) == 3 && norm[1] == ':' && norm[2] == '/' {
		return true
	}
	return false
}

func sameNormalizedPath(a, b string) bool {
	return strings.TrimRight(a, "/") == strings.TrimRight(b, "/")
}

// isSubPathOrSame 判断 child 是否等于 parent 或严格位于 parent 子目录之下
func isSubPathOrSame(child, parent string) bool {
	c := strings.TrimRight(normalizePath(child), "/")
	p := strings.TrimRight(normalizePath(parent), "/")
	if c == "" || p == "" {
		return false
	}
	if c == p {
		return true
	}
	return strings.HasPrefix(c, p+"/")
}

// pathsOverlap 双向重叠检测：目标在媒体库内 OR 媒体库在目标内（禁止删除媒体库父目录）
func pathsOverlap(target, mediaRoot string) bool {
	return isSubPathOrSame(target, mediaRoot) || isSubPathOrSame(mediaRoot, target)
}

// isCanonicalTVPath 检查路径是否直接指向 /TV（不区分大小写）或其子目录
func isCanonicalTVPath(norm string) bool {
	lower := strings.ToLower(strings.TrimRight(normalizePath(norm), "/"))
	return lower == "/tv" || strings.HasPrefix(lower, "/tv/")
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
