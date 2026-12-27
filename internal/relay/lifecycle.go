package relay

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func (m *Manager) createAndDispatchCandidate(
	ctx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	cand SlowCandidate,
) (TaskView, error) {
	now := m.now()
	magnetURL, torrentURL := m.resolveTorrentSource(db, cand.Hash, cand.Name)

	row := database.RelayTask{
		EpisodeID:      cand.EpisodeID,
		SubscriptionID: cand.SubscriptionID,
		TorrentName:    cand.Name,
		LocalHash:      normalizeHash(cand.Hash),
		MagnetURL:      magnetURL,
		TorrentURL:     torrentURL,
		LocalSavePath:  cand.SavePath,
		RemoteSavePath: cfg.RemoteDir,
		TransferMode:   cfg.TransferMode,
		State:          StateDetectedSlow,
		DryRun:         false,
		LocalSpeedBps:  cand.SpeedDownBps,
		TotalBytes:     cand.Size,
		DetectedAt:     &now,
		TimelineJSON: encodeTimeline([]TimelineEntry{
			{
				At:      now,
				State:   StateDetectedSlow,
				Message: "检测到本地慢速下载任务，准备接力至远程下载器",
				Detail:  cand.Reason,
			},
		}),
	}
	if err := db.Create(&row).Error; err != nil {
		return TaskView{}, err
	}

	if err := m.dispatchTask(ctx, db, cfg, remoteQB, &row); err != nil {
		return ToTaskView(row), err
	}
	return ToTaskView(row), nil
}

func (m *Manager) dispatchTask(
	ctx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row *database.RelayTask,
) error {
	sourceURL := strings.TrimSpace(row.MagnetURL)
	if sourceURL == "" {
		sourceURL = strings.TrimSpace(row.TorrentURL)
	}
	if sourceURL == "" {
		magnet, torrent := m.resolveTorrentSource(db, row.LocalHash, row.TorrentName)
		if magnet != "" {
			sourceURL = magnet
		} else {
			sourceURL = torrent
		}
	}
	if sourceURL == "" {
		return m.failTask(ctx, db, row, "无法解析可用于远程投递的磁力链接或种子地址", false)
	}

	if m.localDL == nil {
		return m.failTask(ctx, db, row, ErrDownloaderUnavailable.Error(), false)
	}

	// 1. 先暂停本地慢速任务，避免双端竞争带宽与本地磁盘写入冲突
	if err := m.localDL.Pause(ctx, row.LocalHash); err != nil {
		return m.failTask(ctx, db, row, fmt.Sprintf("暂停本地慢速任务失败: %v", err), false)
	}

	// 2. 推送至远程 qBittorrent；失败时自动恢复本地任务回退
	if err := remoteQB.AddTorrent(ctx, sourceURL, cfg.RemoteDir, cfg.RemoteQBCategory, []string{"ani-go-relay"}); err != nil {
		return m.failTask(ctx, db, row, fmt.Sprintf("推送至远程 qBittorrent 失败: %v", err), true)
	}

	now := m.now()
	row.RemoteHash = normalizeHash(row.LocalHash)
	if cfg.RemoteDir != "" {
		row.RemoteSavePath = cfg.RemoteDir
	}
	row.TransferMode = cfg.TransferMode
	row.State = StateDispatchedRemote
	row.DispatchedAt = &now
	row.LastError = ""
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      now,
		State:   StateDispatchedRemote,
		Message: "已暂停本地慢种并成功推送至远程 qBittorrent",
	})
	return db.Save(row).Error
}

func (m *Manager) registerRunningTask(id uint, parent context.Context) (context.Context, func(), bool) {
	m.taskMu.Lock()
	defer m.taskMu.Unlock()
	if _, busy := m.runningTasks[id]; busy {
		return nil, nil, false
	}
	taskCtx, cancel := context.WithCancel(parent)
	m.runningTasks[id] = cancel
	release := func() {
		m.taskMu.Lock()
		delete(m.runningTasks, id)
		m.taskMu.Unlock()
		cancel()
	}
	return taskCtx, release, true
}

func (m *Manager) cancelRunningTask(id uint) {
	m.taskMu.Lock()
	cancel, ok := m.runningTasks[id]
	m.taskMu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
}

func (m *Manager) isTaskCancelled(db *gorm.DB, id uint) bool {
	var state string
	if err := db.Model(&database.RelayTask{}).Select("state").Where("id = ?", id).Scan(&state).Error; err != nil {
		log.Printf("⚠️ [RemoteRelay] 检查任务 #%d 取消状态失败: %v", id, err)
		return false
	}
	return state == StateCancelled
}

func (m *Manager) advanceOneTask(
	ctx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row database.RelayTask,
) error {
	taskCtx, release, acquired := m.registerRunningTask(row.ID, ctx)
	if !acquired {
		return nil
	}
	defer release()

	// 重新加载最新数据库行，防止并发 cancel/update 脏写
	if err := db.First(&row, row.ID).Error; err != nil {
		return err
	}
	if !IsActiveState(row.State) {
		return nil
	}

	if row.State == StateDetectedSlow {
		if err := m.stepDispatch(taskCtx, db, cfg, remoteQB, &row); err != nil {
			return err
		}
	}

	var remoteFiles []TransferFile
	if row.State == StateDispatchedRemote || row.State == StateRemoteDownloading {
		files, ready, err := m.stepWaitRemote(taskCtx, db, cfg, remoteQB, &row)
		if err != nil || !ready {
			return err
		}
		remoteFiles = files
	}

	if row.State == StateTransferring {
		files, ready, err := m.stepTransfer(taskCtx, db, cfg, remoteQB, &row, remoteFiles)
		if err != nil || !ready {
			return err
		}
		remoteFiles = files
	}

	if row.State == StateVerifying {
		return m.stepVerifyAndInstall(taskCtx, db, cfg, remoteQB, &row, remoteFiles)
	}

	return nil
}

// stepDispatch: detected_slow -> dispatched_remote
func (m *Manager) stepDispatch(
	taskCtx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row *database.RelayTask,
) error {
	return m.dispatchTask(taskCtx, db, cfg, remoteQB, row)
}

// stepWaitRemote: dispatched_remote / remote_downloading -> transferring
func (m *Manager) stepWaitRemote(
	taskCtx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row *database.RelayTask,
) ([]TransferFile, bool, error) {
	remoteTask, err := remoteQB.GetTorrent(taskCtx, row.RemoteHash)
	if err != nil {
		// 刚推送的种子可能短暂未索引完成，在 dispatched_remote 阶段宽容等待；若已被删除且超过 5 分钟再判失败
		if row.State == StateDispatchedRemote && row.DispatchedAt != nil && m.now().Sub(*row.DispatchedAt) < 5*time.Minute {
			return nil, false, nil
		}
		return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("查询远程任务状态失败: %v", err), true)
	}

	lowerStatus := strings.ToLower(strings.TrimSpace(remoteTask.Status))
	if lowerStatus == "error" || lowerStatus == "missingfiles" {
		return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("远程 qBittorrent 任务异常 (%s)", remoteTask.Status), true)
	}

	row.RemoteSpeedBps = remoteTask.SpeedDown
	row.RemoteProgress = float64(remoteTask.Progress)
	if remoteTask.Size > 0 {
		row.TotalBytes = remoteTask.Size
	}
	if strings.TrimSpace(remoteTask.SavePath) != "" {
		row.RemoteSavePath = remoteTask.SavePath
	}

	if row.State == StateDispatchedRemote {
		row.State = StateRemoteDownloading
		row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
			At:      m.now(),
			State:   StateRemoteDownloading,
			Message: "远程 qBittorrent 已接管下载",
			Detail:  fmt.Sprintf("progress=%.1f%% speed=%d B/s", remoteTask.Progress*100, remoteTask.SpeedDown),
		})
		if err := db.Save(row).Error; err != nil {
			return nil, false, err
		}
	}

	if !remoteTask.IsComplete() {
		return nil, false, db.Save(row).Error
	}

	// 远程已下载完成：先停种再拉取文件清单
	if err := remoteQB.StopTorrent(taskCtx, row.RemoteHash); err != nil {
		return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("远程任务完成后停种失败: %v", err), true)
	}
	files, err := remoteQB.ListFiles(taskCtx, row.RemoteHash)
	if err != nil {
		return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("获取远程文件清单失败: %v", err), true)
	}

	now := m.now()
	row.State = StateTransferring
	row.TransferMode = cfg.TransferMode
	row.TransferStartedAt = &now
	row.RemoteProgress = 1.0
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      now,
		State:   StateTransferring,
		Message: fmt.Sprintf("远程下载完成并已停种，开始通过 %s 回传 %d 个文件", cfg.TransferMode, len(files)),
	})
	if err := db.Save(row).Error; err != nil {
		return nil, false, err
	}
	return files, true, nil
}

// stepTransfer: transferring -> verifying
func (m *Manager) stepTransfer(
	taskCtx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row *database.RelayTask,
	remoteFiles []TransferFile,
) ([]TransferFile, bool, error) {
	if len(remoteFiles) == 0 {
		files, err := remoteQB.ListFiles(taskCtx, row.RemoteHash)
		if err != nil {
			return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("重新获取远程文件清单失败: %v", err), true)
		}
		remoteFiles = files
	}
	if strings.TrimSpace(row.LocalSavePath) == "" {
		return nil, false, m.failTask(taskCtx, db, row, "本地下载保存目录为空，无法落盘回传文件", true)
	}
	adapter, err := m.transferAdapterFactory(cfg)
	if err != nil {
		return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("初始化回传适配器失败: %v", err), true)
	}

	stageDir := m.stageDir(row.LocalSavePath, row.ID)
	if err := os.RemoveAll(stageDir); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("⚠️ [RemoteRelay] 清理旧暂存目录失败 (task #%d, %s): %v", row.ID, stageDir, err)
	}
	if err := os.MkdirAll(stageDir, 0755); err != nil {
		return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("创建本地暂存目录失败: %v", err), true)
	}

	taskID := row.ID
	totalBytes := row.TotalBytes
	txRes, err := adapter.Transfer(taskCtx, TransferRequest{
		TaskID:             taskID,
		TorrentName:        row.TorrentName,
		RemoteSavePath:     row.RemoteSavePath,
		LocalStageDir:      stageDir,
		Files:              remoteFiles,
		BandwidthLimitKBps: cfg.BandwidthLimitKBps,
		OnProgress: func() func(int64, int64) {
			var lastWrite time.Time
			var lastBytes int64
			return func(transferredBytes int64, speedBps int64) {
				now := time.Now()
				finished := totalBytes > 0 && transferredBytes >= totalBytes
				if !finished && !lastWrite.IsZero() && now.Sub(lastWrite) < 1500*time.Millisecond && transferredBytes-lastBytes < 8<<20 {
					return
				}
				lastWrite = now
				lastBytes = transferredBytes
				if updateErr := db.Model(&database.RelayTask{}).Where("id = ?", taskID).Updates(map[string]any{
					"transferred_bytes":  transferredBytes,
					"transfer_speed_bps": speedBps,
				}).Error; updateErr != nil {
					log.Printf("⚠️ [RemoteRelay] 更新任务 #%d 传输进度失败: %v", taskID, updateErr)
				}
			}
		}(),
	})
	if err != nil {
		m.cleanupStageDir(row.LocalSavePath, row.ID)
		if m.isTaskCancelled(db, row.ID) {
			return nil, false, nil
		}
		// 回传失败绝不删除远程副本
		return nil, false, m.failTask(taskCtx, db, row, fmt.Sprintf("回传远程文件失败（已保留远程副本）: %v", err), true)
	}

	if m.isTaskCancelled(db, row.ID) {
		m.cleanupStageDir(row.LocalSavePath, row.ID)
		return nil, false, nil
	}

	row.TransferredBytes = txRes.TransferredBytes
	row.TransferSpeedBps = txRes.AverageSpeedBps
	if txRes.TotalBytes > 0 {
		row.TotalBytes = txRes.TotalBytes
	}
	row.State = StateVerifying
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      m.now(),
		State:   StateVerifying,
		Message: fmt.Sprintf("回传完成 (%d 字节)，开始文件大小与完整性校验", txRes.TransferredBytes),
	})
	if err := db.Save(row).Error; err != nil {
		return nil, false, err
	}
	return remoteFiles, true, nil
}

// stepVerifyAndInstall: verifying -> completed
func (m *Manager) stepVerifyAndInstall(
	taskCtx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row *database.RelayTask,
	remoteFiles []TransferFile,
) error {
	if len(remoteFiles) == 0 {
		files, err := remoteQB.ListFiles(taskCtx, row.RemoteHash)
		if err != nil {
			m.cleanupStageDir(row.LocalSavePath, row.ID)
			return m.failTask(taskCtx, db, row, fmt.Sprintf("校验阶段获取远程文件清单失败（已保留远程副本）: %v", err), true)
		}
		remoteFiles = files
	}

	stageDir := m.stageDir(row.LocalSavePath, row.ID)
	verifiedFiles, verifyErr := verifyStagedFiles(stageDir, remoteFiles)
	if verifyErr != nil {
		// 核心红线保护：大小/完整性校验失败绝不删除远程副本！
		m.cleanupStageDir(row.LocalSavePath, row.ID)
		return m.failTask(taskCtx, db, row, fmt.Sprintf("文件完整性校验失败（已保护并保留远程副本）: %v", verifyErr), true)
	}

	if m.isTaskCancelled(db, row.ID) {
		m.cleanupStageDir(row.LocalSavePath, row.ID)
		return nil
	}

	verifiedAt := m.now()
	row.VerifiedAt = &verifiedAt
	row.VerifiedFiles = len(verifiedFiles)

	// 1) 校验通过后，先移除本地僵死任务（deleteFiles=false 避免误删本地目标目录中既有文件），释放句柄
	if m.localDL != nil && row.LocalHash != "" && !row.LocalCleaned {
		if err := m.localDL.Delete(taskCtx, row.LocalHash, false); err != nil {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateVerifying,
				Message: "清理本地僵死任务返回提示（继续落盘入库）",
				Detail:  err.Error(),
			})
		} else {
			row.LocalCleaned = true
		}
	}

	// 2) 将已校验文件从暂存目录原子落盘至本地下载目录
	installed, installErr := installVerifiedFiles(row.LocalSavePath, verifiedFiles)
	m.cleanupStageDir(row.LocalSavePath, row.ID)
	if installErr != nil {
		return m.failTask(taskCtx, db, row, fmt.Sprintf("已校验文件落盘失败（已保留远程副本）: %v", installErr), false)
	}

	// 3) 绑定校验后的文件元数据并交由 Ani-Go 整理入库
	m.handoffToOrganizer(taskCtx, db, *row, installed)

	// 4) 按热配置决定是否清理远程副本（仅在校验通过并落盘后执行）
	if cfg.CleanupRemoteAfterVerify && row.RemoteHash != "" {
		if err := remoteQB.DeleteTorrent(taskCtx, row.RemoteHash, true); err != nil {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateVerifying,
				Message: "本地已校验落盘，但清理远程副本失败（请手动检查远程节点）",
				Detail:  err.Error(),
			})
		} else {
			row.RemoteCleaned = true
		}
	}

	completedAt := m.now()
	row.State = StateCompleted
	row.CompletedAt = &completedAt
	row.LastError = ""
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      completedAt,
		State:   StateCompleted,
		Message: fmt.Sprintf("中转校验与入库交接完成（文件=%d，远程已清理=%t，本地僵死任务已清理=%t）", row.VerifiedFiles, row.RemoteCleaned, row.LocalCleaned),
	})
	return db.Save(row).Error
}

func (m *Manager) failTask(ctx context.Context, db *gorm.DB, row *database.RelayTask, reason string, resumeLocal bool) error {
	now := m.now()
	row.State = StateFailed
	row.LastError = reason
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      now,
		State:   StateFailed,
		Message: "中转流程失败",
		Detail:  reason,
	})
	if resumeLocal && m.localDL != nil && row.LocalHash != "" && !row.LocalCleaned {
		if err := m.localDL.Resume(ctx, row.LocalHash); err != nil {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateFailed,
				Message: "失败回退恢复本地任务警告",
				Detail:  err.Error(),
			})
		} else {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateFailed,
				Message: "已回退恢复本地下载任务",
			})
		}
	}
	if err := db.Save(row).Error; err != nil {
		log.Printf("⚠️ [RemoteRelay] 保存任务 #%d 失败状态到数据库出错: %v", row.ID, err)
	}
	return errors.New(reason)
}
