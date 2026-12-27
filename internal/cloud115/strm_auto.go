package cloud115

import (
	"sort"
	"strings"
	"time"
)

const (
	AutoRecordStatusExported = "exported"
	AutoRecordStatusEmpty    = "empty"
	AutoRecordStatusFailed   = "failed"

	maxStoredAutoRecords = 500
)

// StrmAutoTaskRecord 记录单个已完成 115 任务的幂等导出状态与重试次数。
type StrmAutoTaskRecord struct {
	Key           string `json:"key"`
	InfoHash      string `json:"info_hash,omitempty"`
	FileID        string `json:"file_id,omitempty"`
	TaskName      string `json:"task_name,omitempty"`
	Status        string `json:"status"` // exported | empty | failed
	Generated     int    `json:"generated,omitempty"`
	Skipped       int    `json:"skipped,omitempty"`
	Failed        int    `json:"failed,omitempty"`
	Retries       int    `json:"retries,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	LastAttemptAt string `json:"last_attempt_at,omitempty"`
	ExportedAt    string `json:"exported_at,omitempty"`
}

// StrmAutoState 保存自动导出的全局运行摘要与幂等去重记录表。
type StrmAutoState struct {
	LastRunAt        string                        `json:"last_run_at,omitempty"`
	LastSuccessAt    string                        `json:"last_success_at,omitempty"`
	LastError        string                        `json:"last_error,omitempty"`
	LastScanned      int                           `json:"last_scanned"`
	LastExported     int                           `json:"last_exported"`
	LastRefreshed    bool                          `json:"last_refreshed"`
	LastRefreshAt    string                        `json:"last_refresh_at,omitempty"`
	LastRefreshError string                        `json:"last_refresh_error,omitempty"`
	TotalExported    int                           `json:"total_exported"`
	Records          map[string]StrmAutoTaskRecord `json:"records,omitempty"`
}

// StrmAutoStatusSummary 对外暴露给前端展示的精简状态摘要。
type StrmAutoStatusSummary struct {
	LastRunAt        string `json:"last_run_at,omitempty"`
	LastSuccessAt    string `json:"last_success_at,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	LastScanned      int    `json:"last_scanned"`
	LastExported     int    `json:"last_exported"`
	LastRefreshed    bool   `json:"last_refreshed"`
	LastRefreshAt    string `json:"last_refresh_at,omitempty"`
	LastRefreshError string `json:"last_refresh_error,omitempty"`
	TotalExported    int    `json:"total_exported"`
	ExportedTasks    int    `json:"exported_tasks"`
	FailedTasks      int    `json:"failed_tasks"`
	RetryExhausted   int    `json:"retry_exhausted"`
}

// StrmTaskDedupKey 返回用于去重的稳定任务键（优先 info_hash，回退 file_id）。
func StrmTaskDedupKey(task Task) string {
	if h := strings.ToLower(strings.TrimSpace(task.InfoHash)); h != "" {
		return h
	}
	if fid := strings.TrimSpace(task.FileID); fid != "" {
		return "fid:" + fid
	}
	return ""
}

// ShouldAutoExportTask 判断已完成任务是否需要执行自动导出（幂等去重 + 重试上限）。
func ShouldAutoExportTask(state StrmAutoState, task Task, maxRetries int) (string, bool) {
	if task.Status != "completed" || strings.TrimSpace(task.FileID) == "" {
		return "", false
	}
	key := StrmTaskDedupKey(task)
	if key == "" {
		return "", false
	}
	if maxRetries <= 0 {
		maxRetries = MaxAutoExportRetries
	}
	rec, exists := state.Records[key]
	if !exists {
		return key, true
	}
	switch rec.Status {
	case AutoRecordStatusExported, AutoRecordStatusEmpty:
		return key, false
	case AutoRecordStatusFailed:
		return key, rec.Retries < maxRetries
	default:
		return key, true
	}
}

// RecordExported 记录任务已成功导出（或无可导出视频），保证后续轮询幂等跳过。
func (s *StrmAutoState) RecordExported(task Task, res StrmExportResult, now time.Time) {
	if s.Records == nil {
		s.Records = make(map[string]StrmAutoTaskRecord)
	}
	key := StrmTaskDedupKey(task)
	if key == "" {
		return
	}
	ts := now.UTC().Format(time.RFC3339)
	status := AutoRecordStatusExported
	if res.Total == 0 {
		status = AutoRecordStatusEmpty
	}
	prev, exists := s.Records[key]
	if !exists || (prev.Status != AutoRecordStatusExported && status == AutoRecordStatusExported) {
		if status == AutoRecordStatusExported {
			s.TotalExported++
		}
	}
	s.Records[key] = StrmAutoTaskRecord{
		Key:           key,
		InfoHash:      strings.ToLower(strings.TrimSpace(task.InfoHash)),
		FileID:        strings.TrimSpace(task.FileID),
		TaskName:      strings.TrimSpace(task.Name),
		Status:        status,
		Generated:     res.Generated,
		Skipped:       res.Skipped,
		Failed:        res.Failed,
		Retries:       prev.Retries,
		LastAttemptAt: ts,
		ExportedAt:    ts,
	}
	s.pruneRecords()
}

// RecordFailure 累加任务失败重试次数并保存最近错误。
func (s *StrmAutoState) RecordFailure(task Task, errMsg string, now time.Time) {
	if s.Records == nil {
		s.Records = make(map[string]StrmAutoTaskRecord)
	}
	key := StrmTaskDedupKey(task)
	if key == "" {
		return
	}
	ts := now.UTC().Format(time.RFC3339)
	prev := s.Records[key]
	s.Records[key] = StrmAutoTaskRecord{
		Key:           key,
		InfoHash:      strings.ToLower(strings.TrimSpace(task.InfoHash)),
		FileID:        strings.TrimSpace(task.FileID),
		TaskName:      strings.TrimSpace(task.Name),
		Status:        AutoRecordStatusFailed,
		Retries:       prev.Retries + 1,
		LastError:     strings.TrimSpace(errMsg),
		LastAttemptAt: ts,
		ExportedAt:    prev.ExportedAt,
	}
	s.pruneRecords()
}

// Summary 生成精简状态摘要，避免将全量历史去重键直接返回给前端。
func (s StrmAutoState) Summary(maxRetries int) StrmAutoStatusSummary {
	if maxRetries <= 0 {
		maxRetries = MaxAutoExportRetries
	}
	sum := StrmAutoStatusSummary{
		LastRunAt:        s.LastRunAt,
		LastSuccessAt:    s.LastSuccessAt,
		LastError:        s.LastError,
		LastScanned:      s.LastScanned,
		LastExported:     s.LastExported,
		LastRefreshed:    s.LastRefreshed,
		LastRefreshAt:    s.LastRefreshAt,
		LastRefreshError: s.LastRefreshError,
		TotalExported:    s.TotalExported,
	}
	for _, rec := range s.Records {
		switch rec.Status {
		case AutoRecordStatusExported:
			sum.ExportedTasks++
		case AutoRecordStatusFailed:
			sum.FailedTasks++
			if rec.Retries >= maxRetries {
				sum.RetryExhausted++
			}
		}
	}
	return sum
}

func (s *StrmAutoState) pruneRecords() {
	if len(s.Records) <= maxStoredAutoRecords {
		return
	}
	type entry struct {
		key string
		ts  string
	}
	items := make([]entry, 0, len(s.Records))
	for k, v := range s.Records {
		ts := v.LastAttemptAt
		if ts == "" {
			ts = v.ExportedAt
		}
		items = append(items, entry{key: k, ts: ts})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].ts > items[j].ts
	})
	for _, old := range items[maxStoredAutoRecords:] {
		delete(s.Records, old.key)
	}
}
