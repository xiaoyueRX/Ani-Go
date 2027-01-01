package seedcleanup

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type phase100AFakeQB struct{}

func (phase100AFakeQB) Name() string                                          { return "qBittorrent" }
func (phase100AFakeQB) Add(context.Context, core.TorrentItem, string) error   { return nil }
func (phase100AFakeQB) List(context.Context) ([]core.DownloadTask, error)           { return nil, nil }
func (phase100AFakeQB) GetStatus(context.Context, string) (core.DownloadTask, error) { return core.DownloadTask{}, nil }
func (phase100AFakeQB) Delete(context.Context, string, bool) error            { return nil }
func (phase100AFakeQB) Pause(context.Context, string) error                   { return nil }
func (phase100AFakeQB) Resume(context.Context, string) error                  { return nil }
func (phase100AFakeQB) IsAvailable(context.Context) bool                      { return true }

func TestPhase100A_RunRecordsWatchedSyncWarning(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Episode{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	dry := true
	report, err := Run(context.Background(), db, phase100AFakeQB{}, RunOptions{
		DryRun: &dry,
		WatchedProvider: func(context.Context) (map[WatchedEpisodeKey]bool, error) {
			return nil, errors.New("plex auth expired")
		},
	})
	if err != nil {
		t.Fatalf("expected Run to succeed with warning, got err: %v", err)
	}
	if !strings.Contains(report.WatchedSyncWarning, "plex auth expired") {
		t.Fatalf("expected watched_sync_warning to contain error, got %q", report.WatchedSyncWarning)
	}
	if !strings.Contains(buf.String(), "plex auth expired") {
		t.Fatalf("expected warning log for watched sync failure, got %q", buf.String())
	}
}
