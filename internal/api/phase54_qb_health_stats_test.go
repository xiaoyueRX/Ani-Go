package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

func TestPhase54_QBHealthStatsOmitEmptyWhenZero(t *testing.T) {
	qb := downloader.NewQBittorrent("http://127.0.0.1:0", "u", "p", "cat")
	srv := &Server{
		downloader: downloader.NewDynamicDownloader(qb),
		startedAt:  time.Now(),
	}

	req := httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil)
	rec := httptest.NewRecorder()
	srv.handleGetCacheStats(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200", rec.Code)
	}

	var raw struct {
		SourceHealth map[string]any `json:"source_health"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{
		"qb_list_cooldown_active",
		"qb_list_cooldown_remaining_sec",
		"qb_list_cooldown_skipped",
		"qb_session_rebuild_count",
	} {
		if _, exists := raw.SourceHealth[key]; exists {
			t.Fatalf("expected %s to be omitted when zero, got %v", key, raw.SourceHealth[key])
		}
	}
}

func TestPhase54_QBHealthStatsNonZeroExposed(t *testing.T) {
	srv := &Server{
		startedAt: time.Now(),
	}
	resp := srv.buildCacheStatsResponse()
	if resp.SourceHealth == nil {
		t.Fatalf("expected non-nil SourceHealth")
	}
	qb := downloader.NewQBittorrent("http://127.0.0.1:0", "u", "p", "cat")
	snap := qb.CooldownHealthSnapshot()
	if snap.ListCooldownActive || snap.ListCooldownRemainingSec != 0 || snap.ListCooldownSkipped != 0 || snap.SessionRebuildCount != 0 {
		t.Fatalf("fresh qb snapshot should be zero: %+v", snap)
	}

	sh := SourceHealthStats{
		QBListCooldownActive:       true,
		QBListCooldownRemainingSec: 15,
		QBListCooldownSkipped:      3,
		QBSessionRebuildCount:      2,
	}
	b, err := json.Marshal(sh)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m["qb_list_cooldown_active"] != true ||
		m["qb_list_cooldown_remaining_sec"] != float64(15) ||
		m["qb_list_cooldown_skipped"] != float64(3) ||
		m["qb_session_rebuild_count"] != float64(2) {
		t.Fatalf("unexpected marshaled source health: %s", string(b))
	}
}
