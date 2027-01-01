package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	v2 "github.com/xiaoyueRX/Ani-Go/internal/notifier/v2"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase83A_HandleGetAvatarReturnsJSON404(t *testing.T) {
	setupTestDB(t)
	s := &Server{}

	for _, path := range []string{"/api/user/avatar", "/api/user/avatar?v=nonexistent"} {
		rec := httptest.NewRecorder()
		s.handleGetAvatar(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: expected 404, got %d", path, rec.Code)
		}
		ct := rec.Header().Get("Content-Type")
		if !strings.Contains(ct, "application/json") {
			t.Fatalf("%s: expected JSON Content-Type, got %q (body=%q)", path, ct, rec.Body.String())
		}
		var errBody errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || strings.TrimSpace(errBody.Error) == "" {
			t.Fatalf("%s: expected valid JSON error body, got %q (err=%v)", path, rec.Body.String(), err)
		}
	}
}

func TestPhase83A_HandleScheduleBangumiQueryRoutesToBangumi(t *testing.T) {
	setupTestDB(t)
	if err := database.DB.AutoMigrate(&database.Subscription{}); err != nil {
		t.Fatalf("migrate Subscription: %v", err)
	}
	s := &Server{}
	// Seed a cached bangumi snapshot via ensureScheduleStore so sync.Once doesn't overwrite it.
	s.ensureScheduleStore().set(scheduleCacheKey("bangumi", 2026, 2), scheduleSnapshot{
		UpdatedAt: time.Now().UTC(),
		Days: []source.WeekDayItem{
			{
				DayOfWeek: 1,
				Label:     "星期一",
				Items: []core.TorrentItem{
					{Title: "BangumiOnlyShow", BangumiID: "99999"},
				},
			},
		},
	})

	rec := httptest.NewRecorder()
	s.handleSchedule(rec, httptest.NewRequest(http.MethodGet, "/api/schedule?source=bangumi&year=2026&season=2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "BangumiOnlyShow") {
		t.Fatalf("expected bangumi schedule item in response, got %s", rec.Body.String())
	}
}

type phase83aRoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase83aRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPhase83A_HandleMikanGroups_Returns404OnUpstreamNotFoundAnd500OnError(t *testing.T) {
	// Upstream 404 -> HTTP 404 with JSON error body
	src404 := source.NewMikanSource("mikan-test.example", "", nil)
	src404.SetHTTPClient(&http.Client{
		Transport: phase83aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("Not Found")),
				Request:    r,
			}, nil
		}),
	})
	s404 := &Server{mikanSrc: src404}
	rec404 := httptest.NewRecorder()
	s404.handleMikanGroups(rec404, httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=3141", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on upstream 404, got %d body=%s", rec404.Code, rec404.Body.String())
	}
	if !strings.Contains(rec404.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON Content-Type, got %q", rec404.Header().Get("Content-Type"))
	}
	var err404 errorResponse
	if err := json.Unmarshal(rec404.Body.Bytes(), &err404); err != nil || strings.TrimSpace(err404.Error) == "" {
		t.Fatalf("expected JSON error body, got %q (err=%v)", rec404.Body.String(), err)
	}

	// Upstream 500 -> HTTP 500 with JSON error body
	src500 := source.NewMikanSource("mikan-test.example", "", nil)
	src500.SetHTTPClient(&http.Client{
		Transport: phase83aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("Internal Error")),
				Request:    r,
			}, nil
		}),
	})
	s500 := &Server{mikanSrc: src500}
	rec500 := httptest.NewRecorder()
	s500.handleMikanGroups(rec500, httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=3141", nil))
	if rec500.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on upstream 500, got %d body=%s", rec500.Code, rec500.Body.String())
	}
	var err500 errorResponse
	if err := json.Unmarshal(rec500.Body.Bytes(), &err500); err != nil || strings.TrimSpace(err500.Error) == "" {
		t.Fatalf("expected JSON error body on 500, got %q (err=%v)", rec500.Body.String(), err)
	}
}

func TestPhase83A_QQBotChannelReloadsV2AndLogsStats(t *testing.T) {
	setupTestDB(t)
	if err := notify.EnsureSchema(database.DB); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	// Mock QQBot token + message delivery endpoints
	mockQQClient := &http.Client{
		Transport: phase83aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "getAppAccessToken") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"tok-test","expires_in":7200}`)),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"msg-1","timestamp":"2027-01-01T00:00:00Z"}`)),
				Request:    r,
			}, nil
		}),
	}

	bus := notify.NewBus(database.DB, notify.WithHTTPClient(mockQQClient))
	mgr := v2.NewNotifyManager(nil, nil)
	t.Cleanup(func() { mgr.Stop() })

	s := &Server{
		eventNotify: bus,
		notifyMgr:   mgr,
	}

	// 1. Create an enabled qqbot channel via API -> should reload v2 NotifyManager
	payload := `{"name":"QQBot主渠道","type":"qqbot","enabled":true,"config":{"app_id":"10001","app_secret":"sec-1","user_openid":"openid-1"},"events":["system.test"]}`
	recCreate := httptest.NewRecorder()
	s.handleCreateNotificationChannel(recCreate, httptest.NewRequest(http.MethodPost, "/api/notifications/channels", bytes.NewBufferString(payload)))
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create qqbot channel failed: %d body=%s", recCreate.Code, recCreate.Body.String())
	}

	foundQQ := false
	for _, n := range mgr.Notifiers() {
		if n.Name() == notify.ChannelQQBot {
			foundQQ = true
			break
		}
	}
	if !foundQQ {
		t.Fatalf("expected v2 NotifyManager to register qqbot after channel creation, got %d notifiers", len(mgr.Notifiers()))
	}

	var created struct {
		ID uint `json:"id"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode created channel id failed: %v body=%s", err, recCreate.Body.String())
	}

	// 2. Test delivery via Bus -> writes to notification_logs
	testRes, err := bus.TestChannel(context.Background(), created.ID, "QQ测试", "Phase 83A")
	if err != nil || !testRes.Success {
		t.Fatalf("TestChannel qqbot failed: res=%+v err=%v", testRes, err)
	}

	// 3. Verify /api/notifications/logs and /api/notifications/stats include qqbot
	recLogs := httptest.NewRecorder()
	s.handleListNotificationLogs(recLogs, httptest.NewRequest(http.MethodGet, "/api/notifications/logs?channel=qqbot", nil))
	if recLogs.Code != http.StatusOK {
		t.Fatalf("GET /api/notifications/logs failed: %d body=%s", recLogs.Code, recLogs.Body.String())
	}
	var logsResp struct {
		Total int64                      `json:"total"`
		Logs  []database.NotificationLog `json:"logs"`
	}
	if err := json.Unmarshal(recLogs.Body.Bytes(), &logsResp); err != nil {
		t.Fatalf("decode logs response: %v", err)
	}
	if logsResp.Total != 1 || len(logsResp.Logs) != 1 || logsResp.Logs[0].Channel != notify.ChannelQQBot {
		t.Fatalf("expected 1 qqbot notification log, got %+v", logsResp)
	}

	recStats := httptest.NewRecorder()
	s.handleGetNotificationStats(recStats, httptest.NewRequest(http.MethodGet, "/api/notifications/stats", nil))
	if recStats.Code != http.StatusOK {
		t.Fatalf("GET /api/notifications/stats failed: %d body=%s", recStats.Code, recStats.Body.String())
	}
	var statsResp v2.NotificationStats
	if err := json.Unmarshal(recStats.Body.Bytes(), &statsResp); err != nil {
		t.Fatalf("decode stats response: %v", err)
	}
	if statsResp.Total < 1 || statsResp.Success < 1 || statsResp.ChannelStats[notify.ChannelQQBot].Success != 1 {
		t.Fatalf("expected qqbot stats success=1, got %+v", statsResp)
	}
}
