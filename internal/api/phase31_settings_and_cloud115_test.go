package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"gorm.io/gorm/clause"
)

func TestPhase31_ClearBGMTVUserTokenResetsMemoryAndStatus(t *testing.T) {
	setupTestDB(t)
	var bgmCalls atomic.Int32
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bgmCalls.Add(1)
		if r.Header.Get("Authorization") != "Bearer tok-live-clear" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":9,"username":"clearuser","nickname":"测试清除"}`))
	}))
	defer bgmSrv.Close()

	provider := metadata.NewBGMTVProvider("", []string{bgmSrv.URL})
	srv := &Server{md: provider}

	// 1. Set valid token
	w := webRequest(srv, http.MethodPut, "/api/settings", `{"settings":{"BGMTV_USER_TOKEN":"tok-live-clear","BGMTV_MIRROR_DOMAINS":"`+bgmSrv.URL+`"}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("set token failed: %d %s", w.Code, w.Body.String())
	}
	var resp1 struct {
		BGMTokenStatus mediasync.BGMTokenStatus `json:"bgm_token_status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp1); err != nil || resp1.BGMTokenStatus.Status != mediasync.BGMTokenStatusValid {
		t.Fatalf("expected valid token status, got %+v err=%v", resp1, err)
	}

	// 2. Clear BGMTV_USER_TOKEN via PUT /api/settings -> must clear in-memory provider token and switch to unconfigured
	callsBeforeClear := bgmCalls.Load()
	w = webRequest(srv, http.MethodPut, "/api/settings", `{"settings":{"BGMTV_USER_TOKEN":"   "}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("clear token failed: %d %s", w.Code, w.Body.String())
	}
	var resp2 struct {
		BGMTokenStatus mediasync.BGMTokenStatus `json:"bgm_token_status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp2); err != nil || resp2.BGMTokenStatus.Status != mediasync.BGMTokenStatusUnconfigured {
		t.Fatalf("expected unconfigured after clearing token, got %+v err=%v", resp2, err)
	}
	if bgmCalls.Load() != callsBeforeClear {
		t.Fatalf("expected no upstream BGM call when token cleared, calls before=%d after=%d", callsBeforeClear, bgmCalls.Load())
	}
}

func TestPhase31_Cloud115StrmExportRefreshStateMutualExclusion(t *testing.T) {
	setupTestDB(t)
	t.Setenv("CLOUD115_ACCESS_TOKEN", "fixture-token")

	var refreshFail atomic.Bool
	refreshSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refreshFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("library down"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer refreshSrv.Close()

	mgr := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(mgr.StopAll)
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatal(err)
	}
	mock := mockCloud115StrmClient{
		tasks: []cloud115.Task{{
			InfoHash: "1111111111111111111111111111111111111111",
			Name:     "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
			Status:   "completed",
			Progress: 100,
			FileID:   "file-p31",
		}},
		videos: map[string][]cloud115.CloudFile{
			"file-p31": {{
				FileID:    "file-p31",
				Name:      "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				PickCode:  "pcp31",
				SHA1:      "shap31",
				CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
			}},
		},
	}
	mgr.GetPluginContext(plugin.Cloud115ID).SetService(plugin.Cloud115Service, mock)

	for _, kv := range [][2]string{
		{mediasync.SettingAdapter, string(mediasync.AdapterJellyfin)},
		{mediasync.SettingURL, refreshSrv.URL},
		{mediasync.SettingToken, "jf-key"},
		{mediasync.SettingUserID, "u1"},
	} {
		_ = database.DB.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&database.Setting{Key: kv[0], Value: kv[1]}).Error
	}

	rawCfg, _ := json.Marshal(cloud115.StrmConfig{
		Enabled:             true,
		Preset:              cloud115.StrmPresetLocalMount,
		BasePrefix:          "/mnt/115",
		StripPrefix:         "/云下载",
		OutputDir:           filepath.Join(t.TempDir(), "strm"),
		Overwrite:           true,
		RefreshMediaLibrary: true,
	})
	_ = database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(rawCfg)}).Error

	org := organizer.New(
		"{title_cn}/Season {season}/{title_cn} S{season:02}E{ep:02}{ext}",
		"{title_cn}/{title_cn}{ext}",
		"{title_cn}/Specials/{title_cn} S00E{ep:02}{ext}",
		t.TempDir(), t.TempDir(), true, nil, t.TempDir(),
	)
	mux := http.NewServeMux()
	(&Server{pluginManager: mgr, organizer: org, taskParser: parser.NewRegexParser()}).registerRoutes(mux)

	exportOnce := func() {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export",
			strings.NewReader(`{"info_hash":"1111111111111111111111111111111111111111","dry_run":false}`))
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("export failed: %d %s", w.Code, w.Body.String())
		}
	}

	// Succeed -> Fail must reset LastRefreshed=false while setting LastRefreshError
	refreshFail.Store(false)
	exportOnce()
	stOk := loadCloud115StrmAutoState()
	if !stOk.LastRefreshed || stOk.LastRefreshError != "" {
		t.Fatalf("after success expected refreshed=true err='', got %+v", stOk)
	}

	refreshFail.Store(true)
	exportOnce()
	stFail := loadCloud115StrmAutoState()
	if stFail.LastRefreshed || stFail.LastRefreshError == "" {
		t.Fatalf("after failure expected refreshed=false err!='', got %+v", stFail)
	}

	// Fail -> Succeed must clear LastRefreshError and set LastRefreshed=true
	refreshFail.Store(false)
	exportOnce()
	stRecovered := loadCloud115StrmAutoState()
	if !stRecovered.LastRefreshed || stRecovered.LastRefreshError != "" {
		t.Fatalf("after recovery expected refreshed=true err='', got %+v", stRecovered)
	}
}
