// Package relay 实现开源通用的远程中转下载调度、状态机与可插拔回传引擎。
// 所有远程下载器与回传适配器参数均通过设置热加载生效，无需重启服务。
package relay

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

const (
	StateDetectedSlow      = "detected_slow"
	StateDispatchedRemote  = "dispatched_remote"
	StateRemoteDownloading = "remote_downloading"
	StateTransferring      = "transferring"
	StateVerifying         = "verifying"
	StateCompleted         = "completed"
	StateFailed            = "failed"
	StateCancelled         = "cancelled"
)

var (
	ErrTaskNotFound            = errors.New("中转任务不存在")
	ErrInvalidTransition       = errors.New("当前任务状态不支持此操作")
	ErrConcurrencyLimitReached = errors.New("已达到远程中转最大并发上限")
	ErrNotConfigured           = errors.New("远程中转参数尚未完整配置")
	ErrInvalidConfig           = errors.New("远程中转配置无效")
	ErrDownloaderUnavailable   = errors.New("本地下载器未就绪")
	ErrDatabaseUnavailable     = errors.New("数据库未就绪")
)

// ActiveStates 返回仍占用并发槽位的活动状态集合。
func ActiveStates() []string {
	return []string{
		StateDetectedSlow,
		StateDispatchedRemote,
		StateRemoteDownloading,
		StateTransferring,
		StateVerifying,
	}
}

// IsActiveState 判断给定状态是否属于正在执行中的活动状态。
func IsActiveState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case StateDetectedSlow, StateDispatchedRemote, StateRemoteDownloading, StateTransferring, StateVerifying:
		return true
	default:
		return false
	}
}

// TimelineEntry 审计时间线节点，记录状态机每次流转与关键事件。
type TimelineEntry struct {
	At      time.Time `json:"at"`
	State   string    `json:"state"`
	Message string    `json:"message"`
	Detail  string    `json:"detail,omitempty"`
}

// TaskView 对外展示的中转任务完整视图。
type TaskView struct {
	ID                uint            `json:"id"`
	EpisodeID         uint            `json:"episode_id"`
	SubscriptionID    uint            `json:"subscription_id"`
	TorrentName       string          `json:"torrent_name"`
	LocalHash         string          `json:"local_hash"`
	RemoteHash        string          `json:"remote_hash"`
	LocalSavePath     string          `json:"local_save_path"`
	RemoteSavePath    string          `json:"remote_save_path"`
	TransferMode      string          `json:"transfer_mode"`
	State             string          `json:"state"`
	DryRun            bool            `json:"dry_run"`
	LocalSpeedBps     int64           `json:"local_speed_bps"`
	RemoteSpeedBps    int64           `json:"remote_speed_bps"`
	TransferSpeedBps  int64           `json:"transfer_speed_bps"`
	RemoteProgress    float64         `json:"remote_progress"`
	TotalBytes        int64           `json:"total_bytes"`
	TransferredBytes  int64           `json:"transferred_bytes"`
	VerifiedFiles     int             `json:"verified_files"`
	RemoteCleaned     bool            `json:"remote_cleaned"`
	LocalCleaned      bool            `json:"local_cleaned"`
	LastError         string          `json:"last_error"`
	RetryCount        int             `json:"retry_count"`
	Timeline          []TimelineEntry `json:"timeline"`
	DetectedAt        *time.Time      `json:"detected_at,omitempty"`
	DispatchedAt      *time.Time      `json:"dispatched_at,omitempty"`
	TransferStartedAt *time.Time      `json:"transfer_started_at,omitempty"`
	VerifiedAt        *time.Time      `json:"verified_at,omitempty"`
	CompletedAt       *time.Time      `json:"completed_at,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

func parseTimeline(raw string) []TimelineEntry {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []TimelineEntry{}
	}
	var entries []TimelineEntry
	if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
		return []TimelineEntry{}
	}
	if entries == nil {
		return []TimelineEntry{}
	}
	return entries
}

func encodeTimeline(entries []TimelineEntry) string {
	if len(entries) == 0 {
		return "[]"
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func appendTimelineEntry(raw string, entry TimelineEntry) string {
	entries := parseTimeline(raw)
	entries = append(entries, entry)
	return encodeTimeline(entries)
}

// ToTaskView 将数据库记录转换为 API 视图模型。
func ToTaskView(row database.RelayTask) TaskView {
	return TaskView{
		ID:                row.ID,
		EpisodeID:         row.EpisodeID,
		SubscriptionID:    row.SubscriptionID,
		TorrentName:       row.TorrentName,
		LocalHash:         row.LocalHash,
		RemoteHash:        row.RemoteHash,
		LocalSavePath:     row.LocalSavePath,
		RemoteSavePath:    row.RemoteSavePath,
		TransferMode:      row.TransferMode,
		State:             row.State,
		DryRun:            row.DryRun,
		LocalSpeedBps:     row.LocalSpeedBps,
		RemoteSpeedBps:    row.RemoteSpeedBps,
		TransferSpeedBps:  row.TransferSpeedBps,
		RemoteProgress:    row.RemoteProgress,
		TotalBytes:        row.TotalBytes,
		TransferredBytes:  row.TransferredBytes,
		VerifiedFiles:     row.VerifiedFiles,
		RemoteCleaned:     row.RemoteCleaned,
		LocalCleaned:      row.LocalCleaned,
		LastError:         row.LastError,
		RetryCount:        row.RetryCount,
		Timeline:          parseTimeline(row.TimelineJSON),
		DetectedAt:        row.DetectedAt,
		DispatchedAt:      row.DispatchedAt,
		TransferStartedAt: row.TransferStartedAt,
		VerifiedAt:        row.VerifiedAt,
		CompletedAt:       row.CompletedAt,
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}
}

// SlowCandidate 慢种候选条目（用于 dry-run 预览与调度决策）。
type SlowCandidate struct {
	Hash           string    `json:"hash"`
	Name           string    `json:"name"`
	Status         string    `json:"status"`
	SpeedDownBps   int64     `json:"speed_down_bps"`
	Progress       float64   `json:"progress"`
	Size           int64     `json:"size"`
	SavePath       string    `json:"save_path"`
	StalledMinutes float64   `json:"stalled_minutes"`
	Reason         string    `json:"reason"`
	EpisodeID      uint      `json:"episode_id,omitempty"`
	SubscriptionID uint      `json:"subscription_id,omitempty"`
	DetectedAt     time.Time `json:"detected_at"`
}

// SkippedCandidate 扫描期间因幂等、状态或并发上限跳过的条目说明。
type SkippedCandidate struct {
	Hash   string `json:"hash"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ScanOptions 慢种扫描选项。
type ScanOptions struct {
	DryRun  *bool `json:"dry_run,omitempty"`
	Advance *bool `json:"advance,omitempty"`
}

// ScanReport 单次慢种扫描结果。
type ScanReport struct {
	ScannedAt     time.Time          `json:"scanned_at"`
	DryRun        bool               `json:"dry_run"`
	Enabled       bool               `json:"enabled"`
	TotalLocal    int                `json:"total_local"`
	ActiveCount   int                `json:"active_count"`
	MaxConcurrent int                `json:"max_concurrent"`
	Eligible      []SlowCandidate    `json:"eligible"`
	Dispatched    []TaskView         `json:"dispatched"`
	Skipped       []SkippedCandidate `json:"skipped"`
	Errors        []string           `json:"errors,omitempty"`
	Message       string             `json:"message"`
}

// ComponentTestResult 单项连通性测试结果。
type ComponentTestResult struct {
	OK        bool   `json:"ok"`
	Mode      string `json:"mode,omitempty"`
	Version   string `json:"version,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// TestResult 远程 qB 与回传通道联合测试结果。
type TestResult struct {
	Success  bool                `json:"success"`
	RemoteQB ComponentTestResult `json:"remote_qb"`
	Transfer ComponentTestResult `json:"transfer"`
	Message  string              `json:"message"`
}

// TaskListFilter 查询任务列表的过滤参数。
type TaskListFilter struct {
	Status string // "", "all", "active", "history", or specific state
	Limit  int
	Offset int
}

// TaskListResponse 查询中转队列与历史记录响应。
type TaskListResponse struct {
	Active        []TaskView `json:"active"`
	History       []TaskView `json:"history"`
	Tasks         []TaskView `json:"tasks"`
	Total         int64      `json:"total"`
	ActiveCount   int        `json:"active_count"`
	MaxConcurrent int        `json:"max_concurrent"`
	Enabled       bool       `json:"enabled"`
	DryRun        bool       `json:"dry_run"`
	TransferMode  string     `json:"transfer_mode"`
}
