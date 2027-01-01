package wash

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

// UpgradeRequest 描述一次完整的防误删洗版替换事务上下文。
type UpgradeRequest struct {
	DB              *gorm.DB
	Downloader      core.Downloader
	Subscription    database.Subscription
	OldEpisode      database.Episode
	NewEpisode      database.Episode
	NewSourcePath   string
	TargetFinalPath string
	ExpectedSize    int64
	Policy          Config
	Decision        Decision
	Now             func() time.Time
	// PreCommitHook 仅用于测试在原子发布之后、数据库提交之前注入异常以验证回滚。
	PreCommitHook func(stagedPath, targetPath string) error
}

// RecordDryRun 持久化一条预演审计记录（同一订阅/旧集/新标题/新哈希自动去重）。
func RecordDryRun(ctx context.Context, db *gorm.DB, sub database.Subscription, oldEp database.Episode, newTitle, newGroup, newHash string, decision Decision, policy Config) (*database.WashAuditLog, error) {
	if db == nil {
		return nil, ErrDatabaseUnavailable
	}
	policy = NormalizeConfig(policy)

	var existing database.WashAuditLog
	q := db.WithContext(ctx).Where(
		"subscription_id = ? AND old_episode_id = ? AND status = ? AND new_title = ?",
		sub.ID, oldEp.ID, StatusDryRun, newTitle,
	)
	if strings.TrimSpace(newHash) != "" {
		q = q.Where("new_torrent_hash = ?", strings.TrimSpace(newHash))
	}
	if res := q.Order("id DESC").Limit(1).Find(&existing); res.Error == nil && res.RowsAffected > 0 {
		return &existing, nil
	}

	audit := buildBaseAudit(sub, oldEp, database.Episode{
		Title:       newTitle,
		GroupName:   newGroup,
		TorrentHash: strings.TrimSpace(newHash),
	}, "", policy, decision)
	audit.Status = StatusDryRun
	if audit.Reason == "" {
		audit.Reason = "Dry-Run 预演命中，未下载且未删除任何文件"
	}
	if err := db.WithContext(ctx).Create(&audit).Error; err != nil {
		return nil, err
	}
	return &audit, nil
}

// ExecuteUpgrade 执行防误删洗版替换闭环：
// 1. Dry-Run 拦截（零副作用）
// 2. 新版文件存在、体积与基础可读性校验
// 3. 目标目录暂存（优先硬链接，回退复制 + fsync）与同路径旧版回滚备份
// 4. 原子 Rename 入库 + 二次落盘校验 + 数据库事务提交（任何异常自动回滚且不动旧文件）
// 5. 按热切换清理策略执行立即清理（immediate）或进入延迟待清理队列（delayed）
func ExecuteUpgrade(ctx context.Context, req UpgradeRequest) (*database.WashAuditLog, error) {
	if req.DB == nil {
		return nil, ErrDatabaseUnavailable
	}
	policy := NormalizeConfig(req.Policy)
	nowFn := req.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	newTitle := req.NewEpisode.OriginalName
	if newTitle == "" {
		newTitle = req.NewEpisode.Title
	}
	if newTitle == "" {
		newTitle = req.Decision.New.Title
	}

	// 1. Dry-Run 模式下绝不触碰磁盘文件、数据库剧集或下载器种子。
	if policy.DryRun {
		return RecordDryRun(ctx, req.DB, req.Subscription, req.OldEpisode, newTitle, req.NewEpisode.GroupName, req.NewEpisode.TorrentHash, req.Decision, policy)
	}

	targetPath := strings.TrimSpace(req.TargetFinalPath)
	if targetPath == "" {
		targetPath = strings.TrimSpace(req.OldEpisode.FinalPath)
	}
	if targetPath == "" {
		return recordFailureAudit(ctx, req.DB, req, policy, errors.New("目标入库路径为空"))
	}

	// 2. 新版本必须通过文件存在 + 体积 + 基础可读性校验。
	srcInfo, err := VerifyMediaFile(req.NewSourcePath, VerifyOptions{
		ExpectedSize:     req.ExpectedSize,
		MinFileSizeBytes: policy.MinFileSizeBytes,
	})
	if err != nil {
		markWashCandidateFailed(ctx, req.DB, req.NewEpisode.ID, err.Error())
		return recordFailureAudit(ctx, req.DB, req, policy, err)
	}

	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("创建目标目录失败: %w", err))
	}

	// 3. 在目标同目录暂存新文件，保证后续 Rename 同卷原子替换。
	stageExt := filepath.Ext(targetPath)
	if stageExt == "" {
		stageExt = filepath.Ext(req.NewSourcePath)
	}
	stageFile, err := os.CreateTemp(targetDir, ".anigo-wash-stage-*"+stageExt)
	if err != nil {
		return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("创建暂存文件失败: %w", err))
	}
	stagePath := stageFile.Name()
	if err := stageFile.Close(); err != nil {
		log.Printf("⚠️ [洗版] 关闭暂存占位文件失败 (%s): %v", stagePath, err)
	}
	if err := os.Remove(stagePath); err != nil && !os.IsNotExist(err) {
		log.Printf("⚠️ [洗版] 移除暂存占位文件失败 (%s): %v", stagePath, err)
	}

	cleanupStage := true
	defer func() {
		if cleanupStage {
			if err := os.Remove(stagePath); err != nil && !os.IsNotExist(err) {
				log.Printf("⚠️ [洗版] 清理暂存文件失败 (%s): %v", stagePath, err)
			}
		}
	}()

	if err := stageMediaFile(ctx, req.NewSourcePath, stagePath); err != nil {
		return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("暂存新版文件失败: %w", err))
	}

	// 再次校验暂存副本，避免跨卷复制中途损坏。
	if _, err := VerifyMediaFile(stagePath, VerifyOptions{
		ExpectedSize:     srcInfo.Size(),
		MinFileSizeBytes: policy.MinFileSizeBytes,
	}); err != nil {
		return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("暂存副本校验失败: %w", err))
	}

	// 若新旧路径指向同一媒体库路径，先为旧版创建同目录隔离备份：
	// - 发生提交失败时可无损回滚恢复旧文件；
	// - delayed 模式下作为缓冲期保留副本，不干扰媒体服务器刮削；
	// - immediate 模式下在提交成功后立即清理。
	oldPath := strings.TrimSpace(req.OldEpisode.FinalPath)
	sameTarget := oldPath != "" && pathsReferSameLocation(oldPath, targetPath)
	backupPath := ""
	targetBackupPath := ""
	if sameTarget && fileExists(oldPath) {
		backupPath = filepath.Join(targetDir, fmt.Sprintf(".anigo-wash-bak-%d-%s", now.UnixNano(), filepath.Base(oldPath)))
		if err := stageMediaFile(ctx, oldPath, backupPath); err != nil {
			return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("备份旧版文件失败，已中止替换: %w", err))
		}
	} else if !sameTarget && fileExists(targetPath) {
		// 目标路径已存在其他文件时，同样先创建临时备份，确保回滚无损恢复原文件而非误删
		targetBackupPath = filepath.Join(targetDir, fmt.Sprintf(".anigo-wash-target-bak-%d-%s", now.UnixNano(), filepath.Base(targetPath)))
		if err := stageMediaFile(ctx, targetPath, targetBackupPath); err != nil {
			return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("备份既有目标文件失败，已中止替换: %w", err))
		}
	}
	defer func() {
		if targetBackupPath != "" && fileExists(targetBackupPath) {
			if err := os.Remove(targetBackupPath); err != nil && !os.IsNotExist(err) {
				log.Printf("⚠️ [洗版] 清理目标备份文件失败 (%s): %v", targetBackupPath, err)
			}
		}
	}()

	rollbackFilesystem := func() {
		if sameTarget && backupPath != "" {
			if err := os.Rename(backupPath, oldPath); err != nil {
				log.Printf("⚠️ [洗版回滚] 原子重命名恢复旧文件失败 (%s -> %s): %v，尝试复制回退", backupPath, oldPath, err)
				// 极端情况回退复制恢复
				if copyErr := copyFileWithSync(context.Background(), backupPath, oldPath); copyErr != nil {
					log.Printf("❌ [洗版回滚] 复制恢复旧文件失败 (%s -> %s): %v", backupPath, oldPath, copyErr)
				}
			}
			if err := syncDir(targetDir); err != nil {
				log.Printf("⚠️ [洗版回滚] 同步目录元数据失败 (%s): %v", targetDir, err)
			}
		} else if !sameTarget && targetBackupPath != "" {
			if err := os.Rename(targetBackupPath, targetPath); err != nil {
				log.Printf("⚠️ [洗版回滚] 原子重命名恢复既有目标文件失败 (%s -> %s): %v，尝试复制回退", targetBackupPath, targetPath, err)
				if copyErr := copyFileWithSync(context.Background(), targetBackupPath, targetPath); copyErr != nil {
					log.Printf("❌ [洗版回滚] 复制恢复既有目标文件失败 (%s -> %s): %v", targetBackupPath, targetPath, copyErr)
				}
			}
			targetBackupPath = ""
			if err := syncDir(targetDir); err != nil {
				log.Printf("⚠️ [洗版回滚] 同步目录元数据失败 (%s): %v", targetDir, err)
			}
		} else if !sameTarget {
			if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
				log.Printf("⚠️ [洗版回滚] 移除已发布新文件失败 (%s): %v", targetPath, err)
			}
			if err := syncDir(targetDir); err != nil {
				log.Printf("⚠️ [洗版回滚] 同步目录元数据失败 (%s): %v", targetDir, err)
			}
		}
	}

	// 4. 原子发布新文件到媒体库目标路径。
	if err := os.Rename(stagePath, targetPath); err != nil {
		if backupPath != "" {
			if rmErr := os.Remove(backupPath); rmErr != nil && !os.IsNotExist(rmErr) {
				log.Printf("⚠️ [洗版] 发布失败后清理旧版备份失败 (%s): %v", backupPath, rmErr)
			}
		}
		return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("原子替换媒体库文件失败: %w", err))
	}
	cleanupStage = false
	if err := syncDir(targetDir); err != nil {
		log.Printf("⚠️ [洗版] 原子发布后同步目录元数据失败 (%s): %v", targetDir, err)
	}

	// 落盘后再次确认新文件存在且可读。
	publishedInfo, err := VerifyMediaFile(targetPath, VerifyOptions{
		ExpectedSize:     srcInfo.Size(),
		MinFileSizeBytes: policy.MinFileSizeBytes,
	})
	if err != nil {
		rollbackFilesystem()
		return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("替换后新文件核验失败，已回滚旧文件: %w", err))
	}

	if req.PreCommitHook != nil {
		if err := req.PreCommitHook(stagePath, targetPath); err != nil {
			rollbackFilesystem()
			return recordFailureAudit(ctx, req.DB, req, policy, err)
		}
	}

	// 5. 原子事务提交数据库状态与洗版审计记录。
	audit := buildBaseAudit(req.Subscription, req.OldEpisode, req.NewEpisode, targetPath, policy, req.Decision)
	if policy.CleanupPolicy == CleanupPolicyDelayed {
		after := now.Add(time.Duration(policy.CleanupDelayHours) * time.Hour)
		audit.Status = StatusPendingCleanup
		audit.CleanupAfter = &after
		audit.BackupFilePath = backupPath
	} else {
		audit.Status = StatusUpgraded
		audit.BackupFilePath = backupPath
	}

	err = req.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if req.OldEpisode.ID > 0 {
			if err := tx.Delete(&database.Episode{}, req.OldEpisode.ID).Error; err != nil {
				return err
			}
		}

		canonicalKey := fmt.Sprintf("%d/%d/%g", req.Subscription.ID, req.NewEpisode.Season, req.NewEpisode.Number)
		if req.NewEpisode.ID > 0 {
			updates := map[string]any{
				"status":                 "organized",
				"final_path":             targetPath,
				"organized_at":           now,
				"file_size":              publishedInfo.Size(),
				"wash_target_episode_id": 0,
			}
			if req.NewEpisode.Number > 0 {
				updates["reservation_key"] = canonicalKey
			}
			if err := tx.Model(&database.Episode{}).Where("id = ?", req.NewEpisode.ID).Updates(updates).Error; err != nil {
				return err
			}
		} else {
			ep := req.NewEpisode
			ep.SubscriptionID = req.Subscription.ID
			ep.Status = "organized"
			ep.FinalPath = targetPath
			ep.OrganizedAt = &now
			ep.FileSize = publishedInfo.Size()
			ep.WashTargetEpisodeID = 0
			if ep.Number > 0 {
				ep.ReservationKey = &canonicalKey
			}
			if err := tx.Create(&ep).Error; err != nil {
				return err
			}
			audit.NewEpisodeID = ep.ID
		}

		return tx.Create(&audit).Error
	})
	if err != nil {
		rollbackFilesystem()
		return recordFailureAudit(ctx, req.DB, req, policy, fmt.Errorf("提交洗版数据库事务失败，已回滚旧文件: %w", err))
	}

	// 6. 按热切换策略处理旧版清理。
	if policy.CleanupPolicy == CleanupPolicyImmediate {
		cleaned, cleanErr := executeAuditCleanup(ctx, req.DB, req.Downloader, &audit, now)
		if cleanErr != nil {
			// 新版已经入库成功；旧版清理若因外部下载器暂时不可用失败，保留为 pending_cleanup 供重试而非回滚新版。
			retryAt := now.Add(10 * time.Minute)
			if updErr := req.DB.WithContext(ctx).Model(&database.WashAuditLog{}).Where("id = ?", audit.ID).Updates(map[string]any{
				"status":        StatusPendingCleanup,
				"cleanup_after": retryAt,
				"error_msg":     cleanErr.Error(),
			}).Error; updErr != nil {
				log.Printf("⚠️ [洗版] 更新待清理重试状态失败 (audit_id=%d): %v", audit.ID, updErr)
			}
			audit.Status = StatusPendingCleanup
			audit.CleanupAfter = &retryAt
			audit.ErrorMsg = cleanErr.Error()
			return &audit, nil
		}
		return cleaned, nil
	}

	return &audit, nil
}

// CleanupAuditEntry 手动或定时立即清理处于 pending_cleanup 状态的洗版旧文件与旧种子。
func CleanupAuditEntry(ctx context.Context, db *gorm.DB, dl core.Downloader, auditID uint, now time.Time) (*database.WashAuditLog, error) {
	if db == nil {
		return nil, ErrDatabaseUnavailable
	}
	if now.IsZero() {
		now = time.Now()
	}
	var audit database.WashAuditLog
	if err := db.WithContext(ctx).First(&audit, auditID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAuditNotFound
		}
		return nil, err
	}
	if audit.Status != StatusPendingCleanup || audit.CleanupCancelled {
		return nil, ErrAuditNotPending
	}
	return executeAuditCleanup(ctx, db, dl, &audit, now)
}

// CancelAuditCleanup 取消待清理队列中的旧版清理任务，永久保留旧文件与旧种子，状态转为 upgraded。
func CancelAuditCleanup(ctx context.Context, db *gorm.DB, auditID uint, reason string) (*database.WashAuditLog, error) {
	if db == nil {
		return nil, ErrDatabaseUnavailable
	}
	var audit database.WashAuditLog
	if err := db.WithContext(ctx).First(&audit, auditID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAuditNotFound
		}
		return nil, err
	}
	if audit.Status != StatusPendingCleanup {
		return nil, ErrAuditNotPending
	}
	cancelReason := strings.TrimSpace(reason)
	if cancelReason == "" {
		cancelReason = "已手动取消旧版清理，保留旧文件与旧种子"
	}
	updates := map[string]any{
		"status":            StatusUpgraded,
		"cleanup_cancelled": true,
		"cleanup_after":     nil,
		"reason":            cancelReason,
		"error_msg":         "",
	}
	res := db.WithContext(ctx).Model(&database.WashAuditLog{}).
		Where("id = ? AND status = ?", audit.ID, StatusPendingCleanup).
		Updates(updates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrAuditNotPending
	}
	var refreshed database.WashAuditLog
	if err := db.WithContext(ctx).First(&refreshed, audit.ID).Error; err != nil {
		return nil, err
	}
	return &refreshed, nil
}

// ProcessDueCleanups 扫描并安全清理已到期的延迟洗版待清理队列。
func ProcessDueCleanups(ctx context.Context, db *gorm.DB, dl core.Downloader, now time.Time) (int, error) {
	if db == nil {
		return 0, ErrDatabaseUnavailable
	}
	if now.IsZero() {
		now = time.Now()
	}
	var due []database.WashAuditLog
	if err := db.WithContext(ctx).
		Where("status = ? AND cleanup_cancelled = ? AND cleanup_after IS NOT NULL AND cleanup_after <= ?", StatusPendingCleanup, false, now).
		Order("cleanup_after ASC, id ASC").
		Find(&due).Error; err != nil {
		return 0, err
	}
	cleanedCount := 0
	var firstErr error
	for i := range due {
		if ctx.Err() != nil {
			return cleanedCount, ctx.Err()
		}
		if _, err := executeAuditCleanup(ctx, db, dl, &due[i], now); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			retryCount := parseCleanupRetryCount(due[i].ErrorMsg) + 1
			updates := map[string]any{
				"error_msg": fmt.Sprintf("[retry %d/5] %s", retryCount, err.Error()),
			}
			if retryCount >= 5 {
				updates["cleanup_cancelled"] = true
			} else {
				backoff := []time.Duration{30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}[retryCount-1]
				nextTry := now.Add(backoff)
				updates["cleanup_after"] = &nextTry
			}
			if updErr := db.WithContext(ctx).Model(&database.WashAuditLog{}).
				Where("id = ?", due[i].ID).
				Updates(updates).Error; updErr != nil {
				log.Printf("⚠️ [洗版清理] 更新重试记录失败 (audit_id=%d): %v", due[i].ID, updErr)
			}
			continue
		}
		cleanedCount++
	}
	return cleanedCount, firstErr
}

func executeAuditCleanup(ctx context.Context, db *gorm.DB, dl core.Downloader, audit *database.WashAuditLog, now time.Time) (*database.WashAuditLog, error) {
	notes := make([]string, 0, 2)

	// 1. 清理旧版视频文件（优先清理同路径备份副本；若新旧路径不同则安全清理 OldFilePath）。
	fileToDelete := strings.TrimSpace(audit.BackupFilePath)
	if fileToDelete == "" && strings.TrimSpace(audit.OldFilePath) != "" && !pathsReferSameLocation(audit.OldFilePath, audit.NewFilePath) {
		// 仅在没有任何活跃剧集仍引用旧路径时才允许删除。
		var refCount int64
		if err := db.WithContext(ctx).Model(&database.Episode{}).Where("final_path = ?", audit.OldFilePath).Count(&refCount).Error; err != nil {
			return nil, fmt.Errorf("检查旧文件路径引用失败: %w", err)
		}
		if refCount == 0 {
			fileToDelete = strings.TrimSpace(audit.OldFilePath)
		} else {
			notes = append(notes, "旧文件路径仍被其他剧集引用，已跳过删除")
		}
	}

	if fileToDelete != "" {
		// 终极防误删保护：绝不删除与新版文件指向同一 inode 的文件。
		if samePhysicalFile(fileToDelete, audit.NewFilePath) {
			notes = append(notes, "检测到旧路径与新版指向同一文件，已跳过删除")
		} else if err := os.Remove(fileToDelete); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("清理旧版文件失败: %w", err)
		} else if err == nil {
			if syncErr := syncDir(filepath.Dir(fileToDelete)); syncErr != nil {
				log.Printf("⚠️ [洗版清理] 删除旧文件后同步目录失败 (%s): %v", filepath.Dir(fileToDelete), syncErr)
			}
		}
	}

	// 2. 清理旧种子（避免误删共享合集种子或新版自身种子）。
	oldHash := strings.TrimSpace(audit.OldTorrentHash)
	newHash := strings.TrimSpace(audit.NewTorrentHash)
	if oldHash != "" && !strings.EqualFold(oldHash, newHash) {
		var sharedCount int64
		if err := db.WithContext(ctx).Model(&database.Episode{}).
			Where("torrent_hash = ? COLLATE NOCASE", oldHash).
			Count(&sharedCount).Error; err != nil {
			return nil, fmt.Errorf("检查旧种子归属失败: %w", err)
		}
		if sharedCount > 0 {
			notes = append(notes, "旧种子仍被其他活跃剧集共享，已保留该种子")
		} else if dl == nil {
			skipMsg := "下载器未就绪，已跳过旧种子清理"
			notes = append(notes, skipMsg)
			reason := strings.TrimSpace(audit.Reason)
			noteText := strings.Join(notes, "；")
			if reason != "" {
				reason = reason + "（" + noteText + "）"
			} else {
				reason = noteText
			}
			_ = db.WithContext(ctx).Model(&database.WashAuditLog{}).Where("id = ?", audit.ID).Updates(map[string]any{
				"reason":    reason,
				"error_msg": skipMsg,
			}).Error
			audit.Reason = reason
			audit.ErrorMsg = skipMsg
			return nil, errors.New(skipMsg)
		} else {
			if err := dl.Delete(ctx, oldHash, true); err != nil {
				return nil, fmt.Errorf("清理旧种子 %s 失败: %w", oldHash, err)
			}
		}
	}

	reason := strings.TrimSpace(audit.Reason)
	if len(notes) > 0 {
		noteText := strings.Join(notes, "；")
		if reason != "" {
			reason = reason + "（" + noteText + "）"
		} else {
			reason = noteText
		}
	}

	updates := map[string]any{
		"status":           StatusCleaned,
		"cleaned_at":       now,
		"cleanup_after":    nil,
		"backup_file_path": "",
		"reason":           reason,
		"error_msg":        "",
	}
	if err := db.WithContext(ctx).Model(&database.WashAuditLog{}).Where("id = ?", audit.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	audit.Status = StatusCleaned
	audit.CleanedAt = &now
	audit.CleanupAfter = nil
	audit.BackupFilePath = ""
	audit.Reason = reason
	audit.ErrorMsg = ""
	return audit, nil
}

func buildBaseAudit(sub database.Subscription, oldEp, newEp database.Episode, newFinalPath string, policy Config, decision Decision) database.WashAuditLog {
	oldTitle := oldEp.OriginalName
	if oldTitle == "" {
		oldTitle = oldEp.Title
	}
	if oldTitle == "" {
		oldTitle = decision.Old.Title
	}
	newTitle := newEp.OriginalName
	if newTitle == "" {
		newTitle = newEp.Title
	}
	if newTitle == "" {
		newTitle = decision.New.Title
	}
	oldBreakdown, _ := json.Marshal(decision.Old)
	newBreakdown, _ := json.Marshal(decision.New)
	season := newEp.Season
	if season == 0 {
		season = oldEp.Season
	}
	epNum := newEp.Number
	if epNum == 0 {
		epNum = oldEp.Number
	}
	return database.WashAuditLog{
		SubscriptionID:    sub.ID,
		Season:            season,
		EpisodeNumber:     epNum,
		OldEpisodeID:      oldEp.ID,
		NewEpisodeID:      newEp.ID,
		OldTitle:          oldTitle,
		NewTitle:          newTitle,
		OldGroup:          oldEp.GroupName,
		NewGroup:          newEp.GroupName,
		OldScore:          decision.Old.TotalScore,
		NewScore:          decision.New.TotalScore,
		ScoreDelta:        decision.ScoreDelta,
		OldBreakdownJSON:  string(oldBreakdown),
		NewBreakdownJSON:  string(newBreakdown),
		OldFilePath:       oldEp.FinalPath,
		NewFilePath:       newFinalPath,
		OldTorrentHash:    oldEp.TorrentHash,
		NewTorrentHash:    newEp.TorrentHash,
		CleanupPolicy:     policy.CleanupPolicy,
		CleanupDelayHours: policy.CleanupDelayHours,
		Reason:            decision.Reason,
	}
}

func recordFailureAudit(ctx context.Context, db *gorm.DB, req UpgradeRequest, policy Config, cause error) (*database.WashAuditLog, error) {
	audit := buildBaseAudit(req.Subscription, req.OldEpisode, req.NewEpisode, req.TargetFinalPath, policy, req.Decision)
	audit.Status = StatusFailed
	audit.ErrorMsg = cause.Error()
	if db != nil {
		if err := db.WithContext(ctx).Create(&audit).Error; err != nil {
			log.Printf("⚠️ [洗版] 写入失败审计记录失败 (sub_id=%d, ep=%g): %v", req.Subscription.ID, audit.EpisodeNumber, err)
		}
	}
	return &audit, cause
}

func markWashCandidateFailed(ctx context.Context, db *gorm.DB, epID uint, reason string) {
	if db == nil || epID == 0 {
		return
	}
	if err := db.WithContext(ctx).Model(&database.Episode{}).
		Where("id = ?", epID).
		Updates(map[string]any{
			"status":        "failed",
			"review_reason": reason,
		}).Error; err != nil {
		log.Printf("⚠️ [洗版] 标记候选剧集失败状态异常 (ep_id=%d): %v", epID, err)
	}
}

func stageMediaFile(ctx context.Context, src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		if runtime.GOOS != "windows" {
			if f, openErr := os.Open(dst); openErr == nil {
				if syncErr := f.Sync(); syncErr != nil {
					log.Printf("⚠️ [洗版] 暂存硬链文件同步失败 (%s): %v", dst, syncErr)
				}
				if closeErr := f.Close(); closeErr != nil {
					log.Printf("⚠️ [洗版] 关闭暂存硬链文件失败 (%s): %v", dst, closeErr)
				}
			}
		}
		return nil
	}
	return copyFileWithSync(ctx, src, dst)
}

func copyFileWithSync(ctx context.Context, srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()
	before, err := src.Stat()
	if err != nil {
		return err
	}
	dst, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	buf := make([]byte, 128<<10)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			_ = dst.Close()
			_ = os.Remove(dstPath)
			return err
		}
		n, rErr := src.Read(buf)
		if n > 0 {
			w, wErr := dst.Write(buf[:n])
			written += int64(w)
			if wErr != nil {
				_ = dst.Close()
				_ = os.Remove(dstPath)
				return wErr
			}
		}
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			_ = dst.Close()
			_ = os.Remove(dstPath)
			return rErr
		}
	}
	after, err := src.Stat()
	if err != nil || written != before.Size() || written != after.Size() || before.ModTime() != after.ModTime() {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return fmt.Errorf("复制期间源文件已变更或体积不一致: %s", srcPath)
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	return dst.Close()
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func pathsReferSameLocation(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	ca, errA := filepath.Abs(filepath.Clean(a))
	cb, errB := filepath.Abs(filepath.Clean(b))
	if errA == nil && errB == nil && ca == cb {
		return true
	}
	return samePhysicalFile(a, b)
}

func samePhysicalFile(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return false
	}
	return os.SameFile(ia, ib)
}

func syncDir(dir string) error {
	if runtime.GOOS == "windows" || strings.TrimSpace(dir) == "" {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func parseCleanupRetryCount(msg string) int {
	msg = strings.TrimSpace(msg)
	if !strings.HasPrefix(msg, "[retry ") {
		return 0
	}
	var n int
	if _, err := fmt.Sscanf(msg, "[retry %d/", &n); err == nil && n > 0 {
		return n
	}
	return 0
}
