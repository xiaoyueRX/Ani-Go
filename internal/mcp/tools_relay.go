package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/relay"
)

// RelayDeps 模块 D2（远程中转 Remote Relay）依赖注入。
type RelayDeps struct {
	Manager *relay.Manager
}

var relayBlockedCredentialKeys = map[string]bool{
	"remote_qb_pass":            true,
	"clear_remote_qb_pass":      true,
	"remote_qb_pass_configured": true,
	"transfer_pass":             true,
	"clear_transfer_pass":       true,
	"transfer_pass_configured":  true,
	"ssh_key_path":              true,
	"password":                  true,
	"pass":                      true,
	"token":                     true,
	"secret":                    true,
	"key":                       true,
	"api_key":                   true,
	"apikey":                    true,
	"cookie":                    true,
}

func checkRelayNoSensitiveArgs(args map[string]interface{}, toolName string) error {
	if len(args) == 0 {
		return nil
	}
	if key, found := containsSensitiveKey(args); found {
		return fmt.Errorf("安全拦截：%s 拒收敏感凭证参数 %q（请前往 Web UI 管理密钥）", toolName, key)
	}
	for k := range args {
		lk := strings.ToLower(strings.TrimSpace(k))
		if relayBlockedCredentialKeys[lk] ||
			strings.Contains(lk, "pass") ||
			strings.Contains(lk, "secret") ||
			strings.Contains(lk, "token") ||
			strings.Contains(lk, "key") ||
			strings.Contains(lk, "cookie") {
			return fmt.Errorf("安全拦截：%s 拒收敏感参数 %q（请前往 Web UI 管理凭证）", toolName, k)
		}
	}
	return nil
}

func sanitizeRelayTestResult(res relay.TestResult) relay.TestResult {
	res.Message = sanitizeLogLine(res.Message)
	res.RemoteQB.Error = sanitizeLogLine(res.RemoteQB.Error)
	res.Transfer.Error = sanitizeLogLine(res.Transfer.Error)
	return res
}

func parseRelayNonSensitiveUpdate(args map[string]interface{}) (relay.ConfigUpdate, error) {
	var upd relay.ConfigUpdate
	if err := checkRelayNoSensitiveArgs(args, "update_relay_config"); err != nil {
		return upd, err
	}
	var err error
	if upd.Enabled, err = parseOptionalBoolPtrArg(args, "enabled"); err != nil {
		return upd, err
	}
	if upd.DryRun, err = parseOptionalBoolPtrArg(args, "dry_run"); err != nil {
		return upd, err
	}
	if upd.RemoteQBURL, err = parseOptionalStringPtrArg(args, "remote_qb_url"); err != nil {
		return upd, err
	}
	if upd.RemoteQBURL != nil && strings.TrimSpace(*upd.RemoteQBURL) != "" {
		if _, err := validateOptionalHTTPURL(*upd.RemoteQBURL); err != nil {
			return upd, fmt.Errorf("remote_qb_url 无效: %w", err)
		}
	}
	if upd.RemoteQBUser, err = parseOptionalStringPtrArg(args, "remote_qb_user"); err != nil {
		return upd, err
	}
	if upd.RemoteQBCategory, err = parseOptionalStringPtrArg(args, "remote_qb_category"); err != nil {
		return upd, err
	}
	if upd.MinSpeedKBps, err = parseOptionalIntPtrArg(args, "min_speed_kbps"); err != nil {
		return upd, err
	}
	if upd.StallMinutes, err = parseOptionalIntPtrArg(args, "stall_minutes"); err != nil {
		return upd, err
	}
	if upd.MaxConcurrent, err = parseOptionalIntPtrArg(args, "max_concurrent"); err != nil {
		return upd, err
	}
	if upd.TransferMode, err = parseOptionalStringPtrArg(args, "transfer_mode"); err != nil {
		return upd, err
	}
	if upd.TransferBaseURL, err = parseOptionalStringPtrArg(args, "transfer_base_url"); err != nil {
		return upd, err
	}
	if upd.TransferBaseURL != nil && strings.TrimSpace(*upd.TransferBaseURL) != "" {
		if _, err := validateOptionalHTTPURL(*upd.TransferBaseURL); err != nil {
			return upd, fmt.Errorf("transfer_base_url 无效: %w", err)
		}
	}
	if upd.TransferUser, err = parseOptionalStringPtrArg(args, "transfer_user"); err != nil {
		return upd, err
	}
	if upd.SSHHost, err = parseOptionalStringPtrArg(args, "ssh_host"); err != nil {
		return upd, err
	}
	if upd.SSHPort, err = parseOptionalIntPtrArg(args, "ssh_port"); err != nil {
		return upd, err
	}
	if upd.RemoteDir, err = parseOptionalStringPtrArg(args, "remote_dir"); err != nil {
		return upd, err
	}
	if upd.BandwidthLimitKBps, err = parseOptionalIntPtrArg(args, "bandwidth_limit_kbps"); err != nil {
		return upd, err
	}
	if upd.CleanupRemoteAfterVerify, err = parseOptionalBoolPtrArg(args, "cleanup_remote_after_verify"); err != nil {
		return upd, err
	}
	return upd, nil
}

// RegisterRelayTools 注册模块 D2 全部 7 个远程中转工具。
func (s *Server) RegisterRelayTools(deps RelayDeps) {
	s.RegisterTool(Tool{
		Name:        "get_relay_config",
		Description: "读取远程中转热配置（密码字段严格脱敏视图）",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Manager == nil {
			return ErrorResult("远程中转管理器未配置"), nil
		}
		view, err := deps.Manager.GetConfigView()
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(view)
	})

	s.RegisterTool(Tool{
		Name:        "update_relay_config",
		Description: "仅热更新远程中转非敏感配置项（严禁传入任何 password/token/secret/key 字段）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"enabled":                     {Type: "boolean"},
				"dry_run":                     {Type: "boolean"},
				"remote_qb_url":               {Type: "string"},
				"remote_qb_user":              {Type: "string"},
				"remote_qb_category":          {Type: "string"},
				"min_speed_kbps":              {Type: "integer", Minimum: floatPtr(0)},
				"stall_minutes":               {Type: "integer", Minimum: floatPtr(1)},
				"max_concurrent":              {Type: "integer", Minimum: floatPtr(1)},
				"transfer_mode":               {Type: "string", Enum: []string{"http_pull", "webdav", "sftp_rsync"}},
				"transfer_base_url":           {Type: "string"},
				"transfer_user":               {Type: "string"},
				"ssh_host":                    {Type: "string"},
				"ssh_port":                    {Type: "integer", Minimum: floatPtr(1), Maximum: floatPtr(65535)},
				"remote_dir":                  {Type: "string"},
				"bandwidth_limit_kbps":        {Type: "integer", Minimum: floatPtr(0)},
				"cleanup_remote_after_verify": {Type: "boolean"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Manager == nil {
			return ErrorResult("远程中转管理器未配置"), nil
		}
		upd, err := parseRelayNonSensitiveUpdate(args)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		view, err := deps.Manager.UpdateConfig(upd)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(view)
	})

	s.RegisterTool(Tool{
		Name:        "test_relay",
		Description: "测试已保存的远程中转配置连通性（拒收任何密码/密钥/草稿参数）",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if err := checkRelayNoSensitiveArgs(args, "test_relay"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if len(args) > 0 {
			return ErrorResult("安全拦截：test_relay 仅支持测试已保存配置，不接受草稿参数覆盖"), nil
		}
		if deps.Manager == nil {
			return ErrorResult("远程中转管理器未配置"), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		res := sanitizeRelayTestResult(deps.Manager.TestConnectivity(callCtx, nil))
		return jsonResult(res)
	})

	s.RegisterTool(Tool{
		Name:        "list_relay_tasks",
		Description: "查询远程中转任务队列与历史记录",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"status": {Type: "string", Description: "状态过滤（如 all/active/history 或具体状态）"},
				"limit":  {Type: "integer", Minimum: floatPtr(1), Maximum: floatPtr(200)},
				"offset": {Type: "integer", Minimum: floatPtr(0)},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Manager == nil {
			return ErrorResult("远程中转管理器未配置"), nil
		}
		status, _, err := parseStringArg(args, "status")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 50, 1, 200, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, 1000000, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		resp, err := deps.Manager.ListTasks(relay.TaskListFilter{
			Status: strings.TrimSpace(status),
			Limit:  limit,
			Offset: offset,
		})
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(resp)
	})

	s.RegisterTool(Tool{
		Name:        "trigger_relay_scan",
		Description: "手动触发一次慢种扫描（默认 dry_run=true 只读预览，advance=false）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"dry_run": {Type: "boolean", Default: true, Description: "默认 true 仅预览候选慢种"},
				"advance": {Type: "boolean", Default: false, Description: "是否同时推进已有中转任务（默认 false）"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Manager == nil {
			return ErrorResult("远程中转管理器未配置"), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		advance, err := parseBoolArg(args, "advance", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		report, err := deps.Manager.ScanOnce(callCtx, relay.ScanOptions{
			DryRun:  &dryRun,
			Advance: &advance,
		})
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(report)
	})

	s.RegisterTool(Tool{
		Name:        "cancel_relay_task",
		Description: "取消指定的远程中转任务",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"task_id": {Type: "integer", Minimum: floatPtr(1)}},
			Required:   []string{"task_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Manager == nil {
			return ErrorResult("远程中转管理器未配置"), nil
		}
		taskID, err := parseRequiredPositiveUint(args, "task_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		view, err := deps.Manager.CancelTask(callCtx, taskID)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(view)
	})

	s.RegisterTool(Tool{
		Name:        "retry_relay_task",
		Description: "重试指定的失败/已取消远程中转任务",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{"task_id": {Type: "integer", Minimum: floatPtr(1)}},
			Required:   []string{"task_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.Manager == nil {
			return ErrorResult("远程中转管理器未配置"), nil
		}
		taskID, err := parseRequiredPositiveUint(args, "task_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		view, err := deps.Manager.RetryTask(callCtx, taskID)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(view)
	})
}
