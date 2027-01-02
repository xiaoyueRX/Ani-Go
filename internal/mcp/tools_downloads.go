package mcp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
)

const orphanConfirmTokenTTL = 10 * time.Minute

// DownloadToolsDeps 模块 C（下载队列与自动清旧种）依赖注入。
// 严禁反向 import internal/api；共享锁与热重载动作通过结构体注入。
type DownloadToolsDeps struct {
	Downloader      core.Downloader
	DeleteMu        *sync.Mutex
	SettingsMu      *sync.Mutex
	ReloadIntervals func()
	WatchedProvider seedcleanup.WatchedLookupFunc
}

type orphanConfirmEntry struct {
	hashes      map[string]bool
	deleteFiles bool
	expiresAt   time.Time
}

type orphanTokenStore struct {
	mu      sync.Mutex
	entries map[string]orphanConfirmEntry
}

func newOrphanTokenStore() *orphanTokenStore {
	return &orphanTokenStore{entries: make(map[string]orphanConfirmEntry)}
}

func (ts *orphanTokenStore) issue(candidates []core.OrphanTorrent, deleteFiles bool) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := "qbo-" + hex.EncodeToString(raw)
	allowed := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		h := strings.ToLower(strings.TrimSpace(c.Hash))
		if h != "" {
			allowed[h] = true
		}
	}
	now := time.Now()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for k, v := range ts.entries {
		if now.After(v.expiresAt) {
			delete(ts.entries, k)
		}
	}
	ts.entries[token] = orphanConfirmEntry{
		hashes:      allowed,
		deleteFiles: deleteFiles,
		expiresAt:   now.Add(orphanConfirmTokenTTL),
	}
	return token, nil
}

func (ts *orphanTokenStore) verifyAndConsume(got string, hashes []string, deleteFiles bool) error {
	got = strings.TrimSpace(got)
	if got == "" {
		return errors.New("安全拦截：实删孤儿种子必须提供 dry_run 预览返回的 confirm_token")
	}
	now := time.Now()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var matchedKey string
	var matchedEntry orphanConfirmEntry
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
		return errors.New("安全拦截：confirm_token 不匹配或已过期，请先重新执行 dry_run=true 预览")
	}
	if deleteFiles && !matchedEntry.deleteFiles {
		return errors.New("安全拦截：预览时 delete_files=false，禁止在实删阶段升级为 delete_files=true，请重新预览")
	}
	for _, h := range hashes {
		if !matchedEntry.hashes[strings.ToLower(strings.TrimSpace(h))] {
			return fmt.Errorf("安全拦截：哈希 %s 不在 confirm_token 对应的预览候选范围内，请重新预览", h)
		}
	}
	delete(ts.entries, matchedKey)
	return nil
}

func unwrapCurrentDownloader(dl core.Downloader) core.Downloader {
	if dyn, ok := dl.(*downloader.DynamicDownloader); ok {
		return dyn.GetCurrent()
	}
	return dl
}

func resolveDownloadMutex(mu *sync.Mutex) *sync.Mutex {
	if mu != nil {
		return mu
	}
	return &sync.Mutex{}
}

func isActiveSeedingStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "uploading", "seeding", "stalledup", "forcedup", "queuedup":
		return true
	default:
		return false
	}
}

func formatDownloadActionError(dl core.Downloader, actionLabel string, err error) string {
	msg := sanitizeLogLine(err.Error())
	if cooldownSec := downloader.CooldownRemainingSeconds(err, dl); cooldownSec > 0 {
		return fmt.Sprintf("%s失败，下载器冷却熔断中，请 %d 秒后重试", actionLabel, cooldownSec)
	}
	return fmt.Sprintf("%s失败: %s", actionLabel, msg)
}

func parseDownloadHashArg(args map[string]interface{}) (string, error) {
	hash, has, err := parseStringArg(args, "hash")
	if err != nil {
		return "", err
	}
	hash = strings.TrimSpace(hash)
	if !has || hash == "" {
		return "", errors.New("缺少参数 hash")
	}
	if len(hash) > 128 || hasInvalidKeyChars(hash) {
		return "", errors.New("参数 hash 格式无效")
	}
	return hash, nil
}

func parseOptionalFloat64Arg(args map[string]interface{}, key string) (*float64, error) {
	if args == nil {
		return nil, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil, nil
	}
	var v float64
	switch n := raw.(type) {
	case float64:
		v = n
	case int:
		v = float64(n)
	case int64:
		v = float64(n)
	default:
		return nil, fmt.Errorf("参数 %s 必须是数字", key)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, fmt.Errorf("参数 %s 必须是有效数字", key)
	}
	return &v, nil
}

func parseOptionalBoolPtrArg(args map[string]interface{}, key string) (*bool, error) {
	if args == nil {
		return nil, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil, nil
	}
	b, ok := raw.(bool)
	if !ok {
		return nil, fmt.Errorf("参数 %s 必须是布尔值", key)
	}
	return &b, nil
}

func parseOptionalStringPtrArg(args map[string]interface{}, key string) (*string, error) {
	if args == nil {
		return nil, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil, nil
	}
	str, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("参数 %s 必须是字符串", key)
	}
	return &str, nil
}

func parseOptionalIntPtrArg(args map[string]interface{}, key string) (*int, error) {
	if args == nil {
		return nil, nil
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return nil, nil
	}
	val, _, err := parseBoundedIntArg(args, key, 0, math.MinInt32, math.MaxInt32, false)
	if err != nil {
		return nil, err
	}
	return &val, nil
}

func validateDownloadLink(rawURL, rawMagnet string) error {
	if rawURL != "" {
		if _, err := validateOptionalHTTPURL(rawURL); err != nil {
			return err
		}
	}
	if rawMagnet != "" {
		u, err := url.Parse(rawMagnet)
		if err != nil || !strings.EqualFold(u.Scheme, "magnet") {
			return errors.New("参数 magnet 格式无效，必须为 magnet: 链接")
		}
	}
	return nil
}

func parseSeedCleanupUpdate(args map[string]interface{}) (seedcleanup.ConfigUpdate, error) {
	var upd seedcleanup.ConfigUpdate
	if key, found := containsSensitiveKey(args); found {
		return upd, fmt.Errorf("安全拦截：清旧种配置拒收敏感参数 %q", key)
	}
	var err error
	if upd.Enabled, err = parseOptionalBoolPtrArg(args, "enabled"); err != nil {
		return upd, err
	}
	if upd.DryRun, err = parseOptionalBoolPtrArg(args, "dry_run"); err != nil {
		return upd, err
	}
	if upd.Mode, err = parseOptionalStringPtrArg(args, "mode"); err != nil {
		return upd, err
	}
	if upd.MinSeedDays, err = parseOptionalFloat64Arg(args, "min_seed_days"); err != nil {
		return upd, err
	}
	if upd.ImportedAgeDays, err = parseOptionalFloat64Arg(args, "imported_age_days"); err != nil {
		return upd, err
	}
	if upd.MinRatio, err = parseOptionalFloat64Arg(args, "min_ratio"); err != nil {
		return upd, err
	}
	if upd.DeleteFiles, err = parseOptionalBoolPtrArg(args, "delete_files"); err != nil {
		return upd, err
	}
	if upd.Interval, err = parseOptionalStringPtrArg(args, "interval"); err != nil {
		return upd, err
	}
	if upd.MaxBatch, err = parseOptionalIntPtrArg(args, "max_batch"); err != nil {
		return upd, err
	}
	if dlRoots, present, err := parseStringSliceArg(args, "download_roots", 50); err != nil {
		return upd, err
	} else if present {
		upd.DownloadRoots = dlRoots
		upd.HasDownloadRoot = true
	}
	if mediaRoots, present, err := parseStringSliceArg(args, "media_roots", 50); err != nil {
		return upd, err
	} else if present {
		upd.MediaRoots = mediaRoots
		upd.HasMediaRoot = true
	}
	return upd, nil
}

// RegisterDownloadTools 注册模块 C 全部 12 个下载队列与清旧种工具。
func (s *Server) RegisterDownloadTools(deps DownloadToolsDeps) {
	deleteMu := resolveDownloadMutex(deps.DeleteMu)
	settingsMu := resolveDownloadMutex(deps.SettingsMu)
	tokens := newOrphanTokenStore()

	s.registerAddDownload(deps)
	s.registerSingleDownloadControl(deps)
	s.registerBatchDownloadControl(deps)
	s.registerDeleteDownload(deps, deleteMu)
	s.registerTestDownloader(deps)
	s.registerQBOrphanCleanup(deps, deleteMu, tokens)
	s.registerSeedCleanupTools(deps, deleteMu, settingsMu)
}

func (s *Server) registerAddDownload(deps DownloadToolsDeps) {
	s.RegisterTool(Tool{
		Name:        "add_download",
		Description: "手动添加下载任务（支持种子 URL 或磁链 magnet，至少填其一）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"url":        {Type: "string", Description: "种子 HTTP(S) 下载链接"},
				"magnet":     {Type: "string", Description: "磁力链接（magnet:...）"},
				"title":      {Type: "string", Description: "任务标题（可选）"},
				"info_hash":  {Type: "string", Description: "种子 InfoHash（可选）"},
				"save_path":  {Type: "string", Description: "保存路径（可选）"},
				"group_name": {Type: "string", Description: "字幕组名称（可选）"},
				"resolution": {Type: "string", Description: "分辨率标记（可选）"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		rawURL, _, err := parseStringArg(args, "url")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rawMagnet, _, err := parseStringArg(args, "magnet")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		title, _, err := parseStringArg(args, "title")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		infoHash, _, err := parseStringArg(args, "info_hash")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		savePath, _, err := parseStringArg(args, "save_path")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		groupName, _, err := parseStringArg(args, "group_name")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		resolution, _, err := parseStringArg(args, "resolution")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rawURL = strings.TrimSpace(rawURL)
		rawMagnet = strings.TrimSpace(rawMagnet)
		if rawURL == "" && rawMagnet == "" {
			return ErrorResult("必须提供 url 或 magnet 下载链接"), nil
		}
		if err := validateDownloadLink(rawURL, rawMagnet); err != nil {
			return ErrorResult(err.Error()), nil
		}
		title = strings.TrimSpace(title)
		if title == "" {
			if rawMagnet != "" {
				title = "Magnet Download"
			} else {
				title = "Direct Download"
			}
		}
		item := core.TorrentItem{
			Title:      title,
			URL:        rawURL,
			MagnetURL:  rawMagnet,
			InfoHash:   strings.TrimSpace(infoHash),
			GroupName:  strings.TrimSpace(groupName),
			Resolution: strings.TrimSpace(resolution),
		}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var taskID string
		if tracked, ok := dl.(core.TrackedDownloader); ok {
			taskID, err = tracked.AddWithID(callCtx, item, strings.TrimSpace(savePath))
		} else {
			err = dl.Add(callCtx, item, strings.TrimSpace(savePath))
		}
		if err != nil {
			return ErrorResult(formatDownloadActionError(dl, "添加下载任务", err)), nil
		}
		resp := map[string]any{"success": true, "title": title, "downloader": dl.Name()}
		if taskID != "" {
			resp["id"] = taskID
		}
		return jsonResult(resp)
	})
}

func (s *Server) registerSingleDownloadControl(deps DownloadToolsDeps) {
	s.RegisterTool(Tool{
		Name:        "pause_download",
		Description: "暂停指定 hash 的下载任务",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"hash": {Type: "string", Description: "任务 hash 或 GID"}},
			Required:   []string{"hash"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		hash, err := parseDownloadHashArg(args)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := dl.Pause(callCtx, hash); err != nil {
			return ErrorResult(formatDownloadActionError(dl, "暂停任务", err)), nil
		}
		return jsonResult(map[string]any{"success": true, "hash": hash, "action": "pause"})
	})

	s.RegisterTool(Tool{
		Name:        "resume_download",
		Description: "恢复指定 hash 的下载任务",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"hash": {Type: "string", Description: "任务 hash 或 GID"}},
			Required:   []string{"hash"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		hash, err := parseDownloadHashArg(args)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := dl.Resume(callCtx, hash); err != nil {
			return ErrorResult(formatDownloadActionError(dl, "恢复任务", err)), nil
		}
		return jsonResult(map[string]any{"success": true, "hash": hash, "action": "resume"})
	})
}

func (s *Server) registerBatchDownloadControl(deps DownloadToolsDeps) {
	runBatch := func(ctx context.Context, args map[string]interface{}, pause bool) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		scope, _, err := parseStringArg(args, "scope")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		scope = strings.ToLower(strings.TrimSpace(scope))
		if scope == "" {
			scope = "managed"
		}
		if scope != "managed" && scope != "all" {
			return ErrorResult("参数 scope 仅支持 managed 或 all"), nil
		}
		if pause && scope == "all" {
			confirmAll, err := parseBoolArg(args, "confirm_all", false)
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			if !confirmAll {
				return ErrorResult("安全拦截：pause_all_downloads 在 scope=all 时必须显式传入 confirm_all=true"), nil
			}
		}

		callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		tasks, err := dl.List(callCtx)
		if err != nil {
			return ErrorResult(formatDownloadActionError(dl, "获取任务列表", err)), nil
		}
		if scope == "managed" && len(tasks) > 0 {
			tasks = downloader.FilterManagedTasks(callCtx, dl, database.DB, tasks)
		}

		action, eligible, label := dl.Resume, downloader.CanResume, "恢复"
		if pause {
			action, eligible, label = dl.Pause, downloader.CanPause, "暂停"
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		var succeeded, failed int
		slots := make(chan struct{}, 8)
		for _, task := range tasks {
			if !eligible(task.Status) {
				continue
			}
			slots <- struct{}{}
			wg.Add(1)
			go func(hash string) {
				defer wg.Done()
				defer func() { <-slots }()
				if err := action(callCtx, hash); err != nil {
					mu.Lock()
					failed++
					mu.Unlock()
					return
				}
				mu.Lock()
				succeeded++
				mu.Unlock()
			}(task.Hash)
		}
		wg.Wait()
		return jsonResult(map[string]any{
			"success": failed == 0,
			"scope":   scope,
			"action":  label,
			"count":   succeeded,
			"failed":  failed,
		})
	}

	s.RegisterTool(Tool{
		Name:        "pause_all_downloads",
		Description: "批量暂停下载任务（默认仅 managed；scope=all 时必须传 confirm_all=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"scope":       {Type: "string", Enum: []string{"managed", "all"}, Default: "managed", Description: "作用范围：managed（仅 Ani-Go 管理）或 all（全部种子）"},
				"confirm_all": {Type: "boolean", Default: false, Description: "当 scope=all 时必须为 true"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return runBatch(ctx, args, true)
	})

	s.RegisterTool(Tool{
		Name:        "resume_all_downloads",
		Description: "批量恢复已暂停下载任务（默认仅 managed）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"scope": {Type: "string", Enum: []string{"managed", "all"}, Default: "managed", Description: "作用范围：managed 或 all"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		return runBatch(ctx, args, false)
	})
}

func (s *Server) registerDeleteDownload(deps DownloadToolsDeps, deleteMu *sync.Mutex) {
	s.RegisterTool(Tool{
		Name:        "delete_download",
		Description: "受控删除单个下载任务（默认 dry_run=true 预览详情与做种保护；实删需 dry_run=false + confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"hash":          {Type: "string", Description: "任务 hash 或 GID"},
				"delete_files":  {Type: "boolean", Default: false, Description: "是否同时删除磁盘文件（默认 false，开启后会执行归属与路径保护校验）"},
				"dry_run":       {Type: "boolean", Default: true, Description: "是否仅预览不实际删除（默认 true）"},
				"confirm":       {Type: "boolean", Default: false, Description: "实删二次确认开关（dry_run=false 时必须为 true）"},
				"allow_seeding": {Type: "boolean", Default: false, Description: "若任务正在做种，是否允许强制删除（默认 false）"},
			},
			Required: []string{"hash"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		hash, err := parseDownloadHashArg(args)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		deleteFiles, err := parseBoolArg(args, "delete_files", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		allowSeeding, err := parseBoolArg(args, "allow_seeding", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "delete_download"); err != nil {
			return ErrorResult(err.Error()), nil
		}

		inspect := func(callCtx context.Context) (core.DownloadTask, []database.Episode, bool, string, error) {
			task, err := dl.GetStatus(callCtx, hash)
			if err != nil {
				return core.DownloadTask{}, nil, false, "", err
			}
			var eps []database.Episode
			if database.DB != nil {
				database.DB.WithContext(callCtx).Where("LOWER(torrent_hash) = ?", strings.ToLower(hash)).Find(&eps)
			}
			seedingProtected := isActiveSeedingStatus(task.Status)
			pathGuardErr := ""
			if deleteFiles {
				guard := seedcleanup.BuildPathGuard(database.DB, seedcleanup.LoadConfig(database.DB))
				if _, gerr := guard.ValidateTorrentForDelete(task, eps, true); gerr != nil {
					pathGuardErr = gerr.Error()
				}
			}
			return task, eps, seedingProtected, pathGuardErr, nil
		}

		if dryRun {
			callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			task, eps, seedingProtected, pathGuardErr, err := inspect(callCtx)
			if err != nil {
				return ErrorResult(formatDownloadActionError(dl, "查询下载任务", err)), nil
			}
			return jsonResult(map[string]any{
				"dry_run":           true,
				"hash":              task.Hash,
				"name":              task.Name,
				"status":            task.Status,
				"progress":          task.Progress,
				"size":              task.Size,
				"ratio":             task.Ratio,
				"seeding_time":      task.SeedingTime,
				"save_path":         task.SavePath,
				"delete_files":      deleteFiles,
				"seeding_protected": seedingProtected,
				"shared_episodes":   len(eps),
				"path_guard_error":  pathGuardErr,
				"message":           "dry-run 预览完成，未执行删除；实删请传 dry_run=false 且 confirm=true",
			})
		}

		deleteMu.Lock()
		defer deleteMu.Unlock()
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		task, eps, seedingProtected, pathGuardErr, err := inspect(callCtx)
		if err != nil {
			return ErrorResult(formatDownloadActionError(dl, "查询下载任务", err)), nil
		}
		if seedingProtected && !allowSeeding {
			return ErrorResult(fmt.Sprintf("安全拦截：种子 %s 当前处于做种保护状态 (%s，做种时长=%ds，分享率=%.2f)，如需强制删除请显式传入 allow_seeding=true", hash, task.Status, task.SeedingTime, task.Ratio)), nil
		}
		if deleteFiles && len(eps) > 0 {
			return ErrorResult(fmt.Sprintf("安全拦截：种子 %s 仍被 %d 条剧集记录引用，禁止直接删除磁盘文件", hash, len(eps))), nil
		}
		if pathGuardErr != "" {
			return ErrorResult(fmt.Sprintf("安全拦截：路径防线校验未通过: %s", pathGuardErr)), nil
		}
		if err := dl.Delete(callCtx, hash, deleteFiles); err != nil {
			return ErrorResult(formatDownloadActionError(dl, "删除下载任务", err)), nil
		}
		return jsonResult(map[string]any{
			"dry_run":      false,
			"success":      true,
			"hash":         hash,
			"delete_files": deleteFiles,
			"message":      "下载任务已删除",
		})
	})
}

func (s *Server) registerTestDownloader(deps DownloadToolsDeps) {
	s.RegisterTool(Tool{
		Name:        "test_downloader",
		Description: "测试当前已生效下载器的连通性与响应延迟（严禁传入任何密码/Token/Secret/地址草稿）",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if key, found := containsSensitiveKey(args); found {
			return ErrorResult(fmt.Sprintf("安全拦截：test_downloader 拒收敏感参数 %q，仅支持测试已保存的当前下载器", key)), nil
		}
		for k := range args {
			lk := strings.ToLower(strings.TrimSpace(k))
			switch lk {
			case "host", "url", "username", "user", "category", "type", "use_saved_credentials":
				return ErrorResult(fmt.Sprintf("安全拦截：test_downloader 不接受临时连接参数 %q，仅测试当前已生效下载器", k)), nil
			}
		}
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		start := time.Now()
		ok := dl.IsAvailable(callCtx)
		elapsed := time.Since(start).Milliseconds()
		return jsonResult(map[string]any{
			"success":    ok,
			"name":       dl.Name(),
			"latency_ms": elapsed,
			"message":    fmt.Sprintf("%s 连通性检测完成 (available=%v, %dms)", dl.Name(), ok, elapsed),
		})
	})
}

func (s *Server) registerQBOrphanCleanup(deps DownloadToolsDeps, deleteMu *sync.Mutex, tokens *orphanTokenStore) {
	minZero := floatPtr(0)
	maxOne := floatPtr(1)
	s.RegisterTool(Tool{
		Name:        "qb_orphan_cleanup",
		Description: "受控清理孤儿种子（默认 dry_run=true 并返回 confirm_token；实删需 dry_run=false + confirm=true + confirm_token + hashes）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"dry_run":              {Type: "boolean", Default: true, Description: "默认 true 仅预览"},
				"confirm":              {Type: "boolean", Default: false, Description: "实删二次确认（dry_run=false 时必须为 true）"},
				"confirm_token":        {Type: "string", Description: "由 dry_run=true 预览签发的确认令牌（实删必填）"},
				"hashes":               {Type: "array", Items: &Property{Type: "string"}, Description: "待清理孤儿种子 hash 列表（实删必填）"},
				"category":             {Type: "string", Description: "可选：按分类过滤预览候选"},
				"check_local_files":    {Type: "boolean", Default: false},
				"grace_minutes":        {Type: "integer", Minimum: minZero, Description: "新种子保护宽限期（分钟）"},
				"protect_progress":     {Type: "number", Minimum: minZero, Maximum: maxOne, Description: "高进度保护阈值 (0,1]"},
				"delete_files":         {Type: "boolean", Default: false, Description: "是否同时删除磁盘文件"},
				"confirm_delete_files": {Type: "boolean", Default: false, Description: "delete_files=true 时必须显式确认"},
				"confirm_unmanaged":    {Type: "boolean", Default: false},
				"allow_seeding":        {Type: "boolean", Default: false},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		deleteFiles, err := parseBoolArg(args, "delete_files", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		confirmDeleteFiles, err := parseBoolArg(args, "confirm_delete_files", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		confirmUnmanaged, err := parseBoolArg(args, "confirm_unmanaged", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		allowSeeding, err := parseBoolArg(args, "allow_seeding", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		checkLocal, err := parseBoolArg(args, "check_local_files", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		category, _, err := parseStringArg(args, "category")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		category = strings.TrimSpace(category)
		hashes, _, err := parseStringSliceArg(args, "hashes", downloader.MaxOrphanDeleteBatch)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		gracePtr, err := parseOptionalIntPtrArg(args, "grace_minutes")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		protectPtr, err := parseOptionalFloat64Arg(args, "protect_progress")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		if err := requireConfirm(args, dryRun, "qb_orphan_cleanup"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if !dryRun {
			if len(hashes) == 0 {
				return ErrorResult("安全拦截：dry_run=false 时必须显式传入待清理的 hashes 列表"), nil
			}
			confirmToken, _, err := parseStringArg(args, "confirm_token")
			if err != nil {
				return ErrorResult(err.Error()), nil
			}
			if err := tokens.verifyAndConsume(confirmToken, hashes, deleteFiles); err != nil {
				return ErrorResult(err.Error()), nil
			}
		}

		req := core.OrphanCleanupRequest{
			DryRun:             &dryRun,
			Hashes:             hashes,
			DeleteFiles:        deleteFiles,
			ConfirmDeleteFiles: confirmDeleteFiles,
			ConfirmUnmanaged:   confirmUnmanaged,
			AllowSeeding:       allowSeeding,
			CheckLocalFiles:    checkLocal,
			GraceMinutes:       gracePtr,
			ProtectProgress:    protectPtr,
		}

		if !dryRun {
			deleteMu.Lock()
			defer deleteMu.Unlock()
		}
		callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		res, err := downloader.CleanupOrphanTorrents(callCtx, dl, database.DB, req)
		if err != nil {
			return ErrorResult(fmt.Sprintf("孤儿种子清理失败: %s", sanitizeLogLine(err.Error()))), nil
		}
		if dryRun && category != "" {
			filtered := make([]core.OrphanTorrent, 0, len(res.Candidates))
			for _, c := range res.Candidates {
				if strings.EqualFold(strings.TrimSpace(c.Category), category) {
					filtered = append(filtered, c)
				}
			}
			res.Candidates = filtered
		}

		payload := map[string]any{
			"dry_run":           res.DryRun,
			"delete_files":      res.DeleteFiles,
			"connection_status": res.ConnectionStatus,
			"total_torrents":    res.TotalTorrents,
			"orphan_count":      res.OrphanCount,
			"deleted":           res.Deleted,
			"skipped":           res.Skipped,
			"failed":            res.Failed,
			"candidates":        res.Candidates,
			"message":           res.Message,
		}
		if dryRun {
			tok, err := tokens.issue(res.Candidates, deleteFiles)
			if err != nil {
				return ErrorResult(fmt.Sprintf("签发 confirm_token 失败: %v", err)), nil
			}
			payload["confirm_token"] = tok
			payload["token_ttl_seconds"] = int(orphanConfirmTokenTTL.Seconds())
		}
		return jsonResult(payload)
	})
}

func (s *Server) registerSeedCleanupTools(deps DownloadToolsDeps, deleteMu, settingsMu *sync.Mutex) {
	seedProps := map[string]Property{
		"enabled":           {Type: "boolean"},
		"dry_run":           {Type: "boolean"},
		"mode":              {Type: "string", Enum: []string{"watched_and_seeded", "imported_age", "either"}},
		"min_seed_days":     {Type: "number", Minimum: floatPtr(0)},
		"imported_age_days": {Type: "number", Minimum: floatPtr(0)},
		"min_ratio":         {Type: "number", Minimum: floatPtr(0)},
		"delete_files":      {Type: "boolean"},
		"download_roots":    {Type: "array", Items: &Property{Type: "string"}},
		"media_roots":       {Type: "array", Items: &Property{Type: "string"}},
		"interval":          {Type: "string"},
		"max_batch":         {Type: "integer", Minimum: floatPtr(1), Maximum: floatPtr(500)},
	}

	s.RegisterTool(Tool{
		Name:        "get_seed_cleanup_config",
		Description: "读取看完/超期自动清旧种热配置",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		return jsonResult(seedcleanup.LoadConfig(database.DB.WithContext(ctx)))
	})

	s.RegisterTool(Tool{
		Name:        "update_seed_cleanup_config",
		Description: "热更新自动清旧种配置（拒收敏感键）",
		InputSchema: InputSchema{Type: "object", Properties: seedProps},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		upd, err := parseSeedCleanupUpdate(args)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		settingsMu.Lock()
		saved, intervalChanged, err := seedcleanup.SaveConfig(database.DB.WithContext(ctx), upd)
		settingsMu.Unlock()
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if intervalChanged && deps.ReloadIntervals != nil {
			deps.ReloadIntervals()
		}
		return jsonResult(map[string]any{"config": saved, "interval_changed": intervalChanged})
	})

	s.RegisterTool(Tool{
		Name:        "preview_seed_cleanup",
		Description: "强制 dry_run=true 预览看完/超期自动清旧种候选（绝不删除）",
		InputSchema: InputSchema{Type: "object", Properties: seedProps},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		upd, err := parseSeedCleanupUpdate(args)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		dryRun := true
		callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		report, err := seedcleanup.Run(callCtx, database.DB, dl, seedcleanup.RunOptions{
			DryRun:          &dryRun,
			ConfigOverride:  &upd,
			WatchedProvider: deps.WatchedProvider,
		})
		if err != nil {
			return ErrorResult(fmt.Sprintf("清旧种预览失败: %s", sanitizeLogLine(err.Error()))), nil
		}
		return jsonResult(report)
	})

	runProps := make(map[string]Property, len(seedProps)+1)
	for k, v := range seedProps {
		runProps[k] = v
	}
	runProps["confirm"] = Property{Type: "boolean", Default: false, Description: "实删二次确认（dry_run=false 时必须为 true）"}

	s.RegisterTool(Tool{
		Name:        "run_seed_cleanup",
		Description: "执行看完/超期自动清旧种（默认 dry_run=true；实删需 dry_run=false + confirm=true + 持有 DeleteMu）",
		InputSchema: InputSchema{Type: "object", Properties: runProps},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		dl := unwrapCurrentDownloader(deps.Downloader)
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "run_seed_cleanup"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		upd, err := parseSeedCleanupUpdate(args)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if !dryRun {
			deleteMu.Lock()
			defer deleteMu.Unlock()
		}
		callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		report, err := seedcleanup.Run(callCtx, database.DB, dl, seedcleanup.RunOptions{
			DryRun:          &dryRun,
			ConfigOverride:  &upd,
			WatchedProvider: deps.WatchedProvider,
		})
		if err != nil {
			return ErrorResult(fmt.Sprintf("执行清旧种失败: %s", sanitizeLogLine(err.Error()))), nil
		}
		// 保证返回 JSON 格式稳定
		if _, merr := json.Marshal(report); merr != nil {
			return ErrorResult(fmt.Sprintf("序列化清旧种报告失败: %v", merr)), nil
		}
		return jsonResult(report)
	})
}
