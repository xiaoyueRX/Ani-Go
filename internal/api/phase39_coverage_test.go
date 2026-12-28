package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase39_CacheStatsACGRIPAndBGMAuthCooldown(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p39_cs.db")); err != nil {
		t.Fatal(err)
	}
	acg := source.NewACGRIPSource("example.invalid")
	bgm := metadata.NewBGMTVProvider("expired-tok", []string{"example.invalid"})

	if active, rem, _ := bgm.AuthCooldownStatus(); active || rem != 0 {
		t.Fatalf("expected fresh bgm provider inactive, got active=%v rem=%v", active, rem)
	}

	s := &Server{
		multiSrc:  source.NewMultiSource(acg),
		md:        bgm,
		startedAt: time.Now().Add(-2 * time.Minute),
	}
	req := httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil)
	w := httptest.NewRecorder()
	s.handleGetCacheStats(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp SystemCacheStatsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.SourceHealth == nil || resp.UptimeSeconds < 100 {
		t.Fatalf("unexpected cache stats response: %+v", resp)
	}

	s2 := &Server{multiSrc: acg}
	resp2 := s2.buildCacheStatsResponse()
	if resp2.SourceHealth == nil || resp2.SourceHealth.ACGRIPCooldownActive {
		t.Fatalf("expected inactive ACGRIP health, got %+v", resp2.SourceHealth)
	}
}

func TestPhase39_ProxyImageAndScheduleAndHandlersOffline(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p39_api.db")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := &Server{logPath: filepath.Join(dir, "app.log")}

	w400 := httptest.NewRecorder()
	s.handleProxyImage(w400, httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil))
	if w400.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w400.Code)
	}

	w403 := httptest.NewRecorder()
	s.handleProxyImage(w403, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url=https://example.invalid/a.png", nil))
	if w403.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", w403.Code)
	}

	imgURL := "https://lain.bgm.tv/pic/cover/l/phase39.png"
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	seedResp := &http.Response{
		StatusCode:    http.StatusOK,
		ContentLength: int64(len(pngBytes)),
		Body:          io.NopCloser(bytes.NewReader(pngBytes)),
	}
	serveAndCacheRasterImage(httptest.NewRecorder(), seedResp, s.cacheDir(), imgURL)

	wHit := httptest.NewRecorder()
	s.handleProxyImage(wHit, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+imgURL, nil))
	if wHit.Code != http.StatusOK || wHit.Header().Get("X-Image-Cache") != "HIT" {
		t.Fatalf("expected 200 HIT, got %d %q", wHit.Code, wHit.Header().Get("X-Image-Cache"))
	}

	wSub400 := httptest.NewRecorder()
	s.handleGetBangumiSubject(wSub400, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/", nil))
	if wSub400.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty bangumi id, got %d", wSub400.Code)
	}

	store := s.ensureScheduleStore()
	key := scheduleCacheKey("mikan", 2026, 4)
	freshSnap := scheduleSnapshot{
		UpdatedAt: time.Now(),
		Days:      []source.WeekDayItem{{DayOfWeek: 1, Label: "Mon", Items: []core.TorrentItem{{Title: "A"}}}},
	}
	store.set(key, freshSnap)
	gotSnap, status, err := s.getOrFetchSchedule(context.Background(), "mikan", 2026, 4, false)
	if err != nil || status != "HIT" || len(gotSnap.Days) != 1 {
		t.Fatalf("expected HIT, got status=%s len=%d err=%v", status, len(gotSnap.Days), err)
	}

	staleSnap := freshSnap
	staleSnap.UpdatedAt = time.Now().Add(-24 * time.Hour)
	store.set(key, staleSnap)
	store.beginRefresh(key)
	_, stStatus, stErr := s.getOrFetchSchedule(context.Background(), "mikan", 2026, 4, false)
	store.endRefresh(key)
	if stErr != nil || stStatus != "STALE" {
		t.Fatalf("expected STALE, got status=%s err=%v", stStatus, stErr)
	}

	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	s.warmCurrentSeasonSchedules(cCtx)
	done := make(chan struct{})
	s.startScheduleRefresher(cCtx, done)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("startScheduleRefresher did not exit on canceled context")
	}

	models, err := s.fetchAnthropicModels(context.Background(), "", "")
	if err != nil || len(models) == 0 {
		t.Fatalf("expected anthropic fallback models, got %v err=%v", models, err)
	}
	if maybeLogLowCacheHitRate("p39_small", CacheLayerStats{Hits: 1, Misses: 5, HitRate: 16.7}) {
		t.Fatal("should not alert below min samples")
	}
	if maybeLogLowCacheHitRate("p39_high", CacheLayerStats{Hits: 20, Misses: 5, HitRate: 80.0}) {
		t.Fatal("should not alert above threshold")
	}
	if !maybeLogLowCacheHitRate("p39_low_test", CacheLayerStats{Hits: 2, Misses: 20, HitRate: 9.1}) {
		t.Fatal("expected low hit rate alert on first trigger")
	}
	if maybeLogLowCacheHitRate("p39_low_test", CacheLayerStats{Hits: 2, Misses: 20, HitRate: 9.1}) {
		t.Fatal("expected throttled second alert within interval")
	}
}
