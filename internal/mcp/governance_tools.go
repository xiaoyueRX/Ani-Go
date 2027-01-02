package mcp

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

// GovernanceDeps 系统治理工具所需的依赖
type GovernanceDeps struct {
	PluginManager *plugin.Manager
	Downloader    core.Downloader
	Version       string
}

// 插件列表与启停回执使用同一份运行状态；启用开关本身不能证明已启动。
func formatPluginStatus(p plugin.PluginInfo) string {
	switch p.Status {
	case plugin.StateActive:
		return "🟢 运行中 (active)"
	case plugin.StateInactive:
		return "⚪ 已停用 (inactive)"
	case plugin.StateLoading:
		return "🟡 加载中 (loading)"
	case plugin.StateDisposing:
		return "🟠 正在销毁 (disposing)"
	case plugin.StateSuspended:
		status := "🟡 已挂起 (suspended)"
		if len(p.MissingDependencies) > 0 {
			missing := make([]string, 0, len(p.MissingDependencies))
			for _, dep := range p.MissingDependencies {
				missing = append(missing, string(dep))
			}
			status += "，正在等待服务 " + strings.Join(missing, ", ")
		}
		return status
	case plugin.StateError:
		return strings.TrimSpace("🔴 异常 (error) " + sanitizeLogLine(p.Error))
	default:
		return "状态未知"
	}
}

// RegisterGovernanceTools 注册系统与插件治理工具
func (s *Server) RegisterGovernanceTools(deps GovernanceDeps) {
	// 1. list_plugins
	s.RegisterTool(Tool{
		Name:        "list_plugins",
		Description: "查询系统中所有已安装插件的运行状态与基本信息",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.PluginManager == nil {
			return ErrorResult("插件管理器未启用"), nil
		}

		plugins := deps.PluginManager.List()
		if len(plugins) == 0 {
			return TextResult("当前系统没有安装任何插件"), nil
		}

		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("🧩 插件列表 (共 %d 个)：\n\n", len(plugins)))
		for _, p := range plugins {
			pluginType := "内建功能"
			if !p.IsBuiltIn {
				pluginType = "Webhook 联动"
			}
			sb.WriteString(fmt.Sprintf("• **%s** (`%s`) - %s [%s]\n", p.Name, p.ID, formatPluginStatus(p), pluginType))
			if p.Description != "" {
				sb.WriteString(fmt.Sprintf("  描述: %s\n", p.Description))
			}
			if p.Version != "" {
				sb.WriteString(fmt.Sprintf("  版本: v%s\n", p.Version))
			}
			if len(p.Events) > 0 {
				sb.WriteString(fmt.Sprintf("  监听事件: %s\n", strings.Join(p.Events, ", ")))
			}
			if p.URL != "" {
				sb.WriteString(fmt.Sprintf("  目标 Webhook: %s\n", sanitizeLogLine(p.URL)))
			}
			if p.Error != "" && p.Status != plugin.StateError {
				sb.WriteString(fmt.Sprintf("  最近错误: %s\n", sanitizeLogLine(p.Error)))
			}
		}

		return TextResult(sb.String()), nil
	})

	// 2. toggle_plugin
	s.RegisterTool(Tool{
		Name:        "toggle_plugin",
		Description: "远程启用或停用指定插件（及时释放后台资源）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"plugin_id": {
					Type:        "string",
					Description: "插件 ID (例如 extended-notifiers)",
				},
				"enabled": {
					Type:        "boolean",
					Description: "目标状态: true 为启用, false 为停用",
				},
			},
			Required: []string{"plugin_id", "enabled"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.PluginManager == nil {
			return ErrorResult("插件管理器未启用"), nil
		}

		pluginID, hasID, err := parseStringArg(args, "plugin_id")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		pluginID = strings.TrimSpace(pluginID)
		rawEnabled, hasEnabled := args["enabled"]
		enabled, ok := rawEnabled.(bool)
		if !hasID || pluginID == "" || !hasEnabled || !ok {
			return ErrorResult("参数不合法: 需要提供有效的 plugin_id 和布尔型 enabled"), nil
		}

		if err := deps.PluginManager.TogglePlugin(pluginID, enabled); err != nil {
			return ErrorResult(fmt.Sprintf("切换插件状态失败: %s", sanitizeLogLine(err.Error()))), nil
		}

		for _, p := range deps.PluginManager.List() {
			if p.ID == pluginID {
				message := fmt.Sprintf("插件 %s 的当前状态为 %s", pluginID, formatPluginStatus(p))
				if p.Status == plugin.StateError {
					return ErrorResult(message), nil
				}
				return TextResult(message), nil
			}
		}
		return ErrorResult("插件已不在当前清单中"), nil
	})

	// 3. get_system_status
	s.RegisterTool(Tool{
		Name:        "get_system_status",
		Description: "查询 Ani-Go 系统健康指标、内存占用、下载器连通性与版本",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)

		dlStatus := "未配置"
		if deps.Downloader != nil {
			dlCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			if _, err := deps.Downloader.List(dlCtx); err == nil {
				dlStatus = "🟢 连接正常"
			} else {
				dlStatus = fmt.Sprintf("🔴 异常 (%s)", sanitizeLogLine(err.Error()))
			}
			cancel()
		}

		ver := strings.TrimPrefix(strings.TrimSpace(deps.Version), "v")
		if ver == "" {
			ver = defaultServerVersion
		}

		subSummary := "数据库未就绪"
		if database.DB != nil {
			var subCount int64
			if err := database.DB.WithContext(ctx).Model(&database.Subscription{}).Count(&subCount).Error; err != nil {
				subSummary = fmt.Sprintf("查询失败 (%s)", sanitizeLogLine(err.Error()))
			} else {
				subSummary = fmt.Sprintf("%d 部", subCount)
			}
		}

		var sb strings.Builder
		sb.WriteString("🖥️ **Ani-Go 系统健康报告**\n\n")
		sb.WriteString(fmt.Sprintf("- **内核版本**: v%s (纯 Go 单二进制)\n", ver))
		sb.WriteString(fmt.Sprintf("- **当前内存占用 (Alloc)**: %.2f MB\n", float64(m.Alloc)/(1024*1024)))
		sb.WriteString(fmt.Sprintf("- **系统堆内存 (Sys)**: %.2f MB\n", float64(m.Sys)/(1024*1024)))
		sb.WriteString(fmt.Sprintf("- **活跃 Goroutines**: %d\n", runtime.NumGoroutine()))
		sb.WriteString(fmt.Sprintf("- **下载器状态**: %s\n", dlStatus))
		sb.WriteString(fmt.Sprintf("- **当前总订阅数**: %s\n", subSummary))

		return TextResult(sb.String()), nil
	})

	// 4. update_system_config（仅放行安全白名单键，返回值脱敏不回显明文）
	s.RegisterTool(Tool{
		Name:        "update_system_config",
		Description: "更新非敏感系统配置参数（仅允许安全白名单键，如 RSS_INTERVAL, STALL_TIMEOUT_HOURS, TMDB_LANGUAGE, UI_THEME_PACK 等；镜像域名请使用 select_mirror，禁止修改密钥、认证、路径、中转与域名覆盖键）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"key": {
					Type:        "string",
					Description: "安全白名单内的配置项名称，如 RSS_INTERVAL, STALL_TIMEOUT_HOURS, TMDB_LANGUAGE, UI_THEME_PACK 等（禁止修改密钥、认证、路径、中转与域名覆盖键）",
				},
				"value": {
					Type:        "string",
					Description: "配置项的最新取值（回执将脱敏处理，不回显明文）",
				},
			},
			Required: []string{"key", "value"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}

		key, hasKey, err := parseStringArg(args, "key")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		key = strings.TrimSpace(key)
		if !hasKey || key == "" {
			return ErrorResult("配置项 key 不能为空"), nil
		}
		if utf8.RuneCountInString(key) > 128 {
			return ErrorResult("配置项 key 长度不能超过 128 个字符"), nil
		}
		if hasInvalidKeyChars(key) {
			return ErrorResult("配置项 key 包含非法空白或控制字符"), nil
		}

		// 安全隔离：禁止通过 MCP 篡改内部鉴权密钥、凭证、认证、会话、证书、中转、受管路径与域名覆盖键
		if isProtectedConfigKey(key) {
			return ErrorResult(fmt.Sprintf("安全限制：禁止通过 MCP 修改受保护或敏感配置项 %q", key)), nil
		}
		if !isAllowedConfigKey(key) {
			return ErrorResult(fmt.Sprintf("安全限制：配置项 %q 不在 MCP 安全白名单内（镜像域名请使用 select_mirror）", key)), nil
		}

		val, hasVal, err := parseStringArg(args, "value")
		if err != nil || !hasVal {
			return ErrorResult("配置项 value 必须是字符串"), nil
		}
		if utf8.RuneCountInString(val) > 4096 {
			return ErrorResult("配置项 value 长度不能超过 4096 个字符"), nil
		}

		setting := database.Setting{Key: key, Value: val}
		if err := database.DB.WithContext(ctx).Save(&setting).Error; err != nil {
			return ErrorResult(fmt.Sprintf("保存配置失败: %s", sanitizeLogLine(err.Error()))), nil
		}

		return TextResult(fmt.Sprintf("✅ 已更新配置项: %s = [REDACTED] (len=%d)", key, utf8.RuneCountInString(val))), nil
	})

	// 5. qBittorrent 只读健康诊断 & 孤儿种子 dry-run 预览
	s.RegisterQBHealthTools(deps.Downloader)
}
