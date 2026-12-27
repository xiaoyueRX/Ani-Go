package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

// ============================================================
// 下载队列
// ============================================================

// handleListDownloads 获取当前下载队列
// GET /api/downloads
func (s *Server) handleListDownloads(w http.ResponseWriter, r *http.Request) {
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	tasks, err := s.downloader.List(r.Context())
	if err != nil {
		log.Printf("⚠️  获取下载列表失败 (下载器可能未启动或连接断开): %v", err)
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "无法取得下载任务，请检查下载器连接"})
		return
	}
	if !strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "all") {
		tasks = downloader.FilterManagedTasks(r.Context(), s.downloader, database.DB, tasks)
	}

	type downloadResponse struct {
		Hash          string  `json:"hash"`
		Name          string  `json:"name"`
		SavePath      string  `json:"save_path"`
		Status        string  `json:"status"`
		DisplayStatus string  `json:"display_status"`
		CanPause      bool    `json:"can_pause"`
		CanResume     bool    `json:"can_resume"`
		Complete      bool    `json:"complete"`
		Progress      float32 `json:"progress"`
		SpeedDown     int64   `json:"speed_down"`
		SpeedUp       int64   `json:"speed_up"`
		Size          int64   `json:"size"`
		Done          int64   `json:"done"`
		Uploaded      int64   `json:"uploaded"`
		Ratio         float64 `json:"ratio"`
		SeedingTime   int64   `json:"seeding_time"`
	}

	result := make([]downloadResponse, 0, len(tasks))
	for _, t := range tasks {
		complete := t.IsComplete()
		result = append(result, downloadResponse{
			Hash:          t.Hash,
			Name:          t.Name,
			SavePath:      t.SavePath,
			Status:        t.Status,
			DisplayStatus: downloadDisplayStatus(t.Status, complete),
			CanPause:      downloader.CanPause(t.Status),
			CanResume:     downloader.CanResume(t.Status),
			Complete:      complete,
			Progress:      t.Progress,
			SpeedDown:     t.SpeedDown,
			SpeedUp:       t.SpeedUp,
			Size:          t.Size,
			Done:          t.Done,
			Uploaded:      t.Uploaded,
			Ratio:         t.Ratio,
			SeedingTime:   t.SeedingTime,
		})
	}

	writeJSON(w, http.StatusOK, result)
}

// 展示状态统一转换，API 同时保留下载器的原始状态供调用方查询。
func downloadDisplayStatus(status string, complete bool) string {
	if downloader.CanResume(status) {
		return "paused"
	}
	switch strings.ToLower(status) {
	case "active":
		if complete {
			return "completed"
		}
		return "downloading"
	case "downloading", "stalleddl", "forceddl", "metadl", "forcedmetadl":
		return "downloading"
	case "uploading", "seeding", "stalledup", "forcedup":
		return "seeding"
	case "waiting", "queued", "queueddl", "queuedup":
		return "queued"
	case "checking", "checkingdl", "checkingup", "checkingresumedata":
		return "checking"
	case "error", "missingfiles":
		return "error"
	case "complete", "completed":
		return "completed"
	}
	return status
}

// handleCreateDownload 直接添加下载任务（无需订阅）
// POST /api/downloads
func (s *Server) handleCreateDownload(w http.ResponseWriter, r *http.Request) {
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	var req struct {
		Title      string `json:"title"`
		URL        string `json:"url"`
		Magnet     string `json:"magnet"`
		InfoHash   string `json:"info_hash"`
		SavePath   string `json:"save_path"`
		GroupName  string `json:"group_name"`
		Resolution string `json:"resolution"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求参数格式错误"})
		return
	}

	if req.URL == "" && req.Magnet == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "必须提供 url 或 magnet 下载链接"})
		return
	}
	if req.Title == "" {
		if req.Magnet != "" {
			req.Title = "Magnet Download"
		} else {
			req.Title = "Direct Download"
		}
	}

	item := core.TorrentItem{
		Title:      req.Title,
		URL:        req.URL,
		MagnetURL:  req.Magnet,
		InfoHash:   req.InfoHash,
		GroupName:  req.GroupName,
		Resolution: req.Resolution,
	}

	if err := s.downloader.Add(r.Context(), item, req.SavePath); err != nil {
		log.Printf("❌ 直接添加下载任务失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("添加下载失败: %v", err)})
		return
	}

	log.Printf("📥 用户通过 API 直接添加下载任务: %s", req.Title)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "添加下载任务成功",
		"title":   req.Title,
	})
}

// handleDeleteDownload 删除下载任务
// DELETE /api/downloads/{hash}
func (s *Server) handleDeleteDownload(w http.ResponseWriter, r *http.Request) {
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	hash := r.PathValue("hash")
	if hash == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "缺少 hash 参数"})
		return
	}

	deleteFiles := r.URL.Query().Get("delete_files") == "true"

	if err := s.downloader.Delete(r.Context(), hash, deleteFiles); err != nil {
		log.Printf("❌ 删除下载任务失败 [%s]: %v", hash, err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("删除下载任务失败: %v", err)})
		return
	}

	log.Printf("🗑️  已删除下载任务 [%s] (delete_files=%v)", hash, deleteFiles)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "删除任务成功",
		"hash":    hash,
	})
}

// handlePauseDownload 暂停下载任务
// POST /api/downloads/{hash}/pause
func (s *Server) handlePauseDownload(w http.ResponseWriter, r *http.Request) {
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	hash := r.PathValue("hash")
	if hash == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "缺少 hash 参数"})
		return
	}

	if err := s.downloader.Pause(r.Context(), hash); err != nil {
		log.Printf("❌ 暂停下载任务失败 [%s]: %v", hash, err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("暂停任务失败: %v", err)})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "暂停任务成功",
		"hash":    hash,
	})
}

// handleResumeDownload 恢复下载任务
// POST /api/downloads/{hash}/resume
func (s *Server) handleResumeDownload(w http.ResponseWriter, r *http.Request) {
	if s.downloader == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}

	hash := r.PathValue("hash")
	if hash == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "缺少 hash 参数"})
		return
	}

	if err := s.downloader.Resume(r.Context(), hash); err != nil {
		log.Printf("❌ 恢复下载任务失败 [%s]: %v", hash, err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("恢复任务失败: %v", err)})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "恢复任务成功",
		"hash":    hash,
	})
}

type testDownloaderRequest struct {
	Type             string `json:"type"` // "qbittorrent" / "transmission" / "aria2"
	Host             string `json:"host"`
	Username         string `json:"username"`
	Password         string `json:"password"`
	Secret           string `json:"secret"`
	Category         string `json:"category"`
	ReuseCredentials bool   `json:"use_saved_credentials"`
}

// 仅同一地址与账号可以沿用服务端凭据。新输入的密码或令牌始终优先。
func (req *testDownloaderRequest) useSavedCredentials(cfg config.DownloadersConfig) {
	if req.Host == "" {
		return
	}
	switch req.Type {
	case "qbittorrent":
		if req.Password == "" && req.Host == cfg.QBittorrent.Host && req.Username == cfg.QBittorrent.Username {
			req.Password = cfg.QBittorrent.Password
		}
	case "transmission":
		if req.Password == "" && req.Host == cfg.Transmission.Host && req.Username == cfg.Transmission.Username {
			req.Password = cfg.Transmission.Password
		}
	case "aria2":
		if req.Secret == "" && req.Host == cfg.Aria2.Host {
			req.Secret = cfg.Aria2.Secret
		}
	}
}

// handleTestDownloader 测试下载器连接与健康状态
// POST /api/downloader/test
func (s *Server) handleTestDownloader(w http.ResponseWriter, r *http.Request) {
	var req testDownloaderRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	var targetDL core.Downloader

	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if req.ReuseCredentials && req.Host != "" {
		values, err := settingValues(database.DB.WithContext(ctx))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取下载器配置失败"})
			return
		}
		req.useSavedCredentials(configuredDownloaders(values))
	}
	if req.Type == "" && req.Host == "" {
		// 未指定具体配置，直接探测当前系统生效的下载器
		targetDL = s.downloader
	} else {
		// 根据前端传入的临时配置构造测试实例
		switch req.Type {
		case "transmission":
			host := req.Host
			if host == "" {
				host = "http://localhost:9091"
			}
			targetDL = downloader.NewTransmission(host, req.Username, req.Password)
		case "aria2":
			host := req.Host
			if host == "" {
				host = "http://localhost:6800/jsonrpc"
			}
			targetDL = downloader.NewAria2(host, req.Secret)
		default: // qbittorrent
			host := req.Host
			if host == "" {
				host = "http://localhost:8081"
			}
			cat := req.Category
			if cat == "" {
				cat = "ani-go"
			}
			targetDL = downloader.NewQBittorrent(host, req.Username, req.Password, cat)
		}
	}

	if targetDL == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": false,
			"error":   "未配置下载器或下载器不可用",
		})
		return
	}

	start := time.Now()
	available := targetDL.IsAvailable(ctx)
	elapsed := time.Since(start).Milliseconds()

	if !available {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success":    false,
			"name":       targetDL.Name(),
			"latency_ms": elapsed,
			"error":      fmt.Sprintf("%s 服务无法连通，请检查地址、端口或鉴权凭据", targetDL.Name()),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"name":       targetDL.Name(),
		"latency_ms": elapsed,
		"message":    fmt.Sprintf("%s 连接正常 (响应耗时 %dms)", targetDL.Name(), elapsed),
	})
}

// ============================================================
// 批量下载控制
// ============================================================

// handlePauseAllDownloads 批量暂停所有活跃任务
// POST /api/downloads/pause-all
func (s *Server) handlePauseAllDownloads(w http.ResponseWriter, r *http.Request) {
	s.changeDownloadStates(w, r, true)
}

// handleResumeAllDownloads 恢复所有已暂停的任务。
func (s *Server) handleResumeAllDownloads(w http.ResponseWriter, r *http.Request) {
	s.changeDownloadStates(w, r, false)
}

func (s *Server) changeDownloadStates(w http.ResponseWriter, r *http.Request, pause bool) {
	dl := s.downloader
	if dynamic, ok := dl.(*downloader.DynamicDownloader); ok {
		// 同一批操作与取列表时使用同一个下载器实例。
		dl = dynamic.GetCurrent()
	}
	if dl == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "下载器未配置"})
		return
	}
	tasks, err := dl.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: fmt.Sprintf("获取任务列表失败: %v", err)})
		return
	}

	action, eligible, label := dl.Resume, downloader.CanResume, "恢复"
	if pause {
		action, eligible, label = dl.Pause, downloader.CanPause, "暂停"
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var succeeded, failed int
	slots := make(chan struct{}, 8)
	for _, task := range tasks {
		if !eligible(task.Status) {
			continue
		}
		slots <- struct{}{}
		wg.Add(1)
		go func(hash string) {
			defer wg.Done()
			defer func() { <-slots }()
			err := action(r.Context(), hash)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed++
			} else {
				succeeded++
			}
		}(task.Hash)
	}
	wg.Wait()
	if failed > 0 {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"success": false, "count": succeeded, "failed": failed,
			"error": fmt.Sprintf("已%s %d 个任务，%d 个失败", label, succeeded, failed),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "count": succeeded, "message": fmt.Sprintf("已成功%s %d 个下载任务", label, succeeded),
	})
}
