package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
	"github.com/xiaoyueRX/Ani-Go/internal/update"
)

func TestPhase50_VersionAndUpdateHandlers(t *testing.T) {
	srv := &Server{version: ""}
	rec := httptest.NewRecorder()
	srv.handleGetVersion(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "v0.6.0") {
		t.Fatalf("expected default version v0.6.0, got %d %s", rec.Code, rec.Body.String())
	}

	orig := update.DefaultManager
	defer func() { update.DefaultManager = orig }()
	update.DefaultManager = nil

	rec = httptest.NewRecorder()
	srv.handleGetUpdateProgress(rec, httptest.NewRequest(http.MethodGet, "/api/update/progress", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for progress, got %d", rec.Code)
	}

}

func TestPhase50_PluginPanelAndRelayBranches(t *testing.T) {
	// activePanel with nil pluginManager -> 503
	srv := &Server{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/plugins/missing/credential", strings.NewReader(`{}`))
	req.SetPathValue("id", "missing")
	srv.handlePanelCredential(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil pluginManager, got %d", rec.Code)
	}

	// activePanel with empty pluginManager -> 404
	srv.pluginManager = plugin.NewManager(nil)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/plugins/missing/actions/run", strings.NewReader(`{}`))
	req.SetPathValue("id", "missing")
	req.SetPathValue("action", "run")
	srv.handlePanelAction(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown panel, got %d", rec.Code)
	}

	// decodeOptionalStrictJSON edge cases: nil body, EOF, extra trailing JSON, unknown field
	var dst struct{ Name string `json:"name"` }
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.Body = nil
	if has, err := decodeOptionalStrictJSON(httptest.NewRecorder(), req, &dst); has || err != nil {
		t.Fatalf("expected false,nil for nil body, got %v,%v", has, err)
	}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))
	if has, err := decodeOptionalStrictJSON(httptest.NewRecorder(), req, &dst); has || err != nil {
		t.Fatalf("expected false,nil for empty body, got %v,%v", has, err)
	}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"a"}{"extra":1}`))
	if has, err := decodeOptionalStrictJSON(httptest.NewRecorder(), req, &dst); has || err == nil {
		t.Fatalf("expected error for trailing JSON, got %v,%v", has, err)
	}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"unknown":1}`))
	if has, err := decodeOptionalStrictJSON(httptest.NewRecorder(), req, &dst); has || err == nil {
		t.Fatalf("expected error for unknown field, got %v,%v", has, err)
	}
}

func TestPhase50_RelayConfigAndCustomRegex(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// handleGetRelayConfig with empty DB
	rec := httptest.NewRecorder()
	srv.handleGetRelayConfig(rec, httptest.NewRequest(http.MethodGet, "/api/relay/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for relay config, got %d %s", rec.Code, rec.Body.String())
	}

	// handleTestCustomRegex: wrong method, bad json, empty title, valid title
	rec = httptest.NewRecorder()
	srv.handleTestCustomRegex(rec, httptest.NewRequest(http.MethodGet, "/api/settings/custom-regex/test", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleTestCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/test", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid json, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleTestCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/test", strings.NewReader(`{"title":"   "}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty title, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleTestCustomRegex(rec, httptest.NewRequest(http.MethodPost, "/api/settings/custom-regex/test", strings.NewReader(`{"title":"[Lilith-Raws] Frieren - 01 [Baha][WEB-DL][1080p][AVC AAC][CHT].mp4"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid title, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestPhase50_SettingsAndMirrorsBranches(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// effectiveDownloaders across transmission / aria2 / default
	tr := effectiveDownloaders(map[string]string{"DOWNLOADER_TYPE": "transmission"})
	if tr.QBittorrent.Host != "" || tr.Aria2.Host != "" {
		t.Fatalf("expected qb and aria2 cleared for transmission")
	}
	ar := effectiveDownloaders(map[string]string{"DOWNLOADER_TYPE": "aria2"})
	if ar.QBittorrent.Host != "" || ar.Transmission.Host != "" {
		t.Fatalf("expected qb and transmission cleared for aria2")
	}
	def := effectiveDownloaders(map[string]string{"DOWNLOADER_TYPE": "qbittorrent"})
	if def.Transmission.Host != "" || def.Aria2.Host != "" {
		t.Fatalf("expected transmission and aria2 cleared for qbittorrent")
	}

	// validatePollingIntervals error branches
	if err := validatePollingIntervals(map[string]string{"RSS_INTERVAL": "bad"}); err == nil {
		t.Fatal("expected error for invalid duration")
	}
	if err := validatePollingIntervals(map[string]string{"RSS_INTERVAL": "-5m"}); err == nil {
		t.Fatal("expected error for negative duration")
	}
	if err := validatePollingIntervals(map[string]string{"BACKUP_CRON": "not a cron"}); err == nil {
		t.Fatal("expected error for invalid BACKUP_CRON")
	}
	if err := validatePollingIntervals(map[string]string{"BACKUP_KEEP_COUNT": "0"}); err == nil {
		t.Fatal("expected error for zero BACKUP_KEEP_COUNT")
	}

	// getSettingValue missing & present
	if got := getSettingValue("PHASE50_MISSING"); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
	if err := database.DB.Create(&database.Setting{Key: "PHASE50_KEY", Value: "val50"}).Error; err != nil {
		t.Fatal(err)
	}
	if got := getSettingValue("PHASE50_KEY"); got != "val50" {
		t.Fatalf("expected val50, got %q", got)
	}

	// handleGenerateMCPToken
	rec := httptest.NewRecorder()
	srv.handleGenerateMCPToken(rec, httptest.NewRequest(http.MethodPost, "/api/mcp/token/generate", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "token") {
		t.Fatalf("expected 200 with token, got %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected no-store header")
	}

	// handleSelectMirror & handleBGMSelectMirror: invalid + disallowed + valid
	for _, tc := range []struct {
		name   string
		h      http.HandlerFunc
		domain string
	}{
		{name: "mikan", h: srv.handleSelectMirror, domain: "mikanime.tv"},
		{name: "bgm", h: srv.handleBGMSelectMirror, domain: "api.bangumi.tv"},
	} {
		rec = httptest.NewRecorder()
		tc.h(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s expected 400 for empty domain, got %d", tc.name, rec.Code)
		}
		rec = httptest.NewRecorder()
		tc.h(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"domain":"example.test"}`)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s expected 400 for disallowed domain, got %d", tc.name, rec.Code)
		}
		rec = httptest.NewRecorder()
		tc.h(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"domain":"`+tc.domain+`"}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200 for valid domain, got %d", tc.name, rec.Code)
		}
	}

	// handleTestMirrors with nil mikanSrc -> 503
	rec = httptest.NewRecorder()
	srv.handleTestMirrors(rec, httptest.NewRequest(http.MethodPost, "/api/mikan/test-mirrors", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil mikanSrc, got %d", rec.Code)
	}
}

func TestPhase50_GzipNotificationsAndCloud115Helpers(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// gzip content type helper
	if !isCompressibleContentType("") {
		t.Fatal("empty content type should be compressible")
	}
	if !isCompressibleContentType("application/json; charset=utf-8") {
		t.Fatal("json should be compressible")
	}
	if !isCompressibleContentType("text/plain") {
		t.Fatal("text/plain should be compressible")
	}
	if isCompressibleContentType("text/event-stream") {
		t.Fatal("SSE should not be compressible")
	}
	if isCompressibleContentType("image/png") {
		t.Fatal("image/png should not be compressible")
	}

	// handleGetNotificationStats & getTemplateManager fallback (nil notifyMgr)
	rec := httptest.NewRecorder()
	srv.handleGetNotificationStats(rec, httptest.NewRequest(http.MethodGet, "/api/notifications/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for notification stats, got %d %s", rec.Code, rec.Body.String())
	}
	if tm := srv.getTemplateManager(); tm == nil {
		t.Fatal("expected non-nil TemplateManager fallback")
	}

	// saveCloud115StrmAutoState + loadCloud115StrmAutoState round-trip
	st := cloud115.StrmAutoState{LastRefreshed: true, LastRefreshError: ""}
	srv.saveCloud115StrmAutoState(st)
	got := loadCloud115StrmAutoState()
	if !got.LastRefreshed {
		t.Fatalf("expected LastRefreshed=true after save/load round-trip")
	}

	// handleCloud115StrmConfig: GET, disallowed method, invalid JSON, invalid config, valid PUT
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmConfig(rec, httptest.NewRequest(http.MethodGet, "/api/cloud115/strm/config", nil), nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET strm config, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmConfig(rec, httptest.NewRequest(http.MethodDelete, "/api/cloud115/strm/config", nil), nil, nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for DELETE strm config, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmConfig(rec, httptest.NewRequest(http.MethodPut, "/api/cloud115/strm/config", strings.NewReader(`{`)), nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid JSON, got %d", rec.Code)
	}
	validCfg, _ := json.Marshal(cloud115.DefaultStrmConfig())
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmConfig(rec, httptest.NewRequest(http.MethodPut, "/api/cloud115/strm/config", bytes.NewReader(validCfg)), nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid PUT strm config, got %d %s", rec.Code, rec.Body.String())
	}

	// writeCloud115UpstreamError branches
	for _, tc := range []struct {
		err  error
		want int
	}{
		{cloud115.ErrUnauthorized, http.StatusUnprocessableEntity},
		{cloud115.ErrRateLimited, http.StatusTooManyRequests},
		{context.Canceled, http.StatusConflict},
		{errors.New("boom"), http.StatusBadGateway},
	} {
		rec = httptest.NewRecorder()
		writeCloud115UpstreamError(rec, tc.err)
		if rec.Code != tc.want {
			t.Fatalf("err=%v expected %d, got %d", tc.err, tc.want, rec.Code)
		}
	}
}

func TestPhase50_ExtendedNotificationsAndTemplates(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// handleTestNotify: invalid JSON
	rec := httptest.NewRecorder()
	srv.handleTestNotify(rec, httptest.NewRequest(http.MethodPost, "/api/notify/test", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad notify JSON, got %d", rec.Code)
	}

	// handleTestNotify: nil notifyMgr and empty channel -> success:false
	rec = httptest.NewRecorder()
	srv.handleTestNotify(rec, httptest.NewRequest(http.MethodPost, "/api/notify/test", strings.NewReader(`{}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":false`) {
		t.Fatalf("expected 200 success:false, got %d %s", rec.Code, rec.Body.String())
	}

	// testExtendedNotifier: unconfigured channels return descriptive errors without network I/O
	for _, ch := range []string{"bark", "serverchan", "discord", "slack", "gotify", "ntfy", "pushover", "email", "smtp", "matrix", "line", "whatsapp", "signal", "wechat", "unknown_channel"} {
		if err := srv.testExtendedNotifier(context.Background(), ch, "t", "m"); err == nil {
			t.Fatalf("expected error for unconfigured channel %s", ch)
		}
	}

	// handleListNotificationTemplates
	rec = httptest.NewRecorder()
	srv.handleListNotificationTemplates(rec, httptest.NewRequest(http.MethodGet, "/api/notifications/templates", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for list templates, got %d", rec.Code)
	}

	// handleUpdateNotificationTemplate error branches
	rec = httptest.NewRecorder()
	srv.handleUpdateNotificationTemplate(rec, httptest.NewRequest(http.MethodPut, "/api/notifications/templates", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad update template JSON, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateNotificationTemplate(rec, httptest.NewRequest(http.MethodPut, "/api/notifications/templates", strings.NewReader(`{"event_type":"   "}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty event_type, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateNotificationTemplate(rec, httptest.NewRequest(http.MethodPut, "/api/notifications/templates", strings.NewReader(`{"event_type":"download_completed","channel":"telegram","template":"{{.Bad"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid template syntax, got %d %s", rec.Code, rec.Body.String())
	}

	// handlePreviewNotificationTemplate error branches + valid render
	rec = httptest.NewRecorder()
	srv.handlePreviewNotificationTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/templates/preview", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad preview JSON, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handlePreviewNotificationTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/templates/preview", strings.NewReader(`{"template":"{{.Bad"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid preview template, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handlePreviewNotificationTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/templates/preview", strings.NewReader(`{"template":"hi {{.Title}}","sample_data":{"Title":"Ani"}}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "hi Ani") {
		t.Fatalf("expected 200 rendered preview, got %d %s", rec.Code, rec.Body.String())
	}

	// handleResetNotificationTemplate error branches + valid reset
	rec = httptest.NewRecorder()
	srv.handleResetNotificationTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/templates/reset", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad reset JSON, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleResetNotificationTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/templates/reset", strings.NewReader(`{"event_type":""}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty reset event_type, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleResetNotificationTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/templates/reset", strings.NewReader(`{"event_type":"download_completed","channel":"telegram"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid reset, got %d", rec.Code)
	}
}

func TestPhase50_SearchAndParseErrorBranches(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// handleSearchAnime
	rec := httptest.NewRecorder()
	srv.handleSearchAnime(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty search q, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleSearchAnime(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=frieren", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil multiSrc, got %d", rec.Code)
	}

	// handleMikanGroups
	rec = httptest.NewRecorder()
	srv.handleMikanGroups(rec, httptest.NewRequest(http.MethodGet, "/api/mikan/groups", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty bangumi_id, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleMikanGroups(rec, httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=123", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil mikanSrc, got %d", rec.Code)
	}

	// handleGetBangumiSubject
	rec = httptest.NewRecorder()
	srv.handleGetBangumiSubject(rec, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty subject id, got %d", rec.Code)
	}

	// handleParseTask
	rec = httptest.NewRecorder()
	srv.handleParseTask(rec, httptest.NewRequest(http.MethodGet, "/api/parse", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /api/parse, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleParseTask(rec, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{"input":"test"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil taskParser, got %d", rec.Code)
	}

	// handleSmartSearch
	rec = httptest.NewRecorder()
	srv.handleSmartSearch(rec, httptest.NewRequest(http.MethodGet, "/api/search/smart", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /api/search/smart, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleSmartSearch(rec, httptest.NewRequest(http.MethodPost, "/api/search/smart", strings.NewReader(`{"query":"test"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil smartAggregator, got %d", rec.Code)
	}
}

func TestPhase50_RelayTasksAndSettingsEdgeBranches(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// handleUpdateRelayConfig: empty body & invalid JSON
	rec := httptest.NewRecorder()
	srv.handleUpdateRelayConfig(rec, httptest.NewRequest(http.MethodPut, "/api/relay/config", strings.NewReader("")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty relay update, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateRelayConfig(rec, httptest.NewRequest(http.MethodPut, "/api/relay/config", strings.NewReader(`{"unknown":1}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown field, got %d", rec.Code)
	}

	// handleListRelayTasks: invalid limit / offset
	rec = httptest.NewRecorder()
	srv.handleListRelayTasks(rec, httptest.NewRequest(http.MethodGet, "/api/relay/tasks?limit=999", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid limit, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleListRelayTasks(rec, httptest.NewRequest(http.MethodGet, "/api/relay/tasks?offset=-1", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid offset, got %d", rec.Code)
	}

	// handleCancelRelayTask / handleRetryRelayTask invalid ID
	for _, fn := range []http.HandlerFunc{srv.handleCancelRelayTask, srv.handleRetryRelayTask} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/relay/tasks/0/action", nil)
		req.SetPathValue("id", "0")
		fn(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for id=0, got %d", rec.Code)
		}
	}

	// handleTriggerRelayScan invalid JSON
	rec = httptest.NewRecorder()
	srv.handleTriggerRelayScan(rec, httptest.NewRequest(http.MethodPost, "/api/relay/scan", strings.NewReader(`{"bad":1}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad scan JSON, got %d", rec.Code)
	}

	// handleChangePassword error branches
	rec = httptest.NewRecorder()
	srv.handleChangePassword(rec, httptest.NewRequest(http.MethodPost, "/api/user/password", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad password JSON, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleChangePassword(rec, httptest.NewRequest(http.MethodPost, "/api/user/password", strings.NewReader(`{"old_password":"","new_password":"123456"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty old_password, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleChangePassword(rec, httptest.NewRequest(http.MethodPost, "/api/user/password", strings.NewReader(`{"old_password":"oldpw1","new_password":"123"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short new_password, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleChangePassword(rec, httptest.NewRequest(http.MethodPost, "/api/user/password", strings.NewReader(`{"old_password":"samepw","new_password":"samepw"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for identical password, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleChangePassword(rec, httptest.NewRequest(http.MethodPost, "/api/user/password", strings.NewReader(`{"old_password":"oldpw1","new_password":"newpw1"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing claims, got %d", rec.Code)
	}

	// handleGetLogs with missing file
	srv.logPath = "/nonexistent-phase50-log-file.log"
	rec = httptest.NewRecorder()
	srv.handleGetLogs(rec, httptest.NewRequest(http.MethodGet, "/api/logs?lines=20", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("expected 200 total:0 for missing log, got %d %s", rec.Code, rec.Body.String())
	}

	// handleClearNotificationLogs invalid days param
	rec = httptest.NewRecorder()
	srv.handleClearNotificationLogs(rec, httptest.NewRequest(http.MethodDelete, "/api/notifications/logs?days=abc", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid days, got %d", rec.Code)
	}
}

func TestPhase50_WashAndSubscriptionsErrorBranches(t *testing.T) {
	// nil DB branches for wash handlers
	origDB := database.DB
	database.DB = nil
	srv := &Server{}
	for name, h := range map[string]http.HandlerFunc{
		"getConfig":    srv.handleGetWashConfig,
		"updateConfig": srv.handleUpdateWashConfig,
		"getSubWash":   srv.handleGetSubscriptionWash,
		"updSubWash":   srv.handleUpdateSubscriptionWash,
		"rstSubWash":   srv.handleResetSubscriptionWash,
	} {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("wash %s nil DB expected 503, got %d", name, rec.Code)
		}
	}
	// loadCloud115StrmAutoState / saveCloud115StrmAutoState / handleCloud115StrmConfig nil DB
	if got := loadCloud115StrmAutoState(); got.LastRefreshed {
		t.Fatal("expected zero state on nil DB")
	}
	srv.saveCloud115StrmAutoState(cloud115.StrmAutoState{LastRefreshed: true})

	database.DB = origDB
	setupTestDB(t)

	// wash invalid ID / not found / invalid JSON
	for name, h := range map[string]http.HandlerFunc{
		"getSubWash": srv.handleGetSubscriptionWash,
		"updSubWash": srv.handleUpdateSubscriptionWash,
		"rstSubWash": srv.handleResetSubscriptionWash,
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", strings.NewReader(`{}`))
		req.SetPathValue("id", "bad")
		h(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("wash %s bad id expected 400, got %d", name, rec.Code)
		}
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/", strings.NewReader(`{}`))
		req.SetPathValue("id", "99999")
		h(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("wash %s missing id expected 404, got %d", name, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	srv.handleUpdateWashConfig(rec, httptest.NewRequest(http.MethodPut, "/api/wash/config", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad wash config JSON, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/subscriptions/1/wash", strings.NewReader(`{`))
	req.SetPathValue("id", "1")
	srv.handleUpdateSubscriptionWash(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad sub wash JSON, got %d", rec.Code)
	}

	// handleBatchCreateSubscriptions: bad JSON, empty items, too many items, blank title, negative season
	rec = httptest.NewRecorder()
	srv.handleBatchCreateSubscriptions(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad batch JSON, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleBatchCreateSubscriptions(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch", strings.NewReader(`{"items":[]}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty batch items, got %d", rec.Code)
	}
	many := make([]map[string]any, 21)
	for i := range many {
		many[i] = map[string]any{"title_cn": "x"}
	}
	manyBody, _ := json.Marshal(map[string]any{"items": many})
	rec = httptest.NewRecorder()
	srv.handleBatchCreateSubscriptions(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch", bytes.NewReader(manyBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >20 batch items, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleBatchCreateSubscriptions(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch", strings.NewReader(`{"items":[{"title_cn":"  "},{"title_cn":"Neg","season":-1}]}`)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "季号不能为负数") {
		t.Fatalf("expected 200 with failed entries, got %d %s", rec.Code, rec.Body.String())
	}

	// handleListSubscriptions: deleted=true & enabled/completed filters
	rec = httptest.NewRecorder()
	srv.handleListSubscriptions(rec, httptest.NewRequest(http.MethodGet, "/api/subscriptions?deleted=true&enabled=true&completed=false", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for filtered deleted subscriptions, got %d", rec.Code)
	}

	// handleGetSubgroups on empty DB
	rec = httptest.NewRecorder()
	srv.handleGetSubgroups(rec, httptest.NewRequest(http.MethodGet, "/api/subgroups", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for subgroups, got %d", rec.Code)
	}

	// handleCreateSubscription: invalid JSON
	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad create sub JSON, got %d", rec.Code)
	}
}

type phase50BasicCloudClient struct{}

func (phase50BasicCloudClient) Add(context.Context, string, string) error { return nil }
func (phase50BasicCloudClient) List(context.Context, string, int) (cloud115.TaskPage, error) {
	return cloud115.TaskPage{}, nil
}

func TestPhase50_Cloud115StrmExportBranches(t *testing.T) {
	setupTestDB(t)
	mgr := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(mgr.StopAll)
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatal(err)
	}
	scope := mgr.GetPluginContext(plugin.Cloud115ID)
	srv := &Server{pluginManager: mgr}

	// Wrong method -> 405
	rec := httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodGet, "/api/plugins/cloud-115/strm/export", nil), mockCloud115StrmClient{}, scope)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}

	// Empty token -> 409
	t.Setenv("CLOUD115_ACCESS_TOKEN", "")
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{}`)), mockCloud115StrmClient{}, scope)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for empty token, got %d", rec.Code)
	}

	// Enable token via env
	t.Setenv("CLOUD115_ACCESS_TOKEN", "p50-fixture-token")

	// handleCloud115Tasks POST invalid JSON -> 400
	rec = httptest.NewRecorder()
	srv.handleCloud115Tasks(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/tasks", strings.NewReader(`{`)), mockCloud115StrmClient{}, scope)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad magnet JSON, got %d", rec.Code)
	}

	// Client without collector interface -> 503
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{}`)), phase50BasicCloudClient{}, scope)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for non-collector client, got %d", rec.Code)
	}

	client := mockCloud115StrmClient{
		tasks: []cloud115.Task{
			{InfoHash: "aaa", Status: "running", Name: "Running"},
			{InfoHash: "bbb", Status: "completed", FileID: "", Name: "NoFileID"},
		},
		videos: map[string][]cloud115.CloudFile{},
	}

	// Invalid JSON -> 400
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{`)), client, scope)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad export JSON, got %d", rec.Code)
	}

	// Missing file_id and info_hash -> 400
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{}`)), client, scope)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing identifiers, got %d", rec.Code)
	}

	// Disabled config without dry_run -> 409
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"file_id":"f1"}`)), client, scope)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for disabled strm config, got %d", rec.Code)
	}

	// Persist valid StrmConfig so dry_run reaches task lookup & video collection branches
	p50Strm := cloud115.DefaultStrmConfig()
	p50Strm.OutputDir = t.TempDir()
	p50Strm.BasePrefix = "https://example.test/media"
	p50Raw, _ := json.Marshal(p50Strm)
	_ = database.DB.Create(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(p50Raw)}).Error

	// DryRun with uncompleted task by info_hash -> 409
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"info_hash":"aaa","dry_run":true}`)), client, scope)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for uncompleted task, got %d", rec.Code)
	}

	// DryRun with unknown info_hash -> 404
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"info_hash":"zzz","dry_run":true}`)), client, scope)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown task, got %d: %s", rec.Code, rec.Body.String())
	}

	// DryRun with completed task lacking file_id -> 409
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"info_hash":"bbb","dry_run":true}`)), client, scope)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for empty file_id, got %d", rec.Code)
	}

	// DryRun with direct file_id and empty videos -> 200
	rec = httptest.NewRecorder()
	srv.handleCloud115StrmExport(rec, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"file_id":"empty-dir","dry_run":true}`)), client, scope)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("expected 200 total:0, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestPhase50_BangumiOAuthAndSettingsUpdateBranches(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// Bangumi OAuth link: missing client ID -> 400
	t.Setenv("BANGUMI_CLIENT_ID", "")
	rec := httptest.NewRecorder()
	srv.handleBangumiAuthLink(rec, httptest.NewRequest(http.MethodGet, "/api/auth/bangumi/link", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without client id, got %d", rec.Code)
	}

	// With client ID but no claims -> 401
	t.Setenv("BANGUMI_CLIENT_ID", "bgm-test-client")
	rec = httptest.NewRecorder()
	srv.handleBangumiAuthLink(rec, httptest.NewRequest(http.MethodGet, "/api/auth/bangumi/link", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without claims, got %d", rec.Code)
	}

	// Bangumi OAuth callback: missing code -> 400, invalid session -> 400
	rec = httptest.NewRecorder()
	srv.handleBangumiAuthCallback(rec, httptest.NewRequest(http.MethodGet, "/api/auth/bangumi/callback", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing code, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleBangumiAuthCallback(rec, httptest.NewRequest(http.MethodGet, "/api/auth/bangumi/callback?code=abc&state=bad", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid oauth state, got %d", rec.Code)
	}

	// handleUpdateSettings error branches
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad settings JSON, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"settings":{}}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty settings, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleUpdateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"settings":{"RSS_INTERVAL":"invalid"}}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid interval, got %d", rec.Code)
	}

	// handleGetSettings with MCP_TOKEN & sensitive key masking
	_ = database.DB.Create(&database.Setting{Key: "MCP_TOKEN", Value: "secret-mcp"}).Error
	_ = database.DB.Create(&database.Setting{Key: "DISCORD_WEBHOOK", Value: "https://example.test/hook"}).Error
	rec = httptest.NewRecorder()
	srv.handleGetSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"MCP_TOKEN_CONFIGURED":"true"`) || strings.Contains(rec.Body.String(), "secret-mcp") {
		t.Fatalf("unexpected settings response: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPhase50_AvatarGzipAndSubscriptionValidation(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	rec := httptest.NewRecorder()
	srv.handleUploadAvatar(rec, httptest.NewRequest(http.MethodPost, "/api/user/avatar", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without claims, got %d", rec.Code)
	}

	ctx := context.WithValue(context.Background(), "claims", &auth.Claims{Username: "admin"})
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/user/avatar", strings.NewReader("not-multipart")).WithContext(ctx)
	srv.handleUploadAvatar(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-multipart avatar, got %d", rec.Code)
	}

	var mb bytes.Buffer
	mb.WriteString("--b50\r\nContent-Disposition: form-data; name=\"other\"\r\n\r\nhi\r\n--b50--\r\n")
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/user/avatar", &mb).WithContext(ctx)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b50")
	srv.handleUploadAvatar(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing avatar field, got %d", rec.Code)
	}

	mb.Reset()
	mb.WriteString("--b50\r\nContent-Disposition: form-data; name=\"avatar\"; filename=\"x.png\"\r\nContent-Type: image/png\r\n\r\nnot-a-png\r\n--b50--\r\n")
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/user/avatar", &mb).WithContext(ctx)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b50")
	srv.handleUploadAvatar(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid image content, got %d", rec.Code)
	}

	for name, h := range map[string]http.HandlerFunc{
		"get":    srv.handleGetSubscription,
		"update": srv.handleUpdateSubscription,
		"delete": srv.handleDeleteSubscription,
	} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetPathValue("id", "abc")
		h(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("sub %s bad id expected 400, got %d", name, rec.Code)
		}
	}

	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(`{"title_cn":""}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty title_cn, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(`{"title_cn":"BadURL","rss_url":"ftp://example.test/rss"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-http rss_url, got %d", rec.Code)
	}

	if u, err := validateOptionalHTTPURL("  "); err != nil || u != "" {
		t.Fatalf("expected empty,nil got %q,%v", u, err)
	}
	if _, err := validateOptionalHTTPURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected error for javascript URL")
	}
	if u, err := validateOptionalHTTPURL("https://example.test/feed.xml"); err != nil || u == "" {
		t.Fatalf("expected valid URL, got %q,%v", u, err)
	}

	h := gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	for _, p := range []string{"/api/events/stream", "/mcp", "/api/proxy/image", "/api/backup/download/x.zip"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		h.ServeHTTP(rec, req)
		if rec.Header().Get("Content-Encoding") == "gzip" {
			t.Fatalf("path %s should bypass gzip", p)
		}
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/version", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip encoding for JSON response")
	}

	rec = httptest.NewRecorder()
	srv.handleCreateSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions", strings.NewReader(`{"title_cn":"Phase50 Anime","season":1,"subgroup_name":"LoliHouse"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid create sub, got %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions/1", nil)
	req.SetPathValue("id", "1")
	srv.handleGetSubscription(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for get sub, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/subscriptions/1", nil)
	req.SetPathValue("id", "1")
	srv.handleDeleteSubscription(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for delete sub, got %d", rec.Code)
	}
}
