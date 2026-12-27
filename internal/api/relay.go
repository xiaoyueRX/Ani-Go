package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/relay"
)

func (s *Server) getRelayManager() *relay.Manager {
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	if s.relayManager == nil {
		s.relayManager = relay.NewManager(nil, s.downloader, s.eventBus)
	}
	return s.relayManager
}

func decodeOptionalStrictJSON(w http.ResponseWriter, r *http.Request, dst any) (bool, error) {
	if r.Body == nil {
		return false, nil
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return false, errors.New("请求体包含多余内容")
	}
	return true, nil
}

// handleGetRelayConfig 读取远程中转热配置（密码字段严格脱敏返回）。
// GET /api/relay/config
func (s *Server) handleGetRelayConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	view, err := s.getRelayManager().GetConfigView()
	if err != nil {
		writeRelayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleUpdateRelayConfig 热更新远程中转配置（密码留空或脱敏占位符保留原值，无需重启）。
// PUT /api/relay/config
func (s *Server) handleUpdateRelayConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req relay.ConfigUpdate
	hasBody, err := decodeOptionalStrictJSON(w, r, &req)
	if err != nil || !hasBody {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	view, err := s.getRelayManager().UpdateConfig(req)
	if err != nil {
		writeRelayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleTestRelay 测试远程 qBittorrent 与选定回传通道连通性（支持传入未保存草稿）。
// POST /api/relay/test
func (s *Server) handleTestRelay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var draft relay.ConfigUpdate
	hasBody, err := decodeOptionalStrictJSON(w, r, &draft)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	var draftPtr *relay.ConfigUpdate
	if hasBody {
		draftPtr = &draft
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	res := s.getRelayManager().TestConnectivity(ctx, draftPtr)
	writeJSON(w, http.StatusOK, res)
}

// handleListRelayTasks 查询中转活动队列与历史记录。
// GET /api/relay/tasks?status=all|active|history|<state>&limit=50&offset=0
func (s *Server) handleListRelayTasks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	filter := relay.TaskListFilter{
		Status: strings.TrimSpace(r.URL.Query().Get("status")),
		Limit:  50,
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 || v > 200 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "limit 必须为 1 到 200 的整数"})
			return
		}
		filter.Limit = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "offset 必须为非负整数"})
			return
		}
		filter.Offset = v
	}

	res, err := s.getRelayManager().ListTasks(filter)
	if err != nil {
		writeRelayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleTriggerRelayScan 手动触发一次慢种扫描（支持 dry_run 预览）。
// POST /api/relay/scan
func (s *Server) handleTriggerRelayScan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req relay.ScanOptions
	if _, err := decodeOptionalStrictJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()

	mgr := s.getRelayManager()
	report, err := mgr.ScanOnce(ctx, req)
	if err != nil {
		writeRelayError(w, err)
		return
	}
	if !report.DryRun && req.Advance != nil && *req.Advance {
		if advErr := mgr.AdvanceTasks(ctx); advErr != nil {
			report.Errors = append(report.Errors, advErr.Error())
		}
	}
	writeJSON(w, http.StatusOK, report)
}

// handleCancelRelayTask 手动取消指定中转任务并回退恢复本地任务。
// POST /api/relay/tasks/{id}/cancel
func (s *Server) handleCancelRelayTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的任务 ID"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	task, err := s.getRelayManager().CancelTask(ctx, uint(id))
	if err != nil {
		writeRelayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// handleRetryRelayTask 手动重试失败或已取消的中转任务。
// POST /api/relay/tasks/{id}/retry
func (s *Server) handleRetryRelayTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的任务 ID"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	task, err := s.getRelayManager().RetryTask(ctx, uint(id))
	if err != nil {
		writeRelayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func writeRelayError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, relay.ErrInvalidConfig), errors.Is(err, relay.ErrNotConfigured):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	case errors.Is(err, relay.ErrTaskNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: err.Error()})
	case errors.Is(err, relay.ErrInvalidTransition), errors.Is(err, relay.ErrConcurrencyLimitReached):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
	case errors.Is(err, relay.ErrDownloaderUnavailable), errors.Is(err, relay.ErrDatabaseUnavailable):
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: err.Error()})
	default:
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: err.Error()})
	}
}
