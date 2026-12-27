package mediasync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"gorm.io/gorm"
)

const (
	BGMTokenStatusValid        = "valid"
	BGMTokenStatusExpired      = "expired"
	BGMTokenStatusUnconfigured = "unconfigured"
)

// BGMClient 定义媒体同步与 Token 守护复用的 Bangumi 客户端能力（由 *metadata.BGMTVProvider 实现）
type BGMClient interface {
	HasUserToken() bool
	ValidateToken(ctx context.Context) (metadata.BGMUserProfile, int, error)
	GetUserSubjectEpisodes(ctx context.Context, subjectID string) ([]metadata.BGMUserEpisode, error)
	EnsureSubjectCollection(ctx context.Context, subjectID string, collectionType int) error
	UpdateEpisodeCollection(ctx context.Context, episodeID int, statusType int) error
}

// BGMTokenStatus 描述 Bangumi Access Token 守护的持久化健康状态
type BGMTokenStatus struct {
	Status        string     `json:"status"` // valid | expired | unconfigured
	Configured    bool       `json:"configured"`
	Username      string     `json:"username,omitempty"`
	Nickname      string     `json:"nickname,omitempty"`
	UserID        int        `json:"user_id,omitempty"`
	HTTPStatus    int        `json:"http_status,omitempty"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	LastValidAt   *time.Time `json:"last_valid_at,omitempty"`
	Message       string     `json:"message,omitempty"`
	Error         string     `json:"error,omitempty"`
	Trigger       string     `json:"trigger,omitempty"` // scheduled | manual | settings_update | oauth | sync
}

var nowSource = time.Now

// LoadBGMTokenStatus 读取最近一次持久化的 Bangumi Token 健康状态
func LoadBGMTokenStatus(db *gorm.DB, hasToken bool) BGMTokenStatus {
	var st BGMTokenStatus
	if raw := readDBSetting(db, SettingBGMGuardState); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	if !hasToken {
		st.Status = BGMTokenStatusUnconfigured
		st.Configured = false
		if st.Message == "" {
			st.Message = "未配置 Bangumi Access Token"
		}
		return st
	}
	st.Configured = true
	switch st.Status {
	case BGMTokenStatusValid, BGMTokenStatusExpired:
	default:
		st.Status = BGMTokenStatusUnconfigured
		st.Message = "Token 已配置，等待首次校验"
	}
	return st
}

// SaveBGMTokenStatus 持久化 Bangumi Token 守护校验结果
func SaveBGMTokenStatus(db *gorm.DB, st BGMTokenStatus) error {
	if db == nil {
		return nil
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return db.Save(&database.Setting{Key: SettingBGMGuardState, Value: string(raw)}).Error
}

// RecordOAuthValidStatus 在 OAuth 授权成功后直接落库有效状态，避免重复调用 /v0/me
func RecordOAuthValidStatus(db *gorm.DB, username string, userID int) error {
	now := nowSource().UTC()
	st := BGMTokenStatus{
		Status:        BGMTokenStatusValid,
		Configured:    true,
		Username:      strings.TrimSpace(username),
		UserID:        userID,
		HTTPStatus:    http.StatusOK,
		LastCheckedAt: &now,
		LastValidAt:   &now,
		Message:       "Bangumi OAuth 授权成功，Token 有效",
		Trigger:       "oauth",
	}
	return SaveBGMTokenStatus(db, st)
}

// MarkBGMTokenExpired 在同步过程中捕获到 401 时立即将守护状态标记为 expired 并持久化
func MarkBGMTokenExpired(db *gorm.DB, httpStatus int, err error, trigger string) BGMTokenStatus {
	prev := LoadBGMTokenStatus(db, true)
	now := nowSource().UTC()
	if httpStatus == 0 {
		httpStatus = http.StatusUnauthorized
	}
	st := BGMTokenStatus{
		Status:        BGMTokenStatusExpired,
		Configured:    true,
		Username:      prev.Username,
		Nickname:      prev.Nickname,
		UserID:        prev.UserID,
		HTTPStatus:    httpStatus,
		LastCheckedAt: &now,
		LastValidAt:   prev.LastValidAt,
		Message:       "Bangumi Token 已失效 (401)，请重新授权或更新令牌",
		Error:         sanitizeError(err),
		Trigger:       trigger,
	}
	_ = SaveBGMTokenStatus(db, st)
	return st
}

// CheckBGMToken 执行一次 Bangumi Token 健康校验并持久化状态
func CheckBGMToken(ctx context.Context, db *gorm.DB, client BGMClient, trigger string) BGMTokenStatus {
	if ctx == nil {
		ctx = context.Background()
	}
	now := nowSource().UTC()
	if strings.TrimSpace(trigger) == "" {
		trigger = "manual"
	}

	if client == nil || !client.HasUserToken() {
		st := BGMTokenStatus{
			Status:        BGMTokenStatusUnconfigured,
			Configured:    false,
			LastCheckedAt: &now,
			Message:       "未配置 Bangumi Access Token",
			Trigger:       trigger,
		}
		_ = SaveBGMTokenStatus(db, st)
		return st
	}

	prev := LoadBGMTokenStatus(db, true)
	profile, httpStatus, err := client.ValidateToken(ctx)
	if err == nil {
		st := BGMTokenStatus{
			Status:        BGMTokenStatusValid,
			Configured:    true,
			Username:      strings.TrimSpace(profile.Username),
			Nickname:      strings.TrimSpace(profile.Nickname),
			UserID:        profile.ID,
			HTTPStatus:    httpStatus,
			LastCheckedAt: &now,
			LastValidAt:   &now,
			Message:       "Bangumi Token 有效",
			Trigger:       trigger,
		}
		_ = SaveBGMTokenStatus(db, st)
		return st
	}

	if errors.Is(err, metadata.ErrBGMTokenUnconfigured) {
		st := BGMTokenStatus{
			Status:        BGMTokenStatusUnconfigured,
			Configured:    false,
			LastCheckedAt: &now,
			Message:       "未配置 Bangumi Access Token",
			Trigger:       trigger,
		}
		_ = SaveBGMTokenStatus(db, st)
		return st
	}

	if errors.Is(err, metadata.ErrBGMUnauthorized) || httpStatus == http.StatusUnauthorized || httpStatus == http.StatusForbidden {
		return MarkBGMTokenExpired(db, httpStatus, err, trigger)
	}

	// 网络抖动、超时或上游 5xx：保留既有状态（首次校验未确认过则保持 unconfigured，避免误报 expired）
	status := prev.Status
	if status != BGMTokenStatusValid && status != BGMTokenStatusExpired {
		status = BGMTokenStatusUnconfigured
	}
	msg := "Bangumi Token 校验失败（网络或上游服务异常）"
	if errors.Is(err, context.DeadlineExceeded) {
		msg = "Bangumi Token 校验超时（网络抖动，未判定为失效）"
	} else if httpStatus >= 500 {
		msg = "Bangumi 上游服务异常 (5xx)，未判定为失效"
	}
	st := BGMTokenStatus{
		Status:        status,
		Configured:    true,
		Username:      prev.Username,
		Nickname:      prev.Nickname,
		UserID:        prev.UserID,
		HTTPStatus:    httpStatus,
		LastCheckedAt: &now,
		LastValidAt:   prev.LastValidAt,
		Message:       msg,
		Error:         sanitizeError(err),
		Trigger:       trigger,
	}
	_ = SaveBGMTokenStatus(db, st)
	return st
}
