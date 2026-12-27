package database

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

type Subscription struct {
	gorm.Model
	TitleCN           string `gorm:"not null"`
	TitleEN           string
	TitleJP           string
	Year              int
	Season            int `gorm:"default:1"`
	SourceName        string
	BangumiID         string
	MikanID           string `gorm:"index"`
	RSSURL            string
	SubgroupName      string
	ExcludedKeywords  string `gorm:"type:text;default:''"`
	SkipBulkUpdate    bool   `gorm:"default:false"`
	AllowedSubgroups  string `gorm:"type:text;default:'[]'"`
	SubgroupID        string
	MetadataID        string
	MetadataProvider  string
	CoverURL          string
	Description       string `gorm:"type:text"`
	AnimeType         string
	TotalEpisodes     int
	CurrentEpisodes   int
	Enabled           *bool  `gorm:"default:true"`
	Completed         bool   `gorm:"default:false"`
	FilterJSON        string `gorm:"type:text"`
	CustomPath        string
	SeriesID          string
	TMDBID            string `gorm:"index"`
	IMDBID            string `gorm:"index"`
	StallTimeoutHours int    `gorm:"default:24"`
	WashPolicyJSON    string `gorm:"type:text;default:''"`
}

// BGMSubjectID 只返回已经确认属于 Bangumi.tv 的条目标识。
func (s Subscription) BGMSubjectID() string {
	if strings.EqualFold(s.MetadataProvider, "BGM.tv") {
		return strings.TrimSpace(s.MetadataID)
	}
	return ""
}

type Episode struct {
	gorm.Model
	SubscriptionID      uint `gorm:"not null;index"`
	Season              int
	Number              float32 `gorm:"not null"`
	Title               string
	Status              string  `gorm:"default:'pending'"`
	ManualStatus        string  `json:"ManualStatus,omitempty"`
	ReviewReason        string  `json:"ReviewReason,omitempty"`
	ReviewKind          string  `json:"ReviewKind,omitempty"`
	ConfirmedIdentity   string  `json:"ConfirmedIdentity,omitempty"`
	MovieFeature        *bool   `gorm:"default:false"` // 旧备份缺少正片验证字段时为 nil。
	TorrentHash         string  `gorm:"index:idx_episode_client_hash"`
	OriginKey           string  `gorm:"index"`
	ReservationKey      *string `gorm:"uniqueIndex:idx_episode_claim,where:deleted_at IS NULL"`
	SourceFile          string
	SourceModTime       int64 `json:"-"`
	DownloadRoot        string
	MagnetURL           string
	TorrentURL          string `gorm:"index"`
	OriginalName        string
	MoveSourcePath      string `gorm:"index:idx_episode_move_pending,where:move_source_path <> ''" json:"-"`
	MoveSourceModTime   int64  `json:"-"`
	MoveVolumeRoot      string `json:"-"`
	MoveVolumeID        string `json:"-"`
	FinalPath           string
	FileSize            int64
	GroupName           string
	Resolution          string
	DownloadStartedAt   *time.Time
	DownloadFinishedAt  *time.Time
	OrganizedAt         *time.Time
	WashTargetEpisodeID uint       `gorm:"index;default:0" json:"wash_target_episode_id,omitempty"`
	Watched             bool       `gorm:"default:false" json:"watched,omitempty"`
	WatchedAt           *time.Time `json:"watched_at,omitempty"`
}

type DownloadRecord struct {
	gorm.Model
	TorrentHash string `gorm:"uniqueIndex;not null"`
	TorrentURL  string `gorm:"index"`
	SourceName  string
	AddedAt     time.Time
}

type Setting struct {
	Key   string `gorm:"primaryKey"`
	Value string `gorm:"type:text"`
}

// User 用户模型（鉴权用）
type User struct {
	gorm.Model
	Username     string `gorm:"uniqueIndex;not null"`
	PasswordHash string `gorm:"not null"`
	TokenVersion int    `gorm:"default:1"`
	AvatarURL    string `gorm:"default:''"`
}

// NotificationLog 通知投递履历模型
type NotificationLog struct {
	gorm.Model
	EventType  string `gorm:"index;size:64" json:"event_type"`
	Channel    string `gorm:"index;size:64" json:"channel"`
	Title      string `gorm:"size:255" json:"title"`
	Content    string `gorm:"type:text" json:"content"`
	Status     string `gorm:"index;size:32" json:"status"` // success, failed, dlq
	ErrorMsg   string `gorm:"type:text" json:"error_msg"`
	RetryCount int    `gorm:"default:0" json:"retry_count"`
}

// ParserCache 标题解析持久化缓存
type ParserCache struct {
	gorm.Model
	RawTitle   string  `gorm:"uniqueIndex;not null;type:text"`
	CleanTitle string  `gorm:"type:text"`
	Season     int     `gorm:"default:1"`
	Episode    float32 `gorm:"not null"`
	Subgroup   string  `gorm:"size:128"`
	Resolution string  `gorm:"size:32"`
	Confidence float32 `gorm:"default:1.0"`
	ResolvedBy string  `gorm:"size:32"` // regex, airdate, ai
}

// NotificationChannel 事件通知渠道配置（支持热切换，无需重启）
type NotificationChannel struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Name       string    `gorm:"size:128;not null" json:"name"`
	Type       string    `gorm:"index;size:32;not null" json:"type"` // webhook | telegram | wecom | feishu | bark
	Enabled    bool      `gorm:"index;not null" json:"enabled"`
	ConfigJSON string    `gorm:"type:text;not null" json:"-"`
	EventsJSON string    `gorm:"type:text;not null" json:"-"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// NotificationAlert 站内告警记录（保留最近 200 条）
type NotificationAlert struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	EventType    string     `gorm:"index;size:64;not null" json:"event_type"`
	Severity     string     `gorm:"index;size:16;not null;default:info" json:"severity"` // info | warning | error
	Title        string     `gorm:"size:255;not null" json:"title"`
	Message      string     `gorm:"type:text;not null" json:"message"`
	MetadataJSON string     `gorm:"type:text" json:"metadata_json,omitempty"`
	DedupeKey    string     `gorm:"index;size:128" json:"dedupe_key,omitempty"`
	IsRead       bool       `gorm:"index;not null;default:false" json:"is_read"`
	ReadAt       *time.Time `json:"read_at,omitempty"`
	CreatedAt    time.Time  `gorm:"index" json:"created_at"`
}

// WashAuditLog 自动洗版审计与待清理队列模型
type WashAuditLog struct {
	gorm.Model
	SubscriptionID    uint       `gorm:"index;not null" json:"subscription_id"`
	Season            int        `gorm:"index" json:"season"`
	EpisodeNumber     float32    `gorm:"index" json:"episode_number"`
	OldEpisodeID      uint       `gorm:"index" json:"old_episode_id"`
	NewEpisodeID      uint       `gorm:"index" json:"new_episode_id"`
	OldTitle          string     `gorm:"type:text" json:"old_title"`
	NewTitle          string     `gorm:"type:text" json:"new_title"`
	OldGroup          string     `gorm:"size:128" json:"old_group"`
	NewGroup          string     `gorm:"size:128" json:"new_group"`
	OldScore          int        `json:"old_score"`
	NewScore          int        `json:"new_score"`
	ScoreDelta        int        `json:"score_delta"`
	OldBreakdownJSON  string     `gorm:"type:text" json:"old_breakdown_json,omitempty"`
	NewBreakdownJSON  string     `gorm:"type:text" json:"new_breakdown_json,omitempty"`
	OldFilePath       string     `gorm:"type:text" json:"old_file_path"`
	NewFilePath       string     `gorm:"type:text" json:"new_file_path"`
	BackupFilePath    string     `gorm:"type:text" json:"backup_file_path,omitempty"`
	OldTorrentHash    string     `gorm:"index;size:128" json:"old_torrent_hash"`
	NewTorrentHash    string     `gorm:"index;size:128" json:"new_torrent_hash"`
	CleanupPolicy     string     `gorm:"size:32" json:"cleanup_policy"` // immediate | delayed
	CleanupDelayHours int        `json:"cleanup_delay_hours"`
	CleanupAfter      *time.Time `gorm:"index" json:"cleanup_after,omitempty"`
	CleanedAt         *time.Time `json:"cleaned_at,omitempty"`
	CleanupCancelled  bool       `gorm:"default:false" json:"cleanup_cancelled"`
	Status            string     `gorm:"index;size:32;not null" json:"status"` // dry_run | upgraded | pending_cleanup | cleaned | failed
	Reason            string     `gorm:"type:text" json:"reason,omitempty"`
	ErrorMsg          string     `gorm:"type:text" json:"error_msg,omitempty"`
}

// MediaSyncHistory 记录 Bangumi 与外部媒体服务器之间的双向同步历史，保障点格子幂等与可追溯
type MediaSyncHistory struct {
	gorm.Model
	SyncKey        string     `gorm:"uniqueIndex;size:255;not null" json:"sync_key"`
	Direction      string     `gorm:"index;size:32;not null" json:"direction"` // media_to_bgm | bgm_to_media
	Adapter        string     `gorm:"index;size:32;not null" json:"adapter"`   // fnmedia | emby | jellyfin
	SubscriptionID uint       `gorm:"index" json:"subscription_id"`
	BGMSubjectID   string     `gorm:"index;size:64" json:"bgm_subject_id"`
	BGMEpisodeID   int        `gorm:"index" json:"bgm_episode_id"`
	SeriesTitle    string     `gorm:"size:255" json:"series_title"`
	Season         int        `gorm:"default:1" json:"season"`
	Episode        int        `gorm:"not null" json:"episode"`
	Status         string     `gorm:"index;size:32;not null" json:"status"` // synced | skipped | failed
	Message        string     `gorm:"type:text" json:"message,omitempty"`
	WatchedAt      *time.Time `json:"watched_at,omitempty"`
	SyncedAt       time.Time  `gorm:"index" json:"synced_at"`
}

// RelayTask 远程中转下载任务持久化记录
type RelayTask struct {
	gorm.Model
	EpisodeID         uint       `gorm:"index" json:"episode_id"`
	SubscriptionID    uint       `gorm:"index" json:"subscription_id"`
	TorrentName       string     `gorm:"type:text" json:"torrent_name"`
	LocalHash         string     `gorm:"index;size:128" json:"local_hash"`
	RemoteHash        string     `gorm:"index;size:128" json:"remote_hash"`
	MagnetURL         string     `gorm:"type:text" json:"magnet_url,omitempty"`
	TorrentURL        string     `gorm:"type:text" json:"torrent_url,omitempty"`
	LocalSavePath     string     `gorm:"type:text" json:"local_save_path"`
	RemoteSavePath    string     `gorm:"type:text" json:"remote_save_path"`
	TransferMode      string     `gorm:"size:32" json:"transfer_mode"`
	State             string     `gorm:"index;size:32;not null" json:"state"`
	DryRun            bool       `gorm:"default:false" json:"dry_run"`
	LocalSpeedBps     int64      `json:"local_speed_bps"`
	RemoteSpeedBps    int64      `json:"remote_speed_bps"`
	TransferSpeedBps  int64      `json:"transfer_speed_bps"`
	RemoteProgress    float64    `json:"remote_progress"`
	TotalBytes        int64      `json:"total_bytes"`
	TransferredBytes  int64      `json:"transferred_bytes"`
	VerifiedFiles     int        `json:"verified_files"`
	RemoteCleaned     bool       `gorm:"default:false" json:"remote_cleaned"`
	LocalCleaned      bool       `gorm:"default:false" json:"local_cleaned"`
	LastError         string     `gorm:"type:text" json:"last_error"`
	RetryCount        int        `gorm:"default:0" json:"retry_count"`
	TimelineJSON      string     `gorm:"type:text;default:'[]'" json:"timeline_json"`
	DetectedAt        *time.Time `json:"detected_at,omitempty"`
	DispatchedAt      *time.Time `json:"dispatched_at,omitempty"`
	TransferStartedAt *time.Time `json:"transfer_started_at,omitempty"`
	VerifiedAt        *time.Time `json:"verified_at,omitempty"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
}
