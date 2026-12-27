package relay

import (
	"context"
	"fmt"
)

// TransferFile 待回传的单个远程文件描述。
type TransferFile struct {
	RelPath string `json:"rel_path"`
	Size    int64  `json:"size"`
}

// TransferRequest 回传任务入参。
type TransferRequest struct {
	TaskID             uint
	TorrentName        string
	RemoteSavePath     string
	LocalStageDir      string
	Files              []TransferFile
	BandwidthLimitKBps int
	OnProgress         func(transferredBytes int64, speedBps int64)
}

// LocalTransferFile 单个已落盘至暂存目录的文件信息。
type LocalTransferFile struct {
	RelPath      string
	StagePath    string
	ExpectedSize int64
	ActualSize   int64
}

// TransferResult 回传结果汇总。
type TransferResult struct {
	Files            []LocalTransferFile
	TotalBytes       int64
	TransferredBytes int64
	AverageSpeedBps  int64
}

// TransferAdapter 可插拔回传适配器接口（支持热切换 http_pull / webdav / sftp_rsync）。
type TransferAdapter interface {
	Mode() string
	TestConnection(ctx context.Context) error
	Transfer(ctx context.Context, req TransferRequest) (*TransferResult, error)
}

// NewTransferAdapter 根据当前热配置构造对应的回传适配器。
func NewTransferAdapter(cfg Config) (TransferAdapter, error) {
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	switch cfg.TransferMode {
	case TransferModeHTTPPull:
		return NewHTTPPullAdapter(cfg)
	case TransferModeWebDAV:
		return NewWebDAVAdapter(cfg)
	case TransferModeSFTPRsync:
		return NewSFTPRsyncAdapter(cfg)
	default:
		return nil, fmt.Errorf("%w: 不支持的传输模式 %q", ErrInvalidConfig, cfg.TransferMode)
	}
}
