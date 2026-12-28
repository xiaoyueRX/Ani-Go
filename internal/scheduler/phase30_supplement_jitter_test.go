package scheduler

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type stubSupplementSource struct {
	fetchCount atomic.Int32
}

func (s *stubSupplementSource) Name() string { return "stub" }
func (s *stubSupplementSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *stubSupplementSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *stubSupplementSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	s.fetchCount.Add(1)
	return nil, nil
}
func (s *stubSupplementSource) IsAvailable(context.Context) bool { return true }

func TestPhase30_SupplementDefaultJitterRange(t *testing.T) {
	s := &Scheduler{}
	for i := 0; i < 50; i++ {
		d := s.nextSupplementJitter()
		if d < 300*time.Millisecond || d > 500*time.Millisecond {
			t.Fatalf("default jitter out of [300ms, 500ms]: %v", d)
		}
	}
}

func TestPhase30_PollSupplementThrottleAndCancel(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "supp.db")); err != nil {
		t.Fatalf("init db: %v", err)
	}
	enabled := true
	for _, title := range []string{"Anime A", "Anime B"} {
		if err := database.DB.Create(&database.Subscription{
			TitleCN:       title,
			Season:        1,
			TotalEpisodes: 12,
			Enabled:       &enabled,
		}).Error; err != nil {
			t.Fatalf("create sub %s: %v", title, err)
		}
	}

	// 1. Zero jitter runs both subscriptions and invokes jitter exactly once (for i > 0)
	src := &stubSupplementSource{}
	var jitterCalls atomic.Int32
	s := New(&config.Config{}, src, nil, nil, nil, nil, nil)
	s.supplementJitter = func() time.Duration {
		jitterCalls.Add(1)
		return 0
	}
	s.pollSupplement(context.Background())
	if jitterCalls.Load() != 1 {
		t.Fatalf("expected supplementJitter called 1 time for 2 subs, got %d", jitterCalls.Load())
	}
	if src.fetchCount.Load() != 2 {
		t.Fatalf("expected 2 FetchHistory calls, got %d", src.fetchCount.Load())
	}

	// 2. Context canceled while waiting in jitter aborts before 2nd subscription
	src2 := &stubSupplementSource{}
	ctx, cancel := context.WithCancel(context.Background())
	s2 := New(&config.Config{}, src2, nil, nil, nil, nil, nil)
	s2.supplementJitter = func() time.Duration {
		go func() {
			time.Sleep(15 * time.Millisecond)
			cancel()
		}()
		return 5 * time.Second
	}
	start := time.Now()
	s2.pollSupplement(ctx)
	if elapsed := time.Since(start); elapsed > 1*time.Second {
		t.Fatalf("expected prompt cancellation during jitter, took %v", elapsed)
	}
	if src2.fetchCount.Load() != 1 {
		t.Fatalf("expected only 1st subscription processed before cancel, got %d", src2.fetchCount.Load())
	}
}
