package scheduler

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
)

type phase41ErrRoundTripper struct {
	err error
}

func (e *phase41ErrRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, e.err
}

func TestPhase41_PollDownloadsSuppressesDuplicateErrorOnCooldownTrip(t *testing.T) {
	db := pipelineDB(t)
	en := true
	sub := database.Subscription{TitleCN: "Phase41 QB 降噪测试", Enabled: &en}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Status:         "downloading",
		TorrentHash:    "p41hash",
	}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	// Simulate an already-refused port so List trips stage=list cooldown cleanly without external network.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := srv.URL
	srv.Close()

	qb := downloader.NewQBittorrent(closedURL, "u", "p", "Ani-Go")
	s := &Scheduler{downloader: qb}

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	// 4 consecutive polls: trips cooldown & remains inside cooldown window.
	for i := 0; i < 4; i++ {
		s.pollDownloads(context.Background())
	}

	logs := buf.String()
	if strings.Contains(logs, "列表拉取超时") || strings.Contains(logs, "登录超时") {
		t.Fatalf("connection refused must not be logged as timeout:\n%s", logs)
	}
	if got := strings.Count(logs, "❌ 获取下载列表失败"); got > 2 {
		t.Fatalf("expected duplicate ❌ 获取下载列表失败 lines to be suppressed once cooldown trips, got %d:\n%s", got, logs)
	}
	if !strings.Contains(logs, "冷却熔断") {
		t.Fatalf("expected cooldown notice in logs:\n%s", logs)
	}
	// Verify specifically that once cooldown trips (stage=list or stage=login), subsequent polls emit 0 ❌ errors.
	buf.Reset()
	s.pollDownloads(context.Background())
	s.pollDownloads(context.Background())
	afterLogs := buf.String()
	if strings.Contains(afterLogs, "❌ 获取下载列表失败") {
		t.Fatalf("expected 0 ❌ 获取下载列表失败 during cooldown, got:\n%s", afterLogs)
	}
}

func TestPhase41_PollSyncBangumi401CooldownDedupAndSettingsGuidance(t *testing.T) {
	setupCloud115StrmTestDB(t)
	putPhase23Setting(t, "BGMTV_USERNAME", "phase41user")

	var status atomic.Int32
	status.Store(http.StatusUnauthorized)
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		code := int(status.Load())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if code == http.StatusOK {
			_, _ = w.Write([]byte(`{"total":0,"limit":30,"offset":0,"data":[]}`))
		}
	}))
	defer srv.Close()

	bgm := metadata.NewBGMTVProvider("expired-p41-token", []string{srv.URL})
	bus := &captureEventBus{}
	s := &Scheduler{
		metadataProvider: bgm,
		bus:              bus,
	}

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	// 1st poll: hits upstream 401, enters cooldown, logs guidance, emits 1 fault event.
	s.pollSyncBangumi(context.Background())
	// 2nd & 3rd polls: within cooldown window -> 0 upstream hits, downgraded notice once, no duplicate fault event or ❌ line.
	s.pollSyncBangumi(context.Background())
	s.pollSyncBangumi(context.Background())

	if got := hits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream request before cooldown suppressed subsequent syncs, got %d", got)
	}

	bus.mu.Lock()
	events := append([]core.Event(nil), bus.events...)
	bus.mu.Unlock()
	if len(events) != 1 || events[0].Type != notify.EventFaultBGMToken401 {
		t.Fatalf("expected exactly 1 EventFaultBGMToken401 across 3 polls, got %d", len(events))
	}
	msg, _ := events[0].Payload["message"].(string)
	if !strings.Contains(msg, "设置页") || !strings.Contains(msg, "UserToken") {
		t.Fatalf("expected fault event message to guide updating UserToken in settings page, got %q", msg)
	}

	logs := buf.String()
	if got := strings.Count(logs, "❌ 获取 Bangumi 收藏失败"); got != 0 {
		t.Fatalf("expected 0 duplicate ❌ lines when metadata enters cooldown (Phase 47 merged log), got %d:\n%s", got, logs)
	}
	if got := strings.Count(logs, "Bangumi 收藏同步已触发令牌失效保护"); got != 1 {
		t.Fatalf("expected exactly 1 merged cooldown summary across repeated polls, got %d:\n%s", got, logs)
	}
	if !strings.Contains(logs, "前往设置页更新") {
		t.Fatalf("expected settings page guidance in logs:\n%s", logs)
	}

	// Token rotated -> cooldown resets -> sync recovers cleanly.
	status.Store(http.StatusOK)
	bgm.SetUserToken("fresh-p41-token")
	s.pollSyncBangumi(context.Background())
	if !strings.Contains(buf.String(), "Bangumi 收藏同步已恢复正常") {
		t.Fatalf("expected recovery log after token update, got:\n%s", buf.String())
	}

	// Sanity check helper classification on wrapped cooldown error
	if !isBGMAuthCooldownError(errors.Join(metadata.ErrBGMUnauthorized, metadata.ErrBGMAuthCooldown)) {
		t.Fatal("expected ErrBGMAuthCooldown to be classified as auth cooldown error")
	}
	if isBGMAuthCooldownError(errors.New("network reset")) {
		t.Fatal("unexpected cooldown classification for network reset")
	}
	_ = time.Second
}
