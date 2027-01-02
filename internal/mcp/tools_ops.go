package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
	"github.com/xiaoyueRX/Ani-Go/internal/update"
)

var (
	defaultOpsMikanMirrors = []string{"mikanani.me", "mikanime.tv", "mikanani.kas.pub"}
	defaultOpsBGMMirrors   = []string{"api.bgm.tv", "api.bangumi.tv", "api.chii.in"}
)

const (
	opsMaxLogScanBytes = 2 * 1024 * 1024 // 2 MiB 尾部日志扫描上限
	opsMaxLogScanLines = 5000
)

// OpsDeps 模块 G（系统运维与排障）依赖注入。
// 严禁暴露 backup download / update execute 等高危或敏感凭证接口。
type OpsDeps struct {
	LogPath             string
	Version             string
	BackupManager       *backup.BackupManager
	PluginManager       *plugin.Manager
	MikanSource         *source.MikanSource
	ResolveBGMProvider  func() *metadata.BGMTVProvider
	GetCacheStats       func() any
	AfterRestoreReload  func(ctx context.Context) error
	SettingsMu          *sync.Mutex
	UpdateManager       *update.Manager
	DefaultMikanMirrors []string
	DefaultBGMMirrors   []string
}

func (d OpsDeps) resolveUpdateManager() *update.Manager {
	if d.UpdateManager != nil {
		return d.UpdateManager
	}
	if update.DefaultManager != nil {
		return update.DefaultManager
	}
	v := strings.TrimSpace(d.Version)
	if v == "" {
		v = defaultServerVersion
	}
	return update.InitManager(v)
}

func (d OpsDeps) resolveVersion() string {
	if v := strings.TrimSpace(d.Version); v != "" {
		return v
	}
	return defaultServerVersion
}

func (d OpsDeps) lockSettings() func() {
	if d.SettingsMu == nil {
		return func() {}
	}
	d.SettingsMu.Lock()
	return d.SettingsMu.Unlock
}

func (d OpsDeps) resolveBGMProvider() *metadata.BGMTVProvider {
	if d.ResolveBGMProvider == nil {
		return nil
	}
	return d.ResolveBGMProvider()
}

func loadCustomRegexSettingsMapFromDB() (map[string]string, error) {
	result := make(map[string]string, 10)
	if database.DB == nil {
		return result, errors.New("数据库不可用")
	}
	var rows []database.Setting
	if err := database.DB.Select("key", "value").Where("key LIKE ?", "custom_regex_%").Find(&rows).Error; err != nil {
		return result, fmt.Errorf("读取自定义正则配置失败: %w", err)
	}
	for _, r := range rows {
		result[r.Key] = r.Value
	}
	return result, nil
}

func readOpsLogTail(path string, maxLines int) ([]string, bool, error) {
	if strings.TrimSpace(path) == "" {
		return []string{}, false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, false, nil
		}
		return nil, false, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	var buf [4096]byte
	var chunks []string
	breaks := 0
	var readBytes int64
	pos := info.Size()
	for pos > 0 && breaks < maxLines && readBytes < opsMaxLogScanBytes {
		n := min(pos, int64(len(buf)))
		if readBytes+n > opsMaxLogScanBytes {
			n = opsMaxLogScanBytes - readBytes
		}
		pos -= n
		readBytes += n
		if _, err := f.ReadAt(buf[:n], pos); err != nil {
			return nil, false, err
		}
		chunk := string(buf[:n])
		if len(chunks) == 0 {
			chunk = strings.TrimRight(chunk, "\n")
			if chunk == "" {
				continue
			}
		}
		chunks = append(chunks, chunk)
		breaks += strings.Count(chunk, "\n")
	}
	truncated := pos > 0
	if len(chunks) == 0 {
		return []string{}, truncated, nil
	}
	slices.Reverse(chunks)
	all := strings.Split(strings.Join(chunks, ""), "\n")
	if len(all) > maxLines {
		all = all[len(all)-maxLines:]
		truncated = true
	}
	return all, truncated, nil
}

func opsAllowedMirrorDomains(defaults, runtimeDomains []string, dbSettingKey string) (map[string]struct{}, []string) {
	allowed := make(map[string]struct{}, len(defaults)+len(runtimeDomains))
	ordered := make([]string, 0, len(defaults)+len(runtimeDomains))
	add := func(raw string) {
		d := strings.ToLower(strings.TrimSpace(raw))
		if d == "" {
			return
		}
		if _, ok := allowed[d]; ok {
			return
		}
		allowed[d] = struct{}{}
		ordered = append(ordered, d)
	}
	for _, d := range defaults {
		add(d)
	}
	for _, d := range runtimeDomains {
		add(d)
	}
	if database.DB != nil && dbSettingKey != "" {
		var setting database.Setting
		if err := database.DB.Where("key = ?", dbSettingKey).First(&setting).Error; err == nil && setting.Value != "" {
			for _, part := range strings.Split(setting.Value, ",") {
				add(part)
			}
		}
	}
	return allowed, ordered
}

// RegisterOpsTools 注册模块 G（系统运维与排障）全部 13 个工具。
func (s *Server) RegisterOpsTools(deps OpsDeps) {
	s.registerCustomRegexTools()
	s.registerLogAndCacheTools(deps)
	s.registerBackupTools(deps)
	s.registerMirrorTools(deps)
	s.registerUpdateReadOnlyTools(deps)
}

func (s *Server) registerCustomRegexTools() {
	s.RegisterTool(Tool{
		Name:        "get_custom_regex",
		Description: "获取自定义正则规则槽位（custom_regex_0~9）与当前已编译生效规则（只读）",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(_ context.Context, _ map[string]interface{}) (*ToolCallResult, error) {
		m, err := loadCustomRegexSettingsMapFromDB()
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		rawPatterns := make([]string, 10)
		for i := 0; i < 10; i++ {
			rawPatterns[i] = strings.TrimSpace(m[fmt.Sprintf("custom_regex_%d", i)])
		}
		compiled := source.GetCustomRegexPatterns()
		if compiled == nil {
			compiled = []string{}
		}
		return jsonResult(map[string]any{
			"patterns":      rawPatterns,
			"compiled":      compiled,
			"builtin_count": 8,
		})
	})

	s.RegisterTool(Tool{
		Name:        "reload_custom_regex",
		Description: "从数据库校验并重新加载自定义正则规则到运行时",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(_ context.Context, _ map[string]interface{}) (*ToolCallResult, error) {
		m, err := loadCustomRegexSettingsMapFromDB()
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		slots := make([]string, 10)
		for i := 0; i < 10; i++ {
			slots[i] = strings.TrimSpace(m[fmt.Sprintf("custom_regex_%d", i)])
		}
		if err := parser.ValidateCustomRegexSlots(slots); err != nil {
			return ErrorResult("自定义正则校验失败: " + err.Error()), nil
		}
		if err := source.LoadCustomPatternsFromSettings(func(key string) (string, bool) {
			v, ok := m[key]
			return v, ok
		}); err != nil {
			return ErrorResult("自定义正则重载失败: " + err.Error()), nil
		}
		compiled := source.GetCustomRegexPatterns()
		if compiled == nil {
			compiled = []string{}
		}
		return jsonResult(map[string]any{
			"message":  "自定义正则已重新加载",
			"compiled": compiled,
		})
	})

	s.RegisterTool(Tool{
		Name:        "test_custom_regex",
		Description: "纯内存沙箱测试标题解析效果（不写库、不调用 AI）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"title": {Type: "string", Description: "待测试的原始种子标题"},
			},
			Required: []string{"title"},
		},
	}, func(_ context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		title, _, err := parseStringArg(args, "title")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if title == "" {
			return ErrorResult("title 不能为空"), nil
		}
		info := source.ParseMikanTitle(title)
		return jsonResult(map[string]any{
			"title":          info.Title,
			"raw_title":      info.RawTitle,
			"subgroup":       info.Subgroup,
			"season":         info.Season,
			"catalog_season": parser.CatalogSeason(title),
			"episode":        info.Episode,
			"resolution":     info.Resolution,
			"is_batch":       info.IsBatch,
			"is_special":     info.IsSpecial,
		})
	})
}

func (s *Server) registerLogAndCacheTools(deps OpsDeps) {
	s.RegisterTool(Tool{
		Name:        "get_system_logs",
		Description: "只读分页查看系统运行日志（强制脱敏 Token/Cookie/Bearer/Webhook URL，支持关键词过滤）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"lines":   {Type: "integer", Description: "返回行数 (1-500)", Default: 100, Minimum: floatPtr(1), Maximum: floatPtr(500)},
				"offset":  {Type: "integer", Description: "从最新日志跳过的行数 (>=0)", Default: 0, Minimum: floatPtr(0)},
				"keyword": {Type: "string", Description: "可选关键词过滤（大小写不敏感，基于脱敏后内容匹配）"},
			},
		},
	}, func(_ context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		lines, _, err := parseBoundedIntArg(args, "lines", 100, 1, 500, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		offset, _, err := parseBoundedIntArg(args, "offset", 0, 0, opsMaxLogScanLines, false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		keyword, _, err := parseStringArg(args, "keyword")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		scanLimit := lines + offset
		if keyword != "" || scanLimit < 500 {
			scanLimit = opsMaxLogScanLines
		}
		if scanLimit > opsMaxLogScanLines {
			scanLimit = opsMaxLogScanLines
		}

		raw, truncated, err := readOpsLogTail(deps.LogPath, scanLimit)
		if err != nil {
			return ErrorResult("读取系统日志失败: " + sanitizeLogLine(err.Error())), nil
		}
		// 先脱敏再过滤，避免关键词成为探测敏感凭据的侧信道
		sanitized := sanitizeLogLines(raw)
		matched := sanitized
		if keyword != "" {
			kw := strings.ToLower(keyword)
			matched = make([]string, 0, len(sanitized))
			for _, line := range sanitized {
				if strings.Contains(strings.ToLower(line), kw) {
					matched = append(matched, line)
				}
			}
		}

		total := len(matched)
		end := total - offset
		if end <= 0 {
			return jsonResult(map[string]any{
				"lines":     []string{},
				"total":     total,
				"offset":    offset,
				"returned":  0,
				"truncated": truncated,
			})
		}
		start := end - lines
		if start < 0 {
			start = 0
		}
		page := matched[start:end]
		return jsonResult(map[string]any{
			"lines":     page,
			"total":     total,
			"offset":    offset,
			"returned":  len(page),
			"truncated": truncated,
		})
	})

	s.RegisterTool(Tool{
		Name:        "get_cache_stats",
		Description: "查看系统各缓存层命中率、磁盘占用、上游熔断健康状态与运行时长（只读）",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(_ context.Context, _ map[string]interface{}) (*ToolCallResult, error) {
		if deps.GetCacheStats == nil {
			return jsonResult(map[string]any{
				"available": false,
				"message":   "缓存统计回调未配置",
			})
		}
		return jsonResult(deps.GetCacheStats())
	})
}

func (s *Server) registerBackupTools(deps OpsDeps) {
	s.RegisterTool(Tool{
		Name:        "list_backups",
		Description: "列出本地已有的数据库备份文件元数据（不含下载内容）",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(_ context.Context, _ map[string]interface{}) (*ToolCallResult, error) {
		if deps.BackupManager == nil {
			return ErrorResult("备份管理器未初始化"), nil
		}
		files, err := deps.BackupManager.ListBackups()
		if err != nil {
			return ErrorResult("读取备份列表失败: " + sanitizeLogLine(err.Error())), nil
		}
		if files == nil {
			files = []backup.BackupFileInfo{}
		}
		return jsonResult(map[string]any{
			"backups": files,
			"count":   len(files),
		})
	})

	s.RegisterTool(Tool{
		Name:        "create_backup",
		Description: "手动创建数据库快照备份",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"include_episodes": {Type: "boolean", Description: "是否包含剧集明细记录", Default: false},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.BackupManager == nil {
			return ErrorResult("备份管理器未初始化"), nil
		}
		includeEpisodes, err := parseBoolArg(args, "include_episodes", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if err := deps.BackupManager.CreateBackup(callCtx, includeEpisodes); err != nil {
			return ErrorResult("创建备份失败: " + sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(map[string]any{
			"message":          "备份创建成功",
			"include_episodes": includeEpisodes,
		})
	})

	s.RegisterTool(Tool{
		Name:        "delete_backup",
		Description: "删除指定备份文件（禁止路径穿越，默认 dry_run=true；实删需 dry_run=false && confirm=true && confirm_name==name）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"name":         {Type: "string", Description: "备份文件名（禁止 /、\\、..）"},
				"dry_run":      {Type: "boolean", Description: "预演模式（默认 true）", Default: true},
				"confirm":      {Type: "boolean", Description: "确认删除（实删必须为 true）", Default: false},
				"confirm_name": {Type: "string", Description: "二次确认文件名（实删必须与 name 完全一致）"},
			},
			Required: []string{"name"},
		},
	}, func(_ context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.BackupManager == nil {
			return ErrorResult("备份管理器未初始化"), nil
		}
		rawName, _, err := parseStringArg(args, "name")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		name, err := sanitizePathComponent(rawName)
		if err != nil {
			return ErrorResult("非法备份文件名: " + err.Error()), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		filePath := deps.BackupManager.GetBackupPath(name)
		if filePath == "" {
			return ErrorResult("备份文件不存在"), nil
		}
		info, statErr := os.Stat(filePath)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return ErrorResult("备份文件不存在"), nil
			}
			return ErrorResult("读取备份文件信息失败"), nil
		}
		if dryRun {
			return jsonResult(map[string]any{
				"dry_run":  true,
				"name":     name,
				"size":     info.Size(),
				"mod_time": info.ModTime(),
				"message":  "预演模式：未删除备份文件。实删需传入 dry_run=false、confirm=true 且 confirm_name 等于 name",
			})
		}
		if err := requireConfirm(args, false, "删除备份文件 "+name); err != nil {
			return ErrorResult(err.Error()), nil
		}
		confirmName, _, err := parseStringArg(args, "confirm_name")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if confirmName != name {
			return ErrorResult("安全拦截：实删备份必须提供与 name 完全一致的 confirm_name"), nil
		}
		if err := deps.BackupManager.DeleteBackup(name); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ErrorResult("备份文件不存在"), nil
			}
			return ErrorResult("删除备份失败: " + sanitizeLogLine(err.Error())), nil
		}
		return jsonResult(map[string]any{
			"dry_run": false,
			"deleted": name,
			"message": "备份文件已删除",
		})
	})

	s.RegisterTool(Tool{
		Name:        "restore_backup",
		Description: "从指定备份恢复数据并热重载运行时（禁止路径穿越，默认 dry_run=true；实恢复需 dry_run=false && confirm=true && confirm_name==name）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"name":         {Type: "string", Description: "备份文件名（禁止 /、\\、..）"},
				"dry_run":      {Type: "boolean", Description: "预演模式（默认 true，仅校验文件存在与归档头）", Default: true},
				"confirm":      {Type: "boolean", Description: "确认恢复（实恢复必须为 true）", Default: false},
				"confirm_name": {Type: "string", Description: "二次确认文件名（实恢复必须与 name 完全一致）"},
			},
			Required: []string{"name"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if deps.BackupManager == nil {
			return ErrorResult("备份管理器未初始化"), nil
		}
		rawName, _, err := parseStringArg(args, "name")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		name, err := sanitizePathComponent(rawName)
		if err != nil {
			return ErrorResult("非法备份文件名: " + err.Error()), nil
		}
		dryRun, err := parseBoolArg(args, "dry_run", true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		filePath := deps.BackupManager.GetBackupPath(name)
		if filePath == "" {
			return ErrorResult("备份文件不存在"), nil
		}
		info, statErr := os.Stat(filePath)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return ErrorResult("备份文件不存在"), nil
			}
			return ErrorResult("读取备份文件信息失败"), nil
		}
		headerValid := validateBackupArchiveHeader(filePath)
		if dryRun {
			return jsonResult(map[string]any{
				"dry_run":      true,
				"name":         name,
				"size":         info.Size(),
				"mod_time":     info.ModTime(),
				"header_valid": headerValid,
				"message":      "预演模式：未执行恢复。实恢复需传入 dry_run=false、confirm=true 且 confirm_name 等于 name",
			})
		}
		if err := requireConfirm(args, false, "恢复备份 "+name); err != nil {
			return ErrorResult(err.Error()), nil
		}
		confirmName, _, err := parseStringArg(args, "confirm_name")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if confirmName != name {
			return ErrorResult("安全拦截：实恢复备份必须提供与 name 完全一致的 confirm_name"), nil
		}

		callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		restore := func() error { return deps.BackupManager.RestoreBackup(callCtx, name) }
		var restoreErr error
		if deps.PluginManager == nil {
			restoreErr = restore()
		} else {
			restoreErr = deps.PluginManager.RestoreConfiguration(restore)
		}
		if errors.Is(restoreErr, os.ErrNotExist) {
			return ErrorResult("备份文件不存在"), nil
		}
		var memberErr *backup.UnrepresentableMemberError
		if errors.As(restoreErr, &memberErr) {
			return ErrorResult(sanitizeLogLine(memberErr.Error())), nil
		}
		if errors.Is(restoreErr, backup.ErrInvalidArchive) {
			return ErrorResult("备份格式或完整性校验失败，数据未恢复"), nil
		}
		if errors.Is(restoreErr, plugin.ErrReloadAfterRestore) {
			return ErrorResult("备份已写入数据库，插件重新加载失败，请检查配置后重载插件"), nil
		}
		if restoreErr != nil {
			return ErrorResult("恢复备份失败，请检查备份文件和数据库状态"), nil
		}

		reloaded := false
		reloadWarning := ""
		if deps.AfterRestoreReload != nil {
			if err := deps.AfterRestoreReload(callCtx); err != nil {
				reloadWarning = sanitizeLogLine(err.Error())
			} else {
				reloaded = true
			}
		}
		resp := map[string]any{
			"dry_run":  false,
			"restored": name,
			"reloaded": reloaded,
			"message":  "恢复成功，已同步刷新运行时配置",
		}
		if reloadWarning != "" {
			resp["reload_warning"] = reloadWarning
			resp["message"] = "恢复成功，但部分运行时配置热重载存在警告"
		}
		return jsonResult(resp)
	})
}

var knownBackupHeaderKeys = map[string]string{
	"format_version":        "number",
	"version":               "string",
	"timestamp":             "string",
	"sha256":                "string",
	"settings":              "object",
	"subscriptions":         "array",
	"notification_channels": "array",
	"episodes":              "array",
}

func validateBackupArchiveHeader(filePath string) bool {
	f, err := os.Open(filePath)
	if err != nil {
		return false
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return false
	}

	// 小文件直接做完整 JSON 校验，并确认顶层对象包含已知备份头字段
	if info.Size() <= 4*1024*1024 {
		raw, err := os.ReadFile(filePath)
		if err != nil || !json.Valid(raw) {
			return false
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil || len(obj) == 0 {
			return false
		}
		for k := range obj {
			if _, ok := knownBackupHeaderKeys[k]; ok {
				return true
			}
		}
		return false
	}

	// 大文件（>4MB）：读取前 4KB 校验 JSON 备份对象头（首键与值类型均须合法且匹配备份格式）
	const headerMax = 4096
	buf := make([]byte, headerMax)
	n, _ := f.Read(buf)
	if n == 0 {
		return false
	}
	trimmed := strings.TrimSpace(string(buf[:n]))
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	openTok, err := dec.Token()
	if err != nil {
		return false
	}
	if delim, ok := openTok.(json.Delim); !ok || delim != '{' {
		return false
	}
	keyTok, err := dec.Token()
	if err != nil {
		return false
	}
	firstKey, ok := keyTok.(string)
	if !ok {
		return false
	}
	expectedKind, known := knownBackupHeaderKeys[firstKey]
	if !known {
		return false
	}
	switch expectedKind {
	case "number":
		var v any
		if err := dec.Decode(&v); err != nil {
			return false
		}
		if _, ok := v.(json.Number); !ok {
			return false
		}
	case "string":
		var v any
		if err := dec.Decode(&v); err != nil {
			return false
		}
		if _, ok := v.(string); !ok {
			return false
		}
	case "object":
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if delim, ok := tok.(json.Delim); !ok || delim != '{' {
			return false
		}
	case "array":
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if delim, ok := tok.(json.Delim); !ok || delim != '[' {
			return false
		}
	}

	// 末尾 64 字节 sanity check：确保归档以 '}' 闭合
	tailLen := int64(64)
	if info.Size() < tailLen {
		tailLen = info.Size()
	}
	tailBuf := make([]byte, tailLen)
	tn, err := f.ReadAt(tailBuf, info.Size()-tailLen)
	if tn == 0 || (err != nil && err != io.EOF) {
		return false
	}
	return strings.HasSuffix(strings.TrimSpace(string(tailBuf[:tn])), "}")
}

func (s *Server) registerMirrorTools(deps OpsDeps) {
	mikanDefaults := deps.DefaultMikanMirrors
	if len(mikanDefaults) == 0 {
		mikanDefaults = defaultOpsMikanMirrors
	}
	bgmDefaults := deps.DefaultBGMMirrors
	if len(bgmDefaults) == 0 {
		bgmDefaults = defaultOpsBGMMirrors
	}

	s.RegisterTool(Tool{
		Name:        "test_mirrors",
		Description: "测速 Mikan 与/或 Bangumi 镜像域名延迟（只读）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"target": {Type: "string", Description: "测速目标", Enum: []string{"mikan", "bangumi", "all"}, Default: "all"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		target, _, err := parseStringArg(args, "target")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		if target == "" {
			target = "all"
		}
		target = strings.ToLower(target)
		if target != "mikan" && target != "bangumi" && target != "all" {
			return ErrorResult("target 仅支持 mikan、bangumi 或 all"), nil
		}

		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		out := map[string]any{"target": target}
		if target == "mikan" || target == "all" {
			if deps.MikanSource == nil {
				out["mikan"] = map[string]any{"available": false, "message": "Mikan 服务未初始化"}
			} else {
				out["mikan"] = map[string]any{
					"available": true,
					"results":   deps.MikanSource.TestLatency(callCtx),
				}
			}
		}
		if target == "bangumi" || target == "all" {
			p := deps.resolveBGMProvider()
			if p == nil {
				out["bangumi"] = map[string]any{"available": false, "message": "Bangumi 服务未就绪"}
			} else {
				out["bangumi"] = map[string]any{
					"available": true,
					"results":   p.TestLatency(callCtx),
				}
			}
		}
		return jsonResult(out)
	})

	s.RegisterTool(Tool{
		Name:        "select_mirror",
		Description: "切换并持久化 Mikan 或 Bangumi 主镜像域名（仅允许白名单内已知镜像）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"target": {Type: "string", Description: "目标服务", Enum: []string{"mikan", "bangumi"}},
				"domain": {Type: "string", Description: "镜像域名（必须在已知白名单中）"},
			},
			Required: []string{"target", "domain"},
		},
	}, func(_ context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		target, _, err := parseStringArg(args, "target")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		target = strings.ToLower(target)
		domain, _, err := parseStringArg(args, "domain")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		domain = strings.ToLower(domain)
		if domain == "" {
			return ErrorResult("domain 不能为空"), nil
		}
		if database.DB == nil {
			return ErrorResult("数据库不可用"), nil
		}

		switch target {
		case "mikan":
			var runtimeMirrors []string
			if deps.MikanSource != nil {
				runtimeMirrors = deps.MikanSource.MirrorDomains()
			}
			allowed, ordered := opsAllowedMirrorDomains(mikanDefaults, runtimeMirrors, "MIKAN_MIRROR_DOMAINS")
			if _, ok := allowed[domain]; !ok {
				return ErrorResult("不支持的 Mikan 镜像域名，仅允许已配置的已知镜像: " + strings.Join(ordered, ", ")), nil
			}
			unlock := deps.lockSettings()
			err := database.DB.Save(&database.Setting{Key: "MIKAN_DOMAIN", Value: domain}).Error
			unlock()
			if err != nil {
				return ErrorResult("保存 Mikan 镜像配置失败"), nil
			}
			if deps.MikanSource != nil {
				deps.MikanSource.SetDomain(domain)
			}
			return jsonResult(map[string]any{"target": "mikan", "domain": domain, "message": "Mikan 镜像已切换"})

		case "bangumi":
			bgmProvider := deps.resolveBGMProvider()
			var runtimeMirrors []string
			if bgmProvider != nil {
				runtimeMirrors = bgmProvider.MirrorDomains()
			}
			allowed, ordered := opsAllowedMirrorDomains(bgmDefaults, runtimeMirrors, "BGMTV_MIRROR_DOMAINS")
			if _, ok := allowed[domain]; !ok {
				return ErrorResult("不支持的 Bangumi 镜像域名，仅允许已配置的已知镜像: " + strings.Join(ordered, ", ")), nil
			}
			unlock := deps.lockSettings()
			err := database.DB.Save(&database.Setting{Key: "BGMTV_DOMAIN", Value: domain}).Error
			unlock()
			if err != nil {
				return ErrorResult("保存 Bangumi 镜像配置失败"), nil
			}
			if bgmProvider != nil {
				reordered := make([]string, 0, len(ordered))
				reordered = append(reordered, domain)
				for _, m := range ordered {
					if m != domain {
						reordered = append(reordered, m)
					}
				}
				bgmProvider.SetMirrorDomains(reordered)
			}
			return jsonResult(map[string]any{"target": "bangumi", "domain": domain, "message": "Bangumi 镜像已切换"})

		default:
			return ErrorResult("target 仅支持 mikan 或 bangumi"), nil
		}
	})
}

func (s *Server) registerUpdateReadOnlyTools(deps OpsDeps) {
	s.RegisterTool(Tool{
		Name:        "check_update",
		Description: "检查 Ani-Go 当前版本与云端最新版本信息（严格只读，不提供更新执行入口）",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(ctx context.Context, _ map[string]interface{}) (*ToolCallResult, error) {
		mgr := deps.resolveUpdateManager()
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		info, err := mgr.CheckUpdate(callCtx)
		if err != nil {
			return jsonResult(map[string]any{
				"current_version": deps.resolveVersion(),
				"has_update":      false,
				"error":           sanitizeLogLine(err.Error()),
			})
		}
		return jsonResult(info)
	})

	s.RegisterTool(Tool{
		Name:        "get_update_progress",
		Description: "查询当前版本更新进度（严格只读）",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: map[string]Property{},
		},
	}, func(_ context.Context, _ map[string]interface{}) (*ToolCallResult, error) {
		mgr := deps.resolveUpdateManager()
		return jsonResult(mgr.GetProgress())
	})
}
