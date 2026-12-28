package source

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestMultiSourceCachesAnimeToshoCooldownAcrossSearches(t *testing.T) {
	previous := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "multi_cooldown.db")); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sqlDB.Close()
		database.DB = previous
	})
	t.Setenv("ANIMETOSHO_DOMAIN", "")
	t.Setenv("ANIMETOSHO_ENABLED", "")

	now := time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC)
	var calls atomic.Int32

	tosho := NewAnimeToshoSource("feed.animetosho.test")
	tosho.eofThreshold = 3
	tosho.retryDelays = nil
	tosho.cooldownDuration = 3 * time.Minute
	tosho.now = func() time.Time { return now }
	tosho.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, io.EOF
		}),
	}

	ms := NewMultiSource(tosho)

	// 1st, 2nd, 3rd EOF via MultiSource.SearchAnime must reuse the same AnimeToshoSource instance
	for i := 1; i <= 3; i++ {
		if _, err := ms.SearchAnime(context.Background(), "demo"); err == nil {
			t.Fatalf("expected EOF error on call %d", i)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 upstream calls before cooldown, got %d", calls.Load())
	}
	if !tosho.IsInCooldown() {
		t.Fatal("expected AnimeToshoSource to enter cooldown after 3 EOFs via MultiSource")
	}

	// 4th call via MultiSource.SearchAnime must hit cooldown skip without calling transport
	_, err = ms.SearchAnime(context.Background(), "demo")
	if err == nil || !strings.Contains(err.Error(), "冷却熔断") {
		t.Fatalf("expected cooldown fast-fail error on 4th call, got %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected upstream calls to stay at 3 during cooldown, got %d", calls.Load())
	}
	if tosho.CooldownSkippedCount() != 1 {
		t.Fatalf("expected 1 cooldown skip recorded, got %d", tosho.CooldownSkippedCount())
	}

	// Capture log output when cooldown window expires -> aggregated summary log must be emitted
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	now = now.Add(4 * time.Minute)
	if rem := tosho.CooldownRemaining(); rem != 0 {
		t.Fatalf("expected cooldown expired, got remaining %v", rem)
	}
	logText := logBuf.String()
	if !strings.Contains(logText, "EOF 冷却熔断窗口结束，期间共跳过 1 次请求") {
		t.Fatalf("expected aggregated cooldown end log, got: %q", logText)
	}

	// Changing domain in DB settings must rebuild a new instance
	if err := database.DB.Save(&database.Setting{Key: "ANIMETOSHO_DOMAIN", Value: "mirror.animetosho.test"}).Error; err != nil {
		t.Fatal(err)
	}
	active := ms.Sources()
	if len(active) != 1 {
		t.Fatalf("expected 1 active source, got %d", len(active))
	}
	rebuilt, ok := active[0].(*AnimeToshoSource)
	if !ok {
		t.Fatalf("expected *AnimeToshoSource, got %T", active[0])
	}
	if rebuilt == tosho || rebuilt.domain != "mirror.animetosho.test" {
		t.Fatalf("expected rebuilt source for new domain, got same=%v domain=%q", rebuilt == tosho, rebuilt.domain)
	}
}

type mockHealthySource struct {
	name  string
	items []core.TorrentItem
}

func (m *mockHealthySource) Name() string                      { return m.name }
func (m *mockHealthySource) IsAvailable(context.Context) bool  { return true }
func (m *mockHealthySource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return m.items, nil
}
func (m *mockHealthySource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return m.items, nil
}
func (m *mockHealthySource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return m.items, nil
}

func TestMultiSourceSilentSkipDuringCooldownPreservesHealthySources(t *testing.T) {
	previous := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = previous })

	now := time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC)
	tosho := NewAnimeToshoSource("feed.animetosho.test")
	tosho.eofThreshold = 1
	tosho.cooldownDuration = 3 * time.Minute
	tosho.now = func() time.Time { return now }
	tosho.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, io.EOF
		}),
	}

	// Trigger cooldown
	_, _ = tosho.SearchAnime(context.Background(), "trigger")
	if !tosho.IsInCooldown() {
		t.Fatal("expected AnimeToshoSource to be in cooldown")
	}

	// Verify sentinel error directly
	_, err := tosho.SearchAnime(context.Background(), "check-sentinel")
	if !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected errors.Is(err, ErrSourceInCooldown), got %v", err)
	}

	healthy := &mockHealthySource{
		name: "MockHealthy",
		items: []core.TorrentItem{
			{Title: "[Sub] Test Anime - 01", URL: "https://healthy.test/ep01.torrent", SourceName: "MockHealthy"},
		},
	}
	ms := NewMultiSource(tosho, healthy)

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	items, err := ms.SearchAnime(context.Background(), "Test Anime")
	if err != nil {
		t.Fatalf("expected SearchAnime to succeed via healthy source, got %v", err)
	}
	if len(items) != 1 || items[0].Title != "[Sub] Test Anime - 01" {
		t.Fatalf("unexpected items from healthy source: %+v", items)
	}
	if strings.Contains(logBuf.String(), "搜索失败") || strings.Contains(logBuf.String(), "⚠️") {
		t.Fatalf("expected silent skip during cooldown without warning log, got: %q", logBuf.String())
	}

	// Cooldown end summary log is still preserved
	now = now.Add(4 * time.Minute)
	_ = tosho.CooldownRemaining()
	if !strings.Contains(logBuf.String(), "EOF 冷却熔断窗口结束") {
		t.Fatalf("expected cooldown end summary log, got: %q", logBuf.String())
	}
}
