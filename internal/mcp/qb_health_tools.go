package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

// RegisterQBHealthTools 注册 qBittorrent 只读健康诊断与孤儿种子 dry-run 预览工具
func (s *Server) RegisterQBHealthTools(dl core.Downloader) {
	s.RegisterTool(Tool{
		Name:        "qb_health_check",
		Description: "只读诊断 qBittorrent 连接状态、版本、上传/下载速率、种子统计与磁盘空间预警",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"disk_path": {
					Type:        "string",
					Description: "可选的本地磁盘检测路径（留空则自动探测或读取 qB 剩余空间）",
				},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		diskPath, _, err := parseStringArg(args, "disk_path")
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()

		report := downloader.InspectQBHealth(callCtx, dl, strings.TrimSpace(diskPath))
		var sb strings.Builder
		sb.WriteString("🩺 **qBittorrent 健康诊断报告**\n\n")
		sb.WriteString(fmt.Sprintf("- **下载器**: %s\n", report.Downloader))
		if report.Version != "" {
			sb.WriteString(fmt.Sprintf("- **版本**: %s\n", report.Version))
		}
		sb.WriteString(fmt.Sprintf("- **连接状态**: %s (connected=%v)\n", report.ConnectionStatus, report.Connected))
		sb.WriteString(fmt.Sprintf("- **速率**: ↓ %.2f KiB/s | ↑ %.2f KiB/s | DHT: %d\n",
			float64(report.DownloadSpeed)/1024, float64(report.UploadSpeed)/1024, report.DHTNodes))
		sb.WriteString(fmt.Sprintf("- **种子统计**: 总计 %d | 活跃 %d | 下载中 %d | 做种 %d | 暂停 %d | 停滞 %d | 错误 %d | 缺失文件 %d\n",
			report.Stats.Total, report.Stats.Active, report.Stats.Downloading, report.Stats.Seeding,
			report.Stats.Paused, report.Stats.Stalled, report.Stats.Error, report.Stats.MissingFiles))
		sb.WriteString(fmt.Sprintf("- **磁盘预警**: [%s] 剩余 %.2f GB (阈值 %.2f GB, 来源=%s)\n",
			report.Disk.Level, report.Disk.FreeGB, report.Disk.ThresholdGB, report.Disk.Source))
		if report.Error != "" {
			sb.WriteString(fmt.Sprintf("- **错误**: %s\n", report.Error))
		}
		if len(report.Warnings) > 0 {
			sb.WriteString("\n**告警项**:\n")
			for _, w := range report.Warnings {
				sb.WriteString(fmt.Sprintf("- ⚠️ %s\n", w))
			}
		}
		return TextResult(sb.String()), nil
	})

	s.RegisterTool(Tool{
		Name:        "qb_orphan_preview",
		Description: "只读 dry-run 预览 qBittorrent 中无番剧/RSS 记录或文件缺失的孤儿种子（绝不执行删除）",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"check_local_files": {
					Type:        "boolean",
					Description: "是否同时核验本机下载目录文件是否缺失（默认 false）",
				},
				"limit": {
					Type:        "integer",
					Description: "最多展示的孤儿条目数（默认 20，最大 50）",
				},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*ToolCallResult, error) {
		if dl == nil {
			return ErrorResult("下载器未配置"), nil
		}
		if database.DB == nil {
			return ErrorResult("数据库未就绪"), nil
		}
		checkLocal, err := parseBoolArg(args, "check_local_files", false)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}
		limit, _, err := parseBoundedIntArg(args, "limit", 20, 1, 50, true)
		if err != nil {
			return ErrorResult(err.Error()), nil
		}

		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()

		report, err := downloader.ScanOrphanTorrents(callCtx, dl, database.DB, core.OrphanScanOptions{
			CheckLocalFiles: checkLocal,
			GraceMinutes:    downloader.DefaultOrphanGraceMinutes,
			ProtectProgress: downloader.DefaultOrphanProtectProgress,
		})
		if err != nil {
			return ErrorResult(fmt.Sprintf("孤儿种子预览失败: %v", err)), nil
		}

		var sb strings.Builder
		sb.WriteString("🧹 **孤儿种子 dry-run 预览（仅预览，未删除）**\n\n")
		sb.WriteString(fmt.Sprintf("- **总种子数**: %d | **孤儿数**: %d | **受保护**: %d | **可清理候选**: %d\n",
			report.TotalTorrents, report.OrphanCount, report.ProtectedCount, report.RemovableCount))
		if report.OrphanCount == 0 {
			sb.WriteString("\n当前未发现孤儿种子。")
			return TextResult(sb.String()), nil
		}

		display := limit
		if len(report.Orphans) < display {
			display = len(report.Orphans)
		}
		sb.WriteString(fmt.Sprintf("\n展示前 %d 条：\n", display))
		for i := 0; i < display; i++ {
			o := report.Orphans[i]
			tag := "可清理候选"
			if o.Protected {
				tag = "受保护: " + strings.Join(o.ProtectedReasons, ",")
			}
			sb.WriteString(fmt.Sprintf("%d. `%s` %s | 状态=%s | 原因=%s | %s\n",
				i+1, o.Hash, o.Name, o.Status, strings.Join(o.Reasons, ","), tag))
		}
		return TextResult(sb.String()), nil
	})
}
