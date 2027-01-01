package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/seedcleanup"
)

func decodeStrictOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON payload")
	}
	return nil
}

// resolveLiveBGMProvider 构造或同步当前最新的 BGMTVProvider（支持热切换令牌与镜像）
func (s *Server) resolveLiveBGMProvider(overrideToken string) *metadata.BGMTVProvider {
	var token string
	var mirrors []string
	var hasTokenSetting bool

	if database.DB != nil {
		var rows []database.Setting
		if err := database.DB.Where("key IN ?", []string{"BGMTV_USER_TOKEN", "BGMTV_DOMAIN", "BGMTV_MIRROR_DOMAINS"}).Find(&rows).Error; err == nil {
			vals := make(map[string]string, len(rows))
			for _, row := range rows {
				vals[row.Key] = strings.TrimSpace(row.Value)
			}
			if v, ok := vals["BGMTV_USER_TOKEN"]; ok {
				hasTokenSetting = true
				token = v
			}
			if vals["BGMTV_DOMAIN"] != "" {
				mirrors = append(mirrors, vals["BGMTV_DOMAIN"])
			}
			if vals["BGMTV_MIRROR_DOMAINS"] != "" {
				for _, part := range strings.Split(vals["BGMTV_MIRROR_DOMAINS"], ",") {
					if m := strings.TrimSpace(part); m != "" {
						mirrors = append(mirrors, m)
					}
				}
			}
		}
	}

	if strings.TrimSpace(overrideToken) != "" {
		// 使用临时覆盖令牌做探测时，复用镜像列表但不污染常驻实例的令牌
		if len(mirrors) == 0 && s.md != nil {
			if p, ok := s.md.(*metadata.BGMTVProvider); ok {
				return metadata.NewBGMTVProvider(overrideToken, p.MirrorDomains())
			}
		}
		return metadata.NewBGMTVProvider(overrideToken, mirrors)
	}

	if s.md != nil {
		if p, ok := s.md.(*metadata.BGMTVProvider); ok {
			if hasTokenSetting {
				p.SetUserToken(token)
			}
			if len(mirrors) > 0 {
				p.SetMirrorDomains(mirrors)
			}
			return p
		}
	}

	return metadata.NewBGMTVProvider(token, mirrors)
}

// ============================================================
// Bangumi Token 守护 API
// ============================================================

type bgmTokenStatusResponse struct {
	mediasync.BGMTokenStatus
	AuthCooldownActive       bool  `json:"auth_cooldown_active,omitempty"`
	AuthCooldownRemainingSec int64 `json:"auth_cooldown_remaining_sec,omitempty"`
	AuthCooldownStep         int   `json:"auth_cooldown_step,omitempty"`
}

// handleGetBGMTokenStatus 查询 Bangumi Token 守护持久化状态
// GET /api/bgm/token/status
func (s *Server) handleGetBGMTokenStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	provider := s.resolveLiveBGMProvider("")
	st := mediasync.LoadBGMTokenStatus(database.DB, provider.HasUserToken())
	resp := bgmTokenStatusResponse{BGMTokenStatus: st}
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
	writeJSON(w, http.StatusOK, resp)
}

type bgmTokenCheckRequest struct {
	Token string `json:"token,omitempty"`
}

// handleCheckBGMToken 立即触发一次 Bangumi Token 健康校验并持久化结果
// POST /api/bgm/token/check
func (s *Server) handleCheckBGMToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	var req bgmTokenCheckRequest
	if err := decodeStrictOptionalJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// 若前端传入未保存的临时令牌，直接做即时探测（不覆盖已持久化状态）
	if strings.TrimSpace(req.Token) != "" {
		tempProvider := s.resolveLiveBGMProvider(req.Token)
		st := mediasync.CheckBGMToken(ctx, nil, tempProvider, "manual_probe")
		writeJSON(w, http.StatusOK, st)
		return
	}

	provider := s.resolveLiveBGMProvider("")
	st := mediasync.CheckBGMToken(ctx, database.DB, provider, "manual")
	if isBGMToken401Status(st) {
		s.notifyBGMToken401(ctx, "manual", st, "")
	}
	writeJSON(w, http.StatusOK, st)
}

// ============================================================
// 媒体服务器适配器与双向同步 API
// ============================================================

// handleGetMediaSyncConfig 读取媒体服务器适配器脱敏配置与最近同步报告
// GET /api/mediasync/config
func (s *Server) handleGetMediaSyncConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	cfg := mediasync.LoadConfig(database.DB)
	writeJSON(w, http.StatusOK, cfg.ToView(database.DB))
}

// handleUpdateMediaSyncConfig 热更新媒体服务器适配器与同步策略配置
// PUT /api/mediasync/config
func (s *Server) handleUpdateMediaSyncConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	var req mediasync.ConfigUpdate
	if err := decodeStrictOptionalJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	s.settingsMu.Lock()
	saved, intervalChanged, err := mediasync.SaveConfig(database.DB, req)
	s.settingsMu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if intervalChanged && s.reloadIntervals != nil {
		s.reloadIntervals()
	}
	writeJSON(w, http.StatusOK, saved.ToView(database.DB))
}

// handleTestMediaSyncConnection 测试指定或当前已保存媒体服务器适配器的连通性
// POST /api/mediasync/test
func (s *Server) handleTestMediaSyncConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	var req mediasync.ConfigUpdate
	if err := decodeStrictOptionalJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	effective, _, err := mediasync.MergeConfigUpdate(mediasync.LoadConfig(database.DB), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	adapter, err := mediasync.NewAdapter(effective, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	result := adapter.TestConnection(ctx)
	writeJSON(w, http.StatusOK, result)
}

// handleRunMediaSync 手动触发一次媒体服务器与 Bangumi 双向同步
// POST /api/mediasync/run
func (s *Server) handleRunMediaSync(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	if !s.mediaSyncRunning.CompareAndSwap(false, true) {
		writeJSON(w, http.StatusConflict, errorResponse{Error: "双向同步正在执行中，请稍后再试"})
		return
	}
	defer s.mediaSyncRunning.Store(false)

	cfg := mediasync.LoadConfig(database.DB)
	adapter, err := mediasync.NewAdapter(cfg, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	report, err := mediasync.RunSync(ctx, database.DB, cfg, adapter, s.resolveLiveBGMProvider(""))
	if report.BGMTokenStatus == mediasync.BGMTokenStatusExpired {
		st := mediasync.LoadBGMTokenStatus(database.DB, true)
		if isBGMToken401Status(st) || st.Status == mediasync.BGMTokenStatusExpired {
			s.notifyBGMToken401(ctx, "media_sync", st, strings.Join(report.Errors, "; "))
		}
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  err.Error(),
			"report": report,
		})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleListMediaSyncHistory 查询最近的双向同步历史记录
// GET /api/mediasync/history?limit=50
func (s *Server) handleListMediaSyncHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 || v > 200 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "limit 必须为 1 到 200 的整数"})
			return
		}
		limit = v
	}
	rows, err := mediasync.ListHistory(database.DB, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取同步历史失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": rows,
		"total": len(rows),
	})
}

// ============================================================
// 看完/入库超期自动清旧种 API
// ============================================================

// handleGetSeedCleanupConfig 读取自动清旧种配置与最近一次报告
// GET /api/seedcleanup/config
func (s *Server) handleGetSeedCleanupConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	cfg := seedcleanup.LoadConfig(database.DB)
	writeJSON(w, http.StatusOK, cfg)
}

type seedCleanupConfigRequest struct {
	Enabled         *bool    `json:"enabled,omitempty"`
	DryRun          *bool    `json:"dry_run,omitempty"`
	Mode            *string  `json:"mode,omitempty"`
	MinSeedDays     *float64 `json:"min_seed_days,omitempty"`
	ImportedAgeDays *float64 `json:"imported_age_days,omitempty"`
	MinRatio        *float64 `json:"min_ratio,omitempty"`
	DeleteFiles     *bool    `json:"delete_files,omitempty"`
	DownloadRoots   []string `json:"download_roots,omitempty"`
	MediaRoots      []string `json:"media_roots,omitempty"`
	Interval        *string  `json:"interval,omitempty"`
	MaxBatch        *int     `json:"max_batch,omitempty"`
}

func (req seedCleanupConfigRequest) toUpdate() seedcleanup.ConfigUpdate {
	return seedcleanup.ConfigUpdate{
		Enabled:         req.Enabled,
		DryRun:          req.DryRun,
		Mode:            req.Mode,
		MinSeedDays:     req.MinSeedDays,
		ImportedAgeDays: req.ImportedAgeDays,
		MinRatio:        req.MinRatio,
		DeleteFiles:     req.DeleteFiles,
		DownloadRoots:   req.DownloadRoots,
		HasDownloadRoot: req.DownloadRoots != nil,
		MediaRoots:      req.MediaRoots,
		HasMediaRoot:    req.MediaRoots != nil,
		Interval:        req.Interval,
		MaxBatch:        req.MaxBatch,
	}
}

func (req seedCleanupConfigRequest) hasOverride() bool {
	return req.Mode != nil || req.MinSeedDays != nil || req.ImportedAgeDays != nil ||
		req.MinRatio != nil || req.DeleteFiles != nil || req.DownloadRoots != nil ||
		req.MediaRoots != nil || req.MaxBatch != nil
}

// handleUpdateSeedCleanupConfig 热更新清旧种规则与开关
// PUT /api/seedcleanup/config
func (s *Server) handleUpdateSeedCleanupConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	var req seedCleanupConfigRequest
	if err := decodeStrictOptionalJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	s.settingsMu.Lock()
	saved, intervalChanged, err := seedcleanup.SaveConfig(database.DB, req.toUpdate())
	s.settingsMu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if intervalChanged && s.reloadIntervals != nil {
		s.reloadIntervals()
	}
	writeJSON(w, http.StatusOK, saved)
}

// handlePreviewSeedCleanup 强制以 dry_run=true 执行清旧种预演（绝不触发实际删除）
// POST /api/seedcleanup/preview
func (s *Server) handlePreviewSeedCleanup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	var req seedCleanupConfigRequest
	if err := decodeStrictOptionalJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	dryTrue := true
	opts := seedcleanup.RunOptions{DryRun: &dryTrue}
	if req.hasOverride() {
		upd := req.toUpdate()
		opts.ConfigOverride = &upd
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	report, err := seedcleanup.Run(ctx, database.DB, s.downloader, opts)
	if err != nil {
		if isSeedCleanupDownloaderError(err) {
			if cooldownSec := downloader.CooldownRemainingSeconds(err, s.downloader); cooldownSec > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(cooldownSec))
			}
			writeJSON(w, http.StatusBadGateway, errorResponse{Error: err.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func isSeedCleanupDownloaderError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, downloader.ErrQBListCooldown) ||
		errors.Is(err, downloader.ErrQBLoginCooldown) ||
		errors.Is(err, downloader.ErrDownloaderDisconnected) ||
		errors.Is(err, downloader.ErrDownloaderUnavailable) ||
		errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "获取 qbittorrent 任务列表失败") ||
		strings.Contains(msg, "冷却熔断") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "timeout")
}

// handleRunSeedCleanup 执行清旧种（默认 dry_run=true；仅显式 dry_run=false 时实删，并受路径防线硬保护）
// POST /api/seedcleanup/run
func (s *Server) handleRunSeedCleanup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	var req seedCleanupConfigRequest
	if err := decodeStrictOptionalJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	// 安全默认：未显式传入 dry_run=false 时强制走 dry_run=true
	dryRun := true
	if req.DryRun != nil {
		dryRun = *req.DryRun
	}
	if !dryRun {
		s.deleteMu.Lock()
		defer s.deleteMu.Unlock()
	}

	opts := seedcleanup.RunOptions{DryRun: &dryRun}
	if req.hasOverride() {
		upd := req.toUpdate()
		opts.ConfigOverride = &upd
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()

	report, err := seedcleanup.Run(ctx, database.DB, s.downloader, opts)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func isBGMToken401Status(st mediasync.BGMTokenStatus) bool {
	if st.Status != mediasync.BGMTokenStatusExpired {
		return false
	}
	if st.HTTPStatus == http.StatusUnauthorized || st.HTTPStatus == http.StatusForbidden {
		return true
	}
	lowErr := strings.ToLower(st.Error)
	return strings.Contains(st.Message, "401") || strings.Contains(lowErr, "401") || strings.Contains(lowErr, "unauthorized")
}

func (s *Server) notifyBGMToken401(ctx context.Context, trigger string, st mediasync.BGMTokenStatus, detail string) {
	httpStatus := st.HTTPStatus
	if httpStatus == 0 {
		httpStatus = http.StatusUnauthorized
	}
	msg := strings.TrimSpace(st.Message)
	if msg == "" {
		msg = "Bangumi Token 已失效 (401)，请重新授权或更新令牌"
	}
	extra := strings.TrimSpace(detail)
	if extra == "" {
		extra = strings.TrimSpace(st.Error)
	}
	if extra != "" && !strings.Contains(msg, extra) {
		msg = fmt.Sprintf("%s（%s）", msg, extra)
	}
	meta := map[string]any{
		"http_status": httpStatus,
		"username":    st.Username,
		"trigger":     trigger,
	}
	if bus := s.notifyBus(); bus != nil {
		bus.Emit(ctx, notify.Event{
			Type:       notify.EventFaultBGMToken401,
			Severity:   notify.SeverityError,
			Title:      "Bangumi Token 失效 (401)",
			Message:    msg,
			Metadata:   meta,
			OccurredAt: time.Now(),
		})
		return
	}
	if s.eventBus != nil {
		s.eventBus.Publish(core.Event{
			Type: notify.EventFaultBGMToken401,
			Time: time.Now(),
			Payload: map[string]any{
				"title":       "Bangumi Token 失效 (401)",
				"message":     msg,
				"severity":    notify.SeverityError,
				"http_status": httpStatus,
				"username":    st.Username,
				"trigger":     trigger,
			},
		})
	}
}
