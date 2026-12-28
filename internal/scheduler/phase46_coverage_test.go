package scheduler

import (
	"testing"
	"time"
)

func TestPhase46_ResetWithJitter_And_PollRSSGuard(t *testing.T) {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	time.Sleep(15 * time.Millisecond)
	resetWithJitter(ticker, 50*time.Millisecond)

	s := &Scheduler{}
	s.pollRSSRunning.Store(true)
	// Should immediately return without panicking or accessing DB/network.
	s.pollRSS(t.Context())
	if !s.pollRSSRunning.Load() {
		t.Fatalf("pollRSS should not clear running flag when skipped")
	}
	s.pollRSSRunning.Store(false)
}
