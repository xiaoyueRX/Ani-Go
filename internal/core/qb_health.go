package core

import (
	"context"
	"time"
)

// QBTransferSnapshot 表示 qBittorrent 实时传输与连通性快照（不含任何凭据或 Cookie）
type QBTransferSnapshot struct {
	ConnectionStatus string `json:"connection_status"` // connected | firewalled | disconnected | unknown
	DHTNodes         int    `json:"dht_nodes"`
	DownloadSpeed    int64  `json:"download_speed"`
	UploadSpeed      int64  `json:"upload_speed"`
	FreeSpaceBytes   *int64 `json:"free_space_bytes,omitempty"`
}

// QBHealthInspector 为支持健康诊断查询的下载器可选接口（由 qBittorrent 实现）
type QBHealthInspector interface {
	GetAppVersion(ctx context.Context) (string, error)
	GetTransferSnapshot(ctx context.Context) (QBTransferSnapshot, error)
	Category() string
}

// TorrentStats 汇总下载器内所有种子的分类统计
type TorrentStats struct {
	Total         int            `json:"total"`
	Active        int            `json:"active"`
	Downloading   int            `json:"downloading"`
	Seeding       int            `json:"seeding"`
	Paused        int            `json:"paused"`
	Stalled       int            `json:"stalled"`
	StalledUpload int            `json:"stalled_upload"`
	Error         int            `json:"error"`
	MissingFiles  int            `json:"missing_files"`
	Checking      int            `json:"checking"`
	ByState       map[string]int `json:"by_state"`
}

// DiskHealthStatus 磁盘空间预警信息
type DiskHealthStatus struct {
	Path        string  `json:"path,omitempty"`
	Source      string  `json:"source"` // qbittorrent | local_fs | none
	FreeBytes   uint64  `json:"free_bytes"`
	FreeGB      float64 `json:"free_gb"`
	TotalBytes  uint64  `json:"total_bytes,omitempty"`
	UsedPercent float64 `json:"used_percent,omitempty"`
	ThresholdGB float64 `json:"threshold_gb"`
	Warning     bool    `json:"warning"`
	Level       string  `json:"level"` // ok | warning | critical | unknown
	Message     string  `json:"message,omitempty"`
}

// QBHealthReport qBittorrent 健康诊断面板响应结构
type QBHealthReport struct {
	Downloader           string           `json:"downloader"`
	Connected            bool             `json:"connected"`
	ConnectionStatus     string           `json:"connection_status"`
	ListDegraded         bool             `json:"list_degraded,omitempty"`
	CooldownRemainingSec int              `json:"cooldown_remaining_sec,omitempty"`
	Version              string           `json:"version,omitempty"`
	CheckedAt            time.Time        `json:"checked_at"`
	DownloadSpeed        int64            `json:"download_speed"`
	UploadSpeed          int64            `json:"upload_speed"`
	DHTNodes             int              `json:"dht_nodes"`
	Stats                TorrentStats     `json:"stats"`
	Disk                 DiskHealthStatus `json:"disk"`
	Warnings             []string         `json:"warnings"`
	Error                string           `json:"error,omitempty"`
}

// OrphanTorrent 表示检测到的单个孤儿种子
type OrphanTorrent struct {
	Hash               string     `json:"hash"`
	Name               string     `json:"name"`
	Status             string     `json:"status"`
	Category           string     `json:"category,omitempty"`
	Tags               []string   `json:"tags,omitempty"`
	SavePath           string     `json:"save_path,omitempty"`
	ContentPath        string     `json:"content_path,omitempty"`
	Size               int64      `json:"size"`
	Progress           float32    `json:"progress"`
	SpeedDown          int64      `json:"speed_down"`
	SpeedUp            int64      `json:"speed_up"`
	AddedAt            *time.Time `json:"added_at,omitempty"`
	Managed            bool       `json:"managed"`
	InEpisodes         bool       `json:"in_episodes"`
	InDownloadRecords  bool       `json:"in_download_records"`
	SharedEpisodeCount int        `json:"shared_episode_count"`
	LocalFileMissing   bool       `json:"local_file_missing"`
	Reasons            []string   `json:"reasons"`
	Protected          bool       `json:"protected"`
	ProtectedReasons   []string   `json:"protected_reasons,omitempty"`
}

// OrphanScanOptions 孤儿种子扫描参数
type OrphanScanOptions struct {
	Category        string
	CheckLocalFiles bool
	GraceMinutes    int
	ProtectProgress float64
}

// OrphanScanReport 孤儿种子扫描结果
type OrphanScanReport struct {
	Downloader       string          `json:"downloader"`
	ConnectionStatus string          `json:"connection_status"`
	ScannedAt        time.Time       `json:"scanned_at"`
	DryRun           bool            `json:"dry_run"`
	TotalTorrents    int             `json:"total_torrents"`
	OrphanCount      int             `json:"orphan_count"`
	ProtectedCount   int             `json:"protected_count"`
	RemovableCount   int             `json:"removable_count"`
	TotalBytes       int64           `json:"total_bytes"`
	Orphans          []OrphanTorrent `json:"orphans"`
}

// OrphanCleanupRequest 孤儿种子清理请求（默认 dry_run=true）
type OrphanCleanupRequest struct {
	DryRun             *bool    `json:"dry_run,omitempty"`
	Hashes             []string `json:"hashes,omitempty"`
	DeleteFiles        bool     `json:"delete_files,omitempty"`
	ConfirmDeleteFiles bool     `json:"confirm_delete_files,omitempty"`
	ConfirmUnmanaged   bool     `json:"confirm_unmanaged,omitempty"`
	AllowSeeding       bool     `json:"allow_seeding,omitempty"`
	CheckLocalFiles    bool     `json:"check_local_files,omitempty"`
	GraceMinutes       *int     `json:"grace_minutes,omitempty"`
	ProtectProgress    *float64 `json:"protect_progress,omitempty"`
}

// OrphanActionItem 单个种子的清理预览或执行结果
type OrphanActionItem struct {
	Hash    string   `json:"hash"`
	Name    string   `json:"name,omitempty"`
	Status  string   `json:"status,omitempty"`
	Reasons []string `json:"reasons,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// OrphanCleanupResult 孤儿种子清理响应
type OrphanCleanupResult struct {
	DryRun           bool               `json:"dry_run"`
	DeleteFiles      bool               `json:"delete_files"`
	ConnectionStatus string             `json:"connection_status"`
	ScannedAt        time.Time          `json:"scanned_at"`
	TotalTorrents    int                `json:"total_torrents"`
	OrphanCount      int                `json:"orphan_count"`
	Deleted          []OrphanActionItem `json:"deleted"`
	Skipped          []OrphanActionItem `json:"skipped"`
	Failed           []OrphanActionItem `json:"failed"`
	Candidates       []OrphanTorrent    `json:"candidates,omitempty"`
	Message          string             `json:"message"`
}
