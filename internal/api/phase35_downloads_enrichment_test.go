package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase35_ListDownloadsEnrichesPipelineAndAnimeMetadata(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p35_dl.db")); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}

	sub1 := database.Subscription{
		TitleCN:      "葬送的芙莉莲",
		CoverURL:     "https://img.example.test/frieren.jpg",
		SubgroupName: "ANi",
		CustomPath:   "/downloads/Frieren",
	}
	if err := database.DB.Create(&sub1).Error; err != nil {
		t.Fatalf("create sub1: %v", err)
	}
	sub2 := database.Subscription{
		TitleCN:  "迷宫饭",
		CoverURL: "https://img.example.test/dungeon.jpg",
	}
	if err := database.DB.Create(&sub2).Error; err != nil {
		t.Fatalf("create sub2: %v", err)
	}

	now := time.Now()
	eps := []database.Episode{
		{
			SubscriptionID: sub1.ID,
			Season:         1,
			Number:         8,
			Status:         "downloading",
			TorrentHash:    "HASH_DL_001",
			GroupName:      "LoliHouse",
			Resolution:     "1080p",
		},
		{
			SubscriptionID: sub1.ID,
			Season:         1,
			Number:         7,
			Status:         "downloaded",
			TorrentHash:    "hash_pending_002",
			GroupName:      "LoliHouse",
			Resolution:     "1080p",
		},
		{
			SubscriptionID: sub1.ID,
			Season:         1,
			Number:         6,
			Status:         "organized",
			TorrentHash:    "hash_imported_003",
			FinalPath:      "/media/Frieren/S01E06.mkv",
			OrganizedAt:    &now,
			GroupName:      "ANi",
			Resolution:     "1080p",
		},
	}
	for _, ep := range eps {
		if err := database.DB.Create(&ep).Error; err != nil {
			t.Fatalf("create ep: %v", err)
		}
	}

	tasks := []core.DownloadTask{
		{Hash: "hash_dl_001", Name: "[LoliHouse] Frieren - 08.mkv", Status: "downloading", Progress: 0.45, Size: 1000, Done: 450, SpeedDown: 1024},
		{Hash: "HASH_PENDING_002", Name: "[LoliHouse] Frieren - 07.mkv", Status: "uploading", Progress: 1.0, Size: 1000, Done: 1000},
		{Hash: "hash_imported_003", Name: "[ANi] Frieren - 06.mkv", Status: "uploading", Progress: 1.0, Size: 1000, Done: 1000},
		{Hash: "hash_fallback_004", Name: "[Sub] Dungeon Meshi - 01.mkv", SavePath: "/downloads/迷宫饭", Status: "downloading", Progress: 0.2, Size: 1000, Done: 200},
		{Hash: "hash_unlinked_005", Name: "random-linux-iso.iso", SavePath: "/downloads/other", Status: "uploading", Progress: 1.0, Size: 500, Done: 500},
	}

	w := httptest.NewRecorder()
	srv := &Server{downloader: &stubDownloader{tasks: tasks}}
	srv.handleListDownloads(w, httptest.NewRequest(http.MethodGet, "/api/downloads?scope=all", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var got []struct {
		Hash           string   `json:"hash"`
		DisplayStatus  string   `json:"display_status"`
		SubscriptionID uint     `json:"subscription_id"`
		AnimeTitle     string   `json:"anime_title"`
		CoverURL       string   `json:"cover_url"`
		EpisodeNumber  *float32 `json:"episode_number"`
		ReleaseGroup   string   `json:"release_group"`
		Resolution     string   `json:"resolution"`
		PipelineStatus string   `json:"pipeline_status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("expected 5 items, got %d", len(got))
	}

	// 1. downloading via hash (case-insensitive)
	if got[0].SubscriptionID != sub1.ID || got[0].AnimeTitle != "葬送的芙莉莲" || got[0].CoverURL != sub1.CoverURL ||
		got[0].EpisodeNumber == nil || *got[0].EpisodeNumber != 8 || got[0].ReleaseGroup != "LoliHouse" ||
		got[0].Resolution != "1080p" || got[0].PipelineStatus != "downloading" {
		t.Fatalf("item 0 mismatch: %+v", got[0])
	}
	// 2. pending_import
	if got[1].PipelineStatus != "pending_import" || got[1].EpisodeNumber == nil || *got[1].EpisodeNumber != 7 {
		t.Fatalf("item 1 mismatch: %+v", got[1])
	}
	// 3. imported
	if got[2].PipelineStatus != "imported" || got[2].EpisodeNumber == nil || *got[2].EpisodeNumber != 6 {
		t.Fatalf("item 2 mismatch: %+v", got[2])
	}
	// 4. fallback by save_path title
	if got[3].SubscriptionID != sub2.ID || got[3].AnimeTitle != "迷宫饭" || got[3].PipelineStatus != "downloading" {
		t.Fatalf("item 3 fallback mismatch: %+v", got[3])
	}
	// 5. unlinked
	if got[4].SubscriptionID != 0 || got[4].AnimeTitle != "" || got[4].PipelineStatus != "unlinked" {
		t.Fatalf("item 4 unlinked mismatch: %+v", got[4])
	}
}
