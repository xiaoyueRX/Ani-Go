package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase46B_WriteJSONWithETag_And_Matches(t *testing.T) {
	// etagMatches cases
	if !etagMatches("*", `W/"abcd1234"`) {
		t.Fatalf("wildcard should match")
	}
	if !etagMatches(`"abcd1234"`, `W/"abcd1234"`) {
		t.Fatalf("weak/strong normalized should match")
	}
	if !etagMatches(`W/"1111", W/"abcd1234"`, `W/"abcd1234"`) {
		t.Fatalf("list entry should match")
	}
	if etagMatches(`W/"9999"`, `W/"abcd1234"`) {
		t.Fatalf("different etag should not match")
	}

	// First request returns 200 + ETag
	req1 := httptest.NewRequest(http.MethodGet, "/api/schedule?source=mikan", nil)
	rec1 := httptest.NewRecorder()
	writeJSONWithETag(rec1, req1, map[string]string{"hello": "world"})
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec1.Code)
	}
	etag := rec1.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header")
	}

	// Second request with matching If-None-Match returns 304
	req2 := httptest.NewRequest(http.MethodGet, "/api/schedule?source=mikan", nil)
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	writeJSONWithETag(rec2, req2, map[string]string{"hello": "world"})
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", rec2.Code)
	}
	if rec2.Header().Get("X-Cache-Not-Modified") != "1" {
		t.Fatalf("expected X-Cache-Not-Modified=1")
	}

	// Unmarshalable payload returns 500
	req3 := httptest.NewRequest(http.MethodGet, "/api/schedule", nil)
	rec3 := httptest.NewRecorder()
	writeJSONWithETag(rec3, req3, make(chan int))
	if rec3.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for unmarshalable payload, got %d", rec3.Code)
	}
}

func TestPhase46B_GetOrFetchSchedule_FreshAndStaleHit(t *testing.T) {
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &Server{
		appContext: cancelCtx,
	}
	store := s.ensureScheduleStore()
	year, season := currentYearSeason()
	key := scheduleCacheKey("mikan", year, season)
	sampleDays := []source.WeekDayItem{{DayOfWeek: 1, Label: "Mon"}}

	// Fresh cache hit
	store.set(key, scheduleSnapshot{
		UpdatedAt: time.Now(),
		Days:      sampleDays,
	})
	_, status, err := s.getOrFetchSchedule(context.Background(), "mikan", year, season, false)
	if err != nil || status != "HIT" {
		t.Fatalf("expected fresh HIT, got status=%s err=%v", status, err)
	}

	// Stale cache hit returns STALE immediately
	store.set(key, scheduleSnapshot{
		UpdatedAt: time.Now().Add(-scheduleSnapshotTTL - time.Minute),
		Days:      sampleDays,
	})
	_, status, err = s.getOrFetchSchedule(context.Background(), "mikan", year, season, false)
	if err != nil || status != "STALE" {
		t.Fatalf("expected STALE hit, got status=%s err=%v", status, err)
	}
	time.Sleep(50 * time.Millisecond)
}

func TestPhase46B_Cloud115StrmConfig_GetPutValidation(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "c115.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	s := &Server{}

	// GET returns defaults
	reqGet := httptest.NewRequest(http.MethodGet, "/api/cloud115/strm-config", nil)
	recGet := httptest.NewRecorder()
	s.handleCloud115StrmConfig(recGet, reqGet, nil, nil)
	if recGet.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET strm config, got %d", recGet.Code)
	}

	// Unsupported method returns 405
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/cloud115/strm-config", nil)
	recDel := httptest.NewRecorder()
	s.handleCloud115StrmConfig(recDel, reqDel, nil, nil)
	if recDel.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", recDel.Code)
	}

	// Bad JSON returns 400
	reqBad := httptest.NewRequest(http.MethodPut, "/api/cloud115/strm-config", bytes.NewBufferString("{bad"))
	recBad := httptest.NewRecorder()
	s.handleCloud115StrmConfig(recBad, reqBad, nil, nil)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad JSON, got %d", recBad.Code)
	}

	// Save & load auto state roundtrip
	st := cloud115.StrmAutoState{LastRefreshed: true}
	s.saveCloud115StrmAutoState(st)
	loaded := loadCloud115StrmAutoState()
	if !loaded.LastRefreshed {
		t.Fatalf("expected saved LastRefreshed=true")
	}

	// Subscription batch restore validation
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", bytes.NewBufferString(`{"ids":[]}`))
	recEmpty := httptest.NewRecorder()
	s.handleBatchRestoreSubscriptions(recEmpty, reqEmpty)
	if recEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty ids, got %d", recEmpty.Code)
	}

	over := make([]uint, 101)
	for i := range over {
		over[i] = uint(i + 1)
	}
	overBytes, _ := json.Marshal(map[string]any{"ids": over})
	reqOver := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", bytes.NewReader(overBytes))
	recOver := httptest.NewRecorder()
	s.handleBatchRestoreSubscriptions(recOver, reqOver)
	if recOver.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >100 ids, got %d", recOver.Code)
	}

	// Valid batch restore with soft-deleted subscription
	enabled := true
	sub := database.Subscription{TitleCN: "Deleted Sub 46B", Enabled: &enabled}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{SubscriptionID: sub.ID, Title: "Ep1", Season: 1, Number: 1, Status: "pending"}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}
	database.DB.Delete(&ep)
	database.DB.Delete(&sub)

	restoreBody, _ := json.Marshal(map[string]any{"ids": []uint{sub.ID}})
	reqOK := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", bytes.NewReader(restoreBody))
	recOK := httptest.NewRecorder()
	s.handleBatchRestoreSubscriptions(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid batch restore, got %d body=%s", recOK.Code, recOK.Body.String())
	}

	// handleSupplementAll without triggerSupplement returns 500
	reqSupp := httptest.NewRequest(http.MethodPost, "/api/subscriptions/supplement-all", nil)
	recSupp := httptest.NewRecorder()
	s.handleSupplementAll(recSupp, reqSupp)
	if recSupp.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when triggerSupplement is nil, got %d", recSupp.Code)
	}
}

func TestPhase46B_MediaSyncAndBGMToken_Guards(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	defer func() { database.DB = origDB }()

	s := &Server{}
	checks := []struct {
		name string
		fn   func(http.ResponseWriter, *http.Request)
		req  *http.Request
	}{
		{"bgm_status_nil_db", s.handleGetBGMTokenStatus, httptest.NewRequest(http.MethodGet, "/api/bgm/token/status", nil)},
		{"bgm_check_nil_db", s.handleCheckBGMToken, httptest.NewRequest(http.MethodPost, "/api/bgm/token/check", nil)},
		{"ms_get_nil_db", s.handleGetMediaSyncConfig, httptest.NewRequest(http.MethodGet, "/api/mediasync/config", nil)},
		{"ms_put_nil_db", s.handleUpdateMediaSyncConfig, httptest.NewRequest(http.MethodPut, "/api/mediasync/config", nil)},
		{"ms_test_nil_db", s.handleTestMediaSyncConnection, httptest.NewRequest(http.MethodPost, "/api/mediasync/test", nil)},
	}
	for _, tc := range checks {
		rec := httptest.NewRecorder()
		tc.fn(rec, tc.req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: expected 503, got %d", tc.name, rec.Code)
		}
	}

	if err := database.Init(filepath.Join(t.TempDir(), "ms46b.db")); err != nil {
		t.Fatal(err)
	}

	// Bad JSON branches
	recBad1 := httptest.NewRecorder()
	s.handleCheckBGMToken(recBad1, httptest.NewRequest(http.MethodPost, "/api/bgm/token/check", bytes.NewBufferString("{bad")))
	if recBad1.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad bgm check JSON, got %d", recBad1.Code)
	}
	recBad2 := httptest.NewRecorder()
	s.handleUpdateMediaSyncConfig(recBad2, httptest.NewRequest(http.MethodPut, "/api/mediasync/config", bytes.NewBufferString("{bad")))
	if recBad2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad mediasync update JSON, got %d", recBad2.Code)
	}
	recBad3 := httptest.NewRecorder()
	s.handleTestMediaSyncConnection(recBad3, httptest.NewRequest(http.MethodPost, "/api/mediasync/test", bytes.NewBufferString("{bad")))
	if recBad3.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad mediasync test JSON, got %d", recBad3.Code)
	}

	// Valid GET config & BGM token status
	recGetMS := httptest.NewRecorder()
	s.handleGetMediaSyncConfig(recGetMS, httptest.NewRequest(http.MethodGet, "/api/mediasync/config", nil))
	if recGetMS.Code != http.StatusOK {
		t.Fatalf("expected 200 on get mediasync config, got %d", recGetMS.Code)
	}
	recGetBGM := httptest.NewRecorder()
	s.handleGetBGMTokenStatus(recGetBGM, httptest.NewRequest(http.MethodGet, "/api/bgm/token/status", nil))
	if recGetBGM.Code != http.StatusOK {
		t.Fatalf("expected 200 on get bgm token status, got %d", recGetBGM.Code)
	}
}
