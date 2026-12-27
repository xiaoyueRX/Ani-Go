package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestProxyImageCacheStatsAnd304(t *testing.T) {
	resetImageCacheStats()
	dir := t.TempDir()
	imgURL := "https://lain.bgm.tv/pic/cover/l/test-phase3.png"
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")

	// 1. Upstream fetch -> MISS
	resp := &http.Response{
		StatusCode:    http.StatusOK,
		ContentLength: int64(len(pngBytes)),
		Body:          io.NopCloser(bytes.NewReader(pngBytes)),
	}
	wMiss := httptest.NewRecorder()
	serveAndCacheRasterImage(wMiss, resp, dir, imgURL)
	if wMiss.Code != http.StatusOK || wMiss.Header().Get("X-Image-Cache") != "MISS" {
		t.Fatalf("expected 200 MISS, got code=%d cache=%q", wMiss.Code, wMiss.Header().Get("X-Image-Cache"))
	}

	// 2. Disk cache hit -> 200 HIT
	reqHit := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
	wHit := httptest.NewRecorder()
	if !serveCachedImage(wHit, reqHit, dir, imgURL) {
		t.Fatal("expected disk cache hit")
	}
	etag := wHit.Header().Get("ETag")
	if wHit.Code != http.StatusOK || etag == "" {
		t.Fatalf("expected 200 with ETag, got code=%d etag=%q", wHit.Code, etag)
	}

	// 3. Conditional request -> 304 Not Modified
	req304 := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
	req304.Header.Set("If-None-Match", etag)
	w304 := httptest.NewRecorder()
	if !serveCachedImage(w304, req304, dir, imgURL) {
		t.Fatal("expected disk cache 304 hit")
	}
	if w304.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", w304.Code)
	}

	// 4. Upstream error -> error counter incremented
	errResp := &http.Response{
		StatusCode: http.StatusBadGateway,
		Body:       io.NopCloser(bytes.NewReader(nil)),
	}
	wErr := httptest.NewRecorder()
	serveAndCacheRasterImage(wErr, errResp, dir, imgURL)
	if wErr.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", wErr.Code)
	}

	if imageCacheMisses.Load() != 1 {
		t.Fatalf("expected 1 miss, got %d", imageCacheMisses.Load())
	}
	if imageCacheHits.Load() != 2 {
		t.Fatalf("expected 2 hits, got %d", imageCacheHits.Load())
	}
	if imageCacheNotModified.Load() != 1 {
		t.Fatalf("expected 1 not_modified, got %d", imageCacheNotModified.Load())
	}
	if imageCacheErrors.Load() != 1 {
		t.Fatalf("expected 1 error, got %d", imageCacheErrors.Load())
	}

	diskBytes, entryCount := imageCacheDiskStats(dir)
	if entryCount != 1 || diskBytes <= int64(len(pngBytes)) {
		t.Fatalf("expected 1 image entry with mime metadata, got count=%d bytes=%d", entryCount, diskBytes)
	}
}

func TestHandleGetCacheStatsEndpoint(t *testing.T) {
	resetImageCacheStats()
	parser.ResetCacheStats()
	scheduleNotModifiedCount.Store(0)

	tmpDir := t.TempDir()
	s := &Server{
		logPath: filepath.Join(tmpDir, "anigo.log"),
	}
	store := s.ensureScheduleStore()
	store.set("mikan:2026:4", scheduleSnapshot{
		Days: []source.WeekDayItem{
			{DayOfWeek: 1, Label: "星期一", Items: []core.TorrentItem{{Title: "Demo"}}},
		},
	})
	store.hits.Add(3)
	store.misses.Add(1)
	store.staleHits.Add(1)
	scheduleNotModifiedCount.Add(2)

	imageCacheHits.Add(4)
	imageCacheMisses.Add(1)
	saveCachedImage(s.cacheDir(), "https://lain.bgm.tv/pic/cover/l/a.png", "image/png", []byte("\x89PNG123456"))

	req := httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil)
	w := httptest.NewRecorder()
	s.handleGetCacheStats(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp SystemCacheStatsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if resp.ImageProxy.HitRate != 80.0 || resp.ImageProxy.EntryCount != 1 {
		t.Fatalf("unexpected image_proxy stats: %+v", resp.ImageProxy)
	}
	if resp.Schedule.HitRate != 75.0 || resp.Schedule.NotModified != 2 || resp.Schedule.StaleHits != 1 || resp.Schedule.EntryCount != 1 {
		t.Fatalf("unexpected schedule stats: %+v", resp.Schedule)
	}
	if resp.DiskTotalBytes <= 0 {
		t.Fatalf("expected positive disk_total_bytes, got %d", resp.DiskTotalBytes)
	}
	if resp.UpdatedAt.IsZero() {
		t.Fatal("expected updated_at to be populated")
	}
	if resp.MikanSource == nil {
		t.Fatal("expected mikan_source to be populated")
	}
	if resp.SourceHealth == nil {
		t.Fatal("expected source_health to be populated")
	}
}

func TestHandleGetCacheStats_Phase11ObservabilityAndZeroGuards(t *testing.T) {
	resetImageCacheStats()
	parser.ResetCacheStats()
	source.ResetMikanCacheStats()
	scheduleNotModifiedCount.Store(0)

	// 1. 零除与空目录/空依赖防 panic 校验
	emptySrv := &Server{}
	reqEmpty := httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil)
	wEmpty := httptest.NewRecorder()
	emptySrv.handleGetCacheStats(wEmpty, reqEmpty)
	if wEmpty.Code != http.StatusOK {
		t.Fatalf("expected 200 on empty server, got %d", wEmpty.Code)
	}
	var emptyResp SystemCacheStatsResponse
	if err := json.Unmarshal(wEmpty.Body.Bytes(), &emptyResp); err != nil {
		t.Fatalf("decode emptyResp failed: %v", err)
	}
	if emptyResp.ImageProxy.HitRate != 0 || emptyResp.Schedule.HitRate != 0 || emptyResp.Parser.HitRate != 0 {
		t.Fatalf("expected zero hit rates without NaN/panic, got %+v", emptyResp)
	}
	if emptyResp.MikanSource == nil || emptyResp.SourceHealth == nil {
		t.Fatalf("expected mikan_source and source_health present on empty server, got %+v", emptyResp)
	}
	if emptyResp.SourceHealth.AnimeToshoCooldownActive {
		t.Fatalf("expected inactive cooldown on nil multiSrc")
	}

	// 2. 携带 MikanSource、AnimeTosho 熔断状态与 uptime_seconds 序列化校验
	mikanSrc := source.NewMikanSource("mikanani.me", "", nil)
	source.ResetMikanCacheStats()
	tosho := source.NewAnimeToshoSource("127.0.0.1:1")
	ms := source.NewMultiSource(mikanSrc, tosho)

	srv := &Server{
		mikanSrc: mikanSrc,
		multiSrc: ms,
		logPath:  filepath.Join(t.TempDir(), "anigo.log"),
	}
	req := httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil)
	w := httptest.NewRecorder()
	srv.handleGetCacheStats(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw json failed: %v", err)
	}
	if _, ok := raw["mikan_source"]; !ok {
		t.Fatalf("expected mikan_source key in JSON: %v", raw)
	}
	if _, ok := raw["source_health"]; !ok {
		t.Fatalf("expected source_health key in JSON: %v", raw)
	}
}
