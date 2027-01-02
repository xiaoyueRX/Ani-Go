package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

const (
	mediaAuditTokenTTL       = 15 * time.Minute
	mediaAuditMaxFilesWalked = 50000
	mediaAuditMaxOrphanList  = 500
)

var mediaVideoExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".wmv": true,
	".flv": true, ".webm": true, ".ts": true, ".m2ts": true, ".rmvb": true,
	".mpg": true, ".mpeg": true, ".strm": true,
}

// GovernanceExtraDeps 模块 H（MCP 专属治理工具）依赖注入。
type GovernanceExtraDeps struct {
	Downloader         core.Downloader
	DeleteMu           *sync.Mutex
	MediaRoots         []string
	MikanSource        *source.MikanSource
	ResolveBGMProvider func() *metadata.BGMTVProvider
	PluginManager      *plugin.Manager
	NotifyBus          *notify.Bus
	GetCacheStats      func() any
	Version            string
}

type mediaAuditPlanEntry struct {
	planHash  string
	paths     []string
	expiresAt time.Time
}

type mediaAuditTokenStore struct {
	mu      sync.Mutex
	entries map[string]mediaAuditPlanEntry
}

func newMediaAuditTokenStore() *mediaAuditTokenStore {
	return &mediaAuditTokenStore{entries: make(map[string]mediaAuditPlanEntry)}
}

func computeMediaPlanHash(paths []string) string {
	canon := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		c := filepath.Clean(strings.TrimSpace(p))
		if c == "" || c == "." || seen[c] {
			continue
		}
		seen[c] = true
		canon = append(canon, c)
	}
	sort.Strings(canon)
	sum := sha256.Sum256([]byte(strings.Join(canon, "\n")))
	return hex.EncodeToString(sum[:])
}

func (ts *mediaAuditTokenStore) issue(paths []string) (token, planHash string, expiresAt time.Time, err error) {
	raw := make([]byte, 16)
	if _, err = rand.Read(raw); err != nil {
		return "", "", time.Time{}, err
	}
	token = "mla-" + hex.EncodeToString(raw)
	planHash = computeMediaPlanHash(paths)
	now := time.Now()
	expiresAt = now.Add(mediaAuditTokenTTL)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for k, v := range ts.entries {
		if now.After(v.expiresAt) {
			delete(ts.entries, k)
		}
	}
	cp := slices.Clone(paths)
	sort.Strings(cp)
	ts.entries[token] = mediaAuditPlanEntry{
		planHash:  planHash,
		paths:     cp,
		expiresAt: expiresAt,
	}
	return token, planHash, expiresAt, nil
}

func (ts *mediaAuditTokenStore) lookup(got string) (mediaAuditPlanEntry, bool) {
	got = strings.TrimSpace(got)
	if got == "" {
		return mediaAuditPlanEntry{}, false
	}
	now := time.Now()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var matchedKey string
	var matchedEntry mediaAuditPlanEntry
	found := false
	for k, v := range ts.entries {
		if now.After(v.expiresAt) {
			delete(ts.entries, k)
			continue
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(k)) == 1 {
			matchedKey = k
			matchedEntry = v
			found = true
		}
	}
	if !found {
		return mediaAuditPlanEntry{}, false
	}
	_ = matchedKey
	return matchedEntry, true
}

func (ts *mediaAuditTokenStore) consume(got, expectedPlanHash string) error {
	got = strings.TrimSpace(got)
	if got == "" {
		return errors.New("安全拦截：实删媒体文件必须提供 media_library_audit 或预演签发的 confirm_token")
	}
	now := time.Now()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var matchedKey string
	var matchedEntry mediaAuditPlanEntry
	found := false
	for k, v := range ts.entries {
		if now.After(v.expiresAt) {
			delete(ts.entries, k)
			continue
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(k)) == 1 {
			matchedKey = k
			matchedEntry = v
			found = true
		}
	}
	if !found {
		return errors.New("安全拦截：confirm_token 无效、已过期或已被使用，请重新执行预演")
	}
	if subtle.ConstantTimeCompare([]byte(matchedEntry.planHash), []byte(expectedPlanHash)) != 1 {
		return errors.New("安全拦截：confirm_token 对应的计划哈希与当前目标路径集合不一致")
	}
	delete(ts.entries, matchedKey)
	return nil
}

func resolveManagedMediaRoots(extra []string) []string {
	seen := make(map[string]bool)
	roots := make([]string, 0)
	add := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return
		}
		resolved := abs
		if r, err := filepath.EvalSymlinks(abs); err == nil {
			resolved = r
		}
		resolved = filepath.Clean(resolved)
		if resolved == "/" || resolved == "." {
			return
		}
		if !seen[resolved] {
			seen[resolved] = true
			roots = append(roots, resolved)
		}
	}
	for _, r := range extra {
		add(r)
	}
	if database.DB != nil {
		for _, key := range []string{"TV_BASE_PATH", "MOVIE_BASE_PATH", "OVA_BASE_PATH"} {
			var s database.Setting
			if err := database.DB.Select("value").Where("key = ?", key).Limit(1).Find(&s).Error; err == nil && s.Value != "" {
				add(s.Value)
			}
		}
		scCfg := seedcleanup.LoadConfig(database.DB)
		for _, r := range scCfg.MediaRoots {
			add(r)
		}
	}
	sort.Strings(roots)
	return roots
}

func isStrictlyInsideRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func validateTargetUnderMediaRoots(raw string, roots []string) (resolved string, info os.FileInfo, err error) {
	if len(roots) == 0 {
		return "", nil, errors.New("未配置受管 MEDIA_ROOTS 白名单，拒绝执行")
	}
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", nil, errors.New("文件路径不能为空")
	}
	if !filepath.IsAbs(p) {
		return "", nil, fmt.Errorf("仅允许绝对路径: %s", p)
	}
	cleaned := filepath.Clean(p)
	linfo, err := os.Lstat(cleaned)
	if err != nil {
		return "", nil, fmt.Errorf("文件不存在或无法访问: %w", err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", nil, fmt.Errorf("拒绝删除符号链接: %s", cleaned)
	}
	if !linfo.Mode().IsRegular() {
		return "", nil, fmt.Errorf("仅允许删除常规文件: %s", cleaned)
	}
	evalPath, err := filepath.EvalSymlinks(cleaned)
	if err != nil {
		return "", nil, fmt.Errorf("路径解析失败: %w", err)
	}
	evalPath = filepath.Clean(evalPath)
	inside := false
	for _, root := range roots {
		if isStrictlyInsideRoot(evalPath, root) {
			inside = true
			break
		}
	}
	if !inside {
		return "", nil, fmt.Errorf("路径越界，不在受管 MEDIA_ROOTS 白名单内: %s", cleaned)
	}
	return evalPath, linfo, nil
}

func canonicalExistingPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(r)
	}
	return filepath.Clean(abs)
}

func isActiveOrSeedingTorrent(t core.DownloadTask) bool {
	st := strings.ToLower(strings.TrimSpace(t.Status))
	if st == "paused" || st == "stopped" || st == "error" || st == "missing" {
		return false
	}
	// 默认保守策略：除明确已暂停/错误状态外均视为活跃或做种保护对象
	return true
}

func findTorrentConflict(targetPath string, targetInfo os.FileInfo, tasks []core.DownloadTask) (string, bool) {
	for _, t := range tasks {
		if !isActiveOrSeedingTorrent(t) {
			continue
		}
		for _, candidate := range []string{t.ContentPath, t.SavePath} {
			c := canonicalExistingPath(candidate)
			if c == "" {
				continue
			}
			if targetPath == c {
				return t.Hash, true
			}
			if cInfo, err := os.Stat(c); err == nil {
				if targetInfo != nil && os.SameFile(targetInfo, cInfo) {
					return t.Hash, true
				}
				if cInfo.IsDir() && isStrictlyInsideRoot(targetPath, c) {
					return t.Hash, true
				}
			} else if isStrictlyInsideRoot(targetPath, c) {
				return t.Hash, true
			}
		}
		// 检查 save_path + name 组合
		if t.SavePath != "" && t.Name != "" {
			joined := canonicalExistingPath(filepath.Join(t.SavePath, t.Name))
			if joined != "" && (targetPath == joined || isStrictlyInsideRoot(targetPath, joined)) {
				return t.Hash, true
			}
		}
	}
	return "", false
}

// RegisterGovernanceExtraTools 注册模块 H（MCP 专属治理工具）全部 4 个工具。
func (s *Server) RegisterGovernanceExtraTools(deps GovernanceExtraDeps) {
	tokenStore := newMediaAuditTokenStore()
	localDeleteMu := &sync.Mutex{}
	getDeleteMu := func() *sync.Mutex {
		if deps.DeleteMu != nil {
			return deps.DeleteMu
		}
		return localDeleteMu
	}

	s.registerMediaAuditTool(deps, tokenStore)
	s.registerMediaCleanupTool(deps, tokenStore, getDeleteMu)
	s.registerBatchArchiveTool()
	s.registerFullHealthCheckTool(deps)
}

func (s *Server) registerMediaAuditTool(deps GovernanceExtraDeps, tokenStore *mediaAuditTokenStore) {
	s.RegisterTool(Tool{
		Name:        "media_library_audit",
		Description: "只读审计媒体库：识别重复剧集文件、悬空 DB 记录、孤儿视频文件与磁盘占用 Top 番剧，并签发短期 confirm_token 供受控清理使用",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"subscription_id":    {Type: "integer", Description: "可选：仅审计指定订阅 ID（此时跳过全局孤儿文件扫描）", Minimum: floatPtr(1)},
				"include_disk_usage": {Type: "boolean", Description: "是否统计各番剧磁盘占用 Top 10", Default: true},
			},
		},
	}, func(_ context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库不可用"), nil
		}
		var subID uint
		if raw, exists := args["subscription_id"]; exists && raw != nil {
			id, err := parsePositiveUintValue(raw, "subscription_id")
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			subID = id
		}
		includeDisk, err := parseBoolArg(args, "include_disk_usage", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		roots := resolveManagedMediaRoots(deps.MediaRoots)

		var subs []database.Subscription
		subQ := database.DB.Model(&database.Subscription{})
		if subID > 0 {
			subQ = subQ.Where("id = ?", subID)
		}
		if err := subQ.Find(&subs).Error; err != nil {
			return ErrorResult("查询订阅失败: " + err.Error()), nil
		}
		subTitles := make(map[uint]string, len(subs))
		for _, sub := range subs {
			subTitles[sub.ID] = sub.TitleCN
		}

		var eps []database.Episode
		epQ := database.DB.Model(&database.Episode{})
		if subID > 0 {
			epQ = epQ.Where("subscription_id = ?", subID)
		}
		if err := epQ.Find(&eps).Error; err != nil {
			return ErrorResult("查询剧集失败: " + err.Error()), nil
		}

		type dupKey struct {
			subID  uint
			season int
			number float32
		}
		dupPaths := make(map[dupKey][]string)
		dangling := make([]map[string]any, 0)
		referenced := make(map[string]bool)
		diskBySub := make(map[uint]int64)

		for _, ep := range eps {
			fp := strings.TrimSpace(ep.FinalPath)
			if fp == "" {
				continue
			}
			canon := canonicalExistingPath(fp)
			referenced[canon] = true
			info, statErr := os.Stat(fp)
			if statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					dangling = append(dangling, map[string]any{
						"episode_id":      ep.ID,
						"subscription_id": ep.SubscriptionID,
						"title":           subTitles[ep.SubscriptionID],
						"season":          ep.Season,
						"number":          ep.Number,
						"final_path":      fp,
					})
				}
				continue
			}
			if includeDisk {
				sz := ep.FileSize
				if info.Size() > 0 {
					sz = info.Size()
				}
				diskBySub[ep.SubscriptionID] += sz
			}
			dk := dupKey{subID: ep.SubscriptionID, season: ep.Season, number: ep.Number}
			if !slices.Contains(dupPaths[dk], canon) {
				dupPaths[dk] = append(dupPaths[dk], canon)
			}
		}

		duplicates := make([]map[string]any, 0)
		for dk, paths := range dupPaths {
			if len(paths) > 1 {
				sort.Strings(paths)
				duplicates = append(duplicates, map[string]any{
					"subscription_id": dk.subID,
					"title":           subTitles[dk.subID],
					"season":          dk.season,
					"number":          dk.number,
					"paths":           paths,
				})
			}
		}

		orphans := make([]string, 0)
		orphanScanSkipped := subID > 0
		walkTruncated := false
		if !orphanScanSkipped {
			// 全库引用集合已包含所有非删除剧集
			walked := 0
			for _, root := range roots {
				if info, err := os.Stat(root); err != nil || !info.IsDir() {
					continue
				}
				_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
					if walkErr != nil {
						return nil
					}
					if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
						return nil
					}
					walked++
					if walked > mediaAuditMaxFilesWalked {
						walkTruncated = true
						return fs.SkipAll
					}
					ext := strings.ToLower(filepath.Ext(d.Name()))
					if !mediaVideoExtensions[ext] {
						return nil
					}
					canon := canonicalExistingPath(p)
					if !referenced[canon] && len(orphans) < mediaAuditMaxOrphanList {
						orphans = append(orphans, canon)
					}
					return nil
				})
				if walkTruncated {
					break
				}
			}
			sort.Strings(orphans)
		}

		topDisk := make([]map[string]any, 0)
		if includeDisk {
			type subDisk struct {
				id    uint
				bytes int64
			}
			list := make([]subDisk, 0, len(diskBySub))
			for id, b := range diskBySub {
				list = append(list, subDisk{id: id, bytes: b})
			}
			sort.Slice(list, func(i, j int) bool { return list[i].bytes > list[j].bytes })
			if len(list) > 10 {
				list = list[:10]
			}
			for _, item := range list {
				topDisk = append(topDisk, map[string]any{
					"subscription_id": item.id,
					"title":           subTitles[item.id],
					"bytes":           item.bytes,
				})
			}
		}

		resp := map[string]any{
			"media_roots":             roots,
			"duplicate_files":         duplicates,
			"duplicate_count":         len(duplicates),
			"dangling_records":        dangling,
			"dangling_count":          len(dangling),
			"orphan_files":            orphans,
			"orphan_count":            len(orphans),
			"orphan_scan_skipped":     orphanScanSkipped,
			"walk_truncated":          walkTruncated,
			"top_subscriptions_usage": topDisk,
		}
		if len(orphans) > 0 {
			tok, hash, exp, err := tokenStore.issue(orphans)
			if err == nil {
				resp["confirm_token"] = tok
				resp["plan_hash"] = hash
				resp["confirm_token_expires_at"] = exp.UTC().Format(time.RFC3339)
			}
		}
		return jsonResult(resp)
	})
}

func (s *Server) registerMediaCleanupTool(deps GovernanceExtraDeps, tokenStore *mediaAuditTokenStore, getDeleteMu func() *sync.Mutex) {
	s.RegisterTool(Tool{
		Name:        "media_library_cleanup",
		Description: "受控清理未关联 DB 且无做种占用的媒体库孤儿文件（默认 dry_run=true；实删需 dry_run=false + confirm=true + confirm_token + 零做种冲突 + MEDIA_ROOTS 白名单 + DeleteMu）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"paths":         {Type: "array", Items: &Property{Type: "string"}, Description: "待清理绝对路径列表（省略时默认使用 confirm_token 对应的审计孤儿文件集合）"},
				"dry_run":       {Type: "boolean", Description: "预演模式（默认 true，不删除文件）", Default: true},
				"confirm":       {Type: "boolean", Description: "确认删除（实删必须为 true）", Default: false},
				"confirm_token": {Type: "string", Description: "media_library_audit 或预演签发的一次性计划令牌"},
				"max_delete":    {Type: "integer", Description: "单次最多允许删除文件数 (1-50)", Default: 10, Minimum: floatPtr(1), Maximum: floatPtr(50)},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		maxDelete, _, err := parseBoundedIntArg(args, "max_delete", 10, 1, 50, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		confirmToken, _, err := parseStringArg(args, "confirm_token")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rawPaths, pathsProvided, err := parseStringSliceArg(args, "paths", 50)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		if !pathsProvided || len(rawPaths) == 0 {
			entry, ok := tokenStore.lookup(confirmToken)
			if !ok {
				return ErrorResult("请提供 paths 列表，或先执行 media_library_audit 并传入有效的 confirm_token"), nil
			}
			rawPaths = entry.paths
		}
		if len(rawPaths) == 0 {
			return jsonResult(map[string]any{
				"dry_run": dryRun,
				"deleted": []string{},
				"message": "没有待清理的目标文件",
			})
		}
		if len(rawPaths) > maxDelete {
			return ErrorResult(fmt.Sprintf("目标文件数 %d 超过单次上限 max_delete=%d", len(rawPaths), maxDelete)), nil
		}

		roots := resolveManagedMediaRoots(deps.MediaRoots)
		if len(roots) == 0 {
			return ErrorResult("未配置受管 MEDIA_ROOTS 白名单，拒绝执行"), nil
		}

		// 构建 DB 引用集合，禁止误删仍被订阅剧集引用的媒体文件
		referenced := make(map[string]bool)
		if database.DB != nil {
			var finalPaths []string
			if err := database.DB.Model(&database.Episode{}).Where("final_path <> ''").Pluck("final_path", &finalPaths).Error; err != nil {
				return ErrorResult("校验数据库剧集引用失败"), nil
			}
			for _, fp := range finalPaths {
				referenced[canonicalExistingPath(fp)] = true
			}
		}

		var tasks []core.DownloadTask
		var dlErr error
		if deps.Downloader != nil {
			listCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			tasks, dlErr = deps.Downloader.List(listCtx)
			cancel()
		}

		type validatedTarget struct {
			path string
			info os.FileInfo
		}
		seen := make(map[string]bool)
		valid := make([]validatedTarget, 0, len(rawPaths))
		rejected := make([]map[string]string, 0)
		conflicts := make([]map[string]string, 0)

		for _, rp := range rawPaths {
			evalPath, info, vErr := validateTargetUnderMediaRoots(rp, roots)
			if vErr != nil {
				rejected = append(rejected, map[string]string{"path": rp, "reason": vErr.Error()})
				continue
			}
			if seen[evalPath] {
				continue
			}
			seen[evalPath] = true
			if referenced[evalPath] {
				conflicts = append(conflicts, map[string]string{"path": evalPath, "reason": "仍被数据库剧集记录引用"})
				continue
			}
			if deps.Downloader != nil && dlErr == nil {
				if hash, hit := findTorrentConflict(evalPath, info, tasks); hit {
					conflicts = append(conflicts, map[string]string{"path": evalPath, "reason": "被活跃或做种中任务占用: " + hash})
					continue
				}
			}
			valid = append(valid, validatedTarget{path: evalPath, info: info})
		}

		planPaths := make([]string, len(valid))
		for i, v := range valid {
			planPaths[i] = v.path
		}
		sort.Strings(planPaths)

		if dryRun {
			resp := map[string]any{
				"dry_run":      true,
				"media_roots":  roots,
				"would_delete": planPaths,
				"rejected":     rejected,
				"conflicts":    conflicts,
				"dl_checked":   deps.Downloader != nil && dlErr == nil,
			}
			if len(planPaths) > 0 {
				tok, hash, exp, err := tokenStore.issue(planPaths)
				if err == nil {
					resp["confirm_token"] = tok
					resp["plan_hash"] = hash
					resp["confirm_token_expires_at"] = exp.UTC().Format(time.RFC3339)
				}
			}
			return jsonResult(resp)
		}

		// 实删路径：强制全部安全护栏
		if err := requireConfirm(args, false, "删除媒体库孤儿文件"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if deps.Downloader == nil {
			return ErrorResult("安全拦截：下载器不可用，无法执行活跃/做种冲突校验，拒绝实删"), nil
		}
		if dlErr != nil {
			return ErrorResult("安全拦截：获取下载器任务列表失败，无法完成做种冲突校验，拒绝实删"), nil
		}
		if len(rejected) > 0 || len(conflicts) > 0 {
			return ErrorResult(fmt.Sprintf("安全拦截：目标存在 %d 项路径越界/非法文件与 %d 项引用/做种冲突，整批拒绝删除", len(rejected), len(conflicts))), nil
		}
		if len(planPaths) == 0 {
			return ErrorResult("没有可通过校验的待删文件"), nil
		}

		expectedHash := computeMediaPlanHash(planPaths)
		if err := tokenStore.consume(confirmToken, expectedHash); err != nil {
			return ErrorResult(err.Error()), nil
		}

		mu := getDeleteMu()
		mu.Lock()
		defer mu.Unlock()

		// 持锁后再次复核任务列表与文件状态，防止 TOCTOU 竞态
		reCtx, reCancel := context.WithTimeout(ctx, 15*time.Second)
		reTasks, reErr := deps.Downloader.List(reCtx)
		reCancel()
		if reErr != nil {
			return ErrorResult("安全拦截：持锁复核下载器状态失败，已中止删除"), nil
		}

		deleted := make([]string, 0, len(planPaths))
		failed := make([]map[string]string, 0)
		for _, p := range planPaths {
			evalPath, info, vErr := validateTargetUnderMediaRoots(p, roots)
			if vErr != nil {
				failed = append(failed, map[string]string{"path": p, "error": vErr.Error()})
				continue
			}
			if hash, hit := findTorrentConflict(evalPath, info, reTasks); hit {
				failed = append(failed, map[string]string{"path": evalPath, "error": "做种冲突: " + hash})
				continue
			}
			if err := os.Remove(evalPath); err != nil {
				failed = append(failed, map[string]string{"path": evalPath, "error": err.Error()})
				continue
			}
			deleted = append(deleted, evalPath)
		}
		return jsonResult(map[string]any{
			"dry_run": false,
			"deleted": deleted,
			"failed":  failed,
			"count":   len(deleted),
		})
	})
}

func (s *Server) registerBatchArchiveTool() {
	s.RegisterTool(Tool{
		Name:        "batch_archive_completed_subscriptions",
		Description: "批量停用/归档已完结的启用中订阅（仅置 enabled=false，绝不删除订阅或文件；默认 dry_run=true，实执行需 dry_run=false && confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"min_completed_days": {Type: "integer", Description: "自动判定完结的最短未更新天数 (>=0)", Default: 30, Minimum: floatPtr(0)},
				"subscription_ids":   {Type: "array", Items: &Property{Type: "integer"}, Description: "可选：限定候选订阅 ID 列表"},
				"action":             {Type: "string", Description: "执行动作", Enum: []string{"disable", "mark_completed_and_disable"}, Default: "disable"},
				"dry_run":            {Type: "boolean", Description: "预演模式（默认 true）", Default: true},
				"confirm":            {Type: "boolean", Description: "确认执行（实执行必须为 true）", Default: false},
			},
		},
	}, func(_ context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库不可用"), nil
		}
		minDays, _, err := parseBoundedIntArg(args, "min_completed_days", 30, 0, 3650, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		subIDs, hasIDs, err := parseUintSliceArg(args, "subscription_ids", 200)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		action, _, err := parseStringArg(args, "action")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if action == "" {
			action = "disable"
		}
		if action != "disable" && action != "mark_completed_and_disable" {
			return ErrorResult("action 仅支持 disable 或 mark_completed_and_disable"), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		q := database.DB.Model(&database.Subscription{}).Where("enabled = ?", true)
		if hasIDs && len(subIDs) > 0 {
			q = q.Where("id IN ?", subIDs)
		}
		var enabledSubs []database.Subscription
		if err := q.Find(&enabledSubs).Error; err != nil {
			return ErrorResult("查询订阅失败: " + err.Error()), nil
		}
		allIDs := make([]uint, len(enabledSubs))
		for i, sub := range enabledSubs {
			allIDs[i] = sub.ID
		}
		finishedCounts, _ := database.FinishedEpisodeCounts(database.DB, allIDs)
		cutoff := time.Now().Add(-time.Duration(minDays) * 24 * time.Hour)

		candidates := make([]database.Subscription, 0)
		candidateView := make([]map[string]any, 0)
		for _, sub := range enabledSubs {
			fin := finishedCounts[sub.ID]
			isExplicitCompleted := sub.Completed
			isFullAndStale := sub.TotalEpisodes > 0 && fin >= sub.TotalEpisodes && !sub.UpdatedAt.After(cutoff)
			if !isExplicitCompleted && !isFullAndStale {
				continue
			}
			candidates = append(candidates, sub)
			reason := "completed=true"
			if !isExplicitCompleted {
				reason = fmt.Sprintf("episodes_finished=%d/%d & updated_before=%s", fin, sub.TotalEpisodes, cutoff.Format("2006-01-02"))
			}
			candidateView = append(candidateView, map[string]any{
				"id":             sub.ID,
				"title_cn":       sub.TitleCN,
				"season":         sub.Season,
				"completed":      sub.Completed,
				"total_episodes": sub.TotalEpisodes,
				"finished":       fin,
				"reason":         reason,
			})
		}

		if dryRun {
			return jsonResult(map[string]any{
				"dry_run":    true,
				"action":     action,
				"count":      len(candidates),
				"candidates": candidateView,
				"message":    "预演模式：未修改任何订阅。实执行需传入 dry_run=false && confirm=true（仅停用，绝不删除订阅或文件）",
			})
		}
		if err := requireConfirm(args, false, "批量停用/归档完结订阅"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if len(candidates) == 0 {
			return jsonResult(map[string]any{
				"dry_run":  false,
				"action":   action,
				"archived": 0,
				"message":  "没有符合条件的已完结启用中订阅",
			})
		}

		ids := make([]uint, len(candidates))
		for i, c := range candidates {
			ids[i] = c.ID
		}
		updates := map[string]any{"enabled": false}
		if action == "mark_completed_and_disable" {
			updates["completed"] = true
		}
		tx := database.DB.Begin()
		if err := tx.Model(&database.Subscription{}).Where("id IN ?", ids).Updates(updates).Error; err != nil {
			tx.Rollback()
			return ErrorResult("批量归档失败: " + err.Error()), nil
		}
		if err := tx.Commit().Error; err != nil {
			return ErrorResult("提交归档事务失败: " + err.Error()), nil
		}
		return jsonResult(map[string]any{
			"dry_run":  false,
			"action":   action,
			"archived": len(ids),
			"ids":      ids,
			"message":  "已批量停用/归档完结订阅（未删除任何订阅或文件）",
		})
	})
}

func (s *Server) registerFullHealthCheckTool(deps GovernanceExtraDeps) {
	s.RegisterTool(Tool{
		Name:        "full_health_check",
		Description: "全量健康巡检（只读）：聚合运行状态、DB、下载器/qB、缓存/熔断、Bangumi Token（脱敏）、未读告警、插件异常及可选镜像测速",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"include_mirrors": {Type: "boolean", Description: "是否探测 Mikan/Bangumi 镜像延迟", Default: false},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		includeMirrors, err := parseBoolArg(args, "include_mirrors", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		overall := "ok"
		escalate := func(level string) {
			if level == "error" {
				overall = "error"
			} else if level == "warn" && overall == "ok" {
				overall = "warn"
			}
		}
		recs := make([]string, 0)
		checks := map[string]any{}

		// 1. Runtime
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		checks["runtime"] = map[string]any{
			"go_version": runtime.Version(),
			"goroutines": runtime.NumGoroutine(),
			"alloc_mb":   float64(ms.Alloc) / (1024 * 1024),
			"version":    deps.Version,
		}

		// 2. Database
		if database.DB == nil {
			checks["database"] = map[string]any{"status": "error", "message": "数据库未初始化"}
			escalate("error")
			recs = append(recs, "检查数据库配置与文件权限")
		} else {
			var subTotal, subEnabled, subCompleted, epTotal int64
			database.DB.Model(&database.Subscription{}).Count(&subTotal)
			database.DB.Model(&database.Subscription{}).Where("enabled = ?", true).Count(&subEnabled)
			database.DB.Model(&database.Subscription{}).Where("completed = ?", true).Count(&subCompleted)
			database.DB.Model(&database.Episode{}).Count(&epTotal)
			checks["database"] = map[string]any{
				"status":                 "ok",
				"subscriptions_total":    subTotal,
				"subscriptions_enabled":  subEnabled,
				"subscriptions_complete": subCompleted,
				"episodes_total":         epTotal,
			}
		}

		// 3. Downloader / qB health
		if deps.Downloader == nil {
			checks["downloader"] = map[string]any{"status": "warn", "message": "下载器未配置"}
			escalate("warn")
			recs = append(recs, "配置并测试下载器连接")
		} else {
			dlCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			rep := downloader.InspectQBHealth(dlCtx, deps.Downloader, "")
			cancel()
			dlStatus := "ok"
			if !rep.Connected || rep.ListDegraded || len(rep.Warnings) > 0 || rep.Error != "" {
				dlStatus = "warn"
				escalate("warn")
				recs = append(recs, "下载器状态异常，请使用 qb_health_check 排查")
			}
			checks["downloader"] = map[string]any{
				"status":                 dlStatus,
				"connected":              rep.Connected,
				"connection_status":      rep.ConnectionStatus,
				"list_degraded":          rep.ListDegraded,
				"cooldown_remaining_sec": rep.CooldownRemainingSec,
				"warnings":               sanitizeLogLines(rep.Warnings),
			}
		}

		// 4. Cache stats
		if deps.GetCacheStats != nil {
			checks["cache_stats"] = deps.GetCacheStats()
		} else {
			checks["cache_stats"] = map[string]any{"available": false}
		}

		// 5. Bangumi Token status (strictly redacted)
		if deps.ResolveBGMProvider != nil {
			if p := deps.ResolveBGMProvider(); p != nil {
				st := mediasync.LoadBGMTokenStatus(database.DB, p.HasUserToken())
				cdActive, cdRem, cdSkipped := p.AuthCooldownStatus()
				bgmLevel := "ok"
				if st.Configured && st.Status == "expired" {
					bgmLevel = "warn"
					escalate("warn")
					recs = append(recs, "Bangumi Token 已失效，请前往 Web 设置页面更新")
				}
				checks["bangumi_token"] = map[string]any{
					"status":                  bgmLevel,
					"token_state":             st.Status,
					"configured":              st.Configured,
					"auth_cooldown_active":    cdActive,
					"auth_cooldown_remaining": int64(cdRem.Seconds()),
					"auth_cooldown_skipped":   cdSkipped,
				}
			}
		}

		// 6. Unread alerts
		bus := deps.NotifyBus
		if bus == nil && database.DB != nil {
			bus = notify.NewBus(database.DB)
		}
		if bus != nil {
			alertCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			unread, err := bus.UnreadCount(alertCtx)
			cancel()
			if err == nil {
				level := "ok"
				if unread > 0 {
					level = "warn"
					escalate("warn")
					recs = append(recs, fmt.Sprintf("存在 %d 条未读站内告警，请使用 list_notification_alerts 查看", unread))
				}
				checks["alerts"] = map[string]any{"status": level, "unread_count": unread}
			}
		}

		// 7. Plugins anomalies
		if deps.PluginManager != nil {
			plugins := deps.PluginManager.GetPluginList()
			anomalies := make([]map[string]any, 0)
			for _, pl := range plugins {
				if pl.Enabled && (pl.Error != "" || len(pl.MissingDependencies) > 0) {
					anomalies = append(anomalies, map[string]any{
						"id":                   pl.ID,
						"name":                 pl.Name,
						"status":               pl.Status,
						"error":                sanitizeLogLine(pl.Error),
						"missing_dependencies": pl.MissingDependencies,
					})
				}
			}
			level := "ok"
			if len(anomalies) > 0 {
				level = "warn"
				escalate("warn")
				recs = append(recs, "存在异常插件，请检查依赖或尝试 reload_plugins")
			}
			checks["plugins"] = map[string]any{
				"status":    level,
				"total":     len(plugins),
				"anomalies": anomalies,
			}
		}

		// 8. Optional mirror latency
		if includeMirrors {
			mCtx, mCancel := context.WithTimeout(ctx, 10*time.Second)
			mirrors := map[string]any{}
			if deps.MikanSource != nil {
				mirrors["mikan"] = deps.MikanSource.TestLatency(mCtx)
			}
			if deps.ResolveBGMProvider != nil {
				if p := deps.ResolveBGMProvider(); p != nil {
					mirrors["bangumi"] = p.TestLatency(mCtx)
				}
			}
			mCancel()
			checks["mirrors"] = mirrors
		}

		return jsonResult(map[string]any{
			"status":          overall,
			"checks":          checks,
			"recommendations": recs,
			"checked_at":      time.Now().UTC().Format(time.RFC3339),
		})
	})
}
