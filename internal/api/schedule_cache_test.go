package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestWriteJSONWithETag_NotModified(t *testing.T) {
	payload := map[string]any{"count": 3, "items": []string{"a", "b", "c"}}

	req1 := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	w1 := httptest.NewRecorder()
	writeJSONWithETag(w1, req1, payload)

	if w1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w1.Code)
	}
	etag := w1.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header to be set")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	req2.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	writeJSONWithETag(w2, req2, payload)

	if w2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", w2.Code)
	}
	if w2.Body.Len() != 0 {
		t.Fatalf("expected empty body on 304, got %d bytes", w2.Body.Len())
	}

	// 内容变更后必须返回 200 和新 ETag
	payload["count"] = 4
	req3 := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	req3.Header.Set("If-None-Match", etag)
	w3 := httptest.NewRecorder()
	writeJSONWithETag(w3, req3, payload)

	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 after payload change, got %d", w3.Code)
	}
	if w3.Header().Get("ETag") == etag {
		t.Fatalf("expected new ETag after payload change")
	}
}

func TestScheduleSnapshotStore_DiskPersistence(t *testing.T) {
	dir := t.TempDir()
	store := newScheduleSnapshotStore(dir)
	key := scheduleCacheKey("mikan", 2026, 4)

	store.set(key, scheduleSnapshot{
		Days: []source.WeekDayItem{
			{
				DayOfWeek: 1,
				Label:     "星期一",
				Items:     []core.TorrentItem{{Title: "Test Anime", BangumiID: "123"}},
			},
		},
		UpdatedAt: time.Now(),
	})

	// 模拟重启后从磁盘重新加载
	reloaded := newScheduleSnapshotStore(dir)
	snap, ok := reloaded.get(key)
	if !ok {
		t.Fatalf("expected persisted snapshot to reload from disk")
	}
	if len(snap.Days) != 1 || len(snap.Days[0].Items) != 1 || snap.Days[0].Items[0].Title != "Test Anime" {
		t.Fatalf("unexpected reloaded snapshot: %+v", snap)
	}
}

func TestImageDiskCache_HitAndNotModified(t *testing.T) {
	dir := t.TempDir()
	imgURL := "https://lain.bgm.tv/pic/cover/l/test.jpg"
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}

	saveCachedImage(dir, imgURL, "image/jpeg", fakeJPEG)

	req1 := httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+imgURL, nil)
	w1 := httptest.NewRecorder()
	if !serveCachedImage(w1, req1, dir, imgURL) {
		t.Fatalf("expected disk cache hit")
	}
	if w1.Code != http.StatusOK || w1.Header().Get("X-Image-Cache") != "HIT" {
		t.Fatalf("unexpected status=%d cache=%q", w1.Code, w1.Header().Get("X-Image-Cache"))
	}
	etag := w1.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag on cached image")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+imgURL, nil)
	req2.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	if !serveCachedImage(w2, req2, dir, imgURL) {
		t.Fatalf("expected disk cache hit on conditional request")
	}
	if w2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 on matching ETag, got %d", w2.Code)
	}
}
