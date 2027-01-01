package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

type phase70ACallbackClient struct {
	tasks       []cloud115.Task
	videos      map[string][]cloud115.CloudFile
	onCollect   func(fileID string)
}

func (c *phase70ACallbackClient) List(_ context.Context, _ string, page int) (cloud115.TaskPage, error) {
	return cloud115.TaskPage{Page: page, PageCount: 1, Tasks: c.tasks}, nil
}

func (c *phase70ACallbackClient) CollectTaskVideos(_ context.Context, _ string, fileID string) ([]cloud115.CloudFile, error) {
	if c.onCollect != nil {
		c.onCollect(fileID)
	}
	return c.videos[fileID], nil
}

func TestPhase70A_PollCloud115StrmPartialFailureRetriesAndSucceeds(t *testing.T) {
	client := &phase31Cloud115Client{
		tasks: []cloud115.Task{
			{
				InfoHash: "partial-hash-01",
				FileID:   "fid-partial",
				Name:     "[ANi] 葬送的芙莉莲 S01",
				Status:   "completed",
			},
		},
		videos: map[string][]cloud115.CloudFile{
			"fid-partial": {
				{
					FileID:    "v1",
					Name:      "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
					PickCode:  "pc01",
					CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				},
				{
					FileID:    "v2",
					Name:      "[ANi] 葬送的芙莉莲 - 02 [1080P].mkv",
					PickCode:  "bad\npick", // 模拟第二集 pick_code 含非法字符导致模板渲染失败
					CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 02 [1080P].mkv",
				},
			},
		},
	}
	s, outDir := newPhase31Cloud115Scheduler(t, client)
	// 关闭 Overwrite 验证重试时已存在文件幂等跳过
	rawCfg, _ := json.Marshal(cloud115.StrmConfig{
		Enabled:                   true,
		Preset:                    cloud115.StrmPresetCustom,
		URLTemplate:               "https://media.example.com/d/{pick_code}",
		OutputDir:                 outDir,
		Overwrite:                 false,
		AutoExport:                true,
		AutoExportIntervalMinutes: 10,
		RefreshMediaLibrary:       false,
	})
	upsertSetting(t, cloud115.SettingKeyStrmConfig, string(rawCfg))

	// Round 1: 1 成功 1 失败 -> 必须记为 failed，不能永久标为 exported
	s.pollCloud115Strm(context.Background())
	st1 := loadCloud115StrmAutoState()
	rec1, ok := st1.Records["partial-hash-01"]
	if !ok {
		t.Fatalf("expected task record in state, got %+v", st1.Records)
	}
	if rec1.Status != cloud115.AutoRecordStatusFailed {
		t.Fatalf("expected partial failure status=%q, got %q", cloud115.AutoRecordStatusFailed, rec1.Status)
	}
	if !strings.Contains(rec1.LastError, "部分视频导出失败 (1/2)") {
		t.Fatalf("expected partial failure error message, got %q", rec1.LastError)
	}
	if _, should := cloud115.ShouldAutoExportTask(st1, client.tasks[0], cloud115.MaxAutoExportRetries); !should {
		t.Fatal("expected partially failed task to remain eligible for retry")
	}

	// Round 2: 修复第二集 pick_code 后再次轮询 -> EP01 幂等跳过，EP02 补齐，任务转为 exported
	client.videos["fid-partial"][1].PickCode = "pc02"
	s.pollCloud115Strm(context.Background())
	st2 := loadCloud115StrmAutoState()
	rec2 := st2.Records["partial-hash-01"]
	if rec2.Status != cloud115.AutoRecordStatusExported {
		t.Fatalf("expected retry success status=%q, got %+v", cloud115.AutoRecordStatusExported, rec2)
	}
	if rec2.Skipped != 1 || rec2.Generated != 1 || rec2.Failed != 0 {
		t.Fatalf("expected Skipped=1 Generated=1 Failed=0 on retry, got %+v", rec2)
	}
	if st2.TotalExported != 1 {
		t.Fatalf("expected TotalExported=1, got %d", st2.TotalExported)
	}
}

func TestPhase70A_PollCloud115StrmSilentExitPersistsLastError(t *testing.T) {
	t.Run("empty credential token", func(t *testing.T) {
		client := &phase31Cloud115Client{}
		s, _ := newPhase31Cloud115Scheduler(t, client)
		t.Setenv("CLOUD115_ACCESS_TOKEN", "")
		logBuf := captureSchedulerLog(t)

		s.pollCloud115Strm(context.Background())
		st := loadCloud115StrmAutoState()
		if st.LastError == "" || st.LastRunAt == "" {
			t.Fatalf("expected LastError and LastRunAt persisted on empty token, got %+v", st)
		}
		if !strings.Contains(logBuf.String(), "115 .strm 自动导出") {
			t.Fatalf("expected warning log on empty token, got %q", logBuf.String())
		}
	})

	t.Run("nil organizer", func(t *testing.T) {
		client := &phase31Cloud115Client{}
		s, _ := newPhase31Cloud115Scheduler(t, client)
		s.organizer = nil
		logBuf := captureSchedulerLog(t)

		s.pollCloud115Strm(context.Background())
		st := loadCloud115StrmAutoState()
		if !strings.Contains(st.LastError, "整理器") || st.LastRunAt == "" {
			t.Fatalf("expected organizer-not-ready LastError persisted, got %+v", st)
		}
		if !strings.Contains(logBuf.String(), "整理器") {
			t.Fatalf("expected warning log on nil organizer, got %q", logBuf.String())
		}
	})
}

func TestPhase70A_PollCloud115StrmPreservesConcurrentManualExport(t *testing.T) {
	baseClient := &phase31Cloud115Client{}
	s, outDir := newPhase31Cloud115Scheduler(t, baseClient)
	rawCfg, _ := json.Marshal(cloud115.StrmConfig{
		Enabled:                   true,
		Preset:                    cloud115.StrmPresetLocalMount,
		BasePrefix:                "/mnt/115",
		StripPrefix:               "/云下载",
		OutputDir:                 outDir,
		Overwrite:                 true,
		AutoExport:                true,
		AutoExportIntervalMinutes: 10,
		RefreshMediaLibrary:       false,
	})
	upsertSetting(t, cloud115.SettingKeyStrmConfig, string(rawCfg))

	cbClient := &phase70ACallbackClient{
		tasks: []cloud115.Task{
			{
				InfoHash: "poll-task-hash",
				FileID:   "fid-poll",
				Name:     "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				Status:   "completed",
			},
		},
		videos: map[string][]cloud115.CloudFile{
			"fid-poll": {
				{
					FileID:    "v-poll-1",
					Name:      "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
					CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				},
			},
		},
		onCollect: func(_ string) {
			// 模拟轮询进行期间，API 侧完成了一次手动导出并记录了媒体库刷新错误
			_, _ = cloud115.UpdateStrmAutoState(database.DB, func(st *cloud115.StrmAutoState) {
				st.RecordExported(cloud115.Task{
					InfoHash: "manual-task-hash",
					FileID:   "fid-manual",
					Name:     "Manual Anime EP01",
					Status:   "completed",
				}, cloud115.StrmExportResult{Total: 1, Generated: 1}, time.Now().UTC())
				st.LastRefreshed = false
				st.LastRefreshError = "manual refresh failed"
			})
		},
	}
	s.pluginManager.GetPluginContext(plugin.Cloud115ID).SetService(plugin.Cloud115Service, cbClient)

	s.pollCloud115Strm(context.Background())

	got := loadCloud115StrmAutoState()
	if _, ok := got.Records["manual-task-hash"]; !ok {
		t.Fatalf("concurrent manual export record was overwritten: %+v", got.Records)
	}
	if _, ok := got.Records["poll-task-hash"]; !ok {
		t.Fatalf("polled task record missing: %+v", got.Records)
	}
	if got.TotalExported != 2 {
		t.Fatalf("expected merged TotalExported=2, got %d", got.TotalExported)
	}
	if got.LastRefreshError != "manual refresh failed" {
		t.Fatalf("expected manual LastRefreshError preserved, got %q", got.LastRefreshError)
	}
	_ = filepath.Clean(outDir)
}

type phase80BPagingErrorClient struct {
	tasks  []cloud115.Task
	videos map[string][]cloud115.CloudFile
}

func (c *phase80BPagingErrorClient) List(_ context.Context, _ string, page int) (cloud115.TaskPage, error) {
	if page == 1 {
		return cloud115.TaskPage{Page: 1, PageCount: 2, Tasks: c.tasks}, nil
	}
	return cloud115.TaskPage{}, errors.New("upstream page 2 timeout")
}

func (c *phase80BPagingErrorClient) CollectTaskVideos(_ context.Context, _ string, fileID string) ([]cloud115.CloudFile, error) {
	return c.videos[fileID], nil
}

func TestPhase80B_PollCloud115StrmRefreshesOnPaginationError(t *testing.T) {
	var refreshCalls int32
	embySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/Library/Refresh" {
			atomic.AddInt32(&refreshCalls, 1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer embySrv.Close()

	client := &phase80BPagingErrorClient{
		tasks: []cloud115.Task{
			{
				InfoHash: "p80b-hash-page1",
				FileID:   "fid-p80b-1",
				Name:     "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				Status:   "completed",
			},
		},
		videos: map[string][]cloud115.CloudFile{
			"fid-p80b-1": {
				{
					FileID:    "v-p80b-1",
					Name:      "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
					CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				},
			},
		},
	}

	s, outDir := newPhase31Cloud115Scheduler(t, &phase31Cloud115Client{})
	s.pluginManager.GetPluginContext(plugin.Cloud115ID).SetService(plugin.Cloud115Service, client)

	rawCfg, _ := json.Marshal(cloud115.StrmConfig{
		Enabled:                   true,
		Preset:                    cloud115.StrmPresetLocalMount,
		BasePrefix:                "/mnt/115",
		StripPrefix:               "/云下载",
		OutputDir:                 outDir,
		Overwrite:                 true,
		AutoExport:                true,
		AutoExportIntervalMinutes: 10,
		RefreshMediaLibrary:       true,
	})
	upsertSetting(t, cloud115.SettingKeyStrmConfig, string(rawCfg))
	upsertSetting(t, mediasync.SettingAdapter, string(mediasync.AdapterEmby))
	upsertSetting(t, mediasync.SettingURL, embySrv.URL)
	upsertSetting(t, mediasync.SettingToken, "p80b-emby-token")

	s.pollCloud115Strm(context.Background())

	if atomic.LoadInt32(&refreshCalls) != 1 {
		t.Fatalf("expected Emby refresh triggered once even when page 2 fails, got %d", atomic.LoadInt32(&refreshCalls))
	}
	st := loadCloud115StrmAutoState()
	if !st.LastRefreshed || st.LastRefreshAt == "" {
		t.Fatalf("expected LastRefreshed=true and LastRefreshAt set, got %+v", st)
	}
	if st.LastExported != 1 {
		t.Fatalf("expected LastExported=1, got %d", st.LastExported)
	}
	if !strings.Contains(st.LastError, "upstream page 2 timeout") {
		t.Fatalf("expected LastError to record page 2 error, got %q", st.LastError)
	}
	if st.LastSuccessAt != "" {
		t.Fatalf("expected LastSuccessAt unchanged on pagination error, got %q", st.LastSuccessAt)
	}
	if _, ok := st.Records["p80b-hash-page1"]; !ok {
		t.Fatalf("expected page 1 task record persisted, got %+v", st.Records)
	}
}
