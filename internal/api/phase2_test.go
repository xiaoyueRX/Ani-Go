package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func setupPhase2TestDB(t *testing.T) *Server {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "phase2.sqlite")
	if err := database.Init(dbPath); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}
	return &Server{}
}

func TestPhase2HealCoversStatus(t *testing.T) {
	srv := setupPhase2TestDB(t)
	subs := []database.Subscription{
		{TitleCN: "Missing Cover", CoverURL: ""},
		{TitleCN: "Mikan Cover", CoverURL: "https://mikanani.me/images/Bangumi/1.jpg"},
		{TitleCN: "Bangumi HD", CoverURL: "https://lain.bgm.tv/pic/cover/l/ab/cd/123.jpg"},
	}
	for i := range subs {
		if err := database.DB.Create(&subs[i]).Error; err != nil {
			t.Fatalf("create sub: %v", err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/subscriptions/heal-covers/status", nil)
	rec := httptest.NewRecorder()
	srv.handleGetHealCoversStatus(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var got coverHealStatusResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.TotalSubscriptions != 3 || got.MissingCount != 1 || got.MikanCount != 1 || got.TotalNeedsHeal != 2 {
		t.Fatalf("unexpected status: %+v", got)
	}
}

func TestPhase2CleanupStalledEpisodes(t *testing.T) {
	srv := setupPhase2TestDB(t)
	sub := database.Subscription{TitleCN: "Stalled Test", Season: 1, StallTimeoutHours: 1}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	oldTime := time.Now().Add(-48 * time.Hour)
	epDone := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Title: "EP1 Done", Status: "organized"}
	epSuperseded := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Title: "EP1 Old Pending", Status: "pending"}
	epSuperseded.CreatedAt = oldTime
	epStalled := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Title: "EP2 Stalled", Status: "pending"}
	epStalled.CreatedAt = oldTime
	epDownloading := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 3, Title: "EP3 Downloading", Status: "downloading", DownloadStartedAt: &oldTime}
	for _, ep := range []*database.Episode{&epDone, &epSuperseded, &epStalled, &epDownloading} {
		if err := database.DB.Create(ep).Error; err != nil {
			t.Fatalf("create ep: %v", err)
		}
	}

	call := func(body string) (int, map[string]any) {
		req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/"+strconv.Itoa(int(sub.ID))+"/episodes/cleanup-stalled", bytes.NewBufferString(body))
		req.SetPathValue("id", strconv.Itoa(int(sub.ID)))
		rec := httptest.NewRecorder()
		srv.handleCleanupStalledEpisodes(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	// 1. Default dry_run preview
	code, out := call(`{"dry_run": true, "mode": "all_stalled"}`)
	if code != http.StatusOK {
		t.Fatalf("dry_run failed: %d %+v", code, out)
	}
	if int(out["superseded_count"].(float64)) != 1 || int(out["stalled_count"].(float64)) != 2 {
		t.Fatalf("unexpected preview counts: %+v", out)
	}
	if int(out["cleaned_count"].(float64)) != 0 {
		t.Fatalf("dry_run must not clean rows: %+v", out)
	}

	// 2. superseded_only deletes only duplicate EP1 old pending
	code, out = call(`{"dry_run": false, "mode": "superseded_only"}`)
	if code != http.StatusOK || int(out["cleaned_count"].(float64)) != 1 {
		t.Fatalf("superseded_only failed: %d %+v", code, out)
	}

	// 3. mark_failed marks stalled rows without deleting and clears remaining_stalled
	code, out = call(`{"dry_run": false, "mode": "mark_failed"}`)
	if code != http.StatusOK || int(out["marked_count"].(float64)) != 2 {
		t.Fatalf("mark_failed failed: %d %+v", code, out)
	}
	if int(out["remaining_stalled"].(float64)) != 0 {
		t.Fatalf("expected remaining_stalled=0 after mark_failed, got %+v", out)
	}
	var checkEP2 database.Episode
	if err := database.DB.First(&checkEP2, epStalled.ID).Error; err != nil || checkEP2.ManualStatus != "failed" {
		t.Fatalf("expected EP2 manual_status=failed, got %+v err=%v", checkEP2, err)
	}

	// 3b. repeating mark_failed must not re-process already-failed rows
	code, out = call(`{"dry_run": false, "mode": "mark_failed"}`)
	if code != http.StatusOK || int(out["marked_count"].(float64)) != 0 || int(out["remaining_stalled"].(float64)) != 0 {
		t.Fatalf("repeat mark_failed should be no-op: %d %+v", code, out)
	}

	// 4. all_stalled soft-deletes a newly stalled row while leaving organized EP1 and failed rows untouched
	epStalledNew := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 4, Title: "EP4 New Stalled", Status: "pending"}
	epStalledNew.CreatedAt = oldTime
	if err := database.DB.Create(&epStalledNew).Error; err != nil {
		t.Fatalf("create ep4: %v", err)
	}
	code, out = call(`{"dry_run": false, "mode": "all_stalled"}`)
	if code != http.StatusOK || int(out["cleaned_count"].(float64)) != 1 {
		t.Fatalf("all_stalled failed: %d %+v", code, out)
	}
	var remaining int64
	database.DB.Model(&database.Episode{}).Where("subscription_id = ?", sub.ID).Count(&remaining)
	if remaining != 3 {
		t.Fatalf("expected organized EP1 + 2 manual failed rows remaining, got %d", remaining)
	}
}
