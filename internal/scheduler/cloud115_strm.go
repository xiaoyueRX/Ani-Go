package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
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
	return cloud115.LoadStrmAutoState(database.DB)
}

func saveCloud115StrmAutoState(st cloud115.StrmAutoState) {
	_ = cloud115.SaveStrmAutoState(database.DB, st)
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
		errMsg := "115 访问令牌未配置或已失效"
		if err != nil {
			errMsg = fmt.Sprintf("读取 115 访问凭据失败: %v", err)
		}
		log.Printf("⚠️ [115 .strm 自动导出] %s", errMsg)
		_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
			st.LastRunAt = time.Now().UTC().Format(time.RFC3339)
			st.LastError = errMsg
		})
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
		errMsg := "媒体整理器未就绪，无法解析 .strm 目标路径"
		log.Printf("⚠️ [115 .strm 自动导出] %s", errMsg)
		_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
			st.LastRunAt = time.Now().UTC().Format(time.RFC3339)
			st.LastError = errMsg
		})
		return
	}

	now := time.Now().UTC()
	state := loadCloud115StrmAutoState()

	type taskOutcome struct {
		task   cloud115.Task
		failed bool
		errMsg string
		res    cloud115.StrmExportResult
		at     time.Time
	}
	var outcomes []taskOutcome
	scanned := 0
	newGenerated := 0

	const maxScanPages = 3
	for page := 1; page <= maxScanPages; page++ {
		if runCtx.Err() != nil {
			break
		}
		list, lerr := client.List(runCtx, token, page)
		if lerr != nil {
			_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
				st.LastRunAt = now.Format(time.RFC3339)
				st.LastError = lerr.Error()
				st.LastScanned = scanned
				st.LastExported = newGenerated
				for _, out := range outcomes {
					if out.failed {
						st.RecordFailure(out.task, out.errMsg, out.at)
					} else {
						st.RecordExported(out.task, out.res, out.at)
					}
				}
			})
			log.Printf("⚠️ [115 .strm 自动导出] 查询云端任务失败: %v", lerr)
			return
		}
		for _, task := range list.Tasks {
			if runCtx.Err() != nil {
				break
			}
			scanned++
			if _, should := cloud115.ShouldAutoExportTask(state, task, cloud115.MaxAutoExportRetries); !should {
				continue
			}
			videos, verr := client.CollectTaskVideos(runCtx, token, task.FileID)
			if verr != nil {
				at := time.Now()
				state.RecordFailure(task, verr.Error(), at)
				outcomes = append(outcomes, taskOutcome{task: task, failed: true, errMsg: verr.Error(), at: at})
				continue
			}
			if len(videos) == 0 {
				at := time.Now()
				emptyRes := cloud115.StrmExportResult{Total: 0}
				state.RecordExported(task, emptyRes, at)
				outcomes = append(outcomes, taskOutcome{task: task, res: emptyRes, at: at})
				continue
			}
			res, eerr := cloud115.ExportStrmFiles(runCtx, cfg, resolvePath, s.taskParser, cloud115.StrmExportRequest{
				InfoHash: task.InfoHash,
				FileID:   task.FileID,
				TaskName: task.Name,
				DryRun:   false,
			}, videos)
			if eerr != nil {
				at := time.Now()
				state.RecordFailure(task, eerr.Error(), at)
				outcomes = append(outcomes, taskOutcome{task: task, failed: true, errMsg: eerr.Error(), at: at})
				continue
			}
			if res.Failed > 0 {
				at := time.Now()
				errMsg := fmt.Sprintf("部分视频导出失败 (%d/%d)", res.Failed, res.Total)
				state.RecordFailure(task, errMsg, at)
				outcomes = append(outcomes, taskOutcome{task: task, failed: true, errMsg: errMsg, at: at})
				newGenerated += res.Generated
				continue
			}
			at := time.Now()
			state.RecordExported(task, res, at)
			outcomes = append(outcomes, taskOutcome{task: task, res: res, at: at})
			newGenerated += res.Generated
		}
		if list.PageCount <= page {
			break
		}
	}

	var (
		refreshAttempted bool
		refreshed        bool
		refreshAt        string
		refreshErr       string
	)
	if newGenerated > 0 && cfg.RefreshMediaLibrary {
		refreshAttempted = true
		msCfg := mediasync.LoadConfig(database.DB)
		refreshCtx, rcancel := context.WithTimeout(runCtx, 20*time.Second)
		var rerr error
		refreshed, rerr = mediasync.TriggerLibraryRefresh(refreshCtx, msCfg, nil)
		rcancel()
		if rerr != nil {
			refreshed = false
			refreshErr = rerr.Error()
			log.Printf("⚠️ [115 .strm 自动导出] 媒体库刷新失败: %v", rerr)
		} else if refreshed {
			refreshAt = time.Now().UTC().Format(time.RFC3339)
			log.Printf("🔄 [115 .strm 自动导出] 已触发 %s 媒体库刷新", msCfg.Adapter)
		}
	}

	successAt := time.Now().UTC().Format(time.RFC3339)
	_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
		st.LastRunAt = now.Format(time.RFC3339)
		st.LastSuccessAt = successAt
		st.LastError = ""
		st.LastScanned = scanned
		st.LastExported = newGenerated
		for _, out := range outcomes {
			if out.failed {
				st.RecordFailure(out.task, out.errMsg, out.at)
			} else {
				st.RecordExported(out.task, out.res, out.at)
			}
		}
		if refreshAttempted {
			st.LastRefreshed = refreshed
			st.LastRefreshError = refreshErr
			if refreshed {
				st.LastRefreshAt = refreshAt
			}
		}
	})
	if newGenerated > 0 {
		log.Printf("✅ [115 .strm 自动导出] 本轮生成 %d 个 .strm 文件（扫描 %d 个任务）", newGenerated, scanned)
	}
}
