package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
)

// ============================================================
// 死种/超时检测
// ============================================================

// getStallTimeout 获取指定订阅的超时阈值，默认从设置表读取
func getStallTimeout(sub ...database.Subscription) time.Duration {
	if len(sub) > 0 && sub[0].StallTimeoutHours > 0 {
		return time.Duration(sub[0].StallTimeoutHours) * time.Hour
	}
	var setting database.Setting
	if err := database.DB.Where("key = ?", "stall_timeout_hours").First(&setting).Error; err == nil {
		if hours, err := strconv.Atoi(setting.Value); err == nil && hours > 0 {
			return time.Duration(hours) * time.Hour
		}
	}
	return 24 * time.Hour
}

func countStalledEpisodes(subID uint, timeout time.Duration) int {
	cutoff := time.Now().Add(-timeout)
	var count int64
	database.DB.Model(&database.Episode{}).
		Where("subscription_id = ?", subID).
		Where(database.StalledEpisodePredicate).
		Where("(status = 'pending' AND created_at < ?) OR (status = 'downloading' AND download_started_at < ?)", cutoff, cutoff).
		Count(&count)
	return int(count)
}

// batchStalledCounts 批量获取多个订阅的超时剧集数
func batchStalledCounts(subIDs []uint, timeout time.Duration) map[uint]int {
	if len(subIDs) == 0 {
		return map[uint]int{}
	}
	cutoff := time.Now().Add(-timeout)
	type stalledResult struct {
		SubscriptionID uint
		Count          int64
	}
	var results []stalledResult
	database.DB.Model(&database.Episode{}).
		Select("subscription_id, count(*) as count").
		Where("subscription_id IN ?", subIDs).
		Where(database.StalledEpisodePredicate).
		Where("(status = 'pending' AND created_at < ?) OR (status = 'downloading' AND download_started_at < ?)", cutoff, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM episodes AS done WHERE done.subscription_id = episodes.subscription_id AND done.deleted_at IS NULL AND done.season = episodes.season AND done.number = episodes.number AND done.number > 0 AND done.status IN ('organized', 'completed'))").
		Group("subscription_id").
		Find(&results)

	m := make(map[uint]int, len(results))
	for _, r := range results {
		m[r.SubscriptionID] = int(r.Count)
	}
	return m
}

// isEpisodeStalled 判断单个剧集是否超时
func isEpisodeStalled(ep database.Episode, timeout time.Duration) bool {
	switch ep.ManualStatus {
	case "failed", "completed", "skipped":
		return false
	}
	cutoff := time.Now().Add(-timeout)
	switch ep.Status {
	case "pending":
		return ep.CreatedAt.Before(cutoff)
	case "downloading":
		return ep.DownloadStartedAt != nil && ep.DownloadStartedAt.Before(cutoff)
	default:
		return false
	}
}

// handleUpdateEpisodeStatus 更新或清除手工标记，保留下载器的状态和重试时间。
func (s *Server) handleUpdateEpisodeStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的剧集 ID"})
		return
	}
	var req struct {
		Status *string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Status == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "需要提供状态值"})
		return
	}
	switch *req.Status {
	case "", "pending", "downloading", "completed", "failed":
	default:
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的状态值"})
		return
	}
	updated := database.DB.WithContext(r.Context()).Model(&database.Episode{}).Where("id = ?", id).UpdateColumn("manual_status", *req.Status)
	if updated.Error != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "更新失败"})
		return
	}
	if updated.RowsAffected == 0 {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "剧集不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": *req.Status, "manual_status": *req.Status})
}

type organizePreviewRequest struct {
	FilePath string                  `json:"file_path"`
	Anime    core.Anime              `json:"anime"`
	Episode  core.Episode            `json:"episode"`
	Items    []organizer.PreviewItem `json:"items"`
}

// handlePreviewOrganize 文件整理 Dry-Run 路径预览（不产生任何文件操作）
// POST /api/organize/preview
func (s *Server) handlePreviewOrganize(w http.ResponseWriter, r *http.Request) {
	if s.organizer == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "文件整理器未初始化"})
		return
	}

	var req organizePreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的请求数据: " + err.Error()})
		return
	}

	ctx := r.Context()

	// 批量预览模式
	if len(req.Items) > 0 {
		results, err := s.organizer.PreviewBatch(ctx, req.Items)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "批量整理预览失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 0,
			"data": results,
		})
		return
	}

	// 单项预览模式
	if req.FilePath == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "file_path 或 items 不能为空"})
		return
	}

	result, err := s.organizer.Preview(ctx, req.FilePath, req.Anime, req.Episode)
	if err != nil && result.Action != "cancelled" {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "整理预览失败: " + err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 0,
		"data": result,
	})
}
