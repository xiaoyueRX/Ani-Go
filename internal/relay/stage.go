package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

const stagingParentDirName = ".anigo-relay-staging"

func (m *Manager) stageDir(localSavePath string, taskID uint) string {
	return filepath.Join(localSavePath, stagingParentDirName, fmt.Sprintf("task-%d", taskID))
}

func (m *Manager) cleanupStageDir(localSavePath string, taskID uint) {
	if strings.TrimSpace(localSavePath) == "" {
		return
	}
	dir := m.stageDir(localSavePath, taskID)
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("⚠️ [RemoteRelay] 清理任务 #%d 暂存目录失败 (%s): %v", taskID, dir, err)
	}
	// 父暂存目录在仍有其他并发任务时非空属正常情况，仅在非空/不存在之外不额外告警。
	_ = os.Remove(filepath.Join(localSavePath, stagingParentDirName))
}

type verifiedStageFile struct {
	RelPath      string
	StagePath    string
	ExpectedSize int64
	ActualSize   int64
}

func verifyStagedFiles(stageDir string, expected []TransferFile) ([]verifiedStageFile, error) {
	if len(expected) == 0 {
		return nil, errors.New("待校验文件清单为空")
	}
	verified := make([]verifiedStageFile, 0, len(expected))
	var expectedTotal, actualTotal int64
	for _, f := range expected {
		if f.Size <= 0 {
			return nil, fmt.Errorf("文件 %s 期望大小异常: %d", f.RelPath, f.Size)
		}
		stagePath, err := safeStagePath(stageDir, f.RelPath)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(stagePath)
		if err != nil {
			return nil, fmt.Errorf("缺少已回传文件 %s: %w", f.RelPath, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("回传文件 %s 不是普通文件 (%s)", f.RelPath, info.Mode().Type())
		}
		if info.Size() != f.Size {
			return nil, fmt.Errorf("文件大小校验失败: %s 期望 %d 字节，实际 %d 字节", f.RelPath, f.Size, info.Size())
		}
		expectedTotal += f.Size
		actualTotal += info.Size()
		verified = append(verified, verifiedStageFile{
			RelPath:      normalizeRelPath(f.RelPath),
			StagePath:    stagePath,
			ExpectedSize: f.Size,
			ActualSize:   info.Size(),
		})
	}
	if actualTotal != expectedTotal || actualTotal <= 0 {
		return nil, fmt.Errorf("总字节数校验不一致: 期望 %d，实际 %d", expectedTotal, actualTotal)
	}
	return verified, nil
}

type installedFile struct {
	RelPath   string
	FinalPath string
	Size      int64
	ModTime   int64
}

func installVerifiedFiles(localSavePath string, verified []verifiedStageFile) ([]installedFile, error) {
	if err := os.MkdirAll(localSavePath, 0755); err != nil {
		return nil, err
	}
	installed := make([]installedFile, 0, len(verified))
	for _, vf := range verified {
		destPath, err := safeStagePath(localSavePath, vf.RelPath)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return nil, err
		}
		// 二次核验软链逃逸，防止目标目录中已有指向根目录外的软链接
		if err := ensureNoSymlinkEscape(localSavePath, normalizeRelPath(vf.RelPath)); err != nil {
			return nil, err
		}
		// 清理可能残留的 qBittorrent 未完成后缀文件
		removeTempFileWithLog(destPath+".!qB", "残留 .!qB 文件")
		if err := moveFileAtomically(vf.StagePath, destPath); err != nil {
			return nil, fmt.Errorf("移动 %s 至下载目录失败: %w", vf.RelPath, err)
		}
		info, err := os.Lstat(destPath)
		if err != nil {
			return nil, err
		}
		installed = append(installed, installedFile{
			RelPath:   filepath.FromSlash(vf.RelPath),
			FinalPath: destPath,
			Size:      info.Size(),
			ModTime:   info.ModTime().UnixNano(),
		})
	}
	return installed, nil
}

func moveFileAtomically(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	return copyAndSwapFile(src, dst)
}

func copyAndSwapFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".anigo-relay.swap"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		removeTempFileWithLog(tmp, "跨文件系统 .swap 文件")
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		removeTempFileWithLog(tmp, "跨文件系统 .swap 文件")
		return fmt.Errorf("跨文件系统落盘刷盘失败: %w", err)
	}
	if err := out.Close(); err != nil {
		removeTempFileWithLog(tmp, "跨文件系统 .swap 文件")
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		removeTempFileWithLog(tmp, "跨文件系统 .swap 文件")
		return err
	}
	removeTempFileWithLog(src, "已迁移暂存源文件")
	return nil
}

func (m *Manager) handoffToOrganizer(ctx context.Context, db *gorm.DB, row database.RelayTask, installed []installedFile) {
	if db == nil {
		return
	}
	var episodes []database.Episode
	if row.LocalHash != "" {
		if err := db.Where("LOWER(torrent_hash) = ?", normalizeHash(row.LocalHash)).Find(&episodes).Error; err != nil {
			log.Printf("⚠️ [RemoteRelay] 按哈希查询关联剧集失败 (task #%d, hash=%s): %v", row.ID, row.LocalHash, err)
		}
	}
	if len(episodes) == 0 && row.EpisodeID > 0 {
		var ep database.Episode
		if err := db.First(&ep, row.EpisodeID).Error; err == nil {
			episodes = append(episodes, ep)
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Printf("⚠️ [RemoteRelay] 按 EpisodeID 查询关联剧集失败 (task #%d, episode=%d): %v", row.ID, row.EpisodeID, err)
		}
	}

	var videos []installedFile
	for _, f := range installed {
		if core.IsVideoFile(f.FinalPath) {
			videos = append(videos, f)
		}
	}

	now := m.now()
	for _, ep := range episodes {
		if ep.Status == "organized" {
			continue
		}
		updates := map[string]any{
			"status":               "downloaded",
			"download_finished_at": now,
		}
		var bound *installedFile
		if ep.SourceFile != "" {
			for i := range installed {
				if installed[i].RelPath == filepath.FromSlash(normalizeRelPath(ep.SourceFile)) {
					bound = &installed[i]
					break
				}
			}
		} else if len(videos) == 1 {
			bound = &videos[0]
		} else if len(videos) > 0 && len(episodes) == 1 {
			bound = &videos[0]
		}
		if bound != nil {
			updates["download_root"] = row.LocalSavePath
			updates["source_file"] = bound.RelPath
			updates["file_size"] = bound.Size
			updates["source_mod_time"] = bound.ModTime
		}
		if err := db.Model(&database.Episode{}).Where("id = ?", ep.ID).Updates(updates).Error; err != nil {
			log.Printf("⚠️ [RemoteRelay] 更新剧集 %d 入库状态失败: %v", ep.ID, err)
			continue
		}

		if m.bus != nil {
			var animeTitle string
			if ep.SubscriptionID > 0 {
				var sub database.Subscription
				if err := db.Select("title_cn").First(&sub, ep.SubscriptionID).Error; err == nil {
					animeTitle = sub.TitleCN
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					log.Printf("⚠️ [RemoteRelay] 查询剧集 %d 所属订阅标题失败: %v", ep.ID, err)
				}
			}
			m.bus.Publish(core.Event{
				Type: core.EventDownloadCompleted,
				Payload: map[string]any{
					"episode_id":  ep.ID,
					"title":       ep.Title,
					"anime_title": animeTitle,
					"episode":     ep.Number,
					"hash":        row.LocalHash,
					"size":        row.TotalBytes,
					"relayed":     true,
				},
				Time: now,
			})
		}
	}

	if m.onCompleted != nil {
		m.onCompleted(ctx)
	}
}
