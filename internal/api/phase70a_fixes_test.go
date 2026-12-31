package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

func TestPhase70A_UpdateSubscriptionClearsNullableFields(t *testing.T) {
	setupTestDB(t)
	enabled := true
	sub := database.Subscription{
		TitleCN:      "测试番剧",
		TitleEN:      "Test Anime",
		TitleJP:      "テストアニメ",
		Year:         2026,
		Season:       1,
		BangumiID:    "12345",
		SubgroupName: "ANi",
		AnimeType:    "TV",
		Enabled:      &enabled,
	}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	(&Server{}).registerRoutes(mux)

	// 仅传入 null 清空字段，不应误报 400 未提供任何更新字段，且必须真清空入库
	body := `{"title_en":null,"title_jp":null,"year":null,"bangumi_id":null,"subgroup_name":null,"anime_type":null}`
	rawResp := panelCall(t, mux, http.MethodPut, fmt.Sprintf("/api/subscriptions/%d", sub.ID), body, http.StatusOK)

	var resp subscriptionResponse
	if err := json.Unmarshal([]byte(rawResp), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.TitleEN != "" || resp.TitleJP != "" || resp.Year != 0 || resp.BangumiID != "" || resp.SubgroupName != "" || resp.AnimeType != "" {
		t.Fatalf("expected cleared fields in response, got %+v", resp)
	}
	if resp.TitleCN != "测试番剧" || resp.Season != 1 {
		t.Fatalf("omitted fields should remain intact, got %+v", resp)
	}

	var refreshed database.Subscription
	if err := database.DB.First(&refreshed, sub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.TitleEN != "" || refreshed.TitleJP != "" || refreshed.Year != 0 || refreshed.BangumiID != "" || refreshed.SubgroupName != "" || refreshed.AnimeType != "" {
		t.Fatalf("expected cleared fields persisted in DB, got %+v", refreshed)
	}
}

func TestPhase70A_UpdateSubscriptionRejectsNegativeStallTimeout(t *testing.T) {
	setupTestDB(t)
	sub := database.Subscription{TitleCN: "超时校验番", StallTimeoutHours: 12}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	(&Server{}).registerRoutes(mux)

	rawResp := panelCall(t, mux, http.MethodPut, fmt.Sprintf("/api/subscriptions/%d", sub.ID), `{"stall_timeout_hours":-3}`, http.StatusBadRequest)
	if !strings.Contains(rawResp, "不能为负数") {
		t.Fatalf("expected negative stall_timeout_hours error, got %s", rawResp)
	}

	var unchanged database.Subscription
	if err := database.DB.First(&unchanged, sub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if unchanged.StallTimeoutHours != 12 {
		t.Fatalf("expected StallTimeoutHours unchanged at 12, got %d", unchanged.StallTimeoutHours)
	}

	// 允许置 0 恢复全局默认
	panelCall(t, mux, http.MethodPut, fmt.Sprintf("/api/subscriptions/%d", sub.ID), `{"stall_timeout_hours":0}`, http.StatusOK)
	if err := database.DB.First(&unchanged, sub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if unchanged.StallTimeoutHours != 0 {
		t.Fatalf("expected StallTimeoutHours=0, got %d", unchanged.StallTimeoutHours)
	}
}

func TestPhase70A_ListSubscriptionsRespectsPerSubStallTimeout(t *testing.T) {
	setupTestDB(t)
	if err := database.DB.Create(&database.Setting{Key: "stall_timeout_hours", Value: "24"}).Error; err != nil {
		t.Fatal(err)
	}

	subShort := database.Subscription{TitleCN: "短超时番", StallTimeoutHours: 2}
	subDefault := database.Subscription{TitleCN: "默认超时番", StallTimeoutHours: 0}
	if err := database.DB.Create(&subShort).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&subDefault).Error; err != nil {
		t.Fatal(err)
	}

	sixHoursAgo := time.Now().Add(-6 * time.Hour)
	for _, subID := range []uint{subShort.ID, subDefault.ID} {
		ep := database.Episode{
			SubscriptionID: subID,
			Season:         1,
			Number:         1,
			Status:         "pending",
		}
		ep.CreatedAt = sixHoursAgo
		if err := database.DB.Create(&ep).Error; err != nil {
			t.Fatal(err)
		}
	}

	mux := http.NewServeMux()
	(&Server{}).registerRoutes(mux)

	rawList := panelCall(t, mux, http.MethodGet, "/api/subscriptions", "", http.StatusOK)
	var list []subscriptionResponse
	if err := json.Unmarshal([]byte(rawList), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	got := map[uint]int{}
	for _, item := range list {
		got[item.ID] = item.StalledEpisodes
	}
	if got[subShort.ID] != 1 {
		t.Fatalf("expected subShort (2h timeout) stalled_episodes=1, got %d", got[subShort.ID])
	}
	if got[subDefault.ID] != 0 {
		t.Fatalf("expected subDefault (24h global timeout) stalled_episodes=0, got %d", got[subDefault.ID])
	}
}

func TestPhase70A_UpdateSubscriptionReturnsCurrentAndStalledEpisodes(t *testing.T) {
	setupTestDB(t)
	sub := database.Subscription{TitleCN: "详情回填番", StallTimeoutHours: 2}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	sixHoursAgo := time.Now().Add(-6 * time.Hour)
	if err := database.DB.Create(&database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Status:         "organized",
	}).Error; err != nil {
		t.Fatal(err)
	}
	stalledEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         2,
		Status:         "pending",
	}
	stalledEp.CreatedAt = sixHoursAgo
	if err := database.DB.Create(&stalledEp).Error; err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	(&Server{}).registerRoutes(mux)

	rawPut := panelCall(t, mux, http.MethodPut, fmt.Sprintf("/api/subscriptions/%d", sub.ID), `{"title_cn":"详情回填番-新名"}`, http.StatusOK)
	var resp subscriptionResponse
	if err := json.Unmarshal([]byte(rawPut), &resp); err != nil {
		t.Fatalf("decode put response: %v", err)
	}
	if resp.CurrentEpisodes != 1 {
		t.Fatalf("expected current_episodes=1 after PUT, got %d", resp.CurrentEpisodes)
	}
	if resp.StalledEpisodes != 1 {
		t.Fatalf("expected stalled_episodes=1 after PUT, got %d", resp.StalledEpisodes)
	}
}

func TestPhase70A_HealCoversFallsBackToLegacyBangumiID(t *testing.T) {
	setupTestDB(t)

	var hitDirectSubject atomic.Bool
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v0/subjects/425978" {
			hitDirectSubject.Store(true)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":425978,"name":"Legacy Anime","name_cn":"旧订阅番","images":{"large":"https://lain.bgm.tv/pic/cover/l/ab/cd/425978.jpg"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer bgmSrv.Close()

	sub := database.Subscription{
		TitleCN:          "旧订阅番",
		MetadataProvider: "",
		MetadataID:       "",
		BangumiID:        "425978",
		CoverURL:         "",
	}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		md: metadata.NewBGMTVProvider("", []string{bgmSrv.URL}),
	}
	checked, healed, failed := srv.healMissingSubscriptionCoversDetailed(context.Background(), false)
	if !hitDirectSubject.Load() {
		t.Fatal("expected healMissingSubscriptionCoversDetailed to query Bangumi subject directly via legacy sub.BangumiID")
	}
	if checked != 1 || healed != 1 || failed != 0 {
		t.Fatalf("expected checked=1 healed=1 failed=0, got checked=%d healed=%d failed=%d", checked, healed, failed)
	}

	var refreshed database.Subscription
	if err := database.DB.First(&refreshed, sub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.CoverURL != "https://lain.bgm.tv/pic/cover/l/ab/cd/425978.jpg" {
		t.Fatalf("expected healed cover_url, got %q", refreshed.CoverURL)
	}
}
