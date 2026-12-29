package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

// --- 1. settings.go: sensitiveSetting, internalPluginSetting, configuredDownloaders, settingValues, applySettings ---

func TestPhase62SettingsHelpers(t *testing.T) {
	setupTestDB(t)

	for _, k := range []string{"QB_PASSWORD", "AI_API_KEY", "TMDB_API_KEY", "PROXY_SECRET", "NOTIFY_WEBHOOK", "MCP_TOKEN"} {
		if !sensitiveSetting(k) {
			t.Errorf("sensitiveSetting(%q) = false, want true", k)
		}
	}
	if sensitiveSetting("THEME_MODE") {
		t.Errorf("sensitiveSetting(THEME_MODE) = true, want false")
	}

	if !internalPluginSetting("custom_plugins") || !internalPluginSetting("plugin_status") {
		t.Errorf("expected custom_plugins and plugin_status to be internalPluginSetting")
	}
	if internalPluginSetting("QB_URL") {
		t.Errorf("internalPluginSetting(QB_URL) = true, want false")
	}

	dlCfg := configuredDownloaders(map[string]string{
		"DOWNLOADER_DEFAULT": "transmission",
		"TRANSMISSION_URL":   "http://127.0.0.1:9091/transmission/rpc",
	})
	if !strings.EqualFold(dlCfg.Default, "transmission") {
		t.Fatalf("configuredDownloaders default=%q, want transmission", dlCfg.Default)
	}

	// applySettings + settingValues round-trip (skips internal/protected keys and preserves non-empty sensitive values when blank)
	if err := database.DB.Create(&database.Setting{Key: "QB_PASSWORD", Value: "existing-secret"}).Error; err != nil {
		t.Fatal(err)
	}
	appliedCfg, changed, err := applySettings(database.DB, map[string]string{
		"QB_HOST":        "http://127.0.0.1:8082",
		"QB_PASSWORD":    "", // should NOT overwrite existing non-empty sensitive value
		"custom_plugins": "ignored",
		"JWT_SECRET":     "ignored",
		"RSS_INTERVAL":   "15",
	})
	if err != nil {
		t.Fatalf("applySettings failed: %v", err)
	}
	if !changed || appliedCfg.QBittorrent.Host == "" {
		t.Fatalf("expected changed=true and QB Host set, got changed=%v cfg=%+v", changed, appliedCfg)
	}
	vals, err := settingValues(database.DB)
	if err != nil {
		t.Fatalf("settingValues failed: %v", err)
	}
	if vals["QB_PASSWORD"] != "existing-secret" {
		t.Fatalf("expected blank sensitive update to preserve existing secret, got %q", vals["QB_PASSWORD"])
	}
	if vals["custom_plugins"] != "" || vals["JWT_SECRET"] != "" {
		t.Fatalf("expected internal/protected settings skipped, got %+v", vals)
	}
}

// --- 2. qb_health.go: handleQBHealth, handleScanOrphanTorrents, handleCleanupOrphanTorrents, writeOrphanError ---

func TestPhase62QBHealthAndOrphans(t *testing.T) {
	setupTestDB(t)

	// writeOrphanError status mapping
	for _, tc := range []struct {
		err  error
		code int
	}{
		{downloader.ErrInvalidCleanupRequest, http.StatusBadRequest},
		{downloader.ErrDownloaderDisconnected, http.StatusConflict},
		{downloader.ErrDownloaderUnavailable, http.StatusServiceUnavailable},
		{downloader.ErrDatabaseUnavailable, http.StatusServiceUnavailable},
		{errors.New("generic failure"), http.StatusBadGateway},
	} {
		w := httptest.NewRecorder()
		writeOrphanError(w, tc.err)
		if w.Code != tc.code {
			t.Errorf("writeOrphanError(%v) = %d, want %d", tc.err, w.Code, tc.code)
		}
	}

	// No downloader configured -> 503 on health and scan
	sEmpty := newTestServer()
	wHealthEmpty := httptest.NewRecorder()
	sEmpty.handleQBHealth(wHealthEmpty, httptest.NewRequest(http.MethodGet, "/api/downloads/qb/health", nil))
	if wHealthEmpty.Code != http.StatusServiceUnavailable {
		t.Fatalf("handleQBHealth without downloader: %d %s", wHealthEmpty.Code, wHealthEmpty.Body.String())
	}
	wScanEmpty := httptest.NewRecorder()
	sEmpty.handleScanOrphanTorrents(wScanEmpty, httptest.NewRequest(http.MethodGet, "/api/downloads/orphans", nil))
	if wScanEmpty.Code != http.StatusServiceUnavailable {
		t.Fatalf("handleScanOrphanTorrents without downloader: %d, want 503", wScanEmpty.Code)
	}

	// With stub downloader returning 1 tracked and 1 orphan torrent
	oldTime := time.Now().Add(-2 * time.Hour).UTC()
	hTracked := strings.Repeat("1", 40)
	hOrphan := strings.Repeat("2", 40)
	sub := seedSubscription(t, database.Subscription{TitleCN: "QB健康测试", Season: 1})
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		TorrentHash:    hTracked,
		Status:         "downloading",
	}).Error; err != nil {
		t.Fatal(err)
	}

	stub := &qbHealthAPIStub{
		category: "ani-go",
		version:  "v5.3.1",
		snap: core.QBTransferSnapshot{
			ConnectionStatus: "connected",
			DHTNodes:         64,
			DownloadSpeed:    1024,
			UploadSpeed:      512,
		},
		tasks: []core.DownloadTask{
			{Hash: hTracked, Name: "Tracked Ep01", Status: "downloading", Category: "ani-go", AddedAt: &oldTime},
			{Hash: hOrphan, Name: "Orphan Ep99", Status: "stoppedDL", Category: "ani-go", AddedAt: &oldTime},
		},
	}
	s := &Server{
		downloader: downloader.NewDynamicDownloader(stub),
	}

	// handleQBHealth OK
	wHealth := httptest.NewRecorder()
	s.handleQBHealth(wHealth, httptest.NewRequest(http.MethodGet, "/api/downloads/qb/health", nil))
	if wHealth.Code != http.StatusOK || !strings.Contains(wHealth.Body.String(), "v5.3.1") {
		t.Fatalf("handleQBHealth: %d %s", wHealth.Code, wHealth.Body.String())
	}

	// handleScanOrphanTorrents OK -> finds hOrphan
	wScan := httptest.NewRecorder()
	s.handleScanOrphanTorrents(wScan, httptest.NewRequest(http.MethodGet, "/api/downloads/orphans", nil))
	if wScan.Code != http.StatusOK || !strings.Contains(wScan.Body.String(), hOrphan) {
		t.Fatalf("handleScanOrphanTorrents: %d %s", wScan.Code, wScan.Body.String())
	}

	// handleCleanupOrphanTorrents: invalid JSON -> 400
	wBad := httptest.NewRecorder()
	s.handleCleanupOrphanTorrents(wBad, httptest.NewRequest(http.MethodPost, "/api/downloads/orphans/cleanup", strings.NewReader("{bad")))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("handleCleanupOrphanTorrents bad json: %d, want 400", wBad.Code)
	}

	// handleCleanupOrphanTorrents: valid orphan hash -> 200
	wClean := httptest.NewRecorder()
	body := fmt.Sprintf(`{"dry_run":false,"hashes":[%q],"delete_files":false}`, hOrphan)
	s.handleCleanupOrphanTorrents(wClean, httptest.NewRequest(http.MethodPost, "/api/downloads/orphans/cleanup", strings.NewReader(body)))
	if wClean.Code != http.StatusOK {
		t.Fatalf("handleCleanupOrphanTorrents valid: %d %s", wClean.Code, wClean.Body.String())
	}
	if len(stub.deleted) != 1 || stub.deleted[0] != hOrphan {
		t.Fatalf("expected %s deleted, got %v", hOrphan, stub.deleted)
	}
}

// --- 3. plugin_panel.go: panelRequestContext, servePanelCredential, writePanelStorageError, runPanelAction ---

func TestPhase62PluginPanelHelpers(t *testing.T) {
	setupTestDB(t)

	for _, tc := range []struct {
		err  error
		code int
	}{
		{plugin.ErrPanelInactive, http.StatusConflict},
		{errors.New("db failure"), http.StatusInternalServerError},
	} {
		w := httptest.NewRecorder()
		writePanelStorageError(w, tc.err)
		if w.Code != tc.code {
			t.Errorf("writePanelStorageError(%v) = %d, want %d", tc.err, w.Code, tc.code)
		}
	}

	m := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(m.StopAll)
	info := testPanelManifest("phase62-panel")
	if err := m.AddOrUpdatePlugin(info); err != nil {
		t.Fatal(err)
	}
	gotInfo, scope, ok := m.PanelSnapshot(info.ID)
	if !ok {
		t.Fatal("PanelSnapshot returned !ok")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/plugins/phase62-panel/panel/credential", nil)
	pctx, cancel := panelRequestContext(req, scope)
	if pctx == nil {
		t.Fatal("panelRequestContext returned nil context")
	}
	cancel()

	s := &Server{pluginManager: m}

	wGet := httptest.NewRecorder()
	s.servePanelCredential(wGet, httptest.NewRequest(http.MethodGet, "/cred", nil), gotInfo.URL, scope, true)
	if wGet.Code != http.StatusOK || !strings.Contains(wGet.Body.String(), `"source":"none"`) {
		t.Fatalf("servePanelCredential GET: %d %s", wGet.Code, wGet.Body.String())
	}

	wMismatch := httptest.NewRecorder()
	s.servePanelCredential(wMismatch, httptest.NewRequest(http.MethodPut, "/cred", strings.NewReader(`{"access_token":"tok-1","expected_url":"https://wrong.example"}`)), gotInfo.URL, scope, true)
	if wMismatch.Code != http.StatusConflict {
		t.Fatalf("servePanelCredential PUT mismatch: %d, want 409", wMismatch.Code)
	}

	wPut := httptest.NewRecorder()
	s.servePanelCredential(wPut, httptest.NewRequest(http.MethodPut, "/cred", strings.NewReader(`{"access_token":"tok-valid","expected_url":"https://panel.example/action"}`)), gotInfo.URL, scope, true)
	if wPut.Code != http.StatusOK {
		t.Fatalf("servePanelCredential PUT valid: %d %s", wPut.Code, wPut.Body.String())
	}

	wBadReq := httptest.NewRecorder()
	s.servePanelCredential(wBadReq, httptest.NewRequest(http.MethodPut, "/cred", strings.NewReader(`{"access_token":"tok"}`)), gotInfo.URL, scope, true)
	if wBadReq.Code != http.StatusBadRequest {
		t.Fatalf("servePanelCredential PUT missing expected_url: %d, want 400", wBadReq.Code)
	}

	scope.SetService(plugin.PanelService, panelRunFunc(func(_ context.Context, act plugin.PanelAction, token, input string, page int) (plugin.PanelResult, error) {
		return plugin.PanelResult{Message: fmt.Sprintf("%s:%s:%d", act.ID, input, page)}, nil
	}))
	wAct := httptest.NewRecorder()
	s.runPanelAction(wAct, httptest.NewRequest(http.MethodPost, "/act", strings.NewReader(`{"input":"hello"}`)), gotInfo, scope, gotInfo.Panel.Actions[0])
	if wAct.Code != http.StatusOK || !strings.Contains(wAct.Body.String(), "send:hello:1") {
		t.Fatalf("runPanelAction: %d %s", wAct.Code, wAct.Body.String())
	}

	wDel := httptest.NewRecorder()
	s.servePanelCredential(wDel, httptest.NewRequest(http.MethodDelete, "/cred", nil), gotInfo.URL, scope, true)
	if wDel.Code != http.StatusOK {
		t.Fatalf("servePanelCredential DELETE: %d %s", wDel.Code, wDel.Body.String())
	}
}

// --- 4. episode_review.go: parseReviewConfirmation, currentReviewSource, handleRetryOrganization ---

func TestPhase62EpisodeReviewHelpers(t *testing.T) {
	setupTestDB(t)

	if conf, kind, ok := parseReviewConfirmation(strings.NewReader("")); !ok || kind != "" || conf.Season != nil || conf.Number != nil || conf.ConfirmMovie != nil {
		t.Fatalf("empty body should succeed unassigned: %+v kind=%q ok=%v", conf, kind, ok)
	}
	if conf, kind, ok := parseReviewConfirmation(strings.NewReader(`{"season":1,"number":3}`)); !ok || kind != database.ReviewEpisodeIdentity || conf.Season == nil || *conf.Season != 1 || conf.Number == nil || *conf.Number != 3 {
		t.Fatalf("valid confirmation failed: %+v kind=%q ok=%v", conf, kind, ok)
	}
	if conf, kind, ok := parseReviewConfirmation(strings.NewReader(`{"confirm_movie":true}`)); !ok || kind != database.ReviewMovieSelection || conf.ConfirmMovie == nil || !*conf.ConfirmMovie {
		t.Fatalf("valid confirm_movie failed: %+v kind=%q ok=%v", conf, kind, ok)
	}
	if _, _, ok := parseReviewConfirmation(strings.NewReader(`{"season":1}`)); ok {
		t.Fatal("partial season without number should fail")
	}
	if _, _, ok := parseReviewConfirmation(strings.NewReader(`{"season":-1,"number":1}`)); ok {
		t.Fatal("negative season should fail")
	}

	ep := database.Episode{SourceFile: "dir/video.mkv"}
	path := bindReviewedFile(t, &ep, database.ReviewEpisodeIdentity)
	if !currentReviewSource(ep) {
		t.Fatal("currentReviewSource should return true for matching file")
	}
	epWrongSize := ep
	epWrongSize.FileSize++
	if currentReviewSource(epWrongSize) {
		t.Fatal("currentReviewSource should return false when file size mismatches")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if currentReviewSource(ep) {
		t.Fatal("currentReviewSource should return false after file removed")
	}

	s := newTestServer()
	wBadID := webRequest(s, http.MethodPost, "/api/episodes/notanumber/retry-organize", "")
	if wBadID.Code != http.StatusBadRequest {
		t.Fatalf("invalid episode id: %d, want 400", wBadID.Code)
	}
	wMissing := webRequest(s, http.MethodPost, "/api/episodes/999999/retry-organize", "")
	if wMissing.Code != http.StatusNotFound {
		t.Fatalf("missing episode id: %d, want 404", wMissing.Code)
	}
}

// --- 5. episodes.go: updateEpisodeProgress, deleteOwnedFiles, deleteSubscriptions ---

func TestPhase62EpisodesAndDeletion(t *testing.T) {
	setupTestDB(t)

	sub := seedSubscription(t, database.Subscription{TitleCN: "删除测试番", Season: 1, AnimeType: "tv"})
	dir := t.TempDir()
	mediaFile := filepath.Join(dir, "ep01.mkv")
	if err := os.WriteFile(mediaFile, []byte("media"), 0600); err != nil {
		t.Fatal(err)
	}

	epHash := strings.Repeat("a", 40)
	ep := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Status:         "organized",
		TorrentHash:    epHash,
		FinalPath:      mediaFile,
	}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	if err := updateEpisodeProgress(database.DB, sub.ID); err != nil {
		t.Fatalf("updateEpisodeProgress failed: %v", err)
	}
	var updatedSub database.Subscription
	if err := database.DB.First(&updatedSub, sub.ID).Error; err != nil || updatedSub.CurrentEpisodes != 1 {
		t.Fatalf("expected CurrentEpisodes=1, got %+v err=%v", updatedSub, err)
	}

	sNoDL := newTestServer()
	if fail := sNoDL.deleteOwnedFiles(context.Background(), []database.Episode{ep}, func(ids []uint) error { return nil }); fail == nil || fail.status != http.StatusConflict {
		t.Fatalf("expected 409 when downloader unavailable, got %+v", fail)
	}

	dlStub := &qbHealthAPIStub{category: "ani-go"}
	s := &Server{
		downloader: downloader.NewDynamicDownloader(dlStub),
	}
	var removedIDs []uint
	if fail := s.deleteOwnedFiles(context.Background(), []database.Episode{ep}, func(ids []uint) error {
		removedIDs = append(removedIDs, ids...)
		return database.DB.Delete(&database.Episode{}, ids).Error
	}); fail != nil {
		t.Fatalf("deleteOwnedFiles failed: %+v", fail)
	}
	if len(removedIDs) != 1 || removedIDs[0] != ep.ID {
		t.Fatalf("expected removedIDs=[%d], got %v", ep.ID, removedIDs)
	}
	if len(dlStub.deleted) != 1 || dlStub.deleted[0] != epHash {
		t.Fatalf("expected downloader.Delete called with %s, got %v", epHash, dlStub.deleted)
	}

	sub2 := seedSubscription(t, database.Subscription{TitleCN: "待删订阅2", Season: 1, AnimeType: "tv"})
	deletedCount, fail := s.deleteSubscriptions(context.Background(), []uint{sub.ID, sub2.ID}, false)
	if fail != nil {
		t.Fatalf("deleteSubscriptions failed: %+v", fail)
	}
	if deletedCount != 2 {
		t.Fatalf("expected 2 deleted subscriptions, got %d", deletedCount)
	}
}
