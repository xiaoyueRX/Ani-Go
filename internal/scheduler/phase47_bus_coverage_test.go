package scheduler

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
)

type phase47StubBus struct {
	events []core.Event
}

func (b *phase47StubBus) Publish(event core.Event) {
	b.events = append(b.events, event)
}
func (b *phase47StubBus) Subscribe(string, core.EventHandler) core.SubscriptionID { return 0 }
func (b *phase47StubBus) Unsubscribe(string, core.SubscriptionID)                 {}

func TestPhase47_BusAndMiscCoverage(t *testing.T) {
	bus := &phase47StubBus{}
	s := &Scheduler{
		bus:             bus,
	}

	// ReloadIntervals sends non-blocking signal.
	s.ReloadIntervals()
	s.ReloadIntervals() // second call hits default branch (already full)

	// emitBGMToken401 with empty message/status/extraDetail exercises all fallback branches.
	s.emitBGMToken401("scheduled", mediasync.BGMTokenStatus{Error: "invalid token"}, "")
	if len(bus.events) != 1 {
		t.Fatalf("expected 1 emitted BGM 401 event, got %d", len(bus.events))
	}

	// emitWashCompletedEvent with all title fallbacks.
	ep := database.Episode{Season: 1, Number: 3}
	s.emitWashCompletedEvent(database.Subscription{TitleCN: "CN"}, ep, &database.WashAuditLog{OldGroup: "G1", NewGroup: "G2", NewFilePath: "/a.mkv"})
	s.emitWashCompletedEvent(database.Subscription{TitleJP: "JP"}, ep, &database.WashAuditLog{NewFilePath: "/b.mkv"})
	s.emitWashCompletedEvent(database.Subscription{TitleEN: "EN"}, ep, &database.WashAuditLog{NewFilePath: "/c.mkv"})
	s.emitWashCompletedEvent(database.Subscription{}, ep, &database.WashAuditLog{NewFilePath: "/d.mkv"})
	if len(bus.events) != 5 {
		t.Fatalf("expected 5 emitted events total, got %d", len(bus.events))
	}

	// save/loadCloud115StrmAutoState roundtrip.
	setupCloud115StrmTestDB(t)
	saveCloud115StrmAutoState(cloud115.StrmAutoState{LastRunAt: "2026-12-29T00:00:00Z", LastExported: 2})
	st := loadCloud115StrmAutoState()
	if st.LastExported != 2 {
		t.Fatalf("expected roundtripped LastExported=2, got %d", st.LastExported)
	}

	// availableVideos with a non-regular directory ending in .mkv.
	root := t.TempDir()
	fakeDirVideo := filepath.Join(root, "dir.mkv")
	if err := os.Mkdir(fakeDirVideo, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	sel, err := availableVideos(root, downloader.FileSelection{
		Files: []downloader.CompletedFile{{Path: fakeDirVideo, Size: 100}},
	}, false)
	if err != nil || sel.issues[fakeDirVideo] == "" {
		t.Fatalf("expected non-regular file issue, got err=%v sel=%+v", err, sel)
	}

	// parseEpisodeTitle / isBGMToken401Status with Error containing "unauthorized".
	if !isBGMToken401Status(mediasync.BGMTokenStatus{Status: mediasync.BGMTokenStatusExpired, Error: "HTTP Unauthorized"}) {
		t.Fatalf("expected true for unauthorized error")
	}
}
