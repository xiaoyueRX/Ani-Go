package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

func TestPhase77A_Cloud115StrmPartialSuccessRefreshesAndRecordsFailure(t *testing.T) {
	setupTestDB(t)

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

	// 配置 Emby 媒体服务器以验证刷新联动
	msSettings := map[string]string{
		mediasync.SettingAdapter: string(mediasync.AdapterEmby),
		mediasync.SettingURL:     embySrv.URL,
		mediasync.SettingToken:   "p77a-emby-token",
	}
	for k, v := range msSettings {
		if err := database.DB.Save(&database.Setting{Key: k, Value: v}).Error; err != nil {
			t.Fatal(err)
		}
	}

	mgr := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(mgr.StopAll)
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatal(err)
	}
	scope := mgr.GetPluginContext(plugin.Cloud115ID)

	outDir := t.TempDir()
	org := organizer.New(
		"{title_cn}/Season {season}/{title_cn} S{season:02}E{ep:02}{ext}",
		"{title_cn}/{title_cn}{ext}",
		"{title_cn}/Specials/{title_cn} S00E{ep:02}{ext}",
		outDir, t.TempDir(), true, nil, t.TempDir(),
	)
	srv := &Server{
		pluginManager: mgr,
		organizer:     org,
		taskParser:    parser.NewRegexParser(),
	}

	t.Setenv("CLOUD115_ACCESS_TOKEN", "p77a-fixture-token")

	cfg := cloud115.DefaultStrmConfig()
	cfg.Enabled = true
	cfg.OutputDir = outDir
	cfg.BasePrefix = "https://example.test/media"
	cfg.Overwrite = true
	cfg.RefreshMediaLibrary = true
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Save(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}

	// 制造第 2 集的写入冲突：将目标 .strm 路径预先建为目录，使其导出失败
	conflictPath := filepath.Join(outDir, "Show S01E02.mkv", "Season 1", "Show S01E02.mkv S01E02.strm")
	if err := os.MkdirAll(conflictPath, 0o755); err != nil {
		t.Fatal(err)
	}

	client := mockCloud115StrmClient{
		tasks: []cloud115.Task{
			{InfoHash: "p77ahash", FileID: "p77afile", Name: "Show", Status: "completed"},
		},
		videos: map[string][]cloud115.CloudFile{
			"p77afile": {
				{FileID: "v1", Name: "Show S01E01.mkv", CloudPath: "Show/Show S01E01.mkv"},
				{FileID: "v2", Name: "Show S01E02.mkv", CloudPath: "Show/Show S01E02.mkv"},
			},
		},
	}

	rec := httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(
		http.MethodPost,
		"/api/plugins/cloud-115/strm/export",
		strings.NewReader(`{"info_hash":"p77ahash","file_id":"p77afile","task_name":"Show"}`),
	), client, scope)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var res cloud115.StrmExportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Generated != 1 || res.Failed != 1 {
		t.Fatalf("expected Generated=1 Failed=1, got %+v", res)
	}
	if !res.MediaLibraryRefreshed || atomic.LoadInt32(&refreshCalls) != 1 {
		t.Fatalf("expected media library refresh triggered once on partial success, got refreshed=%v calls=%d err=%q",
			res.MediaLibraryRefreshed, atomic.LoadInt32(&refreshCalls), res.MediaLibraryError)
	}

	st := loadCloud115StrmAutoState()
	key := cloud115.StrmTaskDedupKey(cloud115.Task{InfoHash: "p77ahash", FileID: "p77afile"})
	record, ok := st.Records[key]
	if !ok {
		t.Fatalf("expected StrmAutoState record for key %q, got %+v", key, st.Records)
	}
	if record.Status != cloud115.AutoRecordStatusFailed {
		t.Fatalf("expected record status %q, got %q", cloud115.AutoRecordStatusFailed, record.Status)
	}
	if !strings.Contains(record.LastError, "部分视频导出失败") {
		t.Fatalf("expected LastError to contain partial failure summary, got %q", record.LastError)
	}
	if !st.LastRefreshed {
		t.Fatalf("expected state LastRefreshed=true, got %+v", st)
	}
}
