package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/event"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/wash"
)

func TestSchedulerWashCompletedEmitsNotifyEventWithoutDuplicate(t *testing.T) {
	prev := database.DB
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = prev
	})

	dir := t.TempDir()
	if err := database.Init(filepath.Join(dir, "sched-wash-notify.db")); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Save(&database.Setting{Key: "DISK_MIN_FREE_GB", Value: "0"}).Error; err != nil {
		t.Fatal(err)
	}

	tvDir := filepath.Join(dir, "tv")
	dlDir := filepath.Join(dir, "downloads")
	oldFile := filepath.Join(tvDir, "芙莉莲", "Season 1", "芙莉莲 S01E01.mkv")
	writeSchedMKV(t, oldFile, "OLD-ANI-720P")
	newSrc := filepath.Join(dlDir, "bdrip-01.mkv")
	newBytes := writeSchedMKV(t, newSrc, "NEW-LOLIHOUSE-BDRIP")

	newHash := strings.Repeat("b", 40)
	dl := &washSchedulerDownloader{
		tasks: []core.DownloadTask{{
			Hash:        newHash,
			Name:        "[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit][简繁内封]",
			Progress:    1.0,
			Status:      "uploading",
			ContentPath: newSrc,
			SavePath:    dlDir,
			Size:        int64(len(newBytes)),
		}},
	}
	org := organizer.New("{title_cn}/Season {season}/{title_cn} S{season:02}E{ep:02}{ext}", "", "", tvDir, filepath.Join(dir, "movies"), true, nil)

	coreBus := event.New()
	notifyBus := notify.NewBus(database.DB, notify.WithCoreBus(coreBus))
	t.Cleanup(func() {
		notifyBus.DetachCoreBus()
		_ = coreBus.Close(context.Background())
	})

	cfg := config.Load()
	cfg.Organizer.TVBasePath = tvDir
	s := New(cfg, nil, dl, org, coreBus, nil, nil)

	wcfg := wash.DefaultConfig()
	wcfg.Enabled = true
	wcfg.DryRun = false
	if _, err := wash.SaveGlobalConfig(database.DB, wcfg); err != nil {
		t.Fatal(err)
	}

	enabled := true
	sub := database.Subscription{TitleCN: "芙莉莲", Season: 1, Enabled: &enabled}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	oldKey := "1/1/1/old"
	oldEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Title:          "[ANi] Frieren - 01 [720P WebRip][CHT]",
		OriginalName:   "[ANi] Frieren - 01 [720P WebRip][CHT]",
		Status:         "organized",
		TorrentHash:    strings.Repeat("a", 40),
		OriginKey:      strings.Repeat("a", 40),
		ReservationKey: &oldKey,
		FinalPath:      oldFile,
		GroupName:      "ANi",
		Resolution:     "720p",
		OrganizedAt:    &now,
	}
	if err := database.DB.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}

	washKey := "1/1/1/wash"
	washEp := database.Episode{
		SubscriptionID:      sub.ID,
		Season:              1,
		Number:              1,
		Title:               "[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit][简繁内封]",
		OriginalName:        "[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit][简繁内封]",
		Status:              "downloaded",
		TorrentHash:         newHash,
		OriginKey:           newHash,
		ReservationKey:      &washKey,
		SourceFile:          "bdrip-01.mkv",
		DownloadRoot:        dlDir,
		FileSize:            int64(len(newBytes)),
		GroupName:           "LoliHouse",
		Resolution:          "1080p",
		WashTargetEpisodeID: oldEp.ID,
	}
	if err := database.DB.Create(&washEp).Error; err != nil {
		t.Fatal(err)
	}

	s.pollOrganizer(context.Background())
	coreBus.Wait()

	var alerts []database.NotificationAlert
	if err := database.DB.Order("id asc").Find(&alerts).Error; err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 1 {
		t.Fatalf("期望洗版仅产生 1 条 media.washed 告警（不与 EventFileOrganized 重复），实际 %d 条: %+v", len(alerts), alerts)
	}
	if alerts[0].EventType != notify.EventMediaWashed {
		t.Fatalf("期望事件类型 %q，实际 %q", notify.EventMediaWashed, alerts[0].EventType)
	}
	if !strings.Contains(alerts[0].Title, "芙莉莲") || !strings.Contains(alerts[0].Message, "->") {
		t.Fatalf("洗版告警标题或内容缺少关键信息: title=%q msg=%q", alerts[0].Title, alerts[0].Message)
	}
}

func TestSchedulerBGMTokenGuard401EmitsNotifyEventWithCooldown(t *testing.T) {
	prev := database.DB
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = prev
	})

	dir := t.TempDir()
	if err := database.Init(filepath.Join(dir, "sched-bgm401-notify.db")); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v0/me" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"title":"Unauthorized","description":"invalid access token"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	coreBus := event.New()
	notifyBus := notify.NewBus(database.DB, notify.WithCoreBus(coreBus))
	t.Cleanup(func() {
		notifyBus.DetachCoreBus()
		_ = coreBus.Close(context.Background())
	})

	provider := metadata.NewBGMTVProvider("expired-secret-token", []string{srv.URL})
	cfg := config.Load()
	s := New(cfg, nil, nil, nil, coreBus, provider, nil)

	// 连续触发两次定时校验：第一次写入告警，第二次命中同类故障冷却去重窗口
	s.pollBGMTokenGuard(context.Background())
	coreBus.Wait()
	s.pollBGMTokenGuard(context.Background())
	coreBus.Wait()

	st := mediasync.LoadBGMTokenStatus(database.DB, true)
	if st.Status != mediasync.BGMTokenStatusExpired || st.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("期望 BGM 守护状态为 expired/401，实际: %+v", st)
	}

	var alerts []database.NotificationAlert
	if err := database.DB.Where("event_type = ?", notify.EventFaultBGMToken401).Find(&alerts).Error; err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 1 {
		t.Fatalf("期望 BGM 401 告警在冷却窗口内去重为 1 条，实际 %d 条: %+v", len(alerts), alerts)
	}
	if alerts[0].Severity != notify.SeverityError {
		t.Fatalf("期望告警级别 error，实际 %q", alerts[0].Severity)
	}
}
