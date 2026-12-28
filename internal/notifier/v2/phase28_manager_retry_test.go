package v2

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/event"
)

type failingThenOKNotifier struct {
	name      string
	failUntil int32
	calls     atomic.Int32
}

func (f *failingThenOKNotifier) Name() string { return f.name }

func (f *failingThenOKNotifier) Send(_ context.Context, _, _ string) error {
	n := f.calls.Add(1)
	if n <= f.failUntil {
		return errors.New("temporary downstream failure")
	}
	return nil
}

func TestPhase28_NotifyManagerLifecycleReloadStatsAndLogs(t *testing.T) {
	origDB := database.DB
	db := newTestMemoryDB(t)
	database.DB = db
	defer func() { database.DB = origDB }()

	bus := event.New()
	n1 := newRecordNotifier("telegram")
	n2 := newRecordNotifier("wecom")

	mgr := NewNotifyManager([]Notifier{n1}, bus)
	if mgr.IsEnabled() {
		t.Fatal("manager should not be enabled before Start")
	}

	mgr.SetEnabled(true)
	if !mgr.IsEnabled() {
		t.Fatal("manager should be enabled after SetEnabled(true)")
	}
	// idempotent start
	mgr.Start()

	// SetReloader + Reload + Notifiers
	mgr.SetReloader(func() []Notifier { return []Notifier{n1, n2} })
	mgr.Reload()
	gotNotifiers := mgr.Notifiers()
	if len(gotNotifiers) != 2 {
		t.Fatalf("expected 2 notifiers after Reload, got %d", len(gotNotifiers))
	}

	// Publish events via bus to exercise subscribeEvents & stats
	bus.Publish(core.Event{
		Type: core.EventDownloadStarted,
		Time: time.Now(),
		Payload: map[string]any{
			"title":       "Frieren E01",
			"anime_title": "葬送的芙莉莲",
			"size":        int64(1024 * 1024 * 512),
			"season":      1,
			"episode":     1,
		},
	})
	bus.Publish(core.Event{
		Type: core.EventDownloadCompleted,
		Time: time.Now(),
		Payload: map[string]any{
			"title":       "Frieren E01",
			"anime_title": "葬送的芙莉莲",
			"size":        int64(1024 * 1024 * 512),
			"duration":    "30s",
			"episode":     1,
		},
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if n1.count() >= 2 && n2.count() >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n1.count() < 2 || n2.count() < 2 {
		t.Fatalf("expected >=2 notifications per channel, got n1=%d n2=%d", n1.count(), n2.count())
	}

	// Record manual logs including failed & dlq for stats/filter/clear checks
	mgr.RecordManualLog("test.event", "telegram", "Manual Fail", "body", "failed", "boom")
	mgr.RecordManualLog("test.event", "wecom", "Manual DLQ", "body", "dlq", "dead")

	// SetEnabled(false) stops & flushes logQueue to DB
	mgr.SetEnabled(false)
	if mgr.IsEnabled() {
		t.Fatal("manager should be disabled after SetEnabled(false)")
	}

	statsMap := mgr.GetStats()
	if statsMap["telegram.success"] < 2 || statsMap["wecom.success"] < 2 {
		t.Fatalf("unexpected manager stats: %+v", statsMap)
	}

	total, logs, err := GetNotificationLogs(NotificationLogFilter{
		Channel:   "telegram",
		Status:    "failed",
		EventType: "test.event",
		Page:      0,
		PageSize:  200,
	})
	if err != nil {
		t.Fatalf("GetNotificationLogs failed: %v", err)
	}
	if total != 1 || len(logs) != 1 {
		t.Fatalf("expected 1 filtered log, got total=%d len=%d", total, len(logs))
	}

	nStats, err := GetNotificationStats()
	if err != nil {
		t.Fatalf("GetNotificationStats failed: %v", err)
	}
	if nStats.Total < 6 || nStats.Success < 4 || nStats.Failed < 1 || nStats.DLQ < 1 {
		t.Fatalf("unexpected notification stats: %+v", nStats)
	}
	if nStats.ChannelStats["telegram"].Success < 2 || nStats.ChannelStats["telegram"].Failed < 1 {
		t.Fatalf("unexpected channel stats: %+v", nStats.ChannelStats)
	}

	// ClearNotificationLogs with days > 0 (keeps recent logs) and days <= 0 (clears all)
	oldEntry := database.NotificationLog{
		EventType: "old.event",
		Channel:   "telegram",
		Title:     "Old",
		Content:   "old",
		Status:    "success",
	}
	oldEntry.CreatedAt = time.Now().AddDate(0, 0, -10)
	if err := db.Create(&oldEntry).Error; err != nil {
		t.Fatalf("insert old log failed: %v", err)
	}
	if err := ClearNotificationLogs(5); err != nil {
		t.Fatalf("ClearNotificationLogs(5) failed: %v", err)
	}
	if err := ClearNotificationLogs(0); err != nil {
		t.Fatalf("ClearNotificationLogs(0) failed: %v", err)
	}
	afterTotal, _, err := GetNotificationLogs(NotificationLogFilter{})
	if err != nil || afterTotal != 0 {
		t.Fatalf("expected 0 logs after clear all, got total=%d err=%v", afterTotal, err)
	}

	// Nil DB error branches
	database.DB = nil
	if _, _, err := GetNotificationLogs(NotificationLogFilter{}); err == nil {
		t.Fatal("expected error when database.DB is nil")
	}
	if err := ClearNotificationLogs(0); err == nil {
		t.Fatal("expected error on ClearNotificationLogs when database.DB is nil")
	}
	emptyStats, err := GetNotificationStats()
	if err != nil || emptyStats.Total != 0 {
		t.Fatalf("expected empty stats on nil DB, got %+v err=%v", emptyStats, err)
	}
}

func TestPhase28_NotifyManagerHandleFailureAndRetryScheduler(t *testing.T) {
	origDB := database.DB
	db := newTestMemoryDB(t)
	database.DB = db
	defer func() { database.DB = origDB }()

	flaky := &failingThenOKNotifier{name: "flaky", failUntil: 1}
	mgr := NewNotifyManager([]Notifier{flaky}, nil)
	mgr.Start()
	defer mgr.Stop()

	// 1. Direct DLQ when RetryCount >= MaxRetries
	dlqMsg := &NotifyMessage{
		Title:      "DLQ Test",
		Content:    "body",
		EventType:  "download.failed",
		RetryCount: 2,
		MaxRetries: 2,
	}
	mgr.handleFailure(flaky, dlqMsg, "rendered", errors.New("permanent err"))

	// 2. Enqueue retryable failure via handleFailure (populates retryChan)
	retryable := &NotifyMessage{
		Title:      "Retry Test",
		Content:    "body",
		EventType:  "download.failed",
		RetryCount: 0,
		MaxRetries: 3,
	}
	mgr.handleFailure(flaky, retryable, "rendered", errors.New("transient err"))

	// 3. Also inject an already-due message directly into retryChan so retryScheduler dispatches it on the 5s tick
	dueMsg := &NotifyMessage{
		Title:      "Due Retry",
		Content:    "body",
		EventType:  "download.completed",
		Target:     "flaky",
		RetryCount: 1,
		MaxRetries: 3,
		NextRunAt:  time.Now().Add(-time.Second),
	}
	// First call fails (failUntil=1), second call succeeds!
	_ = flaky.Send(context.Background(), "prime", "prime")
	mgr.retryChan <- dueMsg

	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) {
		if flaky.calls.Load() >= 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if flaky.calls.Load() < 2 {
		t.Fatalf("expected retryScheduler to dispatch due message to flaky notifier, calls=%d", flaky.calls.Load())
	}
}

type stubCoreNotifier struct {
	name      string
	failUntil int32
	calls     atomic.Int32
}

func (s *stubCoreNotifier) Name() string { return s.name }
func (s *stubCoreNotifier) Send(_ context.Context, _, _ string) error {
	if s.calls.Add(1) <= s.failUntil {
		return errors.New("send failed")
	}
	return nil
}

type memoryDLQ struct {
	mu   sync.Mutex
	jobs []*NotificationJob
}

func (m *memoryDLQ) Store(job *NotificationJob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs = append(m.jobs, job)
	return nil
}

func (m *memoryDLQ) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.jobs)
}

func TestPhase28_AsyncCenterFailureRetryAndDLQ(t *testing.T) {
	// Exercise DefaultDLQ.Store
	logDLQ := &DefaultDLQ{}
	if err := logDLQ.Store(&NotificationJob{ID: "j1", Title: "log-dlq", Target: "test", RetryCount: 1, LastError: errors.New("err")}); err != nil {
		t.Fatalf("DefaultDLQ.Store failed: %v", err)
	}

	dlq := &memoryDLQ{}
	ac := NewAsyncCenter(1, dlq)
	flaky := &stubCoreNotifier{name: "flaky", failUntil: 1}
	alwaysFail := &stubCoreNotifier{name: "dead", failUntil: 99}
	ac.RegisterNotifier(flaky)
	ac.RegisterNotifier(alwaysFail)
	ac.Start(context.Background())
	defer ac.Stop()

	// 1. Trigger DLQ directly when RetryCount >= RetryLimit
	ac.handleFailure("dead", &NotificationJob{
		Title:      "DLQ Job",
		RetryCount: 1,
		RetryLimit: 1,
	}, errors.New("fatal"))
	if dlq.count() != 1 {
		t.Fatalf("expected 1 DLQ job, got %d", dlq.count())
	}

	// 2. Trigger retryLoop: send due job into retryChan so 1s ticker re-dispatches to jobQueue
	_ = flaky.Send(context.Background(), "prime", "prime") // consume the 1 failure
	ac.retryChan <- &NotificationJob{
		Title:      "Retry Job",
		Content:    "hello",
		Target:     "flaky",
		RetryCount: 1,
		RetryLimit: 3,
		NextRunAt:  time.Now().Add(-time.Second),
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if flaky.calls.Load() >= 2 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if flaky.calls.Load() < 2 {
		t.Fatalf("expected AsyncCenter retryLoop to re-dispatch job, calls=%d", flaky.calls.Load())
	}

	// 3. Normal handleFailure retry enqueue
	ac.handleFailure("flaky", &NotificationJob{
		Title:      "Queued Retry",
		RetryCount: 0,
		RetryLimit: 2,
	}, errors.New("temp"))
}

func TestPhase28_TemplateManagerSaveToDBAndHelpers(t *testing.T) {
	// toTemplateString branches
	if got := toTemplateString(nil); got != "" {
		t.Fatalf("expected empty for nil, got %q", got)
	}
	if got := toTemplateString("<no value>"); got != "" {
		t.Fatalf("expected empty for <no value>, got %q", got)
	}
	if got := toTemplateString("hello"); got != "hello" {
		t.Fatalf("expected hello, got %q", got)
	}
	if got := toTemplateString(42); got != "42" {
		t.Fatalf("expected 42, got %q", got)
	}
	if got := tmplTruncate(int64(5), "abcdefgh"); got != "ab..." {
		t.Fatalf("unexpected tmplTruncate: %q", got)
	}
	if got := tmplTruncate("abcdefgh", int64(3)); got != "abc" {
		t.Fatalf("unexpected short tmplTruncate: %q", got)
	}

	// SaveToDB error when db is nil
	origDB := database.DB
	database.DB = nil
	tmNoDB := NewTemplateManager()
	if err := tmNoDB.SaveToDB(); err == nil {
		t.Fatal("expected SaveToDB error when DB is nil")
	}

	// SaveToDB success with SQLite memory DB
	db := newTestMemoryDB(t)
	database.DB = db
	defer func() { database.DB = origDB }()

	tm := NewTemplateManagerWithDB(db)
	if err := tm.SetTemplate("download.completed", "telegram", "Done: {{.Title | upper}}"); err != nil {
		t.Fatalf("SetTemplate failed: %v", err)
	}
	if err := tm.SaveToDB(); err != nil {
		t.Fatalf("SaveToDB failed: %v", err)
	}

	tmReload := NewTemplateManagerWithDB(db)
	if err := tmReload.LoadFromDB(); err != nil {
		t.Fatalf("LoadFromDB failed: %v", err)
	}
	rendered, err := tmReload.RenderForChannel("download.completed", "telegram", map[string]any{"Title": "anime"})
	if err != nil || !strings.Contains(rendered, "ANIME") {
		t.Fatalf("expected reloaded template to render ANIME, got %q err=%v", rendered, err)
	}
}

func TestPhase28_AdaptersNamesAndSend(t *testing.T) {
	var hitDingTalk, hitWeCom, hitFeishu, hitTelegram, hitOneBot atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/dingtalk"):
			hitDingTalk.Add(1)
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case strings.HasPrefix(r.URL.Path, "/wecom"):
			hitWeCom.Add(1)
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case strings.HasPrefix(r.URL.Path, "/feishu"):
			hitFeishu.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
		case strings.HasPrefix(r.URL.Path, "/bot"):
			hitTelegram.Add(1)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case strings.HasPrefix(r.URL.Path, "/send_group_msg"):
			hitOneBot.Add(1)
			_, _ = w.Write([]byte(`{"status":"ok","retcode":0}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()

	// DingTalk with secret and existing query param
	dt := NewDingTalkNotifier(srv.URL+"/dingtalk?access_token=abc", "SECtest")
	if dt.Name() != "钉钉" {
		t.Fatalf("unexpected DingTalk name: %s", dt.Name())
	}
	if err := dt.Send(ctx, "Title", "Body"); err != nil {
		t.Fatalf("DingTalk Send failed: %v", err)
	}
	if err := NewDingTalkNotifier("", "").Send(ctx, "T", "B"); err == nil {
		t.Fatal("expected error for empty DingTalk URL")
	}

	// WeCom
	wc := NewWeComNotifier(srv.URL + "/wecom")
	if wc.Name() != "企业微信" {
		t.Fatalf("unexpected WeCom name: %s", wc.Name())
	}
	if err := wc.Send(ctx, "Title", "Body"); err != nil {
		t.Fatalf("WeCom Send failed: %v", err)
	}
	if err := NewWeComNotifier("").Send(ctx, "T", "B"); err == nil {
		t.Fatal("expected error for empty WeCom URL")
	}

	// Feishu
	fs := NewFeishuNotifier(srv.URL + "/feishu")
	if fs.Name() != "飞书" {
		t.Fatalf("unexpected Feishu name: %s", fs.Name())
	}
	if err := fs.Send(ctx, "Title", "Body"); err != nil {
		t.Fatalf("Feishu Send failed: %v", err)
	}
	if err := NewFeishuNotifier("").Send(ctx, "T", "B"); err == nil {
		t.Fatal("expected error for empty Feishu URL")
	}

	// Telegram
	srvURL, _ := url.Parse(srv.URL)
	tg := NewTelegramNotifier("token123", "chat456")
	tg.httpClient = &http.Client{
		Timeout: 5 * time.Second,
		Transport: phase28RoundTripFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.URL.Scheme = srvURL.Scheme
			clone.URL.Host = srvURL.Host
			return http.DefaultTransport.RoundTrip(clone)
		}),
	}
	if tg.Name() != "Telegram" {
		t.Fatalf("unexpected Telegram name: %s", tg.Name())
	}
	if err := tg.Send(ctx, "Title", "Body"); err != nil {
		t.Fatalf("Telegram Send failed: %v", err)
	}
	if err := NewTelegramNotifier("", "").Send(ctx, "T", "B"); err == nil {
		t.Fatal("expected error for empty Telegram token/chatID")
	}

	// OneBot
	ob := NewOneBotNotifier(srv.URL, "secret", 0, 123456)
	if ob.Name() != "QQ(OneBot)" {
		t.Fatalf("unexpected OneBot name: %s", ob.Name())
	}
	if err := ob.Send(ctx, "Title", "Body"); err != nil {
		t.Fatalf("OneBot Send failed: %v", err)
	}

	if hitDingTalk.Load() != 1 || hitWeCom.Load() != 1 || hitFeishu.Load() != 1 || hitTelegram.Load() != 1 || hitOneBot.Load() != 1 {
		t.Fatalf("expected 1 hit per adapter, got dt=%d wc=%d fs=%d tg=%d ob=%d",
			hitDingTalk.Load(), hitWeCom.Load(), hitFeishu.Load(), hitTelegram.Load(), hitOneBot.Load())
	}
}

type phase28RoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase28RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
