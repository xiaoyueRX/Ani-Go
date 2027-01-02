package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

// MediaSyncDeps 模块 D（媒体库双向同步与 Bangumi 联动）依赖注入。
type MediaSyncDeps struct {
	SettingsMu          *sync.Mutex
	ResolveBGMProvider  func() *metadata.BGMTVProvider
	NotifyBGMToken401   func(ctx context.Context, trigger string, st mediasync.BGMTokenStatus, detail string)
	ReloadIntervals     func()
	TryAcquireMediaSync func() (release func(), ok bool)
}

var mediaSyncBlockedCredentialKeys = map[string]bool{
	"token":          true,
	"clear_token":    true,
	"password":       true,
	"clear_password": true,
	"api_key":        true,
	"apikey":         true,
	"secret":         true,
	"cookie":         true,
	"authorization":  true,
	"auth":           true,
	"access_token":   true,
	"bgm_token":      true,
}

func checkMediaSyncNoSensitiveArgs(args map[string]interface{}, toolName string) error {
	if len(args) == 0 {
		return nil
	}
	if key, found := containsSensitiveKey(args); found {
		return fmt.Errorf("安全拦截：%s 拒收敏感凭证参数 %q（请前往 Web UI 管理密钥）", toolName, key)
	}
	for k := range args {
		lk := strings.ToLower(strings.TrimSpace(k))
		if mediaSyncBlockedCredentialKeys[lk] ||
			strings.Contains(lk, "token") ||
			strings.Contains(lk, "pass") ||
			strings.Contains(lk, "secret") ||
			strings.Contains(lk, "api_key") ||
			strings.Contains(lk, "apikey") ||
			strings.Contains(lk, "cookie") {
			return fmt.Errorf("安全拦截：%s 拒收敏感凭证参数 %q（请前往 Web UI 管理密钥）", toolName, k)
		}
	}
	return nil
}

func sanitizeBGMTokenStatus(st mediasync.BGMTokenStatus) mediasync.BGMTokenStatus {
	st.Message = sanitizeLogLine(st.Message)
	st.Error = sanitizeLogLine(st.Error)
	return st
}

func sanitizeMediaSyncReport(report *mediasync.SyncReport) {
	if report == nil || len(report.Errors) == 0 {
		return
	}
	report.Errors = sanitizeLogLines(report.Errors)
}

func parseMediaSyncNonSensitiveUpdate(args map[string]interface{}, toolName string) (mediasync.ConfigUpdate, error) {
	var upd mediasync.ConfigUpdate
	if err := checkMediaSyncNoSensitiveArgs(args, toolName); err != nil {
		return upd, err
	}
	var err error
	if upd.Adapter, err = parseOptionalStringPtrArg(args, "adapter"); err != nil {
		return upd, err
	}
	if upd.URL, err = parseOptionalStringPtrArg(args, "url"); err != nil {
		return upd, err
	}
	if upd.URL != nil && strings.TrimSpace(*upd.URL) != "" {
		if _, err := validateOptionalHTTPURL(*upd.URL); err != nil {
			return upd, fmt.Errorf("url 无效: %w", err)
		}
	}
	if upd.Username, err = parseOptionalStringPtrArg(args, "username"); err != nil {
		return upd, err
	}
	if upd.UserID, err = parseOptionalStringPtrArg(args, "user_id"); err != nil {
		return upd, err
	}
	if upd.SQLitePath, err = parseOptionalStringPtrArg(args, "sqlite_path"); err != nil {
		return upd, err
	}
	if upd.WatchedThreshold, err = parseOptionalFloat64Arg(args, "watched_threshold"); err != nil {
		return upd, err
	}
	if upd.SyncEnabled, err = parseOptionalBoolPtrArg(args, "sync_enabled"); err != nil {
		return upd, err
	}
	if upd.SyncDirection, err = parseOptionalStringPtrArg(args, "sync_direction"); err != nil {
		return upd, err
	}
	if upd.SyncInterval, err = parseOptionalStringPtrArg(args, "sync_interval"); err != nil {
		return upd, err
	}
	if upd.BGMTokenCheckInterval, err = parseOptionalStringPtrArg(args, "bgm_token_check_interval"); err != nil {
		return upd, err
	}
	return upd, nil
}

func isBGMToken401(st mediasync.BGMTokenStatus) bool {
	return st.Status == mediasync.BGMTokenStatusExpired && st.HTTPStatus == http.StatusUnauthorized
}

// RegisterMediaSyncTools 注册模块 D 全部 7 个媒体库双向同步与 Bangumi 联动工具。
func (s *Server) RegisterMediaSyncTools(deps MediaSyncDeps) {
	settingsMu := resolveDownloadMutex(deps.SettingsMu)
	var fallbackRunning atomic.Bool
	tryAcquire := deps.TryAcquireMediaSync
	if tryAcquire == nil {
		tryAcquire = func() (func(), bool) {
			if !fallbackRunning.CompareAndSwap(false, true) {
				return nil, false
			}
			return func() { fallbackRunning.Store(false) }, true
		}
	}

	s.RegisterTool(Tool{
		Name:        "bgm_token_status",
		Description: "查询 Bangumi Access Token 守护状态（脱敏，绝不回传明文 Token）",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		var provider *metadata.BGMTVProvider
		if deps.ResolveBGMProvider != nil {
			provider = deps.ResolveBGMProvider()
		}
		hasToken := provider != nil && provider.HasUserToken()
		st := sanitizeBGMTokenStatus(mediasync.LoadBGMTokenStatus(database.DB, hasToken))
		resp := struct {
			mediasync.BGMTokenStatus
			AuthCooldownActive       bool  `json:"auth_cooldown_active,omitempty"`
			AuthCooldownRemainingSec int64 `json:"auth_cooldown_remaining_sec,omitempty"`
			AuthCooldownStep         int   `json:"auth_cooldown_step,omitempty"`
		}{
			BGMTokenStatus: st,
		}
		if provider != nil {
			if active, rem, _ := provider.AuthCooldownStatus(); active {
				resp.AuthCooldownActive = true
				remSec := int64(rem.Round(time.Second) / time.Second)
				if remSec < 1 {
					remSec = 1
				}
				resp.AuthCooldownRemainingSec = remSec
				resp.AuthCooldownStep = provider.AuthCooldownStep()
			}
		}
		return jsonResult(resp)
	})

	s.RegisterTool(Tool{
		Name:        "bgm_token_check",
		Description: "立即校验已保存的 Bangumi Access Token 有效性（刻意不接收 token 参数，防明文泄露）",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if err := checkMediaSyncNoSensitiveArgs(args, "bgm_token_check"); err != nil {
			return ErrorResult(err.Error()), nil
		}
		if len(args) > 0 {
			return ErrorResult("安全拦截：bgm_token_check 不接受任何参数，仅校验已保存的 Bangumi Token"), nil
		}
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		if deps.ResolveBGMProvider == nil {
			return ErrorResult("Bangumi 元数据提供方未配置"), nil
		}
		provider := deps.ResolveBGMProvider()
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		st := sanitizeBGMTokenStatus(mediasync.CheckBGMToken(callCtx, database.DB, provider, "mcp_manual"))
		if isBGMToken401(st) && deps.NotifyBGMToken401 != nil {
			deps.NotifyBGMToken401(callCtx, "mcp_manual", st, "")
		}
		return jsonResult(st)
	})

	s.RegisterTool(Tool{
		Name:        "get_mediasync_config",
		Description: "读取媒体服务器适配器与双向同步脱敏配置视图",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		view := mediasync.LoadConfig(database.DB).ToView(database.DB)
		sanitizeMediaSyncReport(view.LastReport)
		return jsonResult(view)
	})

	s.RegisterTool(Tool{
		Name:        "update_mediasync_config",
		Description: "热更新媒体服务器双向同步非敏感配置项（拒绝写入 token/password/api_key）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"adapter":                  {Type: "string", Enum: []string{"disabled", "fnmedia", "emby", "jellyfin"}, Description: "媒体服务器适配器类型"},
				"url":                      {Type: "string", Description: "媒体服务器 HTTP/HTTPS 地址"},
				"username":                 {Type: "string", Description: "媒体服务器用户名（非密钥）"},
				"user_id":                  {Type: "string", Description: "目标用户 ID"},
				"sqlite_path":              {Type: "string", Description: "fnmedia 只读 SQLite 路径"},
				"watched_threshold":        {Type: "number", Minimum: floatPtr(1), Maximum: floatPtr(100), Description: "已看判定进度阈值 (1-100)"},
				"sync_enabled":             {Type: "boolean", Description: "是否启用自动双向同步"},
				"sync_direction":           {Type: "string", Enum: []string{"bidirectional", "push"}, Description: "同步方向"},
				"sync_interval":            {Type: "string", Description: "同步周期，例如 30m 或 1h"},
				"bgm_token_check_interval": {Type: "string", Description: "Bangumi Token 巡检周期，例如 6h"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		upd, err := parseMediaSyncNonSensitiveUpdate(args, "update_mediasync_config")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		settingsMu.Lock()
		saved, intervalChanged, err := mediasync.SaveConfig(database.DB, upd)
		settingsMu.Unlock()
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		if intervalChanged && deps.ReloadIntervals != nil {
			deps.ReloadIntervals()
		}
		view := saved.ToView(database.DB)
		sanitizeMediaSyncReport(view.LastReport)
		return jsonResult(view)
	})

	s.RegisterTool(Tool{
		Name:        "test_mediasync_connection",
		Description: "测试媒体服务器适配器连通性（可选覆盖非敏感字段，拒收密码/Token/API Key）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"adapter":           {Type: "string", Enum: []string{"disabled", "fnmedia", "emby", "jellyfin"}},
				"url":               {Type: "string"},
				"username":          {Type: "string"},
				"user_id":           {Type: "string"},
				"sqlite_path":       {Type: "string"},
				"watched_threshold": {Type: "number", Minimum: floatPtr(1), Maximum: floatPtr(100)},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		upd, err := parseMediaSyncNonSensitiveUpdate(args, "test_mediasync_connection")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		effective, _, err := mediasync.MergeConfigUpdate(mediasync.LoadConfig(database.DB), upd)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		adapter, err := mediasync.NewAdapter(effective, nil)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		res := adapter.TestConnection(callCtx)
		res.Message = sanitizeLogLine(res.Message)
		return jsonResult(res)
	})

	s.RegisterTool(Tool{
		Name:        "run_mediasync",
		Description: "手动触发一次媒体服务器与 Bangumi 双向同步（受并发锁保护）",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{}},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		release, ok := tryAcquire()
		if !ok {
			return ErrorResult("双向同步正在执行中，请稍后再试"), nil
		}
		if release != nil {
			defer release()
		}
		cfg := mediasync.LoadConfig(database.DB)
		adapter, err := mediasync.NewAdapter(cfg, nil)
		if err != nil {
			return ErrorResult(sanitizeLogLine(err.Error())), nil
		}
		var provider mediasync.BGMClient
		if deps.ResolveBGMProvider != nil {
			if p := deps.ResolveBGMProvider(); p != nil {
				provider = p
			}
		}
		callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		report, runErr := mediasync.RunSync(callCtx, database.DB, cfg, adapter, provider)
		sanitizeMediaSyncReport(&report)
		if report.BGMTokenStatus == mediasync.BGMTokenStatusExpired && deps.NotifyBGMToken401 != nil {
			st := sanitizeBGMTokenStatus(mediasync.LoadBGMTokenStatus(database.DB, provider != nil && provider.HasUserToken()))
			if isBGMToken401(st) || st.Status == mediasync.BGMTokenStatusExpired {
				deps.NotifyBGMToken401(callCtx, "mcp_media_sync", st, strings.Join(report.Errors, "; "))
			}
		}
		if runErr != nil {
			return jsonResult(map[string]any{
				"error":  sanitizeLogLine(runErr.Error()),
				"report": report,
			})
		}
		return jsonResult(report)
	})

	s.RegisterTool(Tool{
		Name:        "list_mediasync_history",
		Description: "查询最近的媒体库双向同步历史记录",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"limit": {Type: "integer", Default: 50, Minimum: floatPtr(1), Maximum: floatPtr(200), Description: "返回条数上限 (1-200)"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 50, 1, 200, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rows, err := mediasync.ListHistory(database.DB, limit)
		if err != nil {
			return ErrorResult("读取同步历史失败"), nil
		}
		return jsonResult(map[string]any{
			"items": rows,
			"total": len(rows),
		})
	})
}
