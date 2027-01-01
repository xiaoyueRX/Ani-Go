package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

func TestPhase93B_Cloud115ManualExportEmptyVideosWritesEmptyState(t *testing.T) {
	setupTestDB(t)

	mgr := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(mgr.StopAll)
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatal(err)
	}
	scope := mgr.GetPluginContext(plugin.Cloud115ID)
	t.Setenv("CLOUD115_ACCESS_TOKEN", "p93b-fixture-token")

	cfg := cloud115.DefaultStrmConfig()
	cfg.Enabled = true
	cfg.OutputDir = t.TempDir()
	cfg.BasePrefix = "https://example.test/media"
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Save(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		pluginManager: mgr,
		taskParser:    parser.NewRegexParser(),
	}
	client := mockCloud115StrmClient{
		tasks: []cloud115.Task{
			{InfoHash: "emptyhash1", FileID: "emptyfile1", Name: "Empty Task", Status: "completed"},
			{InfoHash: "emptyhash2", FileID: "emptyfile2", Name: "DryRun Empty Task", Status: "completed"},
		},
		videos: map[string][]cloud115.CloudFile{
			"emptyfile1": {},
			"emptyfile2": {},
		},
	}

	// 1. DryRun 为 true 且无视频时，不应写入自动导出状态
	recDry := httptest.NewRecorder()
	srv.handleCloud115StrmExport(recDry, httptest.NewRequest(
		http.MethodPost,
		"/api/plugins/cloud-115/strm/export",
		strings.NewReader(`{"info_hash":"emptyhash2","file_id":"emptyfile2","task_name":"DryRun Empty Task","dry_run":true}`),
	), client, scope)
	if recDry.Code != http.StatusOK {
		t.Fatalf("dryRun status = %d, want 200: %s", recDry.Code, recDry.Body.String())
	}
	stDry := loadCloud115StrmAutoState()
	keyDry := cloud115.StrmTaskDedupKey(cloud115.Task{InfoHash: "emptyhash2", FileID: "emptyfile2"})
	if _, exists := stDry.Records[keyDry]; exists {
		t.Fatalf("expected dryRun empty export not to persist auto state, got %+v", stDry.Records[keyDry])
	}

	// 2. 非 DryRun 且无视频时，应写入 AutoRecordStatusEmpty，防止后台轮询重复拉取
	rec := httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(
		http.MethodPost,
		"/api/plugins/cloud-115/strm/export",
		strings.NewReader(`{"info_hash":"emptyhash1","file_id":"emptyfile1","task_name":"Empty Task","dry_run":false}`),
	), client, scope)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var res cloud115.StrmExportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Total != 0 || len(res.Items) != 0 {
		t.Fatalf("expected empty result, got %+v", res)
	}

	st := loadCloud115StrmAutoState()
	task := cloud115.Task{InfoHash: "emptyhash1", FileID: "emptyfile1", Name: "Empty Task", Status: "completed"}
	key := cloud115.StrmTaskDedupKey(task)
	record, exists := st.Records[key]
	if !exists {
		t.Fatalf("expected empty record persisted for key %q, got %+v", key, st.Records)
	}
	if record.Status != cloud115.AutoRecordStatusEmpty {
		t.Fatalf("expected status %q, got %q", cloud115.AutoRecordStatusEmpty, record.Status)
	}
	if st.TotalExported != 0 {
		t.Fatalf("expected TotalExported=0 for empty task, got %d", st.TotalExported)
	}
	if _, should := cloud115.ShouldAutoExportTask(st, task, cloud115.MaxAutoExportRetries); should {
		t.Fatalf("expected ShouldAutoExportTask=false after recording empty status")
	}
}
