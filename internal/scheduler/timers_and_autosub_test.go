package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type stubMetadataProvider struct {
	name      string
	results   []core.Anime
	searchErr error
	lastQuery string
}

func (p *stubMetadataProvider) Name() string { return p.name }

func (p *stubMetadataProvider) SearchAnime(_ context.Context, keyword string) ([]core.Anime, error) {
	p.lastQuery = keyword
	if p.searchErr != nil {
		return nil, p.searchErr
	}
	return p.results, nil
}

func (p *stubMetadataProvider) GetAnime(_ context.Context, id string) (core.Anime, error) {
	return core.Anime{ID: id, Provider: p.name}, nil
}

func (p *stubMetadataProvider) GetEpisodes(_ context.Context, _ string, _ int) ([]core.Episode, error) {
	return nil, nil
}

func (p *stubMetadataProvider) GetCollections(_ context.Context, _ string) ([]core.Anime, error) {
	return nil, nil
}

func TestRunTimersLifecycleAndHotReload(t *testing.T) {
	db := pipelineDB(t)
	cfg := config.Load()
	cfg.Scheduler.RSSInterval = 24 * time.Hour
	cfg.Scheduler.OrganizerInterval = 24 * time.Hour
	cfg.Scheduler.SupplementInterval = 24 * time.Hour
	cfg.Scheduler.SyncBangumiInterval = 24 * time.Hour
	cfg.Scheduler.SeedCleanupInterval = 24 * time.Hour

	bm := backup.NewBackupManager(cfg)
	rssCh := make(chan struct{}, 8)
	s := &Scheduler{
		cfg:           cfg,
		source:        runtimeRSS{fetched: rssCh},
		mikanRSSURL:   "fixture-rss",
		backupManager: bm,
	}

	// 启动前记录基线 goroutine 数量（容许调度器外的少量波动）
	runtime.GC()
	beforeGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithCancel(context.Background())
	done := s.StartAsync(ctx)

	// 1. 启动即触发首次 RSS 轮询
	select {
	case <-rssCh:
	case <-time.After(2 * time.Second):
		t.Fatal("启动后未立即触发首次 RSS 轮询")
	}

	// 2. settingsChanged 热刷新：缩短 RSS_INTERVAL 并修改 CLOUD115_STRM_CONFIG 触发 cloud115Ticker 重置
	if err := db.Save(&database.Setting{Key: "RSS_INTERVAL", Value: "35ms"}).Error; err != nil {
		t.Fatal(err)
	}
	strmCfgRaw, _ := json.Marshal(cloud115.StrmConfig{
		AutoExport:                true,
		AutoExportIntervalMinutes: 15,
	})
	if err := db.Save(&database.Setting{Key: cloud115.SettingKeyStrmConfig, Value: string(strmCfgRaw)}).Error; err != nil {
		t.Fatal(err)
	}
	s.ReloadIntervals()

	select {
	case <-rssCh:
	case <-time.After(2 * time.Second):
		t.Fatal("settingsChanged 热刷新后未按新间隔触发 RSS 轮询")
	}

	// 3. ctx 取消后 12 个 ticker 正常 Stop、30s 延迟补全 goroutine 立即退出无泄漏、backupManager defer 停止
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ctx 取消后 runTimers 未及时退出（疑似 30s 延迟补全或 ticker 泄漏）")
	}

	// 给 runtime 一点时间回收刚退出的 goroutine
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= beforeGoroutines+4 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > beforeGoroutines+4 {
		t.Fatalf("ctx 取消后 goroutine 疑似泄漏: before=%d after=%d", beforeGoroutines, after)
	}

	// 校验 backupManager 已被 defer Stop（可安全幂等再次 Stop，不会卡死）
	bm.Stop()
}

func TestAutoCreateSubscriptionMikanAndFallback(t *testing.T) {
	t.Run("Mikan详情页提取与幂等复用以及停用拒绝", func(t *testing.T) {
		db := pipelineDB(t)
		origTransport := httpx.Default.Transport
		t.Cleanup(func() { httpx.Default.Transport = origTransport })

		httpx.Default.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			html := `<html><body>
				<button class="js-subscribe_bangumi_page" data-bangumiid="3899"></button>
				<div class="bangumi-poster" style="background-image:url('/images/Bangumi/3899.jpg')"></div>
			</body></html>`
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(html)),
				Header:     make(http.Header),
			}, nil
		})

		mikanSrc := source.NewMikanSource("mikanime.tv", "", nil)
		s := &Scheduler{source: mikanSrc}
		item := core.TorrentItem{
			Title:      "[SubGroup] 葬送的芙莉莲 - 01 [1080P].mkv",
			EpisodeURL: "https://mikanime.tv/Home/Episode/abcdef123456",
		}

		// 首次创建
		subID1, err := autoCreateSubscription(context.Background(), s, item)
		if err != nil {
			t.Fatalf("首次自动创建订阅失败: %v", err)
		}
		if subID1 == 0 {
			t.Fatal("期望返回非零订阅 ID")
		}
		var created database.Subscription
		if err := db.First(&created, subID1).Error; err != nil {
			t.Fatalf("查询新建订阅失败: %v", err)
		}
		if created.MikanID != "3899" || created.CoverURL != "https://mikanime.tv/images/Bangumi/3899.jpg" {
			t.Fatalf("提取的 Mikan 元数据不符: %+v", created)
		}

		// 再次命中相同 mikan_id 幂等复用
		subID2, err := autoCreateSubscription(context.Background(), s, item)
		if err != nil {
			t.Fatalf("幂等复用失败: %v", err)
		}
		if subID2 != subID1 {
			t.Fatalf("期望幂等复用 ID=%d，实际=%d", subID1, subID2)
		}

		// 将订阅设为 Enabled=false 后应返回 "订阅已停用"
		disabled := false
		if err := db.Model(&created).Update("enabled", &disabled).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := autoCreateSubscription(context.Background(), s, item); err == nil || !strings.Contains(err.Error(), "订阅已停用") {
			t.Fatalf("期望返回「订阅已停用」，实际: %v", err)
		}
	})

	t.Run("详情页缺失回退_metadataProvider为nil", func(t *testing.T) {
		pipelineDB(t)
		s := &Scheduler{metadataProvider: nil}
		item := core.TorrentItem{Title: "[Sub] 测试番剧 - 01.mkv"}
		if _, err := autoCreateSubscription(context.Background(), s, item); err == nil || !strings.Contains(err.Error(), "无法识别番剧") {
			t.Fatalf("期望 metadataProvider==nil 返回错误，实际: %v", err)
		}
	})

	t.Run("回退标题搜索_TMDB显式季号剥离与建订阅", func(t *testing.T) {
		db := pipelineDB(t)
		md := &stubMetadataProvider{
			name: "TMDB",
			results: []core.Anime{
				{ID: "tv/209867", TitleCN: "葬送的芙莉莲", TMDBID: "tv/209867"},
			},
		}
		s := &Scheduler{metadataProvider: md}
		item := core.TorrentItem{Title: "[ANi] 葬送的芙莉莲 S02 - 03 [1080P].mp4"}
		subID, err := createSubscriptionFromTitle(context.Background(), s, item, "葬送的芙莉莲 S02")
		if err != nil {
			t.Fatalf("TMDB 回退创建订阅失败: %v", err)
		}
		if md.lastQuery != "葬送的芙莉莲" {
			t.Fatalf("期望 TMDB 搜索词已剥离季号，实际: %q", md.lastQuery)
		}
		var sub database.Subscription
		if err := db.First(&sub, subID).Error; err != nil {
			t.Fatal(err)
		}
		if sub.Season != 2 {
			t.Fatalf("期望 Season=2，实际=%d", sub.Season)
		}
	})

	t.Run("回退标题搜索_搜索报错_空结果_sameAnimeTitle不匹配", func(t *testing.T) {
		pipelineDB(t)
		item := core.TorrentItem{Title: "[Sub] 孤独摇滚 - 01.mkv"}

		sErr := &Scheduler{metadataProvider: &stubMetadataProvider{name: "Bangumi", searchErr: errors.New("upstream 502")}}
		if _, err := createSubscriptionFromTitle(context.Background(), sErr, item, "孤独摇滚"); err == nil || !strings.Contains(err.Error(), "搜索番剧失败") {
			t.Fatalf("期望搜索报错，实际: %v", err)
		}

		sEmpty := &Scheduler{metadataProvider: &stubMetadataProvider{name: "Bangumi", results: nil}}
		if _, err := createSubscriptionFromTitle(context.Background(), sEmpty, item, "孤独摇滚"); err == nil || !strings.Contains(err.Error(), "未找到匹配的番剧") {
			t.Fatalf("期望空结果报错，实际: %v", err)
		}

		sMismatch := &Scheduler{metadataProvider: &stubMetadataProvider{
			name:    "Bangumi",
			results: []core.Anime{{ID: "999", TitleCN: "完全不相关的另一部动画"}},
		}}
		if _, err := createSubscriptionFromTitle(context.Background(), sMismatch, item, "孤独摇滚"); err == nil || !strings.Contains(err.Error(), "无法核实番剧") {
			t.Fatalf("期望 sameAnimeTitle 校验拒绝，实际: %v", err)
		}
	})
}

func TestBestMatchPriority(t *testing.T) {
	if got := bestMatch(nil, "Frieren"); got != nil {
		t.Fatalf("空切片应返回 nil，实际: %+v", got)
	}

	// 1. 精确匹配（忽略大小写，TitleCN 或 TitleEN）优先于更长子串
	exactResults := []core.Anime{
		{ID: "1", TitleCN: "葬送的芙莉莲 第二季 特别篇"},
		{ID: "2", TitleCN: "葬送的芙莉莲", TitleEN: "Frieren"},
	}
	if got := bestMatch(exactResults, "frieren"); got == nil || got.ID != "2" {
		t.Fatalf("期望 TitleEN 精确匹配 ID=2，实际: %+v", got)
	}

	// 2. 子串匹配选 TitleCN 长度最长者
	subResults := []core.Anime{
		{ID: "10", TitleCN: "进击的巨人"},
		{ID: "11", TitleCN: "进击的巨人 最终季 完结篇"},
	}
	if got := bestMatch(subResults, "进击的巨人 最终季"); got == nil || got.ID != "11" {
		t.Fatalf("期望子串最长匹配 ID=11，实际: %+v", got)
	}

	// 3. 无精确与子串匹配时兜底返回 results[0]
	fallbackResults := []core.Anime{
		{ID: "20", TitleCN: "甲番剧"},
		{ID: "21", TitleCN: "乙番剧"},
	}
	if got := bestMatch(fallbackResults, "未知标题"); got == nil || got.ID != "20" {
		t.Fatalf("期望兜底返回 results[0] (ID=20)，实际: %+v", got)
	}
}

func TestProcessRSSFeedAggregatesPersonalSkippedLogs(t *testing.T) {
	pipelineDB(t)
	s := &Scheduler{}

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	items := []core.TorrentItem{
		{Title: "[Sub] 未匹配番剧A - 01", URL: "https://example.test/1.torrent"},
		{Title: "[Sub] 未匹配番剧B - 02", URL: "https://example.test/2.torrent"},
		{Title: "[Sub] 未匹配番剧C - 03", URL: "https://example.test/3.torrent"},
		{Title: "[Sub] 未匹配番剧D - 04", URL: "https://example.test/4.torrent"},
		{Title: "[Sub] 未匹配番剧E - 05", URL: "https://example.test/5.torrent"},
	}
	s.processRSSFeed(context.Background(), items, nil, core.RSSModePersonal, true)

	logs := buf.String()
	if got := strings.Count(logs, "个人RSS模式:"); got != 1 {
		t.Fatalf("期望个人 RSS 跳过日志聚合为 1 行，实际出现 %d 次:\n%s", got, logs)
	}
	if !strings.Contains(logs, "共跳过 5 个未匹配种子") {
		t.Fatalf("期望摘要包含跳过总数 5:\n%s", logs)
	}
	if !strings.Contains(logs, "未匹配番剧A") || !strings.Contains(logs, "未匹配番剧B") || strings.Contains(logs, "未匹配番剧C") {
		t.Fatalf("期望摘要仅包含至多 2 个样例标题:\n%s", logs)
	}
}
