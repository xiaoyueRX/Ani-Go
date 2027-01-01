package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
		msg := "无法取得下载任务，请检查下载器连接"
		if cooldownSec := downloader.CooldownRemainingSeconds(err, s.downloader); cooldownSec > 0 {
			w.Header().Set("Retry-After", fmt.Sprintf("%d", cooldownSec))
			msg = fmt.Sprintf("无法取得下载任务，下载器冷却熔断中，请 %d 秒后重试", cooldownSec)
		}
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: msg})
		return
	}
	if !strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "all") {
		tasks = downloader.FilterManagedTasks(r.Context(), s.downloader, database.DB, tasks)
	}

	type downloadResponse struct {
		Hash           string   `json:"hash"`
		Name           string   `json:"name"`
		SavePath       string   `json:"save_path"`
		Status         string   `json:"status"`
		DisplayStatus  string   `json:"display_status"`
		CanPause       bool     `json:"can_pause"`
		CanResume      bool     `json:"can_resume"`
		Complete       bool     `json:"complete"`
		Progress       float32  `json:"progress"`
		SpeedDown      int64    `json:"speed_down"`
		SpeedUp        int64    `json:"speed_up"`
		Size           int64    `json:"size"`
		Done           int64    `json:"done"`
		Uploaded       int64    `json:"uploaded"`
		Ratio          float64  `json:"ratio"`
		SeedingTime    int64    `json:"seeding_time"`
		SubscriptionID uint     `json:"subscription_id,omitempty"`
		AnimeTitle     string   `json:"anime_title,omitempty"`
		CoverURL       string   `json:"cover_url,omitempty"`
		EpisodeNumber  *float32 `json:"episode_number,omitempty"`
		ReleaseGroup   string   `json:"release_group,omitempty"`
		Resolution     string   `json:"resolution,omitempty"`
		PipelineStatus string   `json:"pipeline_status"`
	}

	enricher := loadDownloadEnricher(r.Context())
	result := make([]downloadResponse, 0, len(tasks))
	for _, t := range tasks {
		complete := t.IsComplete()
		meta := enricher.enrich(t, complete)
		result = append(result, downloadResponse{
			Hash:           t.Hash,
			Name:           t.Name,
			SavePath:       t.SavePath,
			Status:         t.Status,
			DisplayStatus:  downloadDisplayStatus(t.Status, complete),
			CanPause:       downloader.CanPause(t.Status),
			CanResume:      downloader.CanResume(t.Status),
			Complete:       complete,
			Progress:       t.Progress,
			SpeedDown:      t.SpeedDown,
			SpeedUp:        t.SpeedUp,
			Size:           t.Size,
			Done:           t.Done,
			Uploaded:       t.Uploaded,
			Ratio:          t.Ratio,
			SeedingTime:    t.SeedingTime,
			SubscriptionID: meta.SubscriptionID,
			AnimeTitle:     meta.AnimeTitle,
			CoverURL:       meta.CoverURL,
			EpisodeNumber:  meta.EpisodeNumber,
			ReleaseGroup:   meta.ReleaseGroup,
			Resolution:     meta.Resolution,
			PipelineStatus: meta.PipelineStatus,
		})
	}

	writeJSON(w, http.StatusOK, result)
}

type downloadEnrichedMeta struct {
	SubscriptionID uint
	AnimeTitle     string
	CoverURL       string
	EpisodeNumber  *float32
	ReleaseGroup   string
	Resolution     string
	PipelineStatus string
}

type downloadEnricher struct {
	episodeByHash     map[string]database.Episode
	episodeByOrigName map[string]database.Episode
	episodeByPathKey  map[string]database.Episode
	subByID           map[uint]database.Subscription
	subs              []database.Subscription
}

func normalizeDownloadPath(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	s = strings.TrimRight(s, "/")
	return strings.ToLower(s)
}

func loadDownloadEnricher(ctx context.Context) *downloadEnricher {
	e := &downloadEnricher{
		episodeByHash:     make(map[string]database.Episode),
		episodeByOrigName: make(map[string]database.Episode),
		episodeByPathKey:  make(map[string]database.Episode),
		subByID:           make(map[uint]database.Subscription),
	}
	if database.DB == nil {
		return e
	}
	db := database.DB.WithContext(ctx)
	var subs []database.Subscription
	if err := db.Find(&subs).Error; err != nil {
		log.Printf("⚠️  加载下载队列关联订阅失败: %v", err)
	} else {
		e.subs = subs
		for _, sub := range subs {
			e.subByID[sub.ID] = sub
		}
	}
	var eps []database.Episode
	if err := db.Order("updated_at DESC, id DESC").Find(&eps).Error; err != nil {
		log.Printf("⚠️  加载下载队列关联剧集失败: %v", err)
	} else {
		for _, ep := range eps {
			if h := strings.ToLower(strings.TrimSpace(ep.TorrentHash)); h != "" {
				if _, exists := e.episodeByHash[h]; !exists {
					e.episodeByHash[h] = ep
				}
			}
			if orig := strings.ToLower(strings.TrimSpace(ep.OriginalName)); orig != "" {
				if _, exists := e.episodeByOrigName[orig]; !exists {
					e.episodeByOrigName[orig] = ep
				}
			}
			if root := normalizeDownloadPath(ep.DownloadRoot); root != "" && strings.TrimSpace(ep.SourceFile) != "" {
				src := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(ep.SourceFile, "\\", "/")))
				key := root + "|" + src
				if _, exists := e.episodeByPathKey[key]; !exists {
					e.episodeByPathKey[key] = ep
				}
			}
		}
	}
	return e
}

func (e *downloadEnricher) enrich(t core.DownloadTask, complete bool) downloadEnrichedMeta {
	meta := downloadEnrichedMeta{PipelineStatus: "unlinked"}
	if e == nil {
		return meta
	}

	var matchedEp *database.Episode
	if h := strings.ToLower(strings.TrimSpace(t.Hash)); h != "" {
		if ep, ok := e.episodeByHash[h]; ok {
			cp := ep
			matchedEp = &cp
		}
	}
	if matchedEp == nil {
		if name := strings.ToLower(strings.TrimSpace(t.Name)); name != "" {
			if ep, ok := e.episodeByOrigName[name]; ok {
				cp := ep
				matchedEp = &cp
			} else if saveNorm := normalizeDownloadPath(t.SavePath); saveNorm != "" {
				if ep, ok := e.episodeByPathKey[saveNorm+"|"+name]; ok {
					cp := ep
					matchedEp = &cp
				}
			}
		}
	}

	var matchedSub *database.Subscription
	if matchedEp != nil {
		if sub, ok := e.subByID[matchedEp.SubscriptionID]; ok {
			cp := sub
			matchedSub = &cp
		}
	}
	if matchedSub == nil {
		saveNorm := normalizeDownloadPath(t.SavePath)
		if saveNorm != "" {
			bestLen := 0
			for i := range e.subs {
				sub := e.subs[i]
				if cp := normalizeDownloadPath(sub.CustomPath); cp != "" && (saveNorm == cp || strings.HasPrefix(saveNorm, cp+"/")) {
					if len(cp) > bestLen {
						bestLen = len(cp)
						subCopy := sub
						matchedSub = &subCopy
					}
				}
			}
			if matchedSub == nil {
				for i := range e.subs {
					sub := e.subs[i]
					for _, cand := range []string{sub.TitleCN, sub.TitleJP, sub.TitleEN} {
						c := strings.ToLower(strings.TrimSpace(cand))
						if len(c) >= 2 && (strings.HasSuffix(saveNorm, "/"+c) || strings.Contains(saveNorm, "/"+c+"/")) {
							subCopy := sub
							matchedSub = &subCopy
							break
						}
					}
					if matchedSub != nil {
						break
					}
				}
			}
		}
	}

	if matchedSub != nil {
		meta.SubscriptionID = matchedSub.ID
		meta.AnimeTitle = strings.TrimSpace(matchedSub.TitleCN)
		if meta.AnimeTitle == "" {
			meta.AnimeTitle = strings.TrimSpace(matchedSub.TitleJP)
		}
		if meta.AnimeTitle == "" {
			meta.AnimeTitle = strings.TrimSpace(matchedSub.TitleEN)
		}
		meta.CoverURL = strings.TrimSpace(matchedSub.CoverURL)
		meta.ReleaseGroup = strings.TrimSpace(matchedSub.SubgroupName)
	}
	if matchedEp != nil {
		if meta.SubscriptionID == 0 {
			meta.SubscriptionID = matchedEp.SubscriptionID
		}
		if matchedEp.Number > 0 {
			n := matchedEp.Number
			meta.EpisodeNumber = &n
		}
		if g := strings.TrimSpace(matchedEp.GroupName); g != "" {
			meta.ReleaseGroup = g
		}
		if r := strings.TrimSpace(matchedEp.Resolution); r != "" {
			meta.Resolution = r
		}
		if strings.EqualFold(strings.TrimSpace(matchedEp.Status), "organized") || (strings.TrimSpace(matchedEp.FinalPath) != "" && matchedEp.OrganizedAt != nil) {
			meta.PipelineStatus = "imported"
		} else if complete || strings.EqualFold(strings.TrimSpace(matchedEp.Status), "downloaded") || strings.EqualFold(strings.TrimSpace(matchedEp.Status), "needs_review") || strings.EqualFold(strings.TrimSpace(matchedEp.Status), "organizing") {
			meta.PipelineStatus = "pending_import"
		} else {
			meta.PipelineStatus = "downloading"
		}
		return meta
	}
	if matchedSub != nil {
		if complete {
			meta.PipelineStatus = "pending_import"
		} else {
			meta.PipelineStatus = "downloading"
		}
	}
	return meta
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
		writeDownloadActionError(w, s.downloader, "添加下载任务", err)
		return
	}

	log.Printf("📥 用户通过 API 直接添加下载任务: %s", req.Title)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "添加下载任务成功",
		"title":   req.Title,
	})
}

func writeDownloadActionError(w http.ResponseWriter, dl core.Downloader, actionLabel string, err error) {
	msg := fmt.Sprintf("%s失败: %v", actionLabel, err)
	if cooldownSec := downloader.CooldownRemainingSeconds(err, dl); cooldownSec > 0 {
		w.Header().Set("Retry-After", fmt.Sprintf("%d", cooldownSec))
		msg = fmt.Sprintf("%s失败，下载器冷却熔断中，请 %d 秒后重试", actionLabel, cooldownSec)
	}
	writeJSON(w, http.StatusBadGateway, errorResponse{Error: msg})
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

	s.deleteMu.Lock()
	defer s.deleteMu.Unlock()

	if err := s.downloader.Delete(r.Context(), hash, deleteFiles); err != nil {
		log.Printf("❌ 删除下载任务失败 [%s]: %v", hash, err)
		writeDownloadActionError(w, s.downloader, "删除下载任务", err)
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
		writeDownloadActionError(w, s.downloader, "暂停任务", err)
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
		writeDownloadActionError(w, s.downloader, "恢复任务", err)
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
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的请求体 JSON"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	var targetDL core.Downloader

	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if req.ReuseCredentials && req.Host != "" {
		if database.DB == nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未初始化"})
			return
		}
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
				host = "http://localhost:8080"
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
	if len(tasks) > 0 && !strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "all") {
		tasks = downloader.FilterManagedTasks(r.Context(), dl, database.DB, tasks)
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
