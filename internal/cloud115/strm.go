package cloud115

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

var nonEpisodeBonusASCIIRe = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\]()])(?:ncop\d*|nced\d*|creditless|pv\d*|cm\d*|menu\d*|trailer|teaser|preview|promo|bonus|extra)(?:$|[\s._\-\[\]()])`)

var nonEpisodeBonusCJK = []string{"特典", "花絮", "映像特典", "ノンクレジット", "メニュー", "予告"}

func isNonEpisodeBonusFile(fileName string) bool {
	stem := strings.TrimSuffix(filepath.Base(fileName), filepath.Ext(fileName))
	if nonEpisodeBonusASCIIRe.MatchString(stem) {
		return true
	}
	for _, kw := range nonEpisodeBonusCJK {
		if strings.Contains(stem, kw) {
			return true
		}
	}
	return false
}

const (
	SettingKeyStrmConfig    = "CLOUD115_STRM_CONFIG"
	SettingKeyStrmAutoState = "CLOUD115_STRM_AUTO_STATE"

	DefaultAutoExportIntervalMinutes = 15
	MinAutoExportIntervalMinutes     = 5
	MaxAutoExportRetries             = 3
	// MaxTaskScanPages 统一手动导出定位与自动导出轮询扫描的 115 云端任务最大页数，避免自动导出漏扫。
	MaxTaskScanPages = 5

	StrmPresetLocalMount = "local_mount"
	StrmPresetOpenList   = "openlist"
	StrmPresetCustom     = "custom"
)

// StrmConfig 定义 115 离线完成后的 .strm 输出规则、自动导出与媒体库刷新配置。
type StrmConfig struct {
	Enabled                   bool   `json:"enabled"`
	Preset                    string `json:"preset"`                       // local_mount | openlist | custom
	BasePrefix                string `json:"base_prefix"`                  // 本地挂载前缀或 OpenList/AList HTTP 前缀
	URLTemplate               string `json:"url_template"`                 // custom 预设下的变量模板
	StripPrefix               string `json:"strip_prefix"`                 // 可选：裁切云盘根前缀，例如 /云下载
	OutputDir                 string `json:"output_dir"`                   // 可选：覆盖输出根目录；留空则沿用 Ani-Go 媒体库根目录
	URLEncode                 bool   `json:"url_encode"`                   // HTTP 路径是否逐段 URL 编码
	Overwrite                 bool   `json:"overwrite"`                    // 是否覆盖已存在的 .strm 文件
	AutoExport                bool   `json:"auto_export"`                  // 离线完成后后台自动导出 .strm（默认 false）
	AutoExportIntervalMinutes int    `json:"auto_export_interval_minutes"` // 自动轮询间隔（分钟，最小 5）
	RefreshMediaLibrary       bool   `json:"refresh_media_library"`        // 导出新 .strm 后自动刷新已配置的 Emby/Jellyfin 媒体库
}

// DefaultStrmConfig 返回默认 .strm 配置。
func DefaultStrmConfig() StrmConfig {
	return StrmConfig{
		Enabled:                   false,
		Preset:                    StrmPresetOpenList,
		URLEncode:                 true,
		Overwrite:                 true,
		AutoExport:                false,
		AutoExportIntervalMinutes: DefaultAutoExportIntervalMinutes,
		RefreshMediaLibrary:       false,
	}
}

// ParseAndValidateStrmConfigJSON 解析并校验持久化的 .strm 配置 JSON；
// 若反序列化或校验失败，返回安全默认配置与具体错误，避免透传异常配置。
func ParseAndValidateStrmConfigJSON(raw string) (StrmConfig, error) {
	cfg := DefaultStrmConfig()
	if strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	var parsed StrmConfig
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return cfg, fmt.Errorf("解析 .strm 配置 JSON 失败: %w", err)
	}
	norm, err := NormalizeAndValidateStrmConfig(parsed)
	if err != nil {
		return cfg, fmt.Errorf("校验 .strm 配置失败: %w", err)
	}
	return norm, nil
}

// NormalizeAndValidateStrmConfig 规范化并校验 .strm 输出配置。
func NormalizeAndValidateStrmConfig(cfg StrmConfig) (StrmConfig, error) {
	cfg.Preset = strings.ToLower(strings.TrimSpace(cfg.Preset))
	if cfg.Preset == "" {
		cfg.Preset = StrmPresetOpenList
	}
	switch cfg.Preset {
	case StrmPresetLocalMount, StrmPresetOpenList, StrmPresetCustom:
	default:
		return cfg, fmt.Errorf("不支持的 .strm 预设类型: %s", cfg.Preset)
	}
	if cfg.AutoExportIntervalMinutes <= 0 {
		cfg.AutoExportIntervalMinutes = DefaultAutoExportIntervalMinutes
	} else if cfg.AutoExportIntervalMinutes < MinAutoExportIntervalMinutes {
		cfg.AutoExportIntervalMinutes = MinAutoExportIntervalMinutes
	}
	cfg.BasePrefix = strings.TrimSpace(cfg.BasePrefix)
	cfg.URLTemplate = strings.TrimSpace(cfg.URLTemplate)
	cfg.StripPrefix = strings.TrimSpace(cfg.StripPrefix)
	if cfg.StripPrefix != "" {
		cfg.StripPrefix = cleanCloudPath(cfg.StripPrefix)
	}
	cfg.OutputDir = strings.TrimSpace(cfg.OutputDir)
	if cfg.OutputDir != "" {
		if strings.Contains(cfg.OutputDir, "\x00") || containsParentTraversal(cfg.OutputDir) {
			return cfg, errors.New("输出目录包含非法路径段")
		}
		cfg.OutputDir = filepath.Clean(cfg.OutputDir)
	}
	if cfg.AutoExport && !cfg.Enabled {
		return cfg, errors.New("启用自动导出前请先启用 .strm 输出配置")
	}
	if cfg.Enabled {
		switch cfg.Preset {
		case StrmPresetLocalMount:
			if cfg.BasePrefix == "" {
				return cfg, errors.New("本地挂载预设必须填写挂载前缀路径（例如 /mnt/115）")
			}
		case StrmPresetOpenList:
			if cfg.BasePrefix == "" {
				return cfg, errors.New("OpenList / AList 预设必须填写 HTTP 前缀地址")
			}
			parsed, err := url.Parse(cfg.BasePrefix)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return cfg, errors.New("OpenList / AList 前缀必须是有效的 http(s):// 地址")
			}
		case StrmPresetCustom:
			if cfg.URLTemplate == "" {
				return cfg, errors.New("自定义模板预设必须填写播放地址模板")
			}
			if strings.ContainsAny(cfg.URLTemplate, "\r\n\x00") {
				return cfg, errors.New("播放地址模板不能包含换行符")
			}
		}
	}
	return cfg, nil
}

// RenderStrmTarget 根据预设配置与 115 云端文件元数据生成单行 .strm 内容。
func RenderStrmTarget(cfg StrmConfig, file CloudFile) (string, error) {
	cloudPath := cleanCloudPath(file.CloudPath)
	if cloudPath == "" || cloudPath == "/" {
		if strings.TrimSpace(file.Name) == "" {
			return "", errors.New("缺少云盘文件路径")
		}
		cloudPath = "/" + strings.TrimSpace(file.Name)
	}
	if containsParentTraversal(cloudPath) {
		return "", errors.New("云盘文件路径包含非法穿越段")
	}

	relPath := cloudPath
	if cfg.StripPrefix != "" && cfg.StripPrefix != "/" {
		prefix := strings.TrimSuffix(cfg.StripPrefix, "/")
		if strings.HasPrefix(relPath, prefix+"/") {
			relPath = strings.TrimPrefix(relPath, prefix)
		} else if relPath == prefix {
			relPath = "/"
		}
	}
	relNoSlash := strings.TrimPrefix(relPath, "/")
	encodedPath := encodeCloudPath(relPath)
	encodedName := url.PathEscape(file.Name)

	switch cfg.Preset {
	case StrmPresetLocalMount:
		base := strings.TrimRight(cfg.BasePrefix, "/\\")
		if base == "" {
			return "", errors.New("未配置本地挂载前缀")
		}
		if strings.Contains(base, "\\") {
			return base + "\\" + strings.ReplaceAll(relNoSlash, "/", "\\"), nil
		}
		return base + "/" + relNoSlash, nil

	case StrmPresetOpenList:
		base := strings.TrimRight(cfg.BasePrefix, "/")
		if base == "" {
			return "", errors.New("未配置 OpenList / AList HTTP 前缀")
		}
		if cfg.URLEncode {
			return base + encodedPath, nil
		}
		return base + relPath, nil

	case StrmPresetCustom:
		if strings.TrimSpace(cfg.URLTemplate) == "" {
			return "", errors.New("未配置自定义播放地址模板")
		}
		replacer := strings.NewReplacer(
			"{path}", relPath,
			"{path_no_slash}", relNoSlash,
			"{path_encoded}", encodedPath,
			"{pick_code}", file.PickCode,
			"{file_id}", file.FileID,
			"{sha1}", file.SHA1,
			"{name}", file.Name,
			"{name_encoded}", encodedName,
		)
		rendered := strings.TrimSpace(replacer.Replace(cfg.URLTemplate))
		if rendered == "" || strings.ContainsAny(rendered, "\r\n\x00") {
			return "", errors.New("模板渲染结果无效")
		}
		return rendered, nil

	default:
		return "", fmt.Errorf("不支持的 .strm 预设类型: %s", cfg.Preset)
	}
}

// StrmExportRequest 描述一次针对 115 离线任务的 .strm 输出请求。
type StrmExportRequest struct {
	InfoHash   string `json:"info_hash"`
	FileID     string `json:"file_id"`
	TaskName   string `json:"task_name"`
	DryRun     bool   `json:"dry_run"`
	AnimeTitle string `json:"anime_title,omitempty"`
	Season     int    `json:"season,omitempty"`
	AnimeType  string `json:"anime_type,omitempty"`
}

// StrmItemResult 描述单个视频文件的 .strm 生成结果。
type StrmItemResult struct {
	SourceName string `json:"source_name"`
	CloudPath  string `json:"cloud_path"`
	StrmPath   string `json:"strm_path,omitempty"`
	TargetURL  string `json:"target_url,omitempty"`
	Status     string `json:"status"` // generated | preview | skipped | failed
	Error      string `json:"error,omitempty"`
}

// StrmExportResult 汇总一次 .strm 输出任务的结果。
type StrmExportResult struct {
	DryRun                bool             `json:"dry_run"`
	TaskName              string           `json:"task_name,omitempty"`
	FileID                string           `json:"file_id,omitempty"`
	Total                 int              `json:"total"`
	Generated             int              `json:"generated"`
	Skipped               int              `json:"skipped"`
	Failed                int              `json:"failed"`
	MediaLibraryRefreshed bool             `json:"media_library_refreshed,omitempty"`
	MediaLibraryError     string           `json:"media_library_error,omitempty"`
	Items                 []StrmItemResult `json:"items"`
}

// StrmPathPlan 描述单集 .strm 的规范目标路径（由整理器预览返回）。
type StrmPathPlan struct {
	RenderedPath string
	FinalPath    string
}

// StrmPathResolver 将识别出的番剧与集数映射为媒体库规范路径（通常接入 organizer.TVOrganizer.Preview）。
type StrmPathResolver func(ctx context.Context, filePath string, anime core.Anime, episode core.Episode) (StrmPathPlan, error)

// ExportStrmFiles 使用 Ani-Go 现有标题解析器与整理器命名规范，为 115 视频列表输出 .strm 文件。
func ExportStrmFiles(
	ctx context.Context,
	cfg StrmConfig,
	resolvePath StrmPathResolver,
	taskParser core.TaskParser,
	req StrmExportRequest,
	files []CloudFile,
) (StrmExportResult, error) {
	normCfg, err := NormalizeAndValidateStrmConfig(cfg)
	if err != nil {
		return StrmExportResult{}, err
	}
	if !normCfg.Enabled && !req.DryRun {
		return StrmExportResult{}, errors.New("请先启用并保存 115 .strm 输出配置")
	}
	if resolvePath == nil {
		return StrmExportResult{}, errors.New("文件整理器未就绪")
	}
	if taskParser == nil {
		taskParser = parser.NewRegexParser()
	}

	res := StrmExportResult{
		DryRun:   req.DryRun,
		TaskName: strings.TrimSpace(req.TaskName),
		FileID:   strings.TrimSpace(req.FileID),
		Total:    len(files),
		Items:    make([]StrmItemResult, 0, len(files)),
	}

	for idx, file := range files {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		item := StrmItemResult{
			SourceName: file.Name,
			CloudPath:  file.CloudPath,
		}
		targetURL, err := RenderStrmTarget(normCfg, file)
		if err != nil {
			item.Status = "failed"
			item.Error = err.Error()
			res.Failed++
			res.Items = append(res.Items, item)
			continue
		}
		item.TargetURL = targetURL

		anime, ep, skipReason := inferAnimeAndEpisodeWithMode(ctx, taskParser, file.Name, req, idx+1, len(files) > 1)
		if skipReason != "" {
			item.Status = "skipped"
			item.Error = skipReason
			res.Skipped++
			res.Items = append(res.Items, item)
			continue
		}
		virtualStrm := strings.TrimSuffix(file.Name, filepath.Ext(file.Name)) + ".strm"
		plan, err := resolvePath(ctx, virtualStrm, anime, ep)
		if err != nil {
			item.Status = "failed"
			item.Error = err.Error()
			res.Failed++
			res.Items = append(res.Items, item)
			continue
		}

		dstPath := plan.FinalPath
		if normCfg.OutputDir != "" {
			relRendered := strings.TrimLeft(filepath.ToSlash(plan.RenderedPath), "/")
			if filepath.Ext(relRendered) == "" {
				relRendered += ".strm"
			} else if !strings.EqualFold(filepath.Ext(relRendered), ".strm") {
				relRendered = strings.TrimSuffix(relRendered, filepath.Ext(relRendered)) + ".strm"
			}
			candidate := filepath.Join(normCfg.OutputDir, filepath.FromSlash(relRendered))
			if err := verifyWithinRoot(normCfg.OutputDir, candidate); err != nil {
				item.Status = "failed"
				item.Error = err.Error()
				res.Failed++
				res.Items = append(res.Items, item)
				continue
			}
			dstPath = candidate
		}
		if !strings.EqualFold(filepath.Ext(dstPath), ".strm") {
			dstPath = strings.TrimSuffix(dstPath, filepath.Ext(dstPath)) + ".strm"
		}
		item.StrmPath = dstPath

		if req.DryRun {
			item.Status = "preview"
			res.Generated++
			res.Items = append(res.Items, item)
			continue
		}

		if !normCfg.Overwrite {
			if _, statErr := os.Stat(dstPath); statErr == nil {
				item.Status = "skipped"
				res.Skipped++
				res.Items = append(res.Items, item)
				continue
			}
		}

		if err := writeStrmAtomic(dstPath, targetURL+"\n"); err != nil {
			item.Status = "failed"
			item.Error = err.Error()
			res.Failed++
			res.Items = append(res.Items, item)
			continue
		}
		item.Status = "generated"
		res.Generated++
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func inferAnimeAndEpisode(
	ctx context.Context,
	taskParser core.TaskParser,
	fileName string,
	req StrmExportRequest,
	fallbackEp int,
) (core.Anime, core.Episode) {
	anime, ep, _ := inferAnimeAndEpisodeWithMode(ctx, taskParser, fileName, req, fallbackEp, false)
	return anime, ep
}

func inferAnimeAndEpisodeWithMode(
	ctx context.Context,
	taskParser core.TaskParser,
	fileName string,
	req StrmExportRequest,
	fallbackEp int,
	isMultiFile bool,
) (core.Anime, core.Episode, string) {
	parsed, _ := taskParser.Parse(ctx, fileName)
	title := strings.TrimSpace(req.AnimeTitle)
	if title == "" {
		title = strings.TrimSpace(parsed.Title)
	}
	if title == "" && strings.TrimSpace(req.TaskName) != "" {
		taskParsed, _ := taskParser.Parse(ctx, req.TaskName)
		title = strings.TrimSpace(taskParsed.Title)
		if title == "" {
			title = strings.TrimSpace(req.TaskName)
		}
	}
	if title == "" {
		title = strings.TrimSuffix(fileName, filepath.Ext(fileName))
	}

	epSeason, epNum := parser.ExtractEpisode(fileName)
	season := req.Season
	if season <= 0 && epSeason > 0 {
		season = epSeason
	}
	if season <= 0 {
		season = parsed.Season
	}
	if season <= 0 {
		season = 1
	}

	if epNum <= 0 {
		if isNonEpisodeBonusFile(fileName) {
			return core.Anime{}, core.Episode{}, "非正片/特典文件且无明确集号，已跳过自动赋号"
		}
		if isMultiFile {
			return core.Anime{}, core.Episode{}, "多文件任务未识别出集号，已跳过按序号自动赋号以避免覆盖正片"
		}
		epNum = float32(fallbackEp)
	}

	animeType := "TV"
	switch strings.ToLower(strings.TrimSpace(req.AnimeType)) {
	case "movie":
		animeType = "Movie"
	case "ova", "special":
		animeType = "OVA"
		if req.Season <= 0 {
			season = 0
		}
	}

	anime := core.Anime{
		TitleCN: title,
		TitleEN: title,
		Season:  season,
		Type:    animeType,
	}
	ep := core.Episode{
		Season: season,
		Number: epNum,
		Title:  strings.TrimSuffix(fileName, filepath.Ext(fileName)),
	}
	return anime, ep, ""
}

func cleanCloudPath(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return path.Clean(s)
}

func encodeCloudPath(cloudPath string) string {
	trimmed := strings.TrimPrefix(cleanCloudPath(cloudPath), "/")
	if trimmed == "" {
		return "/"
	}
	parts := strings.Split(trimmed, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return "/" + strings.Join(parts, "/")
}

func containsParentTraversal(p string) bool {
	normalized := strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func verifyWithinRoot(root, target string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("无法解析输出根目录: %w", err)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("无法解析目标路径: %w", err)
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return errors.New("目标 .strm 路径超出输出根目录范围")
	}
	return nil
}

func writeStrmAtomic(dstPath, content string) error {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建 .strm 目录失败: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".anigo-strm-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时 .strm 文件失败: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("写入 .strm 内容失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("刷盘 .strm 文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("关闭临时 .strm 文件失败: %w", err)
	}
	if err := os.Rename(tmpName, dstPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("发布 .strm 文件失败: %w", err)
	}
	return nil
}
