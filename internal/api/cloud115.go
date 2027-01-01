package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"gorm.io/gorm/clause"
)

type cloud115Tasks interface {
	Add(context.Context, string, string) error
	List(context.Context, string, int) (cloud115.TaskPage, error)
}

type cloud115VideoCollector interface {
	CollectTaskVideos(context.Context, string, string) ([]cloud115.CloudFile, error)
}

type cloud115StrmConfigResponse struct {
	cloud115.StrmConfig
	AutoStatus cloud115.StrmAutoStatusSummary `json:"auto_status"`
}

func (s *Server) withCloud115(next func(http.ResponseWriter, *http.Request, cloud115Tasks, plugin.PluginContext)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s.pluginManager == nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "插件管理器不可用"})
			return
		}
		_, pctx, _ := s.pluginManager.PanelSnapshot(plugin.Cloud115ID)
		if pctx == nil {
			writeJSON(w, http.StatusConflict, errorResponse{Error: "请先启用 115 云下载插件"})
			return
		}
		service, _ := pctx.GetService(plugin.Cloud115Service)
		client, ok := service.(cloud115Tasks)
		if !ok || pctx.Context().Err() != nil {
			writeJSON(w, http.StatusConflict, errorResponse{Error: "115 云下载插件未就绪"})
			return
		}
		// HTTP 客户端断开或管理员停用插件时，取消已经发出的查询或提交。
		ctx, cancel := panelRequestContext(r, pctx)
		defer cancel()
		next(w, r.WithContext(ctx), client, pctx)
	}
}

func (s *Server) handleCloud115Config(w http.ResponseWriter, r *http.Request, _ cloud115Tasks, scope plugin.PluginContext) {
	s.servePanelCredential(w, r, "", scope, false)
}

func (s *Server) handleCloud115Tasks(w http.ResponseWriter, r *http.Request, client cloud115Tasks, scope plugin.PluginContext) {
	credential, err := s.pluginManager.AccessPanelCredential(r.Context(), scope, nil)
	if err != nil {
		writePanelStorageError(w, err)
		return
	}
	token := credential.Token
	if token == "" {
		writeJSON(w, http.StatusConflict, errorResponse{Error: "请先配置 115 开放平台访问令牌"})
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			Magnet string `json:"magnet"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req) != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的磁力提交请求"})
			return
		}
		magnet := strings.TrimSpace(req.Magnet)
		if cloud115.ValidateMagnet(magnet) != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请输入有效的 BitTorrent 磁力链接"})
			return
		}
		err = client.Add(r.Context(), token, magnet)
		if err == nil {
			writeJSON(w, http.StatusCreated, map[string]bool{"submitted": true})
			return
		}
	} else {
		page := 1
		if raw := r.URL.Query().Get("page"); raw != "" {
			page, err = strconv.Atoi(raw)
			if err != nil || page < 1 {
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "页码必须是正整数"})
				return
			}
		}
		var tasks cloud115.TaskPage
		tasks, err = client.List(r.Context(), token, page)
		if err == nil {
			writeJSON(w, http.StatusOK, tasks)
			return
		}
	}
	writeCloud115UpstreamError(w, err)
}

func loadCloud115StrmConfig() cloud115.StrmConfig {
	cfg := cloud115.DefaultStrmConfig()
	if raw, ok, err := database.GetSettingOptional(database.DB, cloud115.SettingKeyStrmConfig); err == nil && ok && strings.TrimSpace(raw) != "" {
		norm, perr := cloud115.ParseAndValidateStrmConfigJSON(raw)
		if perr != nil {
			log.Printf("⚠️ [115 .strm] %v，已安全降级为默认配置", perr)
			return cfg
		}
		return norm
	}
	return cfg
}

func loadCloud115StrmAutoState() cloud115.StrmAutoState {
	return cloud115.LoadStrmAutoState(database.DB)
}

func (s *Server) saveCloud115StrmAutoState(st cloud115.StrmAutoState) {
	_ = cloud115.SaveStrmAutoState(database.DB, st)
}

func (s *Server) handleCloud115StrmConfig(w http.ResponseWriter, r *http.Request, _ cloud115Tasks, _ plugin.PluginContext) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		writeJSON(w, http.StatusOK, cloud115StrmConfigResponse{
			StrmConfig: loadCloud115StrmConfig(),
			AutoStatus: loadCloud115StrmAutoState().Summary(cloud115.MaxAutoExportRetries),
		})
		return
	}
	if r.Method != http.MethodPut {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "不支持的请求方法"})
		return
	}
	var req cloud115.StrmConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的 .strm 配置 JSON"})
		return
	}
	norm, err := cloud115.NormalizeAndValidateStrmConfig(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库不可用"})
		return
	}
	raw, err := json.Marshal(norm)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "序列化 .strm 配置失败"})
		return
	}
	s.settingsMu.Lock()
	err = database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&database.Setting{
		Key:   cloud115.SettingKeyStrmConfig,
		Value: string(raw),
	}).Error
	s.settingsMu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存 .strm 配置失败"})
		return
	}
	if s.reloadIntervals != nil {
		s.reloadIntervals()
	}
	writeJSON(w, http.StatusOK, cloud115StrmConfigResponse{
		StrmConfig: norm,
		AutoStatus: loadCloud115StrmAutoState().Summary(cloud115.MaxAutoExportRetries),
	})
}

func (s *Server) handleCloud115StrmExport(w http.ResponseWriter, r *http.Request, client cloud115Tasks, scope plugin.PluginContext) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "不支持的请求方法"})
		return
	}
	credential, err := s.pluginManager.AccessPanelCredential(r.Context(), scope, nil)
	if err != nil {
		writePanelStorageError(w, err)
		return
	}
	token := credential.Token
	if token == "" {
		writeJSON(w, http.StatusConflict, errorResponse{Error: "请先配置 115 开放平台访问令牌"})
		return
	}
	collector, ok := client.(cloud115VideoCollector)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "当前 115 客户端不支持云端文件列表读取"})
		return
	}

	var req cloud115.StrmExportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的 .strm 导出请求"})
		return
	}
	req.InfoHash = strings.TrimSpace(req.InfoHash)
	req.FileID = strings.TrimSpace(req.FileID)
	req.TaskName = strings.TrimSpace(req.TaskName)
	if req.FileID == "" && req.InfoHash == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请提供 115 任务的 info_hash 或 file_id"})
		return
	}

	cfg := loadCloud115StrmConfig()
	if !cfg.Enabled && !req.DryRun {
		writeJSON(w, http.StatusConflict, errorResponse{Error: "请先在 115 插件卡片中启用并保存 .strm 输出配置"})
		return
	}
	if req.DryRun {
		if _, err := cloud115.NormalizeAndValidateStrmConfig(cloud115.StrmConfig{
			Enabled:     true,
			Preset:      cfg.Preset,
			BasePrefix:  cfg.BasePrefix,
			URLTemplate: cfg.URLTemplate,
			StripPrefix: cfg.StripPrefix,
			OutputDir:   cfg.OutputDir,
			URLEncode:   cfg.URLEncode,
			Overwrite:   cfg.Overwrite,
		}); err != nil {
			writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
			return
		}
	}

	// 若未直接传 file_id，则按 info_hash 在 115 云端任务列表中定位已完成的任务文件 ID
	if req.FileID == "" {
		found := false
		for page := 1; page <= cloud115.MaxTaskScanPages; page++ {
			list, lerr := client.List(r.Context(), token, page)
			if lerr != nil {
				writeCloud115UpstreamError(w, lerr)
				return
			}
			for _, task := range list.Tasks {
				if strings.EqualFold(strings.TrimSpace(task.InfoHash), req.InfoHash) {
					if task.Status != "completed" {
						writeJSON(w, http.StatusConflict, errorResponse{Error: "该 115 离线任务尚未完成，暂不能生成 .strm"})
						return
					}
					req.FileID = strings.TrimSpace(task.FileID)
					if req.TaskName == "" {
						req.TaskName = task.Name
					}
					found = true
					break
				}
			}
			if found || list.PageCount <= page {
				break
			}
		}
		if !found {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "未在 115 云端任务列表中找到该任务"})
			return
		}
		if req.FileID == "" {
			writeJSON(w, http.StatusConflict, errorResponse{Error: "该 115 任务未返回云端 file_id，请检查云盘目录"})
			return
		}
	}

	videos, err := collector.CollectTaskVideos(r.Context(), token, req.FileID)
	if err != nil {
		writeCloud115UpstreamError(w, err)
		return
	}
	if len(videos) == 0 {
		emptyRes := cloud115.StrmExportResult{
			DryRun:   req.DryRun,
			TaskName: req.TaskName,
			FileID:   req.FileID,
			Total:    0,
			Items:    []cloud115.StrmItemResult{},
		}
		if !req.DryRun && database.DB != nil {
			task := cloud115.Task{
				InfoHash: req.InfoHash,
				FileID:   req.FileID,
				Name:     req.TaskName,
				Status:   "completed",
			}
			_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
				st.RecordExported(task, emptyRes, time.Now().UTC())
			})
		}
		writeJSON(w, http.StatusOK, emptyRes)
		return
	}

	var resolvePath cloud115.StrmPathResolver
	if s.organizer != nil {
		resolvePath = func(ctx context.Context, filePath string, anime core.Anime, episode core.Episode) (cloud115.StrmPathPlan, error) {
			plan, err := s.organizer.Preview(ctx, filePath, anime, episode)
			if err != nil {
				return cloud115.StrmPathPlan{}, err
			}
			return cloud115.StrmPathPlan{
				RenderedPath: plan.RenderedPath,
				FinalPath:    plan.FinalPath,
			}, nil
		}
	}

	result, err := cloud115.ExportStrmFiles(r.Context(), cfg, resolvePath, s.taskParser, req, videos)
	if err != nil {
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
		return
	}
	if !req.DryRun {
		now := time.Now().UTC()
		var (
			refreshAttempted bool
			refreshed        bool
			refreshErr       string
		)
		if result.Generated > 0 && cfg.RefreshMediaLibrary && database.DB != nil {
			refreshAttempted = true
			msCfg := mediasync.LoadConfig(database.DB)
			refreshCtx, rcancel := context.WithTimeout(r.Context(), 15*time.Second)
			var rerr error
			refreshed, rerr = mediasync.TriggerLibraryRefresh(refreshCtx, msCfg, nil)
			rcancel()
			if rerr != nil {
				result.MediaLibraryError = rerr.Error()
				refreshErr = rerr.Error()
			} else if refreshed {
				result.MediaLibraryRefreshed = true
			}
		}
		if (result.Failed > 0 || result.Generated > 0 || result.Skipped > 0) && database.DB != nil {
			task := cloud115.Task{
				InfoHash: req.InfoHash,
				FileID:   req.FileID,
				Name:     req.TaskName,
				Status:   "completed",
			}
			_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
				if result.Failed > 0 {
					st.RecordFailure(task, fmt.Sprintf("部分视频导出失败 (%d/%d)", result.Failed, result.Total), now)
				} else {
					st.RecordExported(task, result, now)
				}
				if refreshAttempted {
					if refreshErr != "" {
						st.LastRefreshed = false
						st.LastRefreshError = refreshErr
					} else if refreshed {
						st.LastRefreshed = true
						st.LastRefreshAt = now.Format(time.RFC3339)
						st.LastRefreshError = ""
					} else {
						st.LastRefreshed = false
						st.LastRefreshError = ""
					}
				}
			})
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func writeCloud115UpstreamError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, cloud115.ErrUnauthorized):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "115 授权无效或已过期，请检查权限并更新访问令牌"})
	case errors.Is(err, cloud115.ErrRateLimited):
		writeJSON(w, http.StatusTooManyRequests, errorResponse{Error: "115 请求频率受限，请稍后重试"})
	case errors.Is(err, context.Canceled):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "115 请求已取消，重新提交前请先刷新云端任务"})
	default:
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "115 暂未确认请求成功，请检查云端任务、离线配额及服务状态"})
	}
}
