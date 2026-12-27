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

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
	"gorm.io/gorm"
)

type washConfigResponse struct {
	Config   wash.Config `json:"config"`
	Defaults wash.Config `json:"defaults"`
}

type subscriptionWashResponse struct {
	SubscriptionID uint                       `json:"subscription_id"`
	HasOverride    bool                       `json:"has_override"`
	Override       *wash.SubscriptionOverride `json:"override"`
	Effective      wash.Config                `json:"effective"`
}

type washScoreRequest struct {
	Title             string       `json:"title"`
	GroupName         string       `json:"group_name"`
	Resolution        string       `json:"resolution"`
	CompareTitle      string       `json:"compare_title"`
	CompareGroupName  string       `json:"compare_group_name"`
	CompareResolution string       `json:"compare_resolution"`
	SubscriptionID    uint         `json:"subscription_id"`
	Config            *wash.Config `json:"config,omitempty"`
}

type washScoreResponse struct {
	Breakdown  wash.ScoreBreakdown `json:"breakdown"`
	Comparison *wash.Decision      `json:"comparison,omitempty"`
}

type washAuditItemResponse struct {
	ID                uint                 `json:"id"`
	SubscriptionID    uint                 `json:"subscription_id"`
	SubscriptionTitle string               `json:"subscription_title,omitempty"`
	Season            int                  `json:"season"`
	EpisodeNumber     float32              `json:"episode_number"`
	OldEpisodeID      uint                 `json:"old_episode_id"`
	NewEpisodeID      uint                 `json:"new_episode_id"`
	OldTitle          string               `json:"old_title"`
	NewTitle          string               `json:"new_title"`
	OldGroup          string               `json:"old_group"`
	NewGroup          string               `json:"new_group"`
	OldScore          int                  `json:"old_score"`
	NewScore          int                  `json:"new_score"`
	ScoreDelta        int                  `json:"score_delta"`
	OldBreakdown      *wash.ScoreBreakdown `json:"old_breakdown,omitempty"`
	NewBreakdown      *wash.ScoreBreakdown `json:"new_breakdown,omitempty"`
	OldFilePath       string               `json:"old_file_path"`
	NewFilePath       string               `json:"new_file_path"`
	OldTorrentHash    string               `json:"old_torrent_hash"`
	NewTorrentHash    string               `json:"new_torrent_hash"`
	CleanupPolicy     string               `json:"cleanup_policy"`
	CleanupDelayHours int                  `json:"cleanup_delay_hours"`
	CleanupAfter      *string              `json:"cleanup_after,omitempty"`
	CleanedAt         *string              `json:"cleaned_at,omitempty"`
	CleanupCancelled  bool                 `json:"cleanup_cancelled"`
	Status            string               `json:"status"`
	Reason            string               `json:"reason,omitempty"`
	ErrorMsg          string               `json:"error_msg,omitempty"`
	CreatedAt         string               `json:"created_at"`
	UpdatedAt         string               `json:"updated_at"`
}

type washAuditListResponse struct {
	Items               []washAuditItemResponse `json:"items"`
	Total               int64                   `json:"total"`
	PendingCleanupCount int64                   `json:"pending_cleanup_count"`
	Stats               map[string]int64        `json:"stats"`
}

type washCancelRequest struct {
	Reason string `json:"reason"`
}

func toWashAuditResponse(row database.WashAuditLog, subTitle string) washAuditItemResponse {
	resp := washAuditItemResponse{
		ID:                row.ID,
		SubscriptionID:    row.SubscriptionID,
		SubscriptionTitle: subTitle,
		Season:            row.Season,
		EpisodeNumber:     row.EpisodeNumber,
		OldEpisodeID:      row.OldEpisodeID,
		NewEpisodeID:      row.NewEpisodeID,
		OldTitle:          row.OldTitle,
		NewTitle:          row.NewTitle,
		OldGroup:          row.OldGroup,
		NewGroup:          row.NewGroup,
		OldScore:          row.OldScore,
		NewScore:          row.NewScore,
		ScoreDelta:        row.ScoreDelta,
		OldFilePath:       row.OldFilePath,
		NewFilePath:       row.NewFilePath,
		OldTorrentHash:    row.OldTorrentHash,
		NewTorrentHash:    row.NewTorrentHash,
		CleanupPolicy:     row.CleanupPolicy,
		CleanupDelayHours: row.CleanupDelayHours,
		CleanupCancelled:  row.CleanupCancelled,
		Status:            row.Status,
		Reason:            row.Reason,
		ErrorMsg:          row.ErrorMsg,
		CreatedAt:         row.CreatedAt.Format(time.RFC3339),
		UpdatedAt:         row.UpdatedAt.Format(time.RFC3339),
	}
	if row.CleanupAfter != nil {
		s := row.CleanupAfter.Format(time.RFC3339)
		resp.CleanupAfter = &s
	}
	if row.CleanedAt != nil {
		s := row.CleanedAt.Format(time.RFC3339)
		resp.CleanedAt = &s
	}
	if strings.TrimSpace(row.OldBreakdownJSON) != "" {
		var bd wash.ScoreBreakdown
		if err := json.Unmarshal([]byte(row.OldBreakdownJSON), &bd); err == nil {
			resp.OldBreakdown = &bd
		}
	}
	if strings.TrimSpace(row.NewBreakdownJSON) != "" {
		var bd wash.ScoreBreakdown
		if err := json.Unmarshal([]byte(row.NewBreakdownJSON), &bd); err == nil {
			resp.NewBreakdown = &bd
		}
	}
	return resp
}

// GET /api/wash/config
func (s *Server) handleGetWashConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	cfg, err := wash.LoadGlobalConfig(database.DB.WithContext(r.Context()))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, washConfigResponse{
		Config:   cfg,
		Defaults: wash.DefaultConfig(),
	})
}

// PUT /api/wash/config
func (s *Server) handleUpdateWashConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	var cfg wash.Config
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	s.settingsMu.Lock()
	saved, err := wash.SaveGlobalConfig(database.DB.WithContext(r.Context()), cfg)
	s.settingsMu.Unlock()
	if err != nil {
		if errors.Is(err, wash.ErrInvalidConfig) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存自动洗版配置失败"})
		return
	}
	writeJSON(w, http.StatusOK, washConfigResponse{
		Config:   saved,
		Defaults: wash.DefaultConfig(),
	})
}

// GET /api/subscriptions/{id}/wash
func (s *Server) handleGetSubscriptionWash(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}
	var sub database.Subscription
	if err := database.DB.WithContext(r.Context()).First(&sub, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取订阅失败"})
		return
	}
	effective, override, err := wash.LoadEffectiveConfig(database.DB.WithContext(r.Context()), sub)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, subscriptionWashResponse{
		SubscriptionID: sub.ID,
		HasOverride:    override != nil && !override.IsEmpty(),
		Override:       override,
		Effective:      effective,
	})
}

// PUT /api/subscriptions/{id}/wash
func (s *Server) handleUpdateSubscriptionWash(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}
	var ov wash.SubscriptionOverride
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&ov); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	if err := wash.ValidateOverride(&ov); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	raw := ""
	if !ov.IsEmpty() {
		encoded, err := json.Marshal(ov)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "序列化洗版覆盖配置失败"})
			return
		}
		raw = string(encoded)
	}

	db := database.DB.WithContext(r.Context())
	var sub database.Subscription
	if err := db.First(&sub, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取订阅失败"})
		return
	}
	if err := db.Model(&database.Subscription{}).Where("id = ?", sub.ID).Update("wash_policy_json", raw).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存订阅洗版配置失败"})
		return
	}
	sub.WashPolicyJSON = raw
	effective, parsedOv, err := wash.LoadEffectiveConfig(db, sub)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, subscriptionWashResponse{
		SubscriptionID: sub.ID,
		HasOverride:    parsedOv != nil && !parsedOv.IsEmpty(),
		Override:       parsedOv,
		Effective:      effective,
	})
}

// DELETE /api/subscriptions/{id}/wash
func (s *Server) handleResetSubscriptionWash(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}
	db := database.DB.WithContext(r.Context())
	var sub database.Subscription
	if err := db.First(&sub, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取订阅失败"})
		return
	}
	if err := db.Model(&database.Subscription{}).Where("id = ?", sub.ID).Update("wash_policy_json", "").Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "重置订阅洗版配置失败"})
		return
	}
	globalCfg, err := wash.LoadGlobalConfig(db)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, subscriptionWashResponse{
		SubscriptionID: sub.ID,
		HasOverride:    false,
		Override:       nil,
		Effective:      globalCfg,
	})
}

// POST /api/wash/score
func (s *Server) handleScoreWashCandidate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req washScoreRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "title 不能为空"})
		return
	}

	var cfg wash.Config
	if req.Config != nil {
		if err := wash.ValidateConfig(*req.Config); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		cfg = wash.NormalizeConfig(*req.Config)
	} else if req.SubscriptionID > 0 && database.DB != nil {
		var sub database.Subscription
		if err := database.DB.WithContext(r.Context()).First(&sub, req.SubscriptionID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取订阅失败"})
			return
		}
		eff, _, err := wash.LoadEffectiveConfig(database.DB.WithContext(r.Context()), sub)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
			return
		}
		cfg = eff
	} else {
		loaded, err := wash.LoadGlobalConfig(database.DB)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
			return
		}
		cfg = loaded
	}

	cand := wash.Candidate{
		Title:      req.Title,
		GroupName:  req.GroupName,
		Resolution: req.Resolution,
	}
	resp := washScoreResponse{
		Breakdown: wash.ScoreCandidate(cfg, cand),
	}

	if strings.TrimSpace(req.CompareTitle) != "" {
		oldCand := wash.Candidate{
			Title:      req.CompareTitle,
			GroupName:  req.CompareGroupName,
			Resolution: req.CompareResolution,
		}
		// 对比试算时，即便全局暂未开启，也按规则展示提分阈值判定或如实展示原因。
		evalCfg := cfg
		evalCfg.Enabled = true
		decision := wash.EvaluateUpgrade(evalCfg, oldCand, cand)
		if !cfg.Enabled {
			decision.Reason = decision.Reason + "（注：当前全局洗版开关处于关闭状态）"
		}
		resp.Comparison = &decision
	}

	writeJSON(w, http.StatusOK, resp)
}

// GET /api/wash/audits?status=&subscription_id=&limit=50&offset=0
func (s *Server) handleListWashAudits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	db := database.DB.WithContext(r.Context())

	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if statusFilter != "" {
		switch statusFilter {
		case wash.StatusDryRun, wash.StatusUpgraded, wash.StatusPendingCleanup, wash.StatusCleaned, wash.StatusFailed:
		default:
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的 status 过滤值"})
			return
		}
	}

	var subID uint64
	if rawSub := strings.TrimSpace(r.URL.Query().Get("subscription_id")); rawSub != "" {
		parsed, err := strconv.ParseUint(rawSub, 10, 64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的 subscription_id"})
			return
		}
		subID = parsed
	}

	limit := 50
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 || parsed > 200 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "limit 必须位于 [1, 200]"})
			return
		}
		limit = parsed
	}

	offset := 0
	if rawOffset := strings.TrimSpace(r.URL.Query().Get("offset")); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil || parsed < 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "offset 必须为非负整数"})
			return
		}
		offset = parsed
	}

	query := db.Model(&database.WashAuditLog{})
	if statusFilter != "" {
		query = query.Where("status = ?", statusFilter)
	}
	if subID > 0 {
		query = query.Where("subscription_id = ?", subID)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "统计洗版审计失败"})
		return
	}

	var rows []database.WashAuditLog
	if err := query.Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "查询洗版审计失败"})
		return
	}

	// 批量补全订阅标题
	subTitles := make(map[uint]string)
	subIDs := make([]uint, 0, len(rows))
	for _, row := range rows {
		if row.SubscriptionID > 0 {
			subIDs = append(subIDs, row.SubscriptionID)
		}
	}
	if len(subIDs) > 0 {
		var subs []database.Subscription
		if err := db.Unscoped().Select("id", "title_cn").Where("id IN ?", subIDs).Find(&subs).Error; err == nil {
			for _, sub := range subs {
				subTitles[sub.ID] = sub.TitleCN
			}
		}
	}

	items := make([]washAuditItemResponse, 0, len(rows))
	for _, row := range rows {
		items = append(items, toWashAuditResponse(row, subTitles[row.SubscriptionID]))
	}

	// 汇总各状态计数
	stats := map[string]int64{
		wash.StatusDryRun:         0,
		wash.StatusUpgraded:       0,
		wash.StatusPendingCleanup: 0,
		wash.StatusCleaned:        0,
		wash.StatusFailed:         0,
	}
	var statRows []struct {
		Status string
		Count  int64
	}
	statQ := db.Model(&database.WashAuditLog{}).Select("status, COUNT(*) AS count")
	if subID > 0 {
		statQ = statQ.Where("subscription_id = ?", subID)
	}
	if err := statQ.Group("status").Scan(&statRows).Error; err == nil {
		for _, sr := range statRows {
			stats[sr.Status] = sr.Count
		}
	}

	writeJSON(w, http.StatusOK, washAuditListResponse{
		Items:               items,
		Total:               total,
		PendingCleanupCount: stats[wash.StatusPendingCleanup],
		Stats:               stats,
	})
}

// POST /api/wash/audits/{id}/cleanup
func (s *Server) handleCleanupWashAudit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的审计记录 ID"})
		return
	}

	s.deleteMu.Lock()
	defer s.deleteMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	audit, err := wash.CleanupAuditEntry(ctx, database.DB, s.downloader, uint(id), time.Now())
	if err != nil {
		switch {
		case errors.Is(err, wash.ErrAuditNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{Error: err.Error()})
		case errors.Is(err, wash.ErrAuditNotPending):
			writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
		default:
			writeJSON(w, http.StatusBadGateway, errorResponse{Error: err.Error()})
		}
		return
	}

	subTitle := ""
	if audit.SubscriptionID > 0 {
		var sub database.Subscription
		if err := database.DB.Unscoped().Select("title_cn").First(&sub, audit.SubscriptionID).Error; err == nil {
			subTitle = sub.TitleCN
		}
	}
	writeJSON(w, http.StatusOK, toWashAuditResponse(*audit, subTitle))
}

// POST /api/wash/audits/{id}/cancel
func (s *Server) handleCancelWashAudit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的审计记录 ID"})
		return
	}

	var req washCancelRequest
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
			return
		}
	}

	s.deleteMu.Lock()
	defer s.deleteMu.Unlock()

	audit, err := wash.CancelAuditCleanup(r.Context(), database.DB, uint(id), req.Reason)
	if err != nil {
		switch {
		case errors.Is(err, wash.ErrAuditNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{Error: err.Error()})
		case errors.Is(err, wash.ErrAuditNotPending):
			writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		}
		return
	}

	subTitle := ""
	if audit.SubscriptionID > 0 {
		var sub database.Subscription
		if err := database.DB.Unscoped().Select("title_cn").First(&sub, audit.SubscriptionID).Error; err == nil {
			subTitle = sub.TitleCN
		}
	}
	writeJSON(w, http.StatusOK, toWashAuditResponse(*audit, subTitle))
}
