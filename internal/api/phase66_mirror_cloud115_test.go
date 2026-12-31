package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase66_SelectMirrorWhitelistAndHotReload(t *testing.T) {
	setupTestDB(t)

	mikan := source.NewMikanSource("mikanani.me", "", []string{"mikanani.me", "mikanime.tv", "mikanani.kas.pub"})
	bgm := metadata.NewBGMTVProvider("", []string{"api.bgm.tv", "api.bangumi.tv", "api.chii.in"})
	srv := &Server{
		mikanSrc: mikan,
		md:       bgm,
	}

	// 1. Mikan: 拒绝非法/未知域名，不修改 DB 或内存状态
	rec := httptest.NewRecorder()
	srv.handleSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/mikan/select-mirror", strings.NewReader(`{"domain":"evil.example"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mikan unknown domain expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := mikan.GetDomain(); got != "mikanani.me" {
		t.Fatalf("mikan runtime domain mutated on error: %q", got)
	}
	var mikanSetting database.Setting
	if err := database.DB.Where("key = ?", "MIKAN_DOMAIN").First(&mikanSetting).Error; err == nil {
		t.Fatalf("MIKAN_DOMAIN should not be written on error, got %q", mikanSetting.Value)
	}

	// 2. Mikan: 合法域名（含大小写与空白规范化）写入 DB 并热更新运行时实例
	rec = httptest.NewRecorder()
	srv.handleSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/mikan/select-mirror", strings.NewReader(`{"domain":"  Mikanime.TV  "}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("mikan valid domain expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := mikan.GetDomain(); got != "mikanime.tv" {
		t.Fatalf("mikan runtime domain not updated, got %q", got)
	}
	if err := database.DB.Where("key = ?", "MIKAN_DOMAIN").First(&mikanSetting).Error; err != nil || mikanSetting.Value != "mikanime.tv" {
		t.Fatalf("MIKAN_DOMAIN mismatch: err=%v value=%q", err, mikanSetting.Value)
	}

	// 3. Mikan: DB 中自定义 MIKAN_MIRROR_DOMAINS 也应允许切换
	if err := database.DB.Save(&database.Setting{Key: "MIKAN_MIRROR_DOMAINS", Value: "custom-mikan.example"}).Error; err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	srv.handleSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/mikan/select-mirror", strings.NewReader(`{"domain":"custom-mikan.example"}`)))
	if rec.Code != http.StatusOK || mikan.GetDomain() != "custom-mikan.example" {
		t.Fatalf("mikan custom configured mirror expected 200 & updated, got %d domain=%q", rec.Code, mikan.GetDomain())
	}

	// 4. Bangumi: 拒绝非法/未知域名，不修改 DB 或内存状态
	rec = httptest.NewRecorder()
	srv.handleBGMSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/bgm/select-mirror", strings.NewReader(`{"domain":"evil.example"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bgm unknown domain expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := bgm.MirrorDomains(); len(got) == 0 || got[0] != "api.bgm.tv" {
		t.Fatalf("bgm runtime mirrors mutated on error: %v", got)
	}
	var bgmSetting database.Setting
	if err := database.DB.Where("key = ?", "BGMTV_DOMAIN").First(&bgmSetting).Error; err == nil {
		t.Fatalf("BGMTV_DOMAIN should not be written on error, got %q", bgmSetting.Value)
	}

	// 5. Bangumi: 合法域名写入 DB 并将选中域名置顶热更新到运行时 Provider
	rec = httptest.NewRecorder()
	srv.handleBGMSelectMirror(rec, httptest.NewRequest(http.MethodPost, "/api/bgm/select-mirror", strings.NewReader(`{"domain":"  API.CHII.IN  "}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("bgm valid domain expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	mirrors := bgm.MirrorDomains()
	if len(mirrors) < 3 || mirrors[0] != "api.chii.in" {
		t.Fatalf("bgm runtime mirrors should prioritize api.chii.in, got %v", mirrors)
	}
	if err := database.DB.Where("key = ?", "BGMTV_DOMAIN").First(&bgmSetting).Error; err != nil || bgmSetting.Value != "api.chii.in" {
		t.Fatalf("BGMTV_DOMAIN mismatch: err=%v value=%q", err, bgmSetting.Value)
	}
}

func TestPhase66_Cloud115StrmExportAllSkippedRecordsStateWithoutRefresh(t *testing.T) {
	setupTestDB(t)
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

	t.Setenv("CLOUD115_ACCESS_TOKEN", "p66-fixture-token")

	cfg := cloud115.DefaultStrmConfig()
	cfg.Enabled = true
	cfg.OutputDir = outDir
	cfg.BasePrefix = "https://example.test/media"
	cfg.Overwrite = false
	cfg.RefreshMediaLibrary = true
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}

	client := mockCloud115StrmClient{
		tasks: []cloud115.Task{
			{InfoHash: "p66hash", FileID: "p66file", Name: "Show", Status: "completed"},
		},
		videos: map[string][]cloud115.CloudFile{
			"p66file": {
				{FileID: "v1", Name: "Show S01E01.mkv", CloudPath: "Show/Show S01E01.mkv"},
			},
		},
	}

	// 第一次导出生成 .strm 文件
	rec := httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"info_hash":"p66hash","file_id":"p66file","task_name":"Show"}`)), client, scope)
	if rec.Code != http.StatusOK {
		t.Fatalf("first export expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var first cloud115.StrmExportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.Generated != 1 || first.Failed != 0 {
		t.Fatalf("unexpected first export result: %+v", first)
	}

	// 清空自动导出记录后再次手动导出，触发全部跳过（幂等已存在）
	if err := database.DB.Where("key = ?", cloud115.SettingKeyStrmAutoState).Delete(&database.Setting{}).Error; err != nil {
		t.Fatal(err)
	}

	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"info_hash":"p66hash","file_id":"p66file","task_name":"Show"}`)), client, scope)
	if rec.Code != http.StatusOK {
		t.Fatalf("second export expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var res cloud115.StrmExportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Generated != 0 || res.Skipped != 1 || res.Failed != 0 {
		t.Fatalf("unexpected export result: %+v", res)
	}
	if res.MediaLibraryRefreshed {
		t.Fatal("all-skipped export must not trigger media library refresh")
	}

	st := loadCloud115StrmAutoState()
	key := cloud115.StrmTaskDedupKey(cloud115.Task{InfoHash: "p66hash", FileID: "p66file"})
	record, ok := st.Records[key]
	if !ok {
		t.Fatalf("expected StrmAutoState record for key %q, got %+v", key, st.Records)
	}
	if record.Status != cloud115.AutoRecordStatusExported || record.Skipped != 1 || record.Generated != 0 {
		t.Fatalf("unexpected recorded state: %+v", record)
	}
}
