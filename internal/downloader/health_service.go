package downloader

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

const (
	// DefaultOrphanGraceMinutes 新添加种子宽限期（分钟），避免误判刚入队的种子
	DefaultOrphanGraceMinutes = 20
	// DefaultOrphanProtectProgress 默认高进度保护阈值
	DefaultOrphanProtectProgress = 0.85
	// MaxOrphanDeleteBatch 单次孤儿清理最大允许删除数量
	MaxOrphanDeleteBatch = 50
	// DefaultMinDHTNodes 判定网络连通异常的最低 DHT 节点数告警线
	DefaultMinDHTNodes = 10
)

var (
	// ErrInvalidCleanupRequest 表示孤儿清理参数未通过安全边界校验
	ErrInvalidCleanupRequest = errors.New("孤儿清理请求参数不合法")
	// ErrDownloaderUnavailable 表示下载器未配置或不可用
	ErrDownloaderUnavailable = errors.New("下载器未配置")
	// ErrDownloaderDisconnected 表示 qBittorrent 网络处于断开状态，拒绝执行清理
	ErrDownloaderDisconnected = errors.New("下载器网络已断开，拒绝执行清理")
	// ErrDatabaseUnavailable 表示数据库未就绪，无法安全判定孤儿归属
	ErrDatabaseUnavailable = errors.New("数据库未就绪，无法安全判定孤儿种子")

	hexHashRegexp      = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	urlCredRegexp      = regexp.MustCompile(`(://[^/\s:@]+:)[^/\s@]+@`)
	secretKVRegexp     = regexp.MustCompile(`(?i)\b(sid|cookie|set-cookie|password|passwd|token|authorization)=([^;\s&]+)`)
	tcpConnTupleRegexp = regexp.MustCompile(`(?i)\b(?:read|write|dial)\s+tcp\d?\s+(?:[^\s]+->[^\s]+|[^\s:]+:\d+:)`)
	nowHealthSource    = time.Now
)

// UnwrapQBHealthInspector 从下载器（含 DynamicDownloader）提取可选的 qBittorrent 健康检查接口
func UnwrapQBHealthInspector(dl core.Downloader) core.QBHealthInspector {
	if dyn, ok := dl.(*DynamicDownloader); ok {
		dl = dyn.GetCurrent()
	}
	if insp, ok := dl.(core.QBHealthInspector); ok {
		return insp
	}
	return nil
}

// ValidateTorrentHash 校验并归一化种子 InfoHash（支持 40 位 SHA-1 与 64 位 SHA-256 十六进制）
func ValidateTorrentHash(raw string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if !hexHashRegexp.MatchString(norm) {
		return "", fmt.Errorf("%w: 非法 hash 格式 %q（仅允许 40 或 64 位十六进制字符）", ErrInvalidCleanupRequest, raw)
	}
	return norm, nil
}

// redactQBTransportError 对 qBittorrent 传输错误文本做统一脱敏，
// 屏蔽凭据、Cookie/会话 ID 以及 Go net/http 暴露的原始 TCP 连接地址元组。
func redactQBTransportError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	msg = urlCredRegexp.ReplaceAllString(msg, "${1}***@")
	msg = secretKVRegexp.ReplaceAllString(msg, "${1}=***")
	msg = tcpConnTupleRegexp.ReplaceAllString(msg, "<redacted-conn>")
	return msg
}

// sanitizeDiagError 对外部错误文本做基础脱敏，防止凭据、Cookie、会话 ID 或原始 TCP 地址元组外泄
func sanitizeDiagError(err error) string {
	msg := redactQBTransportError(err)
	if len(msg) > 240 {
		msg = msg[:240] + "..."
	}
	return msg
}

// FilterManagedTasks 仅保留由 Ani-Go 创建或追踪的下载任务（匹配配置的 qB 分类、ani-go/anigo-id-* 标签或数据库记录）。
// 仅在纯单元测试 stub（无 qB 分类且无数据库）时原样返回，避免干扰非 qB 桩测试。
func FilterManagedTasks(ctx context.Context, dl core.Downloader, db *gorm.DB, tasks []core.DownloadTask) []core.DownloadTask {
	inspector := UnwrapQBHealthInspector(dl)
	configuredCategory := ""
	if inspector != nil {
		configuredCategory = strings.TrimSpace(inspector.Category())
	}
	isRealNonQB := false
	if dl != nil && inspector == nil {
		name := strings.ToLower(strings.TrimSpace(dl.Name()))
		isRealNonQB = name == "transmission" || name == "aria2"
	}
	if inspector == nil && (!isRealNonQB || db == nil) {
		return tasks
	}

	var epRefs map[string]episodeRefMeta
	var dlRefs map[string]bool
	if db != nil {
		var err error
		epRefs, dlRefs, err = loadTrackedHashes(ctx, db)
		if err != nil {
			epRefs, dlRefs = nil, nil
		}
	}

	filtered := make([]core.DownloadTask, 0, len(tasks))
	for _, t := range tasks {
		normHash := strings.ToLower(strings.TrimSpace(t.Hash))
		_, inEp := epRefs[normHash]
		inDL := dlRefs[normHash]
		if inEp || inDL || isManagedByCategoryOrTag(t, configuredCategory) {
			filtered = append(filtered, t)
		}
	}
	return filtered
}

// InspectQBHealth 执行 qBittorrent 健康诊断（只读，不泄露凭据，仅统计 Ani-Go 创建/托管的任务）
func InspectQBHealth(ctx context.Context, dl core.Downloader, diskPath string) core.QBHealthReport {
	report := core.QBHealthReport{
		CheckedAt:        nowHealthSource().UTC(),
		ConnectionStatus: "unconfigured",
		Stats: core.TorrentStats{
			ByState: make(map[string]int),
		},
		Disk: core.DiskHealthStatus{
			Source:      "none",
			ThresholdGB: resolveMinFreeDiskGB(),
			Level:       "unknown",
		},
		Warnings: []string{},
	}

	if dl == nil {
		report.Downloader = "none"
		report.Error = "下载器未配置"
		report.Warnings = append(report.Warnings, "下载器未配置")
		return report
	}
	report.Downloader = dl.Name()

	inspector := UnwrapQBHealthInspector(dl)
	var snap core.QBTransferSnapshot
	var snapErr error
	var hasSnap bool

	if inspector != nil {
		if ver, err := inspector.GetAppVersion(ctx); err == nil {
			report.Version = ver
		} else {
			report.Warnings = append(report.Warnings, "无法读取 qBittorrent 版本信息")
		}
		snap, snapErr = inspector.GetTransferSnapshot(ctx)
		if snapErr == nil {
			hasSnap = true
			report.ConnectionStatus = snap.ConnectionStatus
			report.DHTNodes = snap.DHTNodes
			report.DownloadSpeed = snap.DownloadSpeed
			report.UploadSpeed = snap.UploadSpeed
		} else {
			report.ConnectionStatus = "unreachable"
			report.Warnings = append(report.Warnings, "无法读取 qBittorrent 传输状态")
		}
	}

	tasks, listErr := dl.List(ctx)
	if listErr != nil {
		report.ListDegraded = true
		report.CooldownRemainingSec = CooldownRemainingSeconds(listErr, dl)
		if hasSnap {
			// GetTransferSnapshot 成功说明 qBittorrent WebUI 连通正常，仅列表查询降级，避免返回 connected:false + connection_status:"connected" 的矛盾语义
			report.Connected = true
		} else {
			report.Connected = false
			report.ConnectionStatus = "unreachable"
		}
		report.Error = sanitizeDiagError(listErr)
		if report.Error == "" {
			report.Error = "无法获取下载任务列表"
		}
		warnMsg := "下载器任务列表获取失败"
		if errors.Is(listErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			if hasSnap {
				warnMsg = "健康探测超时，下载器任务列表统计已降级（传输状态正常）"
			} else {
				warnMsg = "健康探测超时，下载器任务列表获取失败"
			}
		} else if hasSnap {
			warnMsg = "下载器任务列表获取失败（传输状态正常，列表统计已降级）"
		}
		if report.CooldownRemainingSec > 0 {
			warnMsg = fmt.Sprintf("%s，预计 %d 秒后恢复重试", warnMsg, report.CooldownRemainingSec)
		}
		report.Warnings = append(report.Warnings, warnMsg)
		report.Disk = evaluateDiskHealth(diskPath, nil, snap.FreeSpaceBytes)
		if report.Disk.Warning {
			report.Warnings = append(report.Warnings, report.Disk.Message)
		}
		return report
	}

	report.Connected = true
	if inspector == nil {
		report.ConnectionStatus = "unsupported"
	} else if !hasSnap {
		// API 列表可读但传输快照失败时保留未知状态并附带告警
		report.ConnectionStatus = "unknown"
	}

	tasks = FilterManagedTasks(ctx, dl, database.DB, tasks)
	report.Stats = summarizeTorrentStats(tasks)
	if !hasSnap {
		var dlSum, upSum int64
		for _, t := range tasks {
			dlSum += t.SpeedDown
			upSum += t.SpeedUp
		}
		report.DownloadSpeed = dlSum
		report.UploadSpeed = upSum
	}

	report.Disk = evaluateDiskHealth(diskPath, tasks, snap.FreeSpaceBytes)

	// 汇总健康预警
	switch report.ConnectionStatus {
	case "disconnected":
		report.Warnings = append(report.Warnings, "qBittorrent 网络状态为 disconnected，可能存在网络或代理异常")
	case "firewalled":
		report.Warnings = append(report.Warnings, "qBittorrent 网络状态为 firewalled，入站连接可能受限")
	}
	if inspector != nil && hasSnap && report.DHTNodes < DefaultMinDHTNodes {
		report.Warnings = append(report.Warnings, fmt.Sprintf("DHT 节点数偏低 (%d < %d)", report.DHTNodes, DefaultMinDHTNodes))
	}
	if report.Stats.MissingFiles > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("检测到 %d 个文件缺失种子 (missingFiles)", report.Stats.MissingFiles))
	}
	clientErrOnly := report.Stats.Error - report.Stats.MissingFiles
	if clientErrOnly > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("检测到 %d 个客户端错误种子 (error)", clientErrOnly))
	}
	if report.Stats.Stalled > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("检测到 %d 个下载停滞或元数据卡住种子", report.Stats.Stalled))
	}
	if report.Disk.Warning && report.Disk.Message != "" {
		report.Warnings = append(report.Warnings, report.Disk.Message)
	}

	return report
}

func summarizeTorrentStats(tasks []core.DownloadTask) core.TorrentStats {
	stats := core.TorrentStats{
		Total:   len(tasks),
		ByState: make(map[string]int),
	}
	for _, t := range tasks {
		state := strings.ToLower(strings.TrimSpace(t.Status))
		if state == "" {
			state = "unknown"
		}
		stats.ByState[state]++

		switch state {
		case "downloading", "forceddl":
			stats.Downloading++
			stats.Active++
		case "metadl", "forcedmetadl":
			stats.Downloading++
			stats.Stalled++
			stats.Active++
		case "stalleddl", "stalled":
			stats.Stalled++
			stats.Downloading++
		case "queueddl", "allocating":
			stats.Downloading++
		case "uploading", "forcedup", "seeding":
			stats.Seeding++
			stats.Active++
		case "stalledup":
			stats.Seeding++
			stats.StalledUpload++
		case "queuedup":
			stats.Seeding++
		case "pauseddl", "stoppeddl", "pausedup", "stoppedup", "paused":
			stats.Paused++
		case "checkingdl", "checkingup", "checkingresumedata", "checking", "moving":
			stats.Checking++
		case "missingfiles":
			stats.MissingFiles++
			stats.Error++
		case "error":
			stats.Error++
		default:
			if t.SpeedDown > 0 || t.SpeedUp > 0 {
				stats.Active++
			}
		}
	}
	return stats
}

func evaluateDiskHealth(explicitPath string, tasks []core.DownloadTask, qbFreeBytes *int64) core.DiskHealthStatus {
	thresholdGB := resolveMinFreeDiskGB()
	status := core.DiskHealthStatus{
		Source:      "none",
		ThresholdGB: thresholdGB,
		Level:       "unknown",
	}

	if thresholdGB <= 0 {
		status.Message = "磁盘空间预警已关闭 (DISK_MIN_FREE_GB <= 0)"
	}

	var localTarget string
	var explicit bool
	if trimmed := strings.TrimSpace(explicitPath); trimmed != "" {
		localTarget = trimmed
		explicit = true
	} else {
		localTarget = discoverExistingDiskPath(tasks)
	}

	if localTarget != "" {
		probePath := localTarget
		if explicit {
			probePath = findExistingAncestor(localTarget)
		}
		if freeBytes, totalBytes, err := getDiskSpaceStats(probePath); err == nil {
			status.Path = localTarget
			status.Source = "local_fs"
			status.FreeBytes = freeBytes
			status.TotalBytes = totalBytes
			status.FreeGB = round2(float64(freeBytes) / float64(bytesPerGB))
			if totalBytes > 0 && freeBytes <= totalBytes {
				status.UsedPercent = round2(float64(totalBytes-freeBytes) / float64(totalBytes) * 100)
			}
			applyDiskWarningLevel(&status)
			return status
		}
	}

	// 回退使用 qBittorrent API 上报的剩余空间（适用于容器或跨节点场景）
	if qbFreeBytes != nil && *qbFreeBytes >= 0 {
		status.Source = "qbittorrent"
		status.FreeBytes = uint64(*qbFreeBytes)
		status.FreeGB = round2(float64(*qbFreeBytes) / float64(bytesPerGB))
		applyDiskWarningLevel(&status)
		return status
	}

	if status.Message == "" {
		status.Message = "未能获取下载磁盘剩余空间"
	}
	return status
}

func applyDiskWarningLevel(status *core.DiskHealthStatus) {
	if status.ThresholdGB <= 0 {
		status.Level = "ok"
		status.Warning = false
		return
	}
	switch {
	case status.FreeGB < status.ThresholdGB:
		status.Level = "critical"
		status.Warning = true
		status.Message = fmt.Sprintf("磁盘空间严重不足: 剩余 %.2f GB，低于安全阈值 %.2f GB", status.FreeGB, status.ThresholdGB)
	case status.FreeGB < status.ThresholdGB*2:
		status.Level = "warning"
		status.Warning = true
		status.Message = fmt.Sprintf("磁盘空间偏低预警: 剩余 %.2f GB，建议保持在 %.2f GB 以上", status.FreeGB, status.ThresholdGB*2)
	default:
		status.Level = "ok"
		status.Warning = false
	}
}

func discoverExistingDiskPath(tasks []core.DownloadTask) string {
	candidates := make([]string, 0, 6)
	if env := strings.TrimSpace(os.Getenv("DOWNLOAD_PATH")); env != "" {
		candidates = append(candidates, env)
	}
	if database.DB != nil {
		var settings []database.Setting
		if err := database.DB.Where("key IN ?", []string{"DOWNLOAD_PATH", "TV_BASE_PATH"}).Find(&settings).Error; err == nil {
			for _, s := range settings {
				if v := strings.TrimSpace(s.Value); v != "" {
					candidates = append(candidates, v)
				}
			}
		}
	}
	for _, t := range tasks {
		if p := strings.TrimSpace(t.SavePath); p != "" {
			candidates = append(candidates, p)
			break
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

type episodeRefMeta struct {
	Count        int
	HasOrganized bool
	HasManual    bool
}

// ScanOrphanTorrents 扫描无对应番剧/RSS 记录或文件缺失的孤儿种子（严格只读）
func ScanOrphanTorrents(ctx context.Context, dl core.Downloader, db *gorm.DB, opts core.OrphanScanOptions) (core.OrphanScanReport, error) {
	if dl == nil {
		return core.OrphanScanReport{}, ErrDownloaderUnavailable
	}
	if db == nil {
		return core.OrphanScanReport{}, ErrDatabaseUnavailable
	}

	opts = normalizeOrphanScanOptions(opts)
	inspector := UnwrapQBHealthInspector(dl)
	if opts.Category == "" && inspector != nil {
		opts.Category = strings.TrimSpace(inspector.Category())
	}

	connStatus := "unsupported"
	if inspector != nil {
		snap, err := inspector.GetTransferSnapshot(ctx)
		if err == nil {
			connStatus = snap.ConnectionStatus
		} else {
			connStatus = "unknown"
		}
	}

	tasks, err := dl.List(ctx)
	if err != nil {
		return core.OrphanScanReport{}, fmt.Errorf("获取下载列表失败: %s", sanitizeDiagError(err))
	}

	epRefs, dlRefs, err := loadTrackedHashes(ctx, db)
	if err != nil {
		return core.OrphanScanReport{}, fmt.Errorf("读取数据库种子记录失败: %w", err)
	}

	now := nowHealthSource().UTC()
	managedTasks := make([]core.DownloadTask, 0, len(tasks))
	for _, t := range tasks {
		normHash := strings.ToLower(strings.TrimSpace(t.Hash))
		_, inEp := epRefs[normHash]
		inDL := dlRefs[normHash]
		if inEp || inDL || isManagedByCategoryOrTag(t, opts.Category) {
			managedTasks = append(managedTasks, t)
		}
	}

	report := core.OrphanScanReport{
		Downloader:       dl.Name(),
		ConnectionStatus: connStatus,
		ScannedAt:        now,
		DryRun:           true,
		TotalTorrents:    len(managedTasks),
		Orphans:          []core.OrphanTorrent{},
	}

	for _, t := range managedTasks {
		orphan, ok := classifyOrphan(t, epRefs, dlRefs, opts, now)
		if !ok {
			continue
		}
		report.Orphans = append(report.Orphans, orphan)
		report.TotalBytes += t.Size
		if orphan.Protected {
			report.ProtectedCount++
		} else {
			report.RemovableCount++
		}
	}
	sort.Slice(report.Orphans, func(i, j int) bool {
		if report.Orphans[i].Protected != report.Orphans[j].Protected {
			return !report.Orphans[i].Protected
		}
		return report.Orphans[i].Hash < report.Orphans[j].Hash
	})
	report.OrphanCount = len(report.Orphans)
	return report, nil
}

// CleanupOrphanTorrents 预览或安全清理孤儿种子（默认 dry_run=true，永不默认删除物理文件）
func CleanupOrphanTorrents(ctx context.Context, dl core.Downloader, db *gorm.DB, req core.OrphanCleanupRequest) (core.OrphanCleanupResult, error) {
	dryRun := true
	if req.DryRun != nil {
		dryRun = *req.DryRun
	}

	if req.DeleteFiles && !req.ConfirmDeleteFiles {
		return core.OrphanCleanupResult{}, fmt.Errorf("%w: 设置 delete_files=true 时必须同时显式传入 confirm_delete_files=true", ErrInvalidCleanupRequest)
	}
	if req.GraceMinutes != nil && *req.GraceMinutes < 0 {
		return core.OrphanCleanupResult{}, fmt.Errorf("%w: grace_minutes 必须为非负整数", ErrInvalidCleanupRequest)
	}
	if req.ProtectProgress != nil && (math.IsNaN(*req.ProtectProgress) || math.IsInf(*req.ProtectProgress, 0) || *req.ProtectProgress <= 0 || *req.ProtectProgress > 1) {
		return core.OrphanCleanupResult{}, fmt.Errorf("%w: protect_progress 必须位于 (0, 1] 区间", ErrInvalidCleanupRequest)
	}

	targetHashes, err := normalizeAndValidateHashes(req.Hashes)
	if err != nil {
		return core.OrphanCleanupResult{}, err
	}

	if !dryRun {
		if len(targetHashes) == 0 {
			return core.OrphanCleanupResult{}, fmt.Errorf("%w: dry_run=false 时必须显式指定待清理的 hashes 列表", ErrInvalidCleanupRequest)
		}
		if len(targetHashes) > MaxOrphanDeleteBatch {
			return core.OrphanCleanupResult{}, fmt.Errorf("%w: 单次最多清理 %d 个种子，当前传入 %d 个", ErrInvalidCleanupRequest, MaxOrphanDeleteBatch, len(targetHashes))
		}
		type freshTransferSnapshotter interface {
			GetTransferSnapshotFresh(context.Context) (core.QBTransferSnapshot, error)
		}
		if fresh, ok := UnwrapQBHealthInspector(dl).(freshTransferSnapshotter); ok {
			_, _ = fresh.GetTransferSnapshotFresh(ctx)
		}
	}

	opts := core.OrphanScanOptions{
		CheckLocalFiles: req.CheckLocalFiles,
		GraceMinutes:    DefaultOrphanGraceMinutes,
		ProtectProgress: DefaultOrphanProtectProgress,
	}
	if req.GraceMinutes != nil {
		opts.GraceMinutes = *req.GraceMinutes
	}
	if req.ProtectProgress != nil {
		opts.ProtectProgress = *req.ProtectProgress
	}

	scanReport, err := ScanOrphanTorrents(ctx, dl, db, opts)
	if err != nil {
		return core.OrphanCleanupResult{}, err
	}

	result := core.OrphanCleanupResult{
		DryRun:           dryRun,
		DeleteFiles:      req.DeleteFiles,
		ConnectionStatus: scanReport.ConnectionStatus,
		ScannedAt:        scanReport.ScannedAt,
		TotalTorrents:    scanReport.TotalTorrents,
		OrphanCount:      scanReport.OrphanCount,
		Deleted:          []core.OrphanActionItem{},
		Skipped:          []core.OrphanActionItem{},
		Failed:           []core.OrphanActionItem{},
	}

	orphanMap := make(map[string]core.OrphanTorrent, len(scanReport.Orphans))
	for _, o := range scanReport.Orphans {
		orphanMap[strings.ToLower(strings.TrimSpace(o.Hash))] = o
	}

	if dryRun {
		selected := scanReport.Orphans
		if len(targetHashes) > 0 {
			selected = make([]core.OrphanTorrent, 0, len(targetHashes))
			for _, h := range targetHashes {
				o, ok := orphanMap[h]
				if !ok {
					result.Skipped = append(result.Skipped, core.OrphanActionItem{
						Hash:   h,
						Reason: "not_an_orphan_or_missing",
					})
					continue
				}
				selected = append(selected, o)
			}
		}
		result.Candidates = selected
		for _, o := range selected {
			if reason := cleanupBlockReason(o, req); reason != "" {
				result.Skipped = append(result.Skipped, core.OrphanActionItem{
					Hash:    o.Hash,
					Name:    o.Name,
					Status:  o.Status,
					Reasons: o.Reasons,
					Reason:  reason,
				})
			}
		}
		result.Message = fmt.Sprintf("dry-run 预览完成：共检测到 %d 个孤儿种子，候选 %d 个，预计拦截跳过 %d 个（未执行任何删除）", scanReport.OrphanCount, len(selected), len(result.Skipped))
		return result, nil
	}

	// 实删前检查下载器网络连通性，避免断网/代理异常时误清
	if scanReport.ConnectionStatus == "disconnected" {
		return result, ErrDownloaderDisconnected
	}

	for _, h := range targetHashes {
		o, ok := orphanMap[h]
		if !ok {
			result.Skipped = append(result.Skipped, core.OrphanActionItem{
				Hash:   h,
				Reason: "not_an_orphan_or_missing",
			})
			continue
		}
		if reason := cleanupBlockReason(o, req); reason != "" {
			result.Skipped = append(result.Skipped, core.OrphanActionItem{
				Hash:    o.Hash,
				Name:    o.Name,
				Status:  o.Status,
				Reasons: o.Reasons,
				Reason:  reason,
			})
			continue
		}
		if err := dl.Delete(ctx, o.Hash, req.DeleteFiles); err != nil {
			result.Failed = append(result.Failed, core.OrphanActionItem{
				Hash:    o.Hash,
				Name:    o.Name,
				Status:  o.Status,
				Reasons: o.Reasons,
				Error:   sanitizeDiagError(err),
			})
			continue
		}
		result.Deleted = append(result.Deleted, core.OrphanActionItem{
			Hash:    o.Hash,
			Name:    o.Name,
			Status:  o.Status,
			Reasons: o.Reasons,
		})
	}

	result.Message = fmt.Sprintf("孤儿清理完成：删除 %d 个，跳过 %d 个，失败 %d 个 (delete_files=%v)", len(result.Deleted), len(result.Skipped), len(result.Failed), req.DeleteFiles)
	return result, nil
}

func normalizeOrphanScanOptions(opts core.OrphanScanOptions) core.OrphanScanOptions {
	opts.Category = strings.TrimSpace(opts.Category)
	if opts.GraceMinutes <= 0 {
		opts.GraceMinutes = DefaultOrphanGraceMinutes
	}
	if opts.ProtectProgress <= 0 || opts.ProtectProgress > 1 || math.IsNaN(opts.ProtectProgress) {
		opts.ProtectProgress = DefaultOrphanProtectProgress
	}
	return opts
}

func normalizeAndValidateHashes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		norm, err := ValidateTorrentHash(r)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out, nil
}

func loadTrackedHashes(ctx context.Context, db *gorm.DB) (map[string]episodeRefMeta, map[string]bool, error) {
	var episodes []struct {
		TorrentHash        string
		Status             string
		ManualStatus       string
		DownloadFinishedAt *time.Time
	}
	if err := db.WithContext(ctx).Model(&database.Episode{}).
		Select("torrent_hash, status, manual_status, download_finished_at").
		Where("torrent_hash <> ''").
		Find(&episodes).Error; err != nil {
		return nil, nil, err
	}

	epRefs := make(map[string]episodeRefMeta, len(episodes))
	for _, ep := range episodes {
		h := strings.ToLower(strings.TrimSpace(ep.TorrentHash))
		if h == "" || strings.HasPrefix(h, "url:") {
			continue
		}
		meta := epRefs[h]
		meta.Count++
		if strings.EqualFold(ep.Status, "organized") || ep.DownloadFinishedAt != nil {
			meta.HasOrganized = true
		}
		if strings.TrimSpace(ep.ManualStatus) != "" {
			meta.HasManual = true
		}
		epRefs[h] = meta
	}

	var dlHashes []string
	if err := db.WithContext(ctx).Model(&database.DownloadRecord{}).
		Where("torrent_hash <> ''").
		Pluck("torrent_hash", &dlHashes).Error; err != nil {
		return nil, nil, err
	}

	dlRefs := make(map[string]bool, len(dlHashes))
	for _, raw := range dlHashes {
		h := strings.ToLower(strings.TrimSpace(raw))
		if h == "" || strings.HasPrefix(h, "url:") {
			continue
		}
		dlRefs[h] = true
	}
	return epRefs, dlRefs, nil
}

func classifyOrphan(t core.DownloadTask, epRefs map[string]episodeRefMeta, dlRefs map[string]bool, opts core.OrphanScanOptions, now time.Time) (core.OrphanTorrent, bool) {
	normHash := strings.ToLower(strings.TrimSpace(t.Hash))
	if normHash == "" {
		return core.OrphanTorrent{}, false
	}

	epMeta, inEpisodes := epRefs[normHash]
	inDownloadRecords := dlRefs[normHash]
	managed := inEpisodes || inDownloadRecords || isManagedByCategoryOrTag(t, opts.Category)

	state := strings.ToLower(strings.TrimSpace(t.Status))
	missing := state == "missingfiles"
	localMissing := false
	if opts.CheckLocalFiles && !missing {
		localMissing = isLocalTorrentMissing(t)
		if localMissing {
			missing = true
		}
	}

	var reasons []string
	if missing {
		reasons = append(reasons, "missing_files")
	}
	if !inEpisodes && !inDownloadRecords {
		reasons = append(reasons, "untracked")
	}
	if len(reasons) == 0 {
		return core.OrphanTorrent{}, false
	}

	var protectedReasons []string
	if !managed {
		protectedReasons = append(protectedReasons, "unmanaged_torrent")
	}
	if epMeta.HasOrganized {
		protectedReasons = append(protectedReasons, "has_organized_episode")
	}
	if epMeta.Count > 1 {
		protectedReasons = append(protectedReasons, "shared_multi_episode_hash")
	}
	if epMeta.HasManual {
		protectedReasons = append(protectedReasons, "manual_episode_status")
	}
	if isActiveDownloading(t, state) {
		protectedReasons = append(protectedReasons, "active_downloading")
	}
	if isSeedingState(state) && !missing {
		protectedReasons = append(protectedReasons, "active_seeding")
	}
	if !missing && float64(t.Progress) >= opts.ProtectProgress {
		protectedReasons = append(protectedReasons, "high_progress")
	}
	if !missing && t.AddedAt != nil && opts.GraceMinutes > 0 && now.Sub(*t.AddedAt) < time.Duration(opts.GraceMinutes)*time.Minute {
		protectedReasons = append(protectedReasons, "recently_added")
	}

	return core.OrphanTorrent{
		Hash:               normHash,
		Name:               t.Name,
		Status:             t.Status,
		Category:           t.Category,
		Tags:               t.Tags,
		SavePath:           t.SavePath,
		ContentPath:        t.ContentPath,
		Size:               t.Size,
		Progress:           t.Progress,
		SpeedDown:          t.SpeedDown,
		SpeedUp:            t.SpeedUp,
		AddedAt:            t.AddedAt,
		Managed:            managed,
		InEpisodes:         inEpisodes,
		InDownloadRecords:  inDownloadRecords,
		SharedEpisodeCount: epMeta.Count,
		LocalFileMissing:   localMissing,
		Reasons:            reasons,
		Protected:          len(protectedReasons) > 0,
		ProtectedReasons:   protectedReasons,
	}, true
}

func isManagedByCategoryOrTag(t core.DownloadTask, configuredCategory string) bool {
	if configuredCategory != "" && strings.EqualFold(strings.TrimSpace(t.Category), configuredCategory) {
		return true
	}
	for _, tag := range t.Tags {
		lower := strings.ToLower(strings.TrimSpace(tag))
		if lower == "ani-go" || strings.HasPrefix(lower, "anigo-id-") {
			return true
		}
	}
	return false
}

func isActiveDownloading(t core.DownloadTask, lowerState string) bool {
	if t.SpeedDown <= 0 {
		return false
	}
	switch lowerState {
	case "downloading", "forceddl", "metadl", "forcedmetadl":
		return true
	}
	return false
}

func isSeedingState(lowerState string) bool {
	switch lowerState {
	case "uploading", "seeding", "stalledup", "forcedup", "queuedup":
		return true
	}
	return false
}

// isLocalTorrentMissing 仅当本机存在父级 SavePath 根目录且目标内容路径返回 ErrNotExist 时才认定缺失，避免跨主机误报
func isLocalTorrentMissing(t core.DownloadTask) bool {
	savePath := strings.TrimSpace(t.SavePath)
	if savePath == "" || !filepath.IsAbs(savePath) {
		return false
	}
	if _, err := os.Stat(savePath); err != nil {
		return false
	}
	target := strings.TrimSpace(t.ContentPath)
	if target == "" {
		if strings.TrimSpace(t.Name) == "" {
			return false
		}
		target = filepath.Join(savePath, t.Name)
	}
	if !filepath.IsAbs(target) {
		return false
	}
	_, err := os.Stat(target)
	return errors.Is(err, os.ErrNotExist)
}

func cleanupBlockReason(o core.OrphanTorrent, req core.OrphanCleanupRequest) string {
	var blocks []string
	for _, r := range o.ProtectedReasons {
		switch r {
		case "unmanaged_torrent":
			if !req.ConfirmUnmanaged {
				blocks = append(blocks, r)
			}
		case "active_seeding":
			if !req.AllowSeeding {
				blocks = append(blocks, r)
			}
		default:
			blocks = append(blocks, r)
		}
	}
	if req.DeleteFiles && (o.InEpisodes || o.InDownloadRecords) {
		blocks = append(blocks, "refuse_delete_files_for_tracked_record")
	}
	return strings.Join(blocks, ",")
}
