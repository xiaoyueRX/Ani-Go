package scheduler

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"gorm.io/gorm/clause"
)

type cloud115AutoClient interface {
	List(context.Context, string, int) (cloud115.TaskPage, error)
	CollectTaskVideos(context.Context, string, string) ([]cloud115.CloudFile, error)
}

func (s *Scheduler) SetPluginManager(pm *plugin.Manager) {
	s.pluginManager = pm
}

func (s *Scheduler) SetTaskParser(tp core.TaskParser) {
	s.taskParser = tp
}

func loadCloud115StrmConfig() cloud115.StrmConfig {
	cfg := cloud115.DefaultStrmConfig()
	if database.DB == nil {
		return cfg
	}
	if raw, ok, err := database.GetSettingOptional(database.DB, cloud115.SettingKeyStrmConfig); err == nil && ok && strings.TrimSpace(raw) != "" {
		var parsed cloud115.StrmConfig
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			if norm, nerr := cloud115.NormalizeAndValidateStrmConfig(parsed); nerr == nil {
				return norm
			}
			return parsed
		}
	}
	return cfg
}

func loadCloud115StrmAutoState() cloud115.StrmAutoState {
	var st cloud115.StrmAutoState
	if database.DB == nil {
		return st
	}
	if raw, ok, err := database.GetSettingOptional(database.DB, cloud115.SettingKeyStrmAutoState); err == nil && ok && strings.TrimSpace(raw) != "" {
		if uerr := json.Unmarshal([]byte(raw), &st); uerr != nil {
			log.Printf("⚠️ [115 .strm 自动导出] 解析状态缓存失败，将重置为空状态: %v", uerr)
		}
	}
	return st
}

func saveCloud115StrmAutoState(st cloud115.StrmAutoState) {
	if database.DB == nil {
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		log.Printf("⚠️ [115 .strm 自动导出] 序列化状态失败: %v", err)
		return
	}
	if serr := database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&database.Setting{
		Key:   cloud115.SettingKeyStrmAutoState,
		Value: string(raw),
	}).Error; serr != nil {
		log.Printf("⚠️ [115 .strm 自动导出] 持久化状态失败: %v", serr)
	}
}

func (s *Scheduler) cloud115StrmInterval() time.Duration {
	cfg := loadCloud115StrmConfig()
	mins := cfg.AutoExportIntervalMinutes
	if mins <= 0 {
		mins = cloud115.DefaultAutoExportIntervalMinutes
	} else if mins < cloud115.MinAutoExportIntervalMinutes {
		mins = cloud115.MinAutoExportIntervalMinutes
	}
	return time.Duration(mins) * time.Minute
}

// pollCloud115Strm 后台轮询已完成的 115 离线任务，幂等自动导出 .strm 并按需触发媒体库刷新。
func (s *Scheduler) pollCloud115Strm(ctx context.Context) {
	if database.DB == nil || s.pluginManager == nil {
		return
	}
	cfg := loadCloud115StrmConfig()
	if !cfg.Enabled || !cfg.AutoExport {
		return
	}
	if !s.pollCloud115StrmRunning.CompareAndSwap(false, true) {
		log.Println("⏳ 上一轮 115 .strm 自动导出尚未完成，跳过本次触发")
		return
	}
	defer s.pollCloud115StrmRunning.Store(false)

	_, pctx, ok := s.pluginManager.PanelSnapshot(plugin.Cloud115ID)
	if !ok || pctx == nil || pctx.Context().Err() != nil {
		return
	}
	service, _ := pctx.GetService(plugin.Cloud115Service)
	client, ok := service.(cloud115AutoClient)
	if !ok {
		return
	}

	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	cred, err := s.pluginManager.AccessPanelCredential(runCtx, pctx, nil)
	if err != nil || strings.TrimSpace(cred.Token) == "" {
		return
	}
	token := cred.Token

	var resolvePath cloud115.StrmPathResolver
	if org, ok := s.organizer.(*organizer.TVOrganizer); ok && org != nil {
		resolvePath = func(ctx context.Context, filePath string, anime core.Anime, episode core.Episode) (cloud115.StrmPathPlan, error) {
			plan, perr := org.Preview(ctx, filePath, anime, episode)
			if perr != nil {
				return cloud115.StrmPathPlan{}, perr
			}
			return cloud115.StrmPathPlan{
				RenderedPath: plan.RenderedPath,
				FinalPath:    plan.FinalPath,
			}, nil
		}
	}
	if resolvePath == nil {
		return
	}

	now := time.Now().UTC()
	state := loadCloud115StrmAutoState()
	state.LastRunAt = now.Format(time.RFC3339)
	state.LastError = ""
	state.LastScanned = 0
	state.LastExported = 0
	state.LastRefreshed = false
	state.LastRefreshError = ""

	const maxScanPages = 3
	newGenerated := 0
	for page := 1; page <= maxScanPages; page++ {
		if runCtx.Err() != nil {
			break
		}
		list, lerr := client.List(runCtx, token, page)
		if lerr != nil {
			state.LastError = lerr.Error()
			saveCloud115StrmAutoState(state)
			log.Printf("⚠️ [115 .strm 自动导出] 查询云端任务失败: %v", lerr)
			return
		}
		for _, task := range list.Tasks {
			if runCtx.Err() != nil {
				break
			}
			state.LastScanned++
			if _, should := cloud115.ShouldAutoExportTask(state, task, cloud115.MaxAutoExportRetries); !should {
				continue
			}
			videos, verr := client.CollectTaskVideos(runCtx, token, task.FileID)
			if verr != nil {
				state.RecordFailure(task, verr.Error(), time.Now())
				continue
			}
			if len(videos) == 0 {
				state.RecordExported(task, cloud115.StrmExportResult{Total: 0}, time.Now())
				continue
			}
			res, eerr := cloud115.ExportStrmFiles(runCtx, cfg, resolvePath, s.taskParser, cloud115.StrmExportRequest{
				InfoHash: task.InfoHash,
				FileID:   task.FileID,
				TaskName: task.Name,
				DryRun:   false,
			}, videos)
			if eerr != nil {
				state.RecordFailure(task, eerr.Error(), time.Now())
				continue
			}
			if res.Failed > 0 && res.Generated == 0 {
				state.RecordFailure(task, "全部视频文件导出 .strm 失败", time.Now())
				continue
			}
			state.RecordExported(task, res, time.Now())
			newGenerated += res.Generated
		}
		if list.PageCount <= page {
			break
		}
	}

	state.LastExported = newGenerated
	state.LastSuccessAt = time.Now().UTC().Format(time.RFC3339)

	if newGenerated > 0 && cfg.RefreshMediaLibrary {
		msCfg := mediasync.LoadConfig(database.DB)
		refreshCtx, rcancel := context.WithTimeout(runCtx, 20*time.Second)
		refreshed, rerr := mediasync.TriggerLibraryRefresh(refreshCtx, msCfg, nil)
		rcancel()
		if rerr != nil {
			state.LastRefreshed = false
			state.LastRefreshError = rerr.Error()
			log.Printf("⚠️ [115 .strm 自动导出] 媒体库刷新失败: %v", rerr)
		} else if refreshed {
			state.LastRefreshed = true
			state.LastRefreshAt = time.Now().UTC().Format(time.RFC3339)
			state.LastRefreshError = ""
			log.Printf("🔄 [115 .strm 自动导出] 已触发 %s 媒体库刷新", msCfg.Adapter)
		} else {
			state.LastRefreshed = false
			state.LastRefreshError = ""
		}
	}

	saveCloud115StrmAutoState(state)
	if newGenerated > 0 {
		log.Printf("✅ [115 .strm 自动导出] 本轮生成 %d 个 .strm 文件（扫描 %d 个任务）", newGenerated, state.LastScanned)
	}
}
