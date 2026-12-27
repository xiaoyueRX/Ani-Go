package scheduler

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
)

type washSchedulerDownloader struct {
	added   []core.TorrentItem
	deleted []string
	tasks   []core.DownloadTask
}

func (d *washSchedulerDownloader) Name() string { return "qBittorrent" }
func (d *washSchedulerDownloader) Add(_ context.Context, item core.TorrentItem, _ string) error {
	d.added = append(d.added, item)
	return nil
}
func (d *washSchedulerDownloader) List(context.Context) ([]core.DownloadTask, error) {
	return d.tasks, nil
}
func (d *washSchedulerDownloader) GetStatus(_ context.Context, hash string) (core.DownloadTask, error) {
	for _, t := range d.tasks {
		if strings.EqualFold(t.Hash, hash) {
			return t, nil
		}
	}
	return core.DownloadTask{}, os.ErrNotExist
}
func (d *washSchedulerDownloader) Delete(_ context.Context, hash string, _ bool) error {
	d.deleted = append(d.deleted, hash)
	return nil
}
func (d *washSchedulerDownloader) Pause(context.Context, string) error  { return nil }
func (d *washSchedulerDownloader) Resume(context.Context, string) error { return nil }
func (d *washSchedulerDownloader) IsAvailable(context.Context) bool     { return true }

func writeSchedMKV(t *testing.T, path, tag string) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	copy(buf[:4], []byte{0x1A, 0x45, 0xDF, 0xA3})
	copy(buf[16:], []byte(tag))
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestSchedulerWashEnqueueDryRunAndUpgradeLoop(t *testing.T) {
	prev := database.DB
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = prev
	})
	dir := t.TempDir()
	if err := database.Init(filepath.Join(dir, "sched-wash.db")); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Save(&database.Setting{Key: "DISK_MIN_FREE_GB", Value: "0"}).Error; err != nil {
		t.Fatal(err)
	}

	tvDir := filepath.Join(dir, "tv")
	dlDir := filepath.Join(dir, "downloads")
	dl := &washSchedulerDownloader{}
	org := organizer.New("{title_cn}/Season {season}/{title_cn} S{season:02}E{ep:02}{ext}", "", "", tvDir, filepath.Join(dir, "movies"), true, nil)
	cfg := config.Load()
	cfg.Organizer.TVBasePath = tvDir
	s := New(cfg, nil, dl, org, nil, nil, nil)

	enabled := true
	sub := database.Subscription{TitleCN: "芙莉莲", Season: 1, Enabled: &enabled}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	oldHash := strings.Repeat("1", 40)
	oldFile := filepath.Join(tvDir, "芙莉莲", "Season 1", "芙莉莲 S01E01.mkv")
	oldBytes := writeSchedMKV(t, oldFile, "OLD-ANI-720P")
	key := "1/1/1"
	now := time.Now()
	oldEp := database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 1,
		Title:        "[ANi] Frieren - 01 [720P][WebRip][AVC][CHS]",
		OriginalName: "[ANi] Frieren - 01 [720P][WebRip][AVC][CHS]",
		Status:       "organized", TorrentHash: oldHash, OriginKey: oldHash,
		ReservationKey: &key, FinalPath: oldFile, GroupName: "ANi", Resolution: "720p",
		OrganizedAt: &now,
	}
	if err := database.DB.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 先启用全局 Dry-Run 预演模式：发现高画质候选只写审计，不下发下载
	wcfg := wash.DefaultConfig()
	wcfg.Enabled = true
	wcfg.DryRun = true
	wcfg.CleanupPolicy = wash.CleanupPolicyDelayed
	wcfg.CleanupDelayHours = 24
	if _, err := wash.SaveGlobalConfig(database.DB, wcfg); err != nil {
		t.Fatal(err)
	}

	newHash := strings.Repeat("2", 40)
	candidate := core.TorrentItem{
		Title:      "[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit FLAC][简繁内封字幕]",
		URL:        "https://example.invalid/torrents/bdrip-01.torrent",
		InfoHash:   newHash,
		GroupName:  "LoliHouse",
		Resolution: "1080p",
	}
	added, err := s.enqueue(context.Background(), sub, candidate, 1, 1)
	if err != nil || added {
		t.Fatalf("dry-run 模式不应投递下载: added=%v err=%v", added, err)
	}
	if len(dl.added) != 0 {
		t.Fatalf("dry-run 模式不应调用下载器: %+v", dl.added)
	}
	var dryCount int64
	database.DB.Model(&database.WashAuditLog{}).Where("status = ?", wash.StatusDryRun).Count(&dryCount)
	if dryCount != 1 {
		t.Fatalf("期望生成 1 条 dry_run 审计，实际 %d", dryCount)
	}

	// 2. 热关闭 Dry-Run：同一高分候选自动进入洗版下载队列
	wcfg.DryRun = false
	if _, err := wash.SaveGlobalConfig(database.DB, wcfg); err != nil {
		t.Fatal(err)
	}
	added, err = s.enqueue(context.Background(), sub, candidate, 1, 1)
	if err != nil || !added || len(dl.added) != 1 {
		t.Fatalf("热关闭 dry-run 后应下发洗版下载: added=%v err=%v dlAdded=%d", added, err, len(dl.added))
	}

	// 确认 wash 候选 episode 已绑定 WashTargetEpisodeID 且旧剧集完好无损
	var washEp database.Episode
	if err := database.DB.Where("torrent_hash = ?", newHash).First(&washEp).Error; err != nil {
		t.Fatal(err)
	}
	if washEp.WashTargetEpisodeID != oldEp.ID {
		t.Fatalf("洗版候选未绑定目标旧剧集: got=%d want=%d", washEp.WashTargetEpisodeID, oldEp.ID)
	}

	// 3. 模拟下载完成并调用 commitWashUpgrade 完成原子替换（delayed 模式）
	newSrc := filepath.Join(dlDir, "bdrip-01.mkv")
	newBytes := writeSchedMKV(t, newSrc, "NEW-LOLIHOUSE-BDRIP")
	washEp.Status = "downloaded"
	washEp.FileSize = int64(len(newBytes))
	if err := database.DB.Save(&washEp).Error; err != nil {
		t.Fatal(err)
	}

	finalPath, handled, err := s.commitWashUpgrade(context.Background(), washEp, sub, newSrc, organizedAnime(sub), core.Episode{Season: 1, Number: 1, Title: washEp.Title})
	if err != nil || !handled || finalPath != oldFile {
		t.Fatalf("commitWashUpgrade 失败: path=%q handled=%v err=%v", finalPath, handled, err)
	}
	got, _ := os.ReadFile(oldFile)
	if !bytes.Equal(got, newBytes) || bytes.Equal(got, oldBytes) {
		t.Fatalf("媒体库目标文件应已被新版原子替换")
	}

	// delayed 模式下旧种子未删除且审计为 pending_cleanup
	if len(dl.deleted) != 0 {
		t.Fatalf("delayed 模式缓冲期内不应删除旧种子: %v", dl.deleted)
	}
	var pending database.WashAuditLog
	if err := database.DB.Where("status = ?", wash.StatusPendingCleanup).First(&pending).Error; err != nil {
		t.Fatalf("未找到 pending_cleanup 审计记录: %v", err)
	}
	if _, err := os.Stat(pending.BackupFilePath); err != nil {
		t.Fatalf("delayed 同路径替换应保留旧版隔离备份: %v", err)
	}
}
