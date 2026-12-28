package scheduler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

type multiFeedStubSource struct {
	core.Source
	feeds map[string][]core.TorrentItem
	errs  map[string]error
}

func (m *multiFeedStubSource) FetchRSS(_ context.Context, url string) ([]core.TorrentItem, error) {
	if err, ok := m.errs[url]; ok {
		return nil, err
	}
	return m.feeds[url], nil
}

type cooldownStubDownloader struct {
	core.Downloader
	err error
}

func (d *cooldownStubDownloader) List(_ context.Context) ([]core.DownloadTask, error) {
	return nil, d.err
}

func TestPollRSSAggregatesSummaryAcrossMultipleFeeds(t *testing.T) {
	db := pipelineDB(t)
	en := true
	subs := []database.Subscription{
		{TitleCN: "番剧甲", RSSURL: "https://rss.test/feed1", Enabled: &en},
		{TitleCN: "番剧乙", RSSURL: "https://rss.test/feed2", Enabled: &en},
		{TitleCN: "番剧丙", RSSURL: "https://rss.test/feed3", Enabled: &en},
	}
	for i := range subs {
		if err := db.Create(&subs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	src := &multiFeedStubSource{
		feeds: map[string][]core.TorrentItem{
			"https://rss.test/feed1": {},
			"https://rss.test/feed2": {
				{Title: "[Sub] 未匹配番剧X - 01", URL: "https://rss.test/x1.torrent"},
			},
		},
		errs: map[string]error{
			"https://rss.test/feed3": errors.New("upstream timeout"),
		},
	}

	cfg := config.Load()
	cfg.Mikan.RSSMode = core.RSSModePersonal
	s := &Scheduler{
		cfg:    cfg,
		source: src,
	}

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	s.pollRSS(context.Background())

	logs := buf.String()
	if got := strings.Count(logs, "✅ RSS 轮询完成"); got != 1 {
		t.Fatalf("expected exactly 1 aggregated RSS summary line, got %d:\n%s", got, logs)
	}
	if !strings.Contains(logs, "扫描 3 个源（失败 1），无新内容") {
		t.Fatalf("expected summary to report 3 feeds (1 failed), got:\n%s", logs)
	}
	if got := strings.Count(logs, "个人RSS模式:"); got != 1 {
		t.Fatalf("expected 1 aggregated personal-skipped line, got %d:\n%s", got, logs)
	}
}

func TestPollDownloadsSuppressesRepeatedCooldownLogs(t *testing.T) {
	db := pipelineDB(t)
	en := true
	sub := database.Subscription{TitleCN: "冷却测试", Enabled: &en}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:     1,
		Status:         "downloading",
		TorrentHash:    "abc123",
	}
	if err := db.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	s := &Scheduler{
		downloader: &cooldownStubDownloader{
			err: fmt.Errorf("查询下载列表失败 (stage=login): %w", downloader.ErrQBLoginCooldown),
		},
	}

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	for i := 0; i < 3; i++ {
		s.pollDownloads(context.Background())
	}

	logs := buf.String()
	if got := strings.Count(logs, "❌ 获取下载列表失败"); got != 0 {
		t.Fatalf("expected 0 repeated error logs during cooldown, got %d:\n%s", got, logs)
	}
	if got := strings.Count(logs, "冷却熔断窗口"); got != 1 {
		t.Fatalf("expected at most 1 cooldown notice across 3 polls, got %d:\n%s", got, logs)
	}
}
