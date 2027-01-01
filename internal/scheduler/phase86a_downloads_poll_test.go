package scheduler

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func TestPhase86A_DownloadPollIndexUpgradeAndQueryPlan(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "phase86a-download-poll.sqlite")
	previous := database.DB
	if err := database.Init(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if database.DB != nil {
			if pool, err := database.DB.DB(); err == nil {
				_ = pool.Close()
			}
		}
		database.DB = previous
	})

	// Simulate legacy idx_episode_download_work without torrent_hash column.
	if err := database.DB.Exec(`DROP INDEX IF EXISTS idx_episode_download_work`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Exec(`CREATE INDEX idx_episode_download_work ON episodes(status, deleted_at)
		WHERE deleted_at IS NULL AND (` + database.DownloadQueuePredicate + `)`).Error; err != nil {
		t.Fatal(err)
	}
	if pool, err := database.DB.DB(); err == nil {
		_ = pool.Close()
	}

	// Re-running database.Init must upgrade idx_episode_download_work to include torrent_hash.
	if err := database.Init(dbPath); err != nil {
		t.Fatal(err)
	}
	db := database.DB

	var idxSQL string
	if err := db.Raw(`SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_episode_download_work'`).Scan(&idxSQL).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(idxSQL), "episodes(status, deleted_at, torrent_hash)") {
		t.Fatalf("expected upgraded idx_episode_download_work with torrent_hash, got: %s", idxSQL)
	}

	// Seed 2000 organized episodes with real hashes + 5 active downloading episodes.
	if err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<2000)
		INSERT INTO episodes(subscription_id,number,status,torrent_hash)
		SELECT 1,i,'organized',printf('hash-%04d',i) FROM n`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<5)
		INSERT INTO episodes(subscription_id,number,status,torrent_hash)
		SELECT 2,i,'downloading',printf('active-%04d',i) FROM n`).Error; err != nil {
		t.Fatal(err)
	}

	var capturedSQL string
	var capturedVars []any
	cb := db.Callback().Query()
	if err := cb.After("gorm:query").Register("test:phase86a_download_plan", func(tx *gorm.DB) {
		if capturedSQL == "" && strings.Contains(tx.Statement.SQL.String(), "episodes") {
			capturedSQL = tx.Statement.SQL.String()
			capturedVars = append([]any(nil), tx.Statement.Vars...)
		}
	}); err != nil {
		t.Fatal(err)
	}

	dl := &countingListDownloader{}
	s := Scheduler{downloader: dl}
	s.pollDownloads(context.Background())
	_ = cb.Remove("test:phase86a_download_plan")

	if capturedSQL == "" {
		t.Fatal("expected pollDownloads to execute episodes query")
	}
	var steps []struct{ Detail string }
	if err := db.Raw("EXPLAIN QUERY PLAN "+capturedSQL, capturedVars...).Scan(&steps).Error; err != nil {
		t.Fatal(err)
	}
	usedIdx := false
	for _, step := range steps {
		if strings.Contains(step.Detail, "SCAN episodes") {
			t.Fatalf("unexpected full table scan in pollDownloads: %v (SQL: %s)", steps, capturedSQL)
		}
		if strings.Contains(step.Detail, "idx_episode_download_work") {
			usedIdx = true
		}
	}
	if !usedIdx {
		t.Fatalf("expected idx_episode_download_work in query plan, got %v", steps)
	}
}
