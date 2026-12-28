package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/relay"
)

func TestPhase36_RelayHandlersAndErrorsOffline(t *testing.T) {
	setupPhase36APIDB(t)
	s := &Server{}

	// writeRelayError all branches
	errCases := []struct {
		err  error
		want int
	}{
		{relay.ErrInvalidConfig, http.StatusBadRequest},
		{relay.ErrNotConfigured, http.StatusBadRequest},
		{relay.ErrTaskNotFound, http.StatusNotFound},
		{relay.ErrInvalidTransition, http.StatusConflict},
		{relay.ErrConcurrencyLimitReached, http.StatusConflict},
		{relay.ErrDownloaderUnavailable, http.StatusServiceUnavailable},
		{relay.ErrDatabaseUnavailable, http.StatusServiceUnavailable},
		{errors.New("other"), http.StatusBadGateway},
	}
	for _, tc := range errCases {
		r := httptest.NewRecorder()
		writeRelayError(r, tc.err)
		if r.Code != tc.want {
			t.Fatalf("writeRelayError(%v) = %d, want %d", tc.err, r.Code, tc.want)
		}
	}

	// handleListRelayTasks validation & happy path
	r1 := httptest.NewRecorder()
	s.handleListRelayTasks(r1, httptest.NewRequest(http.MethodGet, "/api/relay/tasks?limit=0", nil))
	if r1.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for limit=0, got %d", r1.Code)
	}
	r2 := httptest.NewRecorder()
	s.handleListRelayTasks(r2, httptest.NewRequest(http.MethodGet, "/api/relay/tasks?offset=-5", nil))
	if r2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for offset=-5, got %d", r2.Code)
	}
	r3 := httptest.NewRecorder()
	s.handleListRelayTasks(r3, httptest.NewRequest(http.MethodGet, "/api/relay/tasks?status=all&limit=10&offset=0", nil))
	if r3.Code != http.StatusOK {
		t.Fatalf("expected 200 for list relay tasks, got %d: %s", r3.Code, r3.Body.String())
	}

	// handleTriggerRelayScan bad JSON + unavailable downloader
	r4 := httptest.NewRecorder()
	s.handleTriggerRelayScan(r4, httptest.NewRequest(http.MethodPost, "/api/relay/scan", strings.NewReader("{bad")))
	if r4.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad scan json, got %d", r4.Code)
	}
	r5 := httptest.NewRecorder()
	s.handleTriggerRelayScan(r5, httptest.NewRequest(http.MethodPost, "/api/relay/scan", strings.NewReader(`{}`)))
	if r5.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for scan without downloader, got %d", r5.Code)
	}

	// handleCancelRelayTask / handleRetryRelayTask invalid ID & not found
	for _, fn := range []http.HandlerFunc{s.handleCancelRelayTask, s.handleRetryRelayTask} {
		reqBad := httptest.NewRequest(http.MethodPost, "/api/relay/tasks/abc/cancel", nil)
		reqBad.SetPathValue("id", "abc")
		rb := httptest.NewRecorder()
		fn(rb, reqBad)
		if rb.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad id, got %d", rb.Code)
		}
		reqNF := httptest.NewRequest(http.MethodPost, "/api/relay/tasks/99999/cancel", nil)
		reqNF.SetPathValue("id", "99999")
		rnf := httptest.NewRecorder()
		fn(rnf, reqNF)
		if rnf.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for missing id, got %d", rnf.Code)
		}
	}
}

func TestPhase36_PasswordAndMCPTokenAndParseTaskOffline(t *testing.T) {
	setupPhase36APIDB(t)
	s := &Server{}

	// 1. handleChangePassword validation + wrong old password + success
	for _, body := range []string{
		"{bad",
		`{"old_password":"","new_password":"abcdef"}`,
		`{"old_password":"old123","new_password":"123"}`,
		`{"old_password":"same123","new_password":"same123"}`,
	} {
		r := httptest.NewRecorder()
		s.handleChangePassword(r, httptest.NewRequest(http.MethodPost, "/api/auth/password", strings.NewReader(body)))
		if r.Code != http.StatusBadRequest {
			t.Fatalf("handleChangePassword(%s) = %d, want 400", body, r.Code)
		}
	}
	// Missing claims -> 401
	rNoClaims := httptest.NewRecorder()
	s.handleChangePassword(rNoClaims, httptest.NewRequest(http.MethodPost, "/api/auth/password", strings.NewReader(`{"old_password":"oldpass","new_password":"newpass123"}`)))
	if rNoClaims.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without claims, got %d", rNoClaims.Code)
	}

	// Create user with hashed password
	pwHash, err := auth.HashPassword("oldpass123")
	if err != nil {
		t.Fatal(err)
	}
	user := database.User{Username: "admin", PasswordHash: pwHash, TokenVersion: 1}
	_ = database.DB.Create(&user)

	// Wrong old password -> 403
	reqWrong := httptest.NewRequest(http.MethodPost, "/api/auth/password", strings.NewReader(`{"old_password":"wrongpass","new_password":"newpass123"}`))
	reqWrong = reqWrong.WithContext(context.WithValue(reqWrong.Context(), "claims", &auth.Claims{Username: "admin", TokenVersion: 1}))
	rWrong := httptest.NewRecorder()
	s.handleChangePassword(rWrong, reqWrong)
	if rWrong.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong old password, got %d", rWrong.Code)
	}

	// Valid password change -> 200
	reqOK := httptest.NewRequest(http.MethodPost, "/api/auth/password", strings.NewReader(`{"old_password":"oldpass123","new_password":"newpass123"}`))
	reqOK = reqOK.WithContext(context.WithValue(reqOK.Context(), "claims", &auth.Claims{Username: "admin", TokenVersion: 1}))
	rOK := httptest.NewRecorder()
	s.handleChangePassword(rOK, reqOK)
	if rOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on password change, got %d: %s", rOK.Code, rOK.Body.String())
	}

	// 2. handleGenerateMCPToken -> 200
	rMCP := httptest.NewRecorder()
	s.handleGenerateMCPToken(rMCP, httptest.NewRequest(http.MethodPost, "/api/mcp/token/generate", nil))
	if rMCP.Code != http.StatusOK || !strings.Contains(rMCP.Body.String(), "token") {
		t.Fatalf("expected 200 with token, got %d: %s", rMCP.Code, rMCP.Body.String())
	}

	// 3. handleParseTask method/nil/bad-json/empty-input guards
	rPT1 := httptest.NewRecorder()
	s.handleParseTask(rPT1, httptest.NewRequest(http.MethodGet, "/api/parse", nil))
	if rPT1.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rPT1.Code)
	}
	rPT2 := httptest.NewRecorder()
	s.handleParseTask(rPT2, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{"input":"hi"}`)))
	if rPT2.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil taskParser, got %d", rPT2.Code)
	}

	// 4. handleSelectMirror & handleBGMSelectMirror validation
	rM1 := httptest.NewRecorder()
	s.handleSelectMirror(rM1, httptest.NewRequest(http.MethodPost, "/api/mirrors/select", strings.NewReader("{bad")))
	if rM1.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad mirror json, got %d", rM1.Code)
	}
	rM2 := httptest.NewRecorder()
	s.handleBGMSelectMirror(rM2, httptest.NewRequest(http.MethodPost, "/api/bgm/mirrors/select", strings.NewReader("{bad")))
	if rM2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad bgm mirror json, got %d", rM2.Code)
	}
}

func TestPhase36_WashAndNotificationHandlersOffline(t *testing.T) {
	setupPhase36APIDB(t)
	s := &Server{}

	// 1. Wash config GET + bad JSON PUT + valid PUT
	rWG := httptest.NewRecorder()
	s.handleGetWashConfig(rWG, httptest.NewRequest(http.MethodGet, "/api/wash/config", nil))
	if rWG.Code != http.StatusOK {
		t.Fatalf("handleGetWashConfig = %d, want 200", rWG.Code)
	}
	rWPBad := httptest.NewRecorder()
	s.handleUpdateWashConfig(rWPBad, httptest.NewRequest(http.MethodPut, "/api/wash/config", strings.NewReader("{bad")))
	if rWPBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad wash config json, got %d", rWPBad.Code)
	}

	// Subscription wash GET/PUT/RESET invalid ID & not found
	for _, fn := range []http.HandlerFunc{
		s.handleGetSubscriptionWash,
		s.handleUpdateSubscriptionWash,
		s.handleResetSubscriptionWash,
	} {
		reqBad := httptest.NewRequest(http.MethodGet, "/api/subscriptions/abc/wash", strings.NewReader(`{}`))
		reqBad.SetPathValue("id", "abc")
		rb := httptest.NewRecorder()
		fn(rb, reqBad)
		if rb.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid sub id, got %d", rb.Code)
		}
		reqNF := httptest.NewRequest(http.MethodGet, "/api/subscriptions/99999/wash", strings.NewReader(`{}`))
		reqNF.SetPathValue("id", "99999")
		rnf := httptest.NewRecorder()
		fn(rnf, reqNF)
		if rnf.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for missing sub id, got %d", rnf.Code)
		}
	}

	// handleScoreWashCandidate bad JSON & valid candidate
	rScBad := httptest.NewRecorder()
	s.handleScoreWashCandidate(rScBad, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader("{bad")))
	if rScBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad score json, got %d", rScBad.Code)
	}
	rScOk := httptest.NewRecorder()
	s.handleScoreWashCandidate(rScOk, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":"[LoliHouse] Frieren - 01 [1080p][CHS]"}`)))
	if rScOk.Code != http.StatusOK {
		t.Fatalf("expected 200 for score candidate, got %d: %s", rScOk.Code, rScOk.Body.String())
	}

	// handleListWashAudits with invalid limit/offset & valid
	rWA1 := httptest.NewRecorder()
	s.handleListWashAudits(rWA1, httptest.NewRequest(http.MethodGet, "/api/wash/audits?limit=10&offset=0", nil))
	if rWA1.Code != http.StatusOK {
		t.Fatalf("expected 200 for wash audits, got %d", rWA1.Code)
	}

	// 2. Notification channels/config/QQ bind error branches
	rNC := httptest.NewRecorder()
	s.handleListNotificationChannels(rNC, httptest.NewRequest(http.MethodGet, "/api/notifications/channels", nil))
	if rNC.Code != http.StatusOK {
		t.Fatalf("expected 200 for list channels, got %d", rNC.Code)
	}
	rNConf := httptest.NewRecorder()
	s.handleGetNotificationConfig(rNConf, httptest.NewRequest(http.MethodGet, "/api/notifications/config", nil))
	if rNConf.Code != http.StatusOK {
		t.Fatalf("expected 200 for get notify config, got %d", rNConf.Code)
	}
	rNUpdBad := httptest.NewRecorder()
	s.handleUpdateNotificationConfig(rNUpdBad, httptest.NewRequest(http.MethodPut, "/api/notifications/config", strings.NewReader("{bad")))
	if rNUpdBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad notify config json, got %d", rNUpdBad.Code)
	}
	for _, fn := range []http.HandlerFunc{
		s.handleUpdateNotificationChannel,
		s.handleDeleteNotificationChannel,
		s.handleTestNotificationChannel,
	} {
		req := httptest.NewRequest(http.MethodDelete, "/api/notifications/channels/bad", strings.NewReader(`{}`))
		req.SetPathValue("id", "bad")
		rb := httptest.NewRecorder()
		fn(rb, req)
		if rb.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad channel id, got %d", rb.Code)
		}
	}
	rQQ := httptest.NewRecorder()
	s.handleQQBindPoll(rQQ, httptest.NewRequest(http.MethodGet, "/api/notifications/qq-bind/poll", nil))
	if rQQ.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing qq bind session id, got %d", rQQ.Code)
	}
}


func TestPhase36_WashScoreAndAuditsAndSearchGuardsOffline(t *testing.T) {
	setupPhase36APIDB(t)
	s := &Server{}

	// 1. handleScoreWashCandidate branches
	rBad := httptest.NewRecorder()
	s.handleScoreWashCandidate(rBad, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader("{bad")))
	if rBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad wash score json, got %d", rBad.Code)
	}
	rEmpty := httptest.NewRecorder()
	s.handleScoreWashCandidate(rEmpty, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":""}`)))
	if rEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty wash title, got %d", rEmpty.Code)
	}
	rMissingSub := httptest.NewRecorder()
	s.handleScoreWashCandidate(rMissingSub, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":"[Group] Show - 01 [1080p]","subscription_id":99999}`)))
	if rMissingSub.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing sub wash score, got %d", rMissingSub.Code)
	}
	sub := database.Subscription{TitleCN: "Wash Score Show"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	rWithSub := httptest.NewRecorder()
	s.handleScoreWashCandidate(rWithSub, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":"[ANi] Wash Score Show - 01 [1080P][HEVC][CHS]","compare_title":"[Other] Wash Score Show - 01 [720P]","subscription_id":1}`)))
	if rWithSub.Code != http.StatusOK {
		t.Fatalf("expected 200 for wash score with sub + compare, got %d: %s", rWithSub.Code, rWithSub.Body.String())
	}
	rWithCfg := httptest.NewRecorder()
	s.handleScoreWashCandidate(rWithCfg, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":"[ANi] Show - 01 [2160P]","config":{"enabled":true,"min_score_delta":10}}`)))
	if rWithCfg.Code != http.StatusOK {
		t.Fatalf("expected 200 for wash score with inline config, got %d: %s", rWithCfg.Code, rWithCfg.Body.String())
	}
	rBadCfg := httptest.NewRecorder()
	s.handleScoreWashCandidate(rBadCfg, httptest.NewRequest(http.MethodPost, "/api/wash/score", strings.NewReader(`{"title":"[ANi] Show - 01","config":{"min_score_delta":-5}}`)))
	if rBadCfg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid wash inline config, got %d", rBadCfg.Code)
	}

	// 2. handleListWashAudits validation branches
	rBadStatus := httptest.NewRecorder()
	s.handleListWashAudits(rBadStatus, httptest.NewRequest(http.MethodGet, "/api/wash/audits?status=invalid", nil))
	if rBadStatus.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid audit status, got %d", rBadStatus.Code)
	}
	rBadSub := httptest.NewRecorder()
	s.handleListWashAudits(rBadSub, httptest.NewRequest(http.MethodGet, "/api/wash/audits?subscription_id=abc", nil))
	if rBadSub.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid audit sub id, got %d", rBadSub.Code)
	}
	rFiltered := httptest.NewRecorder()
	s.handleListWashAudits(rFiltered, httptest.NewRequest(http.MethodGet, "/api/wash/audits?status=dry_run&subscription_id=1&limit=50&offset=0", nil))
	if rFiltered.Code != http.StatusOK {
		t.Fatalf("expected 200 for filtered wash audits, got %d", rFiltered.Code)
	}

	// 3. handleGetBangumiSubject & handleSmartSearch & handleTestMirrors guards
	rBGMEmpty := httptest.NewRecorder()
	s.handleGetBangumiSubject(rBGMEmpty, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/", nil))
	if rBGMEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty bgm subject id, got %d", rBGMEmpty.Code)
	}
	rSSGet := httptest.NewRecorder()
	s.handleSmartSearch(rSSGet, httptest.NewRequest(http.MethodGet, "/api/search/smart", nil))
	if rSSGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET smart search, got %d", rSSGet.Code)
	}
	rSSNil := httptest.NewRecorder()
	s.handleSmartSearch(rSSNil, httptest.NewRequest(http.MethodPost, "/api/search/smart", strings.NewReader(`{"query":"test"}`)))
	if rSSNil.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil smart search services, got %d", rSSNil.Code)
	}

	// 4. handleCleanupWashAudit / handleCancelWashAudit bad id & not found
	for _, fn := range []http.HandlerFunc{s.handleCleanupWashAudit, s.handleCancelWashAudit} {
		reqBad := httptest.NewRequest(http.MethodPost, "/api/wash/audits/bad", nil)
		reqBad.SetPathValue("id", "bad")
		rb := httptest.NewRecorder()
		fn(rb, reqBad)
		if rb.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad wash audit id, got %d", rb.Code)
		}
		req404 := httptest.NewRequest(http.MethodPost, "/api/wash/audits/99999", nil)
		req404.SetPathValue("id", "99999")
		r4 := httptest.NewRecorder()
		fn(r4, req404)
		if r4.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for missing wash audit id, got %d", r4.Code)
		}
	}
}
