package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

// qbHealthCheckTimeout 对齐单次 qBittorrent List() 20s 预算并留出余量，
// 避免父 context 在 15s 提前取消导致健康状态失真。
var qbHealthCheckTimeout = 25 * time.Second

// handleQBHealth 返回 qBittorrent 健康诊断报告（只读）
// GET /api/downloads/qb/health?disk_path=...
func (s *Server) handleQBHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), qbHealthCheckTimeout)
	defer cancel()

	diskPath := strings.TrimSpace(r.URL.Query().Get("disk_path"))
	report := downloader.InspectQBHealth(ctx, s.downloader, diskPath)
	writeJSON(w, http.StatusOK, report)
}

// handleScanOrphanTorrents 扫描 qBittorrent 中无番剧/RSS 记录或文件缺失的孤儿种子（只读预览）
// GET /api/downloads/orphans?check_local_files=false&category=...&grace_minutes=20&protect_progress=0.85
func (s *Server) handleScanOrphanTorrents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	opts := core.OrphanScanOptions{
		Category:        strings.TrimSpace(r.URL.Query().Get("category")),
		CheckLocalFiles: r.URL.Query().Get("check_local_files") == "true",
		GraceMinutes:    downloader.DefaultOrphanGraceMinutes,
		ProtectProgress: downloader.DefaultOrphanProtectProgress,
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("grace_minutes")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "grace_minutes 必须为非负整数"})
			return
		}
		opts.GraceMinutes = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("protect_progress")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "protect_progress 必须位于 (0, 1] 区间"})
			return
		}
		opts.ProtectProgress = v
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	report, err := downloader.ScanOrphanTorrents(ctx, s.downloader, database.DB, opts)
	if err != nil {
		writeOrphanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleCleanupOrphanTorrents 执行孤儿种子清理（默认 dry_run=true 仅预览不删除）
// POST /api/downloads/orphans/cleanup
func (s *Server) handleCleanupOrphanTorrents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	var req core.OrphanCleanupRequest
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			if !errors.Is(err, io.EOF) {
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
				return
			}
		} else {
			var extra interface{}
			if err := dec.Decode(&extra); err != io.EOF {
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
				return
			}
		}
	}

	if req.GraceMinutes != nil && *req.GraceMinutes < 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "grace_minutes 必须为非负整数"})
		return
	}
	if req.ProtectProgress != nil && (math.IsNaN(*req.ProtectProgress) || math.IsInf(*req.ProtectProgress, 0) || *req.ProtectProgress <= 0 || *req.ProtectProgress > 1) {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "protect_progress 必须位于 (0, 1] 区间"})
		return
	}

	// 实删路径与常规删除接口共用互斥锁，避免并发归属检查竞态
	dryRun := req.DryRun == nil || *req.DryRun
	if !dryRun {
		s.deleteMu.Lock()
		defer s.deleteMu.Unlock()
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	result, err := downloader.CleanupOrphanTorrents(ctx, s.downloader, database.DB, req)
	if err != nil {
		writeOrphanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeOrphanError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, downloader.ErrInvalidCleanupRequest):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	case errors.Is(err, downloader.ErrDownloaderDisconnected):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
	case errors.Is(err, downloader.ErrDownloaderUnavailable), errors.Is(err, downloader.ErrDatabaseUnavailable):
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: err.Error()})
	default:
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: err.Error()})
	}
}
