package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
	"gorm.io/gorm"
)

// ============================================================
// 订阅 CRUD
// ============================================================

// subscriptionResponse API 返回的订阅数据结构
type subscriptionResponse struct {
	MikanID           string  `json:"mikan_id"`
	ID                uint    `json:"id"`
	TitleCN           string  `json:"title_cn"`
	TitleEN           string  `json:"title_en"`
	TitleJP           string  `json:"title_jp"`
	Year              int     `json:"year"`
	Season            int     `json:"season"`
	BangumiID         string  `json:"bangumi_id"`
	SubgroupName      string  `json:"subgroup_name"`
	MetadataID        string  `json:"metadata_id"`
	MetadataProvider  string  `json:"metadata_provider"`
	CoverURL          string  `json:"cover_url"`
	AvatarURL         string  `json:"avatar_url"` // 兼容前端 Layout.vue
	Description       string  `json:"description"`
	AnimeType         string  `json:"anime_type"`
	TotalEpisodes     int     `json:"total_episodes"`
	CurrentEpisodes   int     `json:"current_episodes"`
	Enabled           bool    `json:"enabled"`
	Completed         bool    `json:"completed"`
	FilterJSON        string  `json:"filter_json"`
	RSSURL            string  `json:"rss_url"`
	CustomPath        string  `json:"custom_path"`
	ExcludedKeywords  string  `json:"excluded_keywords"`
	AllowedSubgroups  string  `json:"allowed_subgroups"`
	SkipBulkUpdate    bool    `json:"skip_bulk_update"`
	StallTimeoutHours int     `json:"stall_timeout_hours"`
	WashPolicyJSON    string  `json:"wash_policy_json"`
	StalledEpisodes   int     `json:"stalled_episodes"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
	DeletedAt         *string `json:"deleted_at,omitempty"`
}

type createSubscriptionRequest struct {
	MikanID          string   `json:"mikan_id"`
	MetadataID       string   `json:"metadata_id"`
	MetadataProvider string   `json:"metadata_provider"`
	Season           *int     `json:"season"`
	TitleCN          string   `json:"title_cn"`
	AnimeType        string   `json:"anime_type"`
	TotalEpisodes    *int     `json:"total_episodes"`
	BangumiID        string   `json:"bangumi_id"`
	SubgroupName     string   `json:"subgroup_name"`
	SubgroupNames    []string `json:"subgroup_names"`
	AllowedSubgroups []string `json:"allowed_subgroups"`
	ExcludedKeywords string   `json:"excluded_keywords"`
	RSSURL           string   `json:"rss_url"`
	FilterJSON       string   `json:"filter_json"`
	CustomPath       string   `json:"custom_path"`
	CoverURL         string   `json:"cover_url"`
}

// validateOptionalJSONField 校验非空字符串是否为合法 JSON。
func validateOptionalJSONField(raw, label string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" && !json.Valid([]byte(trimmed)) {
		return fmt.Errorf("%s必须是有效的 JSON", label)
	}
	return nil
}

// validateFilterJSON 校验 filter_json 是否为合法 JSON，且其中正则字段均可正常编译。
func validateFilterJSON(raw string) error {
	if err := validateOptionalJSONField(raw, "过滤规则"); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil
	}
	for k, v := range obj {
		lk := strings.ToLower(k)
		if !strings.Contains(lk, "regex") && !strings.Contains(lk, "pattern") {
			continue
		}
		tv := bytes.TrimSpace(v)
		if len(tv) == 0 || bytes.Equal(tv, []byte("null")) {
			continue
		}
		var single string
		if err := json.Unmarshal(tv, &single); err == nil {
			if single != "" {
				if _, err := regexp.Compile(single); err != nil {
					return fmt.Errorf("过滤规则正则字段 %s 无效: %v", k, err)
				}
			}
			continue
		}
		var list []string
		if err := json.Unmarshal(tv, &list); err == nil {
			for _, pat := range list {
				if pat != "" {
					if _, err := regexp.Compile(pat); err != nil {
						return fmt.Errorf("过滤规则正则字段 %s 无效: %v", k, err)
					}
				}
			}
		}
	}
	return nil
}

// validateOptionalHTTPURL 校验可选的 http/https 链接，空字符串原样放行。
func validateOptionalHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("rss_url 格式无效，仅支持 http/https 协议的完整链接")
	}
	return trimmed, nil
}

type batchSubscriptionItem struct {
	Season           *int     `json:"season"`
	MikanID          string   `json:"mikan_id"`
	MetadataID       string   `json:"metadata_id"`
	MetadataProvider string   `json:"metadata_provider"`
	TitleCN          string   `json:"title_cn"`
	BangumiID        string   `json:"bangumi_id"`
	CoverURL         string   `json:"cover_url"`
	Subgroups        []string `json:"subgroups"`
	TotalEpisodes    int      `json:"total_episodes"`
	IsFinished       bool     `json:"is_finished"`
}

type batchSubscriptionRequest struct {
	Items []batchSubscriptionItem `json:"items"`
}

type batchSubscriptionResponse struct {
	Success []batchSubResult `json:"success"`
	Failed  []batchSubResult `json:"failed"`
}

type batchSubResult struct {
	Title string `json:"title"`
	ID    uint   `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
}

type updateSubscriptionRequest struct {
	TitleCN           *string         `json:"title_cn"`
	TitleEN           json.RawMessage `json:"title_en"`
	TitleJP           json.RawMessage `json:"title_jp"`
	Year              json.RawMessage `json:"year"`
	Season            *int            `json:"season"`
	BangumiID         json.RawMessage `json:"bangumi_id"`
	MikanID           json.RawMessage `json:"mikan_id"`
	SubgroupName      json.RawMessage `json:"subgroup_name"`
	Subgroup          json.RawMessage `json:"subgroup"`
	MetadataID        json.RawMessage `json:"metadata_id"`
	MetadataProvider  json.RawMessage `json:"metadata_provider"`
	CoverURL          json.RawMessage `json:"cover_url"`
	Description       json.RawMessage `json:"description"`
	AnimeType         json.RawMessage `json:"anime_type"`
	Category          json.RawMessage `json:"category"`
	TotalEpisodes     *int            `json:"total_episodes"`
	Enabled           *bool           `json:"enabled"`
	Completed         *bool           `json:"completed"`
	FilterJSON        json.RawMessage `json:"filter_json"`
	RSSURL            json.RawMessage `json:"rss_url"`
	CustomPath        json.RawMessage `json:"custom_path"`
	ExcludedKeywords  json.RawMessage `json:"excluded_keywords"`
	AllowedSubgroups  json.RawMessage `json:"allowed_subgroups"`
	SkipBulkUpdate    *bool           `json:"skip_bulk_update"`
	StallTimeoutHours json.RawMessage `json:"stall_timeout_hours"`
	WashPolicyJSON    json.RawMessage `json:"wash_policy_json"`
}

func parseNullableStringField(raw json.RawMessage, fieldLabel string) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	var v string
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return "", fmt.Errorf("%s必须是字符串或 null", fieldLabel)
	}
	return v, nil
}

func parseNullableIntField(raw json.RawMessage, fieldLabel string) (int, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte(`""`)) {
		return 0, nil
	}
	var v int
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return 0, fmt.Errorf("%s必须是整数或 null", fieldLabel)
	}
	return v, nil
}

type batchDeleteRequest struct {
	IDs         []uint `json:"ids"`
	DeleteFiles bool   `json:"delete_files"`
}

type batchRestoreRequest struct {
	IDs []uint `json:"ids"`
}

type batchDeleteResponse struct {
	Deleted int `json:"deleted"`
}

type batchRestoreResponse struct {
	Restored int `json:"restored"`
}

// episodeResponse API 返回的剧集数据结构
type episodeResponse struct {
	ID                uint    `json:"id"`
	SubscriptionID    uint    `json:"subscription_id"`
	Season            int     `json:"season"`
	Number            float32 `json:"number"`
	Title             string  `json:"title"`
	Status            string  `json:"status"`
	ManualStatus      string  `json:"manual_status,omitempty"`
	ReviewReason      string  `json:"review_reason"`
	ReviewKind        string  `json:"review_kind"`
	CanRetryOrganize  bool    `json:"can_retry_organize"`
	CanConfirmMovie   bool    `json:"can_confirm_movie"`
	CanAssignEpisode  bool    `json:"can_assign_episode"`
	SourceFile        string  `json:"source_file,omitempty"`
	TorrentHash       string  `json:"torrent_hash"`
	TorrentURL        string  `json:"torrent_url"`
	OriginalName      string  `json:"original_name"`
	FinalPath         string  `json:"final_path"`
	FileSize          int64   `json:"file_size"`
	IsStalled         bool    `json:"is_stalled"`
	GroupName         string  `json:"group_name"`
	DownloadStartedAt string  `json:"download_started_at,omitempty"`
	CreatedAt         string  `json:"created_at"`
}

func toSubscriptionResponse(sub database.Subscription) subscriptionResponse {
	return subscriptionResponse{
		ID:                sub.ID,
		TitleCN:           sub.TitleCN,
		TitleEN:           sub.TitleEN,
		TitleJP:           sub.TitleJP,
		Year:              sub.Year,
		Season:            sub.Season,
		BangumiID:         sub.BangumiID,
		MikanID:           sub.MikanID,
		SubgroupName:      sub.SubgroupName,
		MetadataID:        sub.MetadataID,
		MetadataProvider:  sub.MetadataProvider,
		CoverURL:          sub.CoverURL,
		AvatarURL:         sub.CoverURL, // 暂时兼容前端 Layout.vue 头像显示
		Description:       sub.Description,
		AnimeType:         sub.AnimeType,
		TotalEpisodes:     sub.TotalEpisodes,
		CurrentEpisodes:   sub.CurrentEpisodes, // 注意：这将在 handleListSubscriptions 中被实时统计值更新
		Enabled:           sub.Enabled != nil && *sub.Enabled,
		Completed:         sub.Completed,
		FilterJSON:        sub.FilterJSON,
		RSSURL:            sub.RSSURL,
		CustomPath:        sub.CustomPath,
		ExcludedKeywords:  sub.ExcludedKeywords,
		AllowedSubgroups:  sub.AllowedSubgroups,
		SkipBulkUpdate:    sub.SkipBulkUpdate,
		StallTimeoutHours: sub.StallTimeoutHours,
		WashPolicyJSON:    sub.WashPolicyJSON,
		CreatedAt:         sub.CreatedAt.Format(time.RFC3339),
		UpdatedAt:         sub.UpdatedAt.Format(time.RFC3339),
		DeletedAt: func() *string {
			if sub.DeletedAt.Valid {
				t := sub.DeletedAt.Time.Format(time.RFC3339)
				return &t
			}
			return nil
		}(),
	}
}

func toEpisodeResponse(ep database.Episode) episodeResponse {
	r := episodeResponse{
		ID:             ep.ID,
		SubscriptionID: ep.SubscriptionID,
		Season:         ep.Season,
		Number:         ep.Number,
		Title:          ep.Title,
		Status:         ep.Status,
		ManualStatus:   ep.ManualStatus,
		ReviewReason:   ep.ReviewReason,
		ReviewKind:     ep.ReviewKind,
		TorrentHash:    ep.TorrentHash,
		TorrentURL:     ep.TorrentURL,
		OriginalName:   ep.OriginalName,
		FinalPath:      ep.FinalPath,
		FileSize:       ep.FileSize,
		GroupName:      ep.GroupName,
		CreatedAt:      ep.CreatedAt.Format(time.RFC3339),
	}
	if ep.Status == database.EpisodeNeedsReview {
		r.CanRetryOrganize = ep.CanRetryOrganization()
		if ep.HasBoundReviewFile() {
			r.SourceFile = ep.SourceFile
			if ep.ConfirmationSignature(ep.ReviewKind) != "" {
				r.CanAssignEpisode = ep.ReviewKind == database.ReviewEpisodeIdentity
				r.CanConfirmMovie = ep.ReviewKind == database.ReviewMovieSelection
			}
		}
	}
	if ep.DownloadStartedAt != nil {
		r.DownloadStartedAt = ep.DownloadStartedAt.Format(time.RFC3339)
	}
	return r
}

// handleListSubscriptions 获取订阅列表
// GET /api/subscriptions?enabled=true&completed=false&deleted=false
func (s *Server) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	isDeleted := r.URL.Query().Get("deleted") == "true"
	var query *gorm.DB
	if isDeleted {
		query = database.DB.Unscoped().Model(&database.Subscription{}).Where("deleted_at IS NOT NULL")
	} else {
		query = database.DB.Model(&database.Subscription{})
	}

	if v := r.URL.Query().Get("enabled"); v != "" {
		b, _ := strconv.ParseBool(v)
		query = query.Where("enabled = ?", b)
	}
	if v := r.URL.Query().Get("completed"); v != "" {
		b, _ := strconv.ParseBool(v)
		query = query.Where("completed = ?", b)
	}

	var subs []database.Subscription
	orderClause := "created_at DESC"
	if isDeleted {
		orderClause = "deleted_at DESC"
	}
	if err := query.Order(orderClause).Find(&subs).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "查询订阅失败"})
		return
	}

	// 批量统计超时剧集（已完结订阅不再计入停滞；按单番自定义 stall_timeout_hours 分组）
	subIDs := make([]uint, len(subs))
	defaultTimeout := getStallTimeout()
	stalledGroups := make(map[time.Duration][]uint)
	for i, sub := range subs {
		subIDs[i] = sub.ID
		if !sub.Completed {
			timeout := defaultTimeout
			if sub.StallTimeoutHours > 0 {
				timeout = time.Duration(sub.StallTimeoutHours) * time.Hour
			}
			stalledGroups[timeout] = append(stalledGroups[timeout], sub.ID)
		}
	}
	stalledMap := make(map[uint]int, len(subs))
	for timeout, ids := range stalledGroups {
		for subID, count := range batchStalledCounts(ids, timeout) {
			stalledMap[subID] = count
		}
	}

	counts, err := database.FinishedEpisodeCounts(database.DB.WithContext(r.Context()), subIDs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取剧集进度失败"})
		return
	}
	result := make([]subscriptionResponse, 0, len(subs))
	for _, sub := range subs {
		sub.CurrentEpisodes = counts[sub.ID]

		r := toSubscriptionResponse(sub)
		r.StalledEpisodes = stalledMap[sub.ID]
		// 可以在 response 中额外带一个进度信息（已完成/总计/下载中）
		// 虽然进度条是前端算，但这里确保基础数据正确
		result = append(result, r)
	}
	writeJSONWithETag(w, r, result)
}

// handleGetSubgroups 获取系统中可用的字幕组列表
// GET /api/subgroups
func (s *Server) handleGetSubgroups(w http.ResponseWriter, r *http.Request) {
	var names []string
	database.DB.Model(&database.Episode{}).
		Where("group_name != ''").
		Distinct("group_name").
		Pluck("group_name", &names)
	if names == nil {
		names = []string{}
	}
	writeJSON(w, http.StatusOK, names)
}

func newSubscriptionSeason(title string, requested *int) int {
	if requested == nil {
		return parser.CatalogSeason(title)
	}
	return *requested
}

// handleBatchCreateSubscriptions 批量创建订阅
// POST /api/subscriptions/batch
func (s *Server) handleBatchCreateSubscriptions(w http.ResponseWriter, r *http.Request) {
	var req batchSubscriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	// 限制批量数量
	maxItems := 20
	if len(req.Items) > maxItems {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: fmt.Sprintf("批量订阅最多 %d 部", maxItems)})
		return
	}
	if len(req.Items) == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "未提供任何订阅项"})
		return
	}

	resp := batchSubscriptionResponse{
		Success: []batchSubResult{},
		Failed:  []batchSubResult{},
	}

	for _, item := range req.Items {
		item.TitleCN = strings.TrimSpace(item.TitleCN)
		if item.TitleCN == "" {
			resp.Failed = append(resp.Failed, batchSubResult{Title: item.TitleCN, Error: "番剧标题不能为空"})
			continue
		}

		season := newSubscriptionSeason(item.TitleCN, item.Season)
		if season < 0 {
			resp.Failed = append(resp.Failed, batchSubResult{Title: item.TitleCN, Error: "季号不能为负数"})
			continue
		}

		subgroup, allowed := subscriptionGroups("", item.Subgroups, nil)

		sub := database.Subscription{
			TitleCN:          item.TitleCN,
			Season:           season,
			BangumiID:        item.BangumiID,
			SubgroupName:     subgroup,
			AllowedSubgroups: allowed,
			MikanID:          item.MikanID,
			MetadataID:       item.MetadataID,
			MetadataProvider: item.MetadataProvider,
			CoverURL:         item.CoverURL,
			TotalEpisodes:    item.TotalEpisodes,
			Completed:        item.IsFinished,
			Enabled:          &[]bool{true}[0],
		}

		if err := database.CreateSubscription(database.DB.WithContext(r.Context()), &sub); err != nil {
			message := "创建订阅失败"
			if errors.Is(err, database.ErrSubscriptionExists) {
				message = "已存在订阅"
			} else {
				log.Printf("创建订阅失败: %v", err)
			}
			resp.Failed = append(resp.Failed, batchSubResult{Title: item.TitleCN, Error: message})
			continue
		}

		resp.Success = append(resp.Success, batchSubResult{Title: item.TitleCN, ID: sub.ID})
		if s.eventBus != nil {
			s.eventBus.Publish(core.Event{
				Type: core.EventSubscriptionAdded,
				Payload: map[string]any{
					"subscription_id": sub.ID,
					"title":           sub.TitleCN,
					"bangumi_id":      sub.BangumiID,
					"mikan_id":        sub.MikanID,
				},
				Time: time.Now(),
			})
		}

		// 异步补全 ID 及触发首次补全
		go func(subID uint) {
			time.Sleep(1 * time.Second)
			if s.triggerSupplement != nil {
				_ = s.triggerSupplement(context.Background(), subID)
			}
		}(sub.ID)
	}

	writeJSON(w, http.StatusCreated, resp)
}

// 多选字幕组匹配任一候选，单选兼容历史首选组字段。
func subscriptionGroups(preferred string, groups, allowed []string) (string, string) {
	if len(groups) == 1 {
		preferred = groups[0]
	} else if len(groups) > 1 {
		preferred = ""
	}
	if len(allowed) == 0 && len(groups) > 1 {
		allowed = groups
	}
	if len(allowed) == 0 {
		return preferred, "[]"
	}
	data, _ := json.Marshal(allowed)
	return preferred, string(data)
}

// handleCreateSubscription 创建新订阅
// POST /api/subscriptions
func (s *Server) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var req createSubscriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	req.TitleCN = strings.TrimSpace(req.TitleCN)
	if req.TitleCN == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "番剧标题 (title_cn) 不能为空"})
		return
	}

	season := newSubscriptionSeason(req.TitleCN, req.Season)
	if season < 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "季号不能为负数"})
		return
	}
	if req.TotalEpisodes != nil && *req.TotalEpisodes < 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "总集数不能为负数"})
		return
	}
	if err := validateFilterJSON(req.FilterJSON); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if err := validateOptionalJSONField(req.ExcludedKeywords, "排除关键词"); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	validRSSURL, err := validateOptionalHTTPURL(req.RSSURL)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	subgroupName, allowedSubgroupsJSON := subscriptionGroups(req.SubgroupName, req.SubgroupNames, req.AllowedSubgroups)
	if err := validateOptionalJSONField(allowedSubgroupsJSON, "允许字幕组"); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	sub := database.Subscription{
		TitleCN:          req.TitleCN,
		Season:           season,
		AnimeType:        strings.TrimSpace(req.AnimeType),
		TotalEpisodes: func() int {
			if req.TotalEpisodes != nil {
				return *req.TotalEpisodes
			}
			return 0
		}(),
		MikanID:          req.MikanID,
		MetadataID:       req.MetadataID,
		MetadataProvider: req.MetadataProvider,
		BangumiID:        req.BangumiID,
		SubgroupName:     subgroupName,
		AllowedSubgroups: allowedSubgroupsJSON,
		ExcludedKeywords: req.ExcludedKeywords,
		RSSURL:           validRSSURL,
		FilterJSON:       req.FilterJSON,
		CustomPath:       req.CustomPath,
		CoverURL:         req.CoverURL,
		Enabled:          &[]bool{true}[0],
	}

	if err := database.CreateSubscription(database.DB.WithContext(r.Context()), &sub); err != nil {
		if errors.Is(err, database.ErrSubscriptionExists) {
			writeJSON(w, http.StatusConflict, errorResponse{Error: database.ErrSubscriptionExists.Error()})
			return
		}
		log.Printf("❌ 创建订阅失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "创建订阅失败"})
		return
	}

	if s.eventBus != nil {
		s.eventBus.Publish(core.Event{
			Type: core.EventSubscriptionAdded,
			Payload: map[string]any{
				"subscription_id": sub.ID,
				"title":           sub.TitleCN,
				"bangumi_id":      sub.BangumiID,
				"mikan_id":        sub.MikanID,
			},
			Time: time.Now(),
		})
	}

	// 如果有 BangumiID 但前端未提供 RSS URL，后台异步解析 Mikan 字幕组 RSS
	if sub.MikanID != "" && sub.RSSURL == "" && s.mikanSrc != nil {
		go func(subID uint, bangumiID string) {
			rssURL, err := s.mikanSrc.ResolveFirstRSSURL(context.Background(), bangumiID)
			if err != nil {
				log.Printf("⚠️  自动解析 RSS URL 失败 [%s]: %v (可手动设置)", bangumiID, err)
				return
			}
			if err := database.DB.Model(&database.Subscription{}).Where("id = ?", subID).Update("rss_url", rssURL).Error; err != nil {
				log.Printf("⚠️  保存 RSS URL 失败: %v", err)
			} else {
				log.Printf("✅ 已自动解析 RSS URL [%s]: %s", bangumiID, rssURL)
			}
		}(sub.ID, sub.MikanID)
	}

	// 如果没有 BangumiID，尝试自动找回（用于处理通过 API 创建但缺失 ID 的情况）
	if sub.BangumiID == "" {
		go func(subID uint, title string) {
			time.Sleep(1 * time.Second)
			// 手动补全触发器内部已有自动找回 BangumiID 的逻辑，此处只需触发一次补全即可自动补完 ID
			if s.triggerSupplement != nil {
				_ = s.triggerSupplement(context.Background(), subID)
			}
		}(sub.ID, sub.TitleCN)
	} else if s.triggerSupplement != nil {
		go func(subID uint) {
			_ = s.triggerSupplement(context.Background(), subID)
		}(sub.ID)
	}

	log.Printf("✅ 已创建订阅: %s (ID=%d)", sub.TitleCN, sub.ID)
	writeJSON(w, http.StatusCreated, toSubscriptionResponse(sub))
}

// handleGetSubscription 获取单个订阅详情（含剧集列表）
// GET /api/subscriptions/{id}
func (s *Server) handleGetSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}

	db := database.DB.WithContext(r.Context())
	var sub database.Subscription
	if err := db.First(&sub, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
		} else {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取订阅失败"})
		}
		return
	}

	var episodes []database.Episode
	if err := db.Where("subscription_id = ?", sub.ID).Order("season ASC, number ASC, id ASC").Find(&episodes).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取剧集失败"})
		return
	}

	timeout := getStallTimeout(sub)
	eps := make([]episodeResponse, 0, len(episodes))
	for _, ep := range episodes {
		r := toEpisodeResponse(ep)
		r.IsStalled = isEpisodeStalled(ep, timeout)
		eps = append(eps, r)
	}

	// 计算卡住总数
	stalledCount := 0
	for _, ep := range eps {
		if ep.IsStalled {
			stalledCount++
		}
	}
	subResp := toSubscriptionResponse(sub)
	counts, err := database.FinishedEpisodeCounts(db, []uint{sub.ID})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取剧集进度失败"})
		return
	}
	subResp.CurrentEpisodes = counts[sub.ID]
	subResp.StalledEpisodes = stalledCount

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"subscription": subResp,
		"episodes":     eps,
	})
}

// handleUpdateSubscription 更新订阅
// PUT /api/subscriptions/{id}
func (s *Server) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}

	var req updateSubscriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	updates := map[string]interface{}{}
	if req.TitleCN != nil {
		title := strings.TrimSpace(*req.TitleCN)
		if title == "" {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "番剧标题不能为空"})
			return
		}
		updates["title_cn"] = title
	}
	if req.TitleEN != nil {
		v, err := parseNullableStringField(req.TitleEN, "英文名")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["title_en"] = v
	}
	if req.TitleJP != nil {
		v, err := parseNullableStringField(req.TitleJP, "日文名")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["title_jp"] = v
	}
	if req.Year != nil {
		v, err := parseNullableIntField(req.Year, "年份")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["year"] = v
	}
	if req.Season != nil {
		if *req.Season < 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "季号不能为负数"})
			return
		}
		updates["season"] = *req.Season
	}
	if req.BangumiID != nil {
		v, err := parseNullableStringField(req.BangumiID, "Bangumi ID")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["bangumi_id"] = v
	}
	if req.MikanID != nil {
		v, err := parseNullableStringField(req.MikanID, "Mikan ID")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["mikan_id"] = strings.TrimSpace(v)
	}
	if req.SubgroupName != nil {
		v, err := parseNullableStringField(req.SubgroupName, "字幕组")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["subgroup_name"] = v
	} else if req.Subgroup != nil {
		v, err := parseNullableStringField(req.Subgroup, "字幕组")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["subgroup_name"] = v
	}
	if req.MetadataID != nil {
		v, err := parseNullableStringField(req.MetadataID, "元数据 ID")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["metadata_id"] = v
	}
	if req.MetadataProvider != nil {
		v, err := parseNullableStringField(req.MetadataProvider, "元数据来源")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["metadata_provider"] = v
	}
	if req.CoverURL != nil {
		v, err := parseNullableStringField(req.CoverURL, "封面地址")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["cover_url"] = v
	}
	if req.Description != nil {
		v, err := parseNullableStringField(req.Description, "简介")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["description"] = v
	}
	if req.AnimeType != nil {
		v, err := parseNullableStringField(req.AnimeType, "分类")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["anime_type"] = v
	} else if req.Category != nil {
		v, err := parseNullableStringField(req.Category, "分类")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["anime_type"] = v
	}
	if req.TotalEpisodes != nil {
		if *req.TotalEpisodes < 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "总集数不能为负数"})
			return
		}
		updates["total_episodes"] = *req.TotalEpisodes
	}
	if req.Enabled != nil {
		updates["enabled"] = *req.Enabled
	}
	if req.Completed != nil {
		updates["completed"] = *req.Completed
	}
	if req.FilterJSON != nil {
		v, err := parseNullableStringField(req.FilterJSON, "过滤规则")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		if err := validateFilterJSON(v); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["filter_json"] = v
	}
	if req.RSSURL != nil {
		rawRSS, err := parseNullableStringField(req.RSSURL, "RSS 链接")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		validRSS, err := validateOptionalHTTPURL(rawRSS)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["rss_url"] = validRSS
	}
	if req.CustomPath != nil {
		var path string
		if err := json.Unmarshal(req.CustomPath, &path); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "下载目录必须是字符串或 null"})
			return
		}
		updates["custom_path"] = path
	}
	if req.ExcludedKeywords != nil {
		v, err := parseNullableStringField(req.ExcludedKeywords, "排除关键词")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		if err := validateOptionalJSONField(v, "排除关键词"); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["excluded_keywords"] = v
	}
	if req.AllowedSubgroups != nil {
		v, err := parseNullableStringField(req.AllowedSubgroups, "允许字幕组")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		if err := validateOptionalJSONField(v, "允许字幕组"); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		updates["allowed_subgroups"] = v
	}
	if req.SkipBulkUpdate != nil {
		updates["skip_bulk_update"] = *req.SkipBulkUpdate
	}
	if req.StallTimeoutHours != nil {
		v, err := parseNullableIntField(req.StallTimeoutHours, "死种超时时间")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		if v < 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "死种超时时间不能为负数"})
			return
		}
		updates["stall_timeout_hours"] = v
	}
	if req.WashPolicyJSON != nil {
		rawWash, err := parseNullableStringField(req.WashPolicyJSON, "洗版策略")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		rawWash = strings.TrimSpace(rawWash)
		if rawWash != "" {
			if _, err := wash.ParseSubscriptionOverride(rawWash); err != nil {
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
				return
			}
		}
		updates["wash_policy_json"] = rawWash
	}

	if len(updates) == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "未提供任何更新字段"})
		return
	}

	sub, err := database.UpdateSubscription(database.DB.WithContext(r.Context()), uint(id), updates)
	if errors.Is(err, database.ErrTMDBKindMismatch) {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if errors.Is(err, database.ErrSubscriptionExists) {
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
		return
	}
	if err != nil {
		log.Printf("❌ 更新订阅失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "更新订阅失败"})
		return
	}

	subResp := toSubscriptionResponse(sub)
	db := database.DB.WithContext(r.Context())
	if counts, cerr := database.FinishedEpisodeCounts(db, []uint{sub.ID}); cerr == nil {
		subResp.CurrentEpisodes = counts[sub.ID]
	}
	if !sub.Completed {
		stalledMap := batchStalledCounts([]uint{sub.ID}, getStallTimeout(sub))
		subResp.StalledEpisodes = stalledMap[sub.ID]
	}
	log.Printf("✅ 已更新订阅: ID=%d", sub.ID)
	writeJSON(w, http.StatusOK, subResp)
}

// handleDeleteSubscription 删除订阅及其关联剧集
// DELETE /api/subscriptions/{id}
func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}

	deleted, failure := s.deleteSubscriptions(r.Context(), []uint{uint(id)}, r.URL.Query().Get("delete_files") == "true")
	if failure != nil {
		failure.write(w)
		return
	}
	if deleted == 0 {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "订阅已删除"})
}

// handleTriggerSupplement 手动触发单个订阅的补全扫描
// POST /api/subscriptions/{id}/trigger-supplement
func (s *Server) handleTriggerSupplement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}

	var sub database.Subscription
	if err := database.DB.First(&sub, id).Error; err != nil {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
		return
	}

	if sub.Enabled != nil && !*sub.Enabled {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "订阅未启用，无法触发补全"})
		return
	}

	if s.triggerSupplement == nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "补全调度器未配置"})
		return
	}

	go func() {
		// 不能用 r.Context() — HTTP 响应返回后会被 Cancel
		ctx, cancel := context.WithTimeout(s.jobContext(), 5*time.Minute)
		defer cancel()
		if err := s.triggerSupplement(ctx, uint(id)); err != nil {
			log.Printf("❌ 手动补全失败 [%s]: %v", sub.TitleCN, err)
		}
	}()

	log.Printf("🔍 手动触发补全: %s (ID=%d)", sub.TitleCN, sub.ID)
	writeJSON(w, http.StatusAccepted, map[string]string{
		"message": "补全任务已触发，将在后台执行",
	})
}

// handleSupplementAll 一键触发所有订阅的补全扫描（并发控制）
// POST /api/subscriptions/supplement-all
func (s *Server) handleSupplementAll(w http.ResponseWriter, r *http.Request) {
	if s.triggerSupplement == nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "补全调度器未配置"})
		return
	}

	var subs []database.Subscription
	if err := database.DB.Where("enabled = ?", true).Find(&subs).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "查询订阅列表失败"})
		return
	}

	// 并发控制：信号量限制为 3（获取到信号量才启动任务，避免海量订阅时瞬间创建过量 goroutine）
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup

	// 先过滤出真正需要补全的订阅
	var targets []database.Subscription
	for _, sub := range subs {
		if sub.Completed && sub.SkipBulkUpdate {
			log.Printf("⏭️  跳过批量补全 [%s]: 已完结且设置跳过", sub.TitleCN)
			continue
		}
		targets = append(targets, sub)
	}

	go func() {
		root := s.jobContext()
		defer wg.Wait()
		for _, sub := range targets {
			select {
			case <-root.Done():
				return
			case sem <- struct{}{}:
			}
			wg.Go(func() {
				defer func() { <-sem }()
				ctx, cancel := context.WithTimeout(root, 10*time.Minute)
				defer cancel()
				if err := s.triggerSupplement(ctx, sub.ID); err != nil && root.Err() == nil {
					log.Printf("批量补全失败 [%s]: %v", sub.TitleCN, err)
				}
			})
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]string{
		"message": fmt.Sprintf("全量补全已异步触发，共 %d 个订阅（并发限制 3）", len(targets)),
	})
}

func (s *Server) handleBatchDeleteSubscriptions(w http.ResponseWriter, r *http.Request) {
	var req batchDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的请求体"})
		return
	}
	if len(req.IDs) == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "ID 列表不能为空"})
		return
	}
	if len(req.IDs) > 100 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "单次最多删除 100 个订阅"})
		return
	}

	deleted, failure := s.deleteSubscriptions(r.Context(), req.IDs, req.DeleteFiles)
	if failure != nil {
		failure.write(w)
		return
	}
	writeJSON(w, http.StatusOK, batchDeleteResponse{Deleted: deleted})
}

func (s *Server) handleBatchRestoreSubscriptions(w http.ResponseWriter, r *http.Request) {
	var req batchRestoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的请求体"})
		return
	}
	if len(req.IDs) == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "ID 列表不能为空"})
		return
	}
	if len(req.IDs) > 100 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "单次最多恢复 100 个订阅"})
		return
	}

	// 事务：恢复订阅 + 关联剧集（都用 Unscoped 绕过软删除过滤）
	tx := database.DB.Begin()
	res := tx.Unscoped().Model(&database.Subscription{}).Where("id IN ?", req.IDs).Update("deleted_at", nil)
	if res.Error != nil {
		tx.Rollback()
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "恢复失败"})
		return
	}
	if err := tx.Unscoped().Model(&database.Episode{}).Where("subscription_id IN ?", req.IDs).Update("deleted_at", nil).Error; err != nil {
		tx.Rollback()
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "恢复关联剧集失败"})
		return
	}
	if err := tx.Commit().Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "提交恢复事务失败"})
		return
	}

	log.Printf("↩️  批量恢复订阅: %v (实际恢复 %d 条)", req.IDs, res.RowsAffected)
	writeJSON(w, http.StatusOK, batchRestoreResponse{Restored: int(res.RowsAffected)})
}

// ============================================================
// TMDB Collection 系列自动归并
// ============================================================

type mergeCollectionsRequest struct {
	SubscriptionIDs []uint `json:"subscription_ids"`
	Apply           bool   `json:"apply"`
	Overwrite       bool   `json:"overwrite"`
}

// handleMergeCollections 批量同系列 TMDB Collection 自动归并（支持 Dry-Run 预测与落地应用）
// POST /api/subscriptions/merge-collections
func (s *Server) handleMergeCollections(w http.ResponseWriter, r *http.Request) {
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	var req mergeCollectionsRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的归并参数"})
			return
		}
	}

	ctx := r.Context()

	var subs []database.Subscription
	query := database.DB.WithContext(ctx)
	if len(req.SubscriptionIDs) > 0 {
		query = query.Where("id IN ?", req.SubscriptionIDs)
	}
	if err := query.Find(&subs).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "查询订阅列表失败: " + err.Error()})
		return
	}

	tmdbProvider := s.resolveTMDBProvider()

	merger := metadata.NewCollectionMerger(database.DB, tmdbProvider)

	summary, err := merger.GenerateMergePlans(ctx, subs, req.Overwrite)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "生成系列归并计划失败: " + err.Error()})
		return
	}

	if req.Apply {
		applied, err := merger.ApplyMergePlans(ctx, summary.Plans)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "应用系列归并失败: " + err.Error()})
			return
		}
		summary.TotalApplied = applied
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 0,
		"data": summary,
	})
}

// handleResolveSubscriptionCollection 单部订阅解析系列归并建议
// POST /api/subscriptions/{id}/resolve-collection
func (s *Server) handleResolveSubscriptionCollection(w http.ResponseWriter, r *http.Request) {
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未就绪"})
		return
	}

	idStr := r.PathValue("id")
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "无效的订阅 ID"})
		return
	}

	ctx := r.Context()
	var sub database.Subscription
	if err := database.DB.WithContext(ctx).First(&sub, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "订阅不存在"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "查询订阅失败: " + err.Error()})
		return
	}

	tmdbProvider := s.resolveTMDBProvider()

	merger := metadata.NewCollectionMerger(database.DB, tmdbProvider)
	info, err := merger.ResolveSingleSubscription(ctx, &sub)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "解析系列归并失败: " + err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 0,
		"data": info,
	})
}

// resolveTMDBProvider 解析可用的 TMDBProvider（优先复用 s.md，其次回退 DB 与环境变量配置）
func (s *Server) resolveTMDBProvider() *metadata.TMDBProvider {
	if p, ok := s.md.(*metadata.TMDBProvider); ok {
		return p
	}
	apiKey := ""
	lang := "zh-CN"
	var mirrorDomains []string
	if database.DB != nil {
		var apiKeySetting, langSetting, mirrorSetting database.Setting
		if err := database.DB.Where("key = ?", "TMDB_API_KEY").First(&apiKeySetting).Error; err == nil && apiKeySetting.Value != "" {
			apiKey = strings.TrimSpace(apiKeySetting.Value)
		}
		if err := database.DB.Where("key = ?", "TMDB_LANGUAGE").First(&langSetting).Error; err == nil && langSetting.Value != "" {
			lang = strings.TrimSpace(langSetting.Value)
		}
		if err := database.DB.Where("key = ?", "TMDB_MIRROR_DOMAINS").First(&mirrorSetting).Error; err == nil && mirrorSetting.Value != "" {
			for _, d := range strings.Split(mirrorSetting.Value, ",") {
				if trimmed := strings.TrimSpace(d); trimmed != "" {
					mirrorDomains = append(mirrorDomains, trimmed)
				}
			}
		}
	}
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("TMDB_API_KEY"))
	}
	if apiKey != "" {
		return metadata.NewTMDBProvider(apiKey, lang, mirrorDomains)
	}
	return nil
}
