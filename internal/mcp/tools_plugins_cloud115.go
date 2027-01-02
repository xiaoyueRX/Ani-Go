package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"gorm.io/gorm/clause"
)

// PluginsCloud115Deps 模块 E（插件扩展与 115 网盘 STRM）依赖注入。
type PluginsCloud115Deps struct {
	PluginManager    *plugin.Manager
	PluginReloadMu   *sync.Mutex
	SettingsMu       *sync.Mutex
	ReloadNotifiers  func()
	ReloadIntervals  func()
	StrmPathResolver cloud115.StrmPathResolver
	TaskParser       core.TaskParser
}

type cloud115TaskClient interface {
	Add(context.Context, string, string) error
	List(context.Context, string, int) (cloud115.TaskPage, error)
}

type cloud115VideoCollector interface {
	CollectTaskVideos(context.Context, string, string) ([]cloud115.CloudFile, error)
}

func resolveCloud115Client(ctx context.Context, mgr *plugin.Manager) (cloud115TaskClient, plugin.PluginContext, string, context.Context, func(), error) {
	if mgr == nil {
		return nil, nil, "", nil, nil, errors.New("插件管理器不可用")
	}
	_, pctx, _ := mgr.PanelSnapshot(plugin.Cloud115ID)
	if pctx == nil {
		return nil, nil, "", nil, nil, errors.New("请先启用 115 云下载插件")
	}
	service, _ := pctx.GetService(plugin.Cloud115Service)
	client, ok := service.(cloud115TaskClient)
	if !ok || pctx.Context().Err() != nil {
		return nil, nil, "", nil, nil, errors.New("115 云下载插件未就绪")
	}
	callCtx, cancel := context.WithCancel(ctx)
	lifetime := pctx.Context()
	stop := context.AfterFunc(lifetime, cancel)
	if lifetime.Err() != nil {
		cancel()
	}
	cleanup := func() {
		stop()
		cancel()
	}
	cred, err := mgr.AccessPanelCredential(callCtx, pctx, nil)
	if err != nil {
		cleanup()
		return nil, nil, "", nil, nil, mapPanelStorageErr(err)
	}
	if cred.Token == "" {
		cleanup()
		return nil, nil, "", nil, nil, errors.New("请先配置 115 开放平台访问令牌")
	}
	return client, pctx, cred.Token, callCtx, cleanup, nil
}

func mapPanelStorageErr(err error) error {
	switch {
	case errors.Is(err, plugin.ErrPanelCredentialReadOnly):
		return errors.New("凭据由环境变量配置，请在部署环境中修改")
	case errors.Is(err, plugin.ErrPanelInactive), errors.Is(err, context.Canceled):
		return errors.New("插件面板已停用")
	default:
		return errors.New("访问插件凭据失败")
	}
}

func mapCloud115UpstreamErr(err error) string {
	switch {
	case errors.Is(err, cloud115.ErrUnauthorized):
		return "115 授权无效或已过期，请检查权限并更新访问令牌"
	case errors.Is(err, cloud115.ErrRateLimited):
		return "115 请求频率受限，请稍后重试"
	case errors.Is(err, context.Canceled):
		return "115 请求已取消，重新提交前请先刷新云端任务"
	default:
		return "115 暂未确认请求成功，请检查云端任务、离线配额及服务状态"
	}
}

func loadMCPStrmConfig() (cloud115.StrmConfig, error) {
	cfg := cloud115.DefaultStrmConfig()
	if database.DB == nil {
		return cfg, nil
	}
	if raw, ok, err := database.GetSettingOptional(database.DB, cloud115.SettingKeyStrmConfig); err == nil && ok && strings.TrimSpace(raw) != "" {
		return cloud115.ParseAndValidateStrmConfigJSON(raw)
	}
	return cfg, nil
}

// RegisterPluginsCloud115Tools 注册模块 E 全部 7 个插件扩展与 115 网盘 STRM 工具。
// 严禁暴露 panel/credential 与 cloud-115/config 凭证读写接口。
func (s *Server) RegisterPluginsCloud115Tools(deps PluginsCloud115Deps) {
	reloadMu := resolveDownloadMutex(deps.PluginReloadMu)
	settingsMu := resolveDownloadMutex(deps.SettingsMu)

	s.RegisterTool(Tool{
		Name:        "reload_plugins",
		Description: "安全重载所有插件与通知器，返回脱敏后的插件数量与状态摘要",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (res *ToolCallResult, retErr error) {
		if deps.PluginManager == nil {
			return ErrorResult("插件管理器未配置"), nil
		}
		reloadMu.Lock()
		defer reloadMu.Unlock()
		defer func() {
			if r := recover(); r != nil {
				res = ErrorResult("插件重载过程发生异常，已隔离保护")
				retErr = nil
			}
		}()
		if err := deps.PluginManager.Load(); err != nil {
			return ErrorResult("插件重载失败"), nil
		}
		if deps.ReloadNotifiers != nil {
			deps.ReloadNotifiers()
		}
		plugins := deps.PluginManager.GetPluginList()
		summary := make([]map[string]any, 0, len(plugins))
		for _, p := range plugins {
			state, _ := deps.PluginManager.GetPluginStatus(p.ID)
			summary = append(summary, map[string]any{
				"id":      p.ID,
				"name":    p.Name,
				"version": p.Version,
				"enabled": deps.PluginManager.IsPluginEnabled(p.ID),
				"state":   string(state),
			})
		}
		return jsonResult(map[string]any{
			"reloaded": true,
			"count":    len(summary),
			"plugins":  summary,
		})
	})

	s.RegisterTool(Tool{
		Name:        "run_plugin_panel_action",
		Description: "执行指定插件面板已声明的操作（内部取凭证，绝不回传明文凭证或上游错误原文）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"plugin_id":    {Type: "string", Description: "插件 ID"},
				"action":       {Type: "string", Description: "面板声明的操作 ID"},
				"input":        {Type: "string", Description: "可选操作输入"},
				"page":         {Type: "integer", Default: 1, Minimum: floatPtr(1), Description: "可选页码（仅 tasks 结果操作）"},
				"placement":    {Type: "string", Description: "可选入口位置（需与 expected_url 同传）"},
				"expected_url": {Type: "string", Description: "可选已确认的目标 URL（需与 placement 同传）"},
			},
			Required: []string{"plugin_id", "action"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.PluginManager == nil {
			return ErrorResult("插件管理器不可用"), nil
		}
		pluginID, _, err := parseStringArg(args, "plugin_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		pluginID = strings.TrimSpace(pluginID)
		actionID, _, err := parseStringArg(args, "action")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		actionID = strings.TrimSpace(actionID)
		if pluginID == "" || actionID == "" {
			return ErrorResult("plugin_id 和 action 不能为空"), nil
		}
		info, scope, found := deps.PluginManager.PanelSnapshot(pluginID)
		if !found || info.Panel == nil {
			return ErrorResult("未找到插件面板"), nil
		}
		if scope == nil || scope.Context().Err() != nil {
			return ErrorResult("插件面板当前不可用，请检查插件运行状态"), nil
		}
		var selected *plugin.PanelAction
		for i := range info.Panel.Actions {
			if info.Panel.Actions[i].ID == actionID {
				selected = &info.Panel.Actions[i]
				break
			}
		}
		if selected == nil {
			return ErrorResult("插件未声明此操作"), nil
		}

		placement, hasPlacement, err := parseStringArg(args, "placement")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		expectedURL, hasExpectedURL, err := parseStringArg(args, "expected_url")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if hasPlacement || hasExpectedURL {
			if placement != plugin.SearchResultPlacement || !hasExpectedURL {
				return ErrorResult("请同时提供搜索入口和已确认的插件目标"), nil
			}
			if placement != selected.Placement || expectedURL != info.URL {
				return ErrorResult("插件目标或操作已变更，请重新选择"), nil
			}
		}
		page, hasPage, err := parseBoundedIntArg(args, "page", 1, 1, 100000, false)
		if err != nil {
			return ErrorResult("操作输入或页码无效"), nil
		}
		if hasPage && selected.Result != "tasks" {
			return ErrorResult("此操作不接受页码"), nil
		}
		input, _, err := parseStringArg(args, "input")
		if err != nil {
			return ErrorResult("操作输入或页码无效"), nil
		}
		input = strings.TrimSpace(input)
		if selected.ValidateInput(input, page) != nil {
			return ErrorResult("操作输入或页码无效"), nil
		}
		runner, ready := plugin.LocalPanelRunner(scope)
		if !ready {
			return ErrorResult("插件操作尚未就绪"), nil
		}
		callCtx, cancel := context.WithCancel(ctx)
		lifetime := scope.Context()
		stop := context.AfterFunc(lifetime, cancel)
		if lifetime.Err() != nil {
			cancel()
		}
		defer func() {
			stop()
			cancel()
		}()
		var token string
		if info.Panel.Credential != nil {
			cred, err := deps.PluginManager.AccessPanelCredential(callCtx, scope, nil)
			if err != nil {
				return ErrorResult(mapPanelStorageErr(err).Error()), nil
			}
			token = cred.Token
			if token == "" && info.Panel.Credential.Required {
				return ErrorResult("请先配置插件凭据"), nil
			}
		}
		if callCtx.Err() != nil || scope.Context().Err() != nil {
			return ErrorResult("插件面板已停用"), nil
		}
		result, err := runner.Run(callCtx, *selected, token, input, page)
		if err == nil {
			err = result.Validate(selected.Result, token)
		}
		if callCtx.Err() != nil || scope.Context().Err() != nil {
			return ErrorResult("插件面板已停用"), nil
		}
		switch {
		case err == nil:
			return jsonResult(result)
		case errors.Is(err, plugin.ErrPanelInput):
			return ErrorResult("插件操作参数无效"), nil
		case errors.Is(err, plugin.ErrPanelUnauthorized):
			return ErrorResult("插件授权无效或已过期"), nil
		case errors.Is(err, plugin.ErrPanelRateLimited):
			return ErrorResult("插件请求频率受限"), nil
		default:
			return ErrorResult("插件服务未确认操作成功"), nil
		}
	})

	s.RegisterTool(Tool{
		Name:        "cloud115_list_tasks",
		Description: "查询 115 网盘离线下载任务列表（只读，内部取令牌）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"page": {Type: "integer", Default: 1, Minimum: floatPtr(1), Description: "页码（>=1）"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		page, _, err := parseBoundedIntArg(args, "page", 1, 1, 100000, false)
		if err != nil {
			return ErrorResult("页码必须是正整数"), nil
		}
		client, _, token, callCtx, cleanup, err := resolveCloud115Client(ctx, deps.PluginManager)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		defer cleanup()
		callCtx, cancel := context.WithTimeout(callCtx, 20*time.Second)
		defer cancel()
		tasks, err := client.List(callCtx, token, page)
		if err != nil {
			return ErrorResult(mapCloud115UpstreamErr(err)), nil
		}
		return jsonResult(tasks)
	})

	s.RegisterTool(Tool{
		Name:        "cloud115_add_task",
		Description: "向 115 网盘提交离线磁力任务（配额操作：默认 dry_run=true 预校验，实提交需 dry_run=false && confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"magnet":  {Type: "string", Description: "合法 BitTorrent 磁力链接"},
				"dry_run": {Type: "boolean", Default: true, Description: "默认 true 仅校验磁链不消耗配额"},
				"confirm": {Type: "boolean", Default: false, Description: "实提交时必须为 true"},
			},
			Required: []string{"magnet"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		magnet, _, err := parseStringArg(args, "magnet")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		magnet = strings.TrimSpace(magnet)
		if cloud115.ValidateMagnet(magnet) != nil {
			return ErrorResult("请输入有效的 BitTorrent 磁力链接"), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "115 网盘离线任务提交"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if dryRun {
			return jsonResult(map[string]any{
				"dry_run":   true,
				"valid":     true,
				"submitted": false,
				"message":   "dry-run 预校验通过，未提交 115 离线任务；实提交请传 dry_run=false 且 confirm=true",
			})
		}
		client, _, token, callCtx, cleanup, err := resolveCloud115Client(ctx, deps.PluginManager)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		defer cleanup()
		callCtx, cancel := context.WithTimeout(callCtx, 20*time.Second)
		defer cancel()
		if err := client.Add(callCtx, token, magnet); err != nil {
			return ErrorResult(mapCloud115UpstreamErr(err)), nil
		}
		return jsonResult(map[string]any{
			"dry_run":   false,
			"submitted": true,
		})
	})

	s.RegisterTool(Tool{
		Name:        "cloud115_get_strm_config",
		Description: "读取 115 网盘 .strm 输出规则与自动导出状态摘要",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		cfg, err := loadMCPStrmConfig()
		degraded := false
		if err != nil {
			cfg = cloud115.DefaultStrmConfig()
			degraded = true
		}
		return jsonResult(map[string]any{
			"config":      cfg,
			"degraded":    degraded,
			"auto_status": cloud115.LoadStrmAutoState(database.DB).Summary(cloud115.MaxAutoExportRetries),
		})
	})

	s.RegisterTool(Tool{
		Name:        "cloud115_update_strm_config",
		Description: "更新 115 网盘 .strm 输出规则配置（拒绝任何敏感凭证键）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"config": {
					Type:        "object",
					Description: "StrmConfig 配置对象（enabled, preset, base_prefix, url_template, strip_prefix, output_dir, url_encode, overwrite, auto_export, auto_export_interval_minutes, refresh_media_library）",
				},
			},
			Required: []string{"config"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库不可用"), nil
		}
		rawCfg, exists := args["config"]
		if !exists || rawCfg == nil {
			return ErrorResult("缺少参数 config"), nil
		}
		cfgMap, ok := rawCfg.(map[string]any)
		if !ok {
			return ErrorResult("参数 config 必须是对象"), nil
		}
		if key, found := containsSensitiveKey(cfgMap); found {
			return ErrorResult(fmt.Sprintf("安全拦截：cloud115_update_strm_config 拒收敏感键 %q", key)), nil
		}
		rawJSON, err := json.Marshal(cfgMap)
		if err != nil {
			return ErrorResult("序列化 .strm 配置失败"), nil
		}
		var req cloud115.StrmConfig
		dec := json.NewDecoder(strings.NewReader(string(rawJSON)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			return ErrorResult(fmt.Sprintf("无效的 .strm 配置字段: %v", err)), nil
		}
		norm, err := cloud115.NormalizeAndValidateStrmConfig(req)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		encoded, err := json.Marshal(norm)
		if err != nil {
			return ErrorResult("序列化 .strm 配置失败"), nil
		}
		settingsMu.Lock()
		err = database.DB.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&database.Setting{
			Key:   cloud115.SettingKeyStrmConfig,
			Value: string(encoded),
		}).Error
		settingsMu.Unlock()
		if err != nil {
			return ErrorResult("保存 .strm 配置失败"), nil
		}
		if deps.ReloadIntervals != nil {
			deps.ReloadIntervals()
		}
		return jsonResult(map[string]any{
			"config":      norm,
			"auto_status": cloud115.LoadStrmAutoState(database.DB).Summary(cloud115.MaxAutoExportRetries),
		})
	})

	s.RegisterTool(Tool{
		Name:        "cloud115_export_strm",
		Description: "导出 115 已完成任务为 .strm 文件（默认 dry_run=true 预览，实写需 dry_run=false && confirm=true）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"info_hash": {Type: "string", Description: "115 任务 InfoHash（与 file_id 至少填一个）"},
				"file_id":   {Type: "string", Description: "115 云端目录/文件 ID"},
				"task_name": {Type: "string", Description: "可选任务名称"},
				"dry_run":   {Type: "boolean", Default: true, Description: "默认 true 仅预览输出路径，不写磁盘"},
				"confirm":   {Type: "boolean", Default: false, Description: "实写磁盘时必须为 true"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		infoHash, _, err := parseStringArg(args, "info_hash")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		fileID, _, err := parseStringArg(args, "file_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		taskName, _, err := parseStringArg(args, "task_name")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if err := requireConfirm(args, dryRun, "115 网盘 .strm 文件写入导出"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		req := cloud115.StrmExportRequest{
			InfoHash: strings.TrimSpace(infoHash),
			FileID:   strings.TrimSpace(fileID),
			TaskName: strings.TrimSpace(taskName),
			DryRun:   dryRun,
		}
		if req.FileID == "" && req.InfoHash == "" {
			return ErrorResult("请提供 115 任务的 info_hash 或 file_id"), nil
		}

		cfg, cfgErr := loadMCPStrmConfig()
		if cfgErr != nil {
			cfg = cloud115.DefaultStrmConfig()
		}
		if !cfg.Enabled && !req.DryRun {
			return ErrorResult("请先启用并保存 115 .strm 输出配置"), nil
		}
		if req.DryRun {
			if _, err := cloud115.NormalizeAndValidateStrmConfig(cloud115.StrmConfig{
				Enabled:     true,
				Preset:      cfg.Preset,
				BasePrefix:  cfg.BasePrefix,
				URLTemplate: cfg.URLTemplate,
				StripPrefix: cfg.StripPrefix,
				OutputDir:   cfg.OutputDir,
				URLEncode:   cfg.URLEncode,
				Overwrite:   cfg.Overwrite,
			}); err != nil {
				return ErrorResult(sanitizeLogLine(err.Error())), nil
			}
		}

		client, _, token, callCtx, cleanup, err := resolveCloud115Client(ctx, deps.PluginManager)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		defer cleanup()
		collector, ok := client.(cloud115VideoCollector)
		if !ok {
			return ErrorResult("当前 115 客户端不支持云端文件列表读取"), nil
		}
		if req.FileID == "" {
			found := false
			for page := 1; page <= cloud115.MaxTaskScanPages; page++ {
				list, lerr := client.List(callCtx, token, page)
				if lerr != nil {
					return ErrorResult(mapCloud115UpstreamErr(lerr)), nil
				}
				for _, task := range list.Tasks {
					if strings.EqualFold(strings.TrimSpace(task.InfoHash), req.InfoHash) {
						if task.Status != "completed" {
							return ErrorResult("该 115 离线任务尚未完成，暂不能生成 .strm"), nil
						}
						req.FileID = strings.TrimSpace(task.FileID)
						if req.TaskName == "" {
							req.TaskName = task.Name
						}
						found = true
						break
					}
				}
				if found || list.PageCount <= page {
					break
				}
			}
			if !found {
				return ErrorResult("未在 115 云端任务列表中找到该任务"), nil
			}
			if req.FileID == "" {
				return ErrorResult("该 115 任务未返回云端 file_id，请检查云盘目录"), nil
			}
		}

		videos, err := collector.CollectTaskVideos(callCtx, token, req.FileID)
		if err != nil {
			return ErrorResult(mapCloud115UpstreamErr(err)), nil
		}
		if len(videos) == 0 {
			emptyRes := cloud115.StrmExportResult{
				DryRun:   req.DryRun,
				TaskName: req.TaskName,
				FileID:   req.FileID,
				Total:    0,
				Items:    []cloud115.StrmItemResult{},
			}
			if !req.DryRun && database.DB != nil {
				task := cloud115.Task{InfoHash: req.InfoHash, FileID: req.FileID, Name: req.TaskName, Status: "completed"}
				_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
					st.RecordExported(task, emptyRes, time.Now().UTC())
				})
			}
			return jsonResult(emptyRes)
		}

		result, err := cloud115.ExportStrmFiles(callCtx, cfg, deps.StrmPathResolver, deps.TaskParser, req, videos)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		if !req.DryRun && database.DB != nil {
			now := time.Now().UTC()
			var refreshAttempted, refreshed bool
			var refreshErr string
			if result.Generated > 0 && cfg.RefreshMediaLibrary {
				refreshAttempted = true
				msCfg := mediasync.LoadConfig(database.DB)
				rctx, rcancel := context.WithTimeout(callCtx, 15*time.Second)
				var rerr error
				refreshed, rerr = mediasync.TriggerLibraryRefresh(rctx, msCfg, nil)
				rcancel()
				if rerr != nil {
					result.MediaLibraryError = sanitizeLogLine(rerr.Error())
					refreshErr = result.MediaLibraryError
				} else if refreshed {
					result.MediaLibraryRefreshed = true
				}
			}
			if result.Failed > 0 || result.Generated > 0 || result.Skipped > 0 {
				task := cloud115.Task{InfoHash: req.InfoHash, FileID: req.FileID, Name: req.TaskName, Status: "completed"}
				_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
					if result.Failed > 0 {
						st.RecordFailure(task, fmt.Sprintf("部分视频导出失败 (%d/%d)", result.Failed, result.Total), now)
					} else {
						st.RecordExported(task, result, now)
					}
					if refreshAttempted {
						if refreshErr != "" {
							st.LastRefreshed = false
							st.LastRefreshError = refreshErr
						} else if refreshed {
							st.LastRefreshed = true
							st.LastRefreshAt = now.Format(time.RFC3339)
							st.LastRefreshError = ""
						}
					}
				})
			}
		}
		return jsonResult(result)
	})
}
