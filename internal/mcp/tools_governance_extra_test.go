package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"gorm.io/gorm"
)

type govMockDownloader struct {
	tasks []core.DownloadTask
	err   error
}

func (m *govMockDownloader) Name() string                                      { return "mock" }
func (m *govMockDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }
func (m *govMockDownloader) List(context.Context) ([]core.DownloadTask, error) { return m.tasks, m.err }
func (m *govMockDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (m *govMockDownloader) Pause(context.Context, string) error        { return nil }
func (m *govMockDownloader) Resume(context.Context, string) error       { return nil }
func (m *govMockDownloader) Delete(context.Context, string, bool) error { return nil }
func (m *govMockDownloader) IsAvailable(context.Context) bool           { return m.err == nil }

func setupGovExtraDB(t *testing.T) *gorm.DB {
	t.Helper()
	setupMCPTestDB(t)
	if err := notify.EnsureSchema(database.DB); err != nil {
		t.Fatalf("notify.EnsureSchema: %v", err)
	}
	return database.DB
}

func callGovTool(t *testing.T, s *Server, name string, args map[string]interface{}) (map[string]any, *ToolCallResult) {
	t.Helper()
	res, err := s.CallTool(context.Background(), name, args)
	if err != nil {
		t.Fatalf("CallTool(%s) err: %v", name, err)
	}
	if res.IsError {
		return nil, res
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
		t.Fatalf("CallTool(%s) invalid JSON: %v (%s)", name, err, res.Content[0].Text)
	}
	return out, res
}

func TestGovExtra_AuditCleanupFullGuards(t *testing.T) {
	db := setupGovExtraDB(t)
	root := t.TempDir()
	outside := t.TempDir()

	// Create files
	kept := filepath.Join(root, "Show", "ep01.mkv")
	dup := filepath.Join(root, "Show", "ep01_v2.mkv")
	orphan := filepath.Join(root, "Show", "orphan.mkv")
	seeding := filepath.Join(root, "Show", "seeding_orphan.mkv")
	outFile := filepath.Join(outside, "secret.mkv")
	for _, p := range []string{kept, dup, orphan, seeding, outFile} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	enabled := true
	sub := database.Subscription{TitleCN: "测试番", Season: 1, Enabled: &enabled}
	db.Create(&sub)
	db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, FinalPath: kept, FileSize: 5})
	db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, FinalPath: dup, FileSize: 5})
	db.Create(&database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, FinalPath: filepath.Join(root, "Show", "missing.mkv")})

	var mu sync.Mutex
	dl := &govMockDownloader{
		tasks: []core.DownloadTask{
			{Hash: "abc123", Status: "uploading", ContentPath: seeding},
		},
	}

	s := NewServer(func() string { return "tok" })
	s.RegisterGovernanceExtraTools(GovernanceExtraDeps{
		Downloader: dl,
		DeleteMu:   &mu,
		MediaRoots: []string{root},
	})
	if len(s.ListTools()) != 4 {
		t.Fatalf("expected 4 extra governance tools, got %d", len(s.ListTools()))
	}

	audit, res := callGovTool(t, s, "media_library_audit", map[string]interface{}{})
	if res.IsError {
		t.Fatalf("audit error: %v", res.Content)
	}
	if int(audit["duplicate_count"].(float64)) != 1 {
		t.Fatalf("expected 1 duplicate group, got %v", audit["duplicate_count"])
	}
	if int(audit["dangling_count"].(float64)) != 1 {
		t.Fatalf("expected 1 dangling record, got %v", audit["dangling_count"])
	}
	if int(audit["orphan_count"].(float64)) != 2 {
		t.Fatalf("expected 2 orphan files, got %v", audit["orphan_count"])
	}
	tok, _ := audit["confirm_token"].(string)
	if !strings.HasPrefix(tok, "mla-") {
		t.Fatalf("expected mla- confirm token, got %q", tok)
	}

	// Reject outside MEDIA_ROOTS and seeding conflict on real delete
	if _, r := callGovTool(t, s, "media_library_cleanup", map[string]interface{}{
		"paths":         []string{outFile},
		"dry_run":       false,
		"confirm":       true,
		"confirm_token": tok,
	}); !r.IsError {
		t.Fatalf("expected outside path rejected")
	}
	if _, r := callGovTool(t, s, "media_library_cleanup", map[string]interface{}{
		"paths":         []string{seeding},
		"dry_run":       false,
		"confirm":       true,
		"confirm_token": tok,
	}); !r.IsError {
		t.Fatalf("expected seeding conflict rejected")
	}

	// Safe single-file dry_run -> real delete succeeds
	dr, res := callGovTool(t, s, "media_library_cleanup", map[string]interface{}{
		"paths": []string{orphan},
	})
	if res.IsError || !dr["dry_run"].(bool) {
		t.Fatalf("cleanup dry_run failed: %v %v", dr, res.Content)
	}
	orphanTok := dr["confirm_token"].(string)

	// Missing confirm blocked
	if _, r := callGovTool(t, s, "media_library_cleanup", map[string]interface{}{
		"paths":         []string{orphan},
		"dry_run":       false,
		"confirm_token": orphanTok,
	}); !r.IsError {
		t.Fatalf("expected confirm=true required")
	}

	// Real delete with valid token succeeds
	realDel, res := callGovTool(t, s, "media_library_cleanup", map[string]interface{}{
		"paths":         []string{orphan},
		"dry_run":       false,
		"confirm":       true,
		"confirm_token": orphanTok,
	})
	if res.IsError || int(realDel["count"].(float64)) != 1 {
		t.Fatalf("expected 1 deleted, got %v %v", realDel, res.Content)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("expected orphan removed from disk")
	}
	// Replay token rejected
	if _, r := callGovTool(t, s, "media_library_cleanup", map[string]interface{}{
		"paths":         []string{orphan},
		"dry_run":       false,
		"confirm":       true,
		"confirm_token": orphanTok,
	}); !r.IsError {
		t.Fatalf("expected replayed token rejected")
	}
}

func TestGovExtra_BatchArchiveCompletedSubscriptions(t *testing.T) {
	db := setupGovExtraDB(t)
	enabled := true
	old := time.Now().Add(-60 * 24 * time.Hour)
	subDone := database.Subscription{TitleCN: "已完结", Season: 1, Enabled: &enabled, Completed: true}
	subActive := database.Subscription{TitleCN: "连载中", Season: 1, Enabled: &enabled, Completed: false, TotalEpisodes: 12}
	subFull := database.Subscription{TitleCN: "集齐未标完结", Season: 1, Enabled: &enabled, Completed: false, TotalEpisodes: 1}
	db.Create(&subDone)
	db.Create(&subActive)
	db.Create(&subFull)
	db.Model(&subFull).UpdateColumn("updated_at", old)
	db.Create(&database.Episode{SubscriptionID: subFull.ID, Season: 1, Number: 1, Status: "organized"})

	s := NewServer(func() string { return "tok" })
	s.RegisterGovernanceExtraTools(GovernanceExtraDeps{})

	dr, res := callGovTool(t, s, "batch_archive_completed_subscriptions", map[string]interface{}{
		"min_completed_days": 30,
	})
	if res.IsError || !dr["dry_run"].(bool) || int(dr["count"].(float64)) != 2 {
		t.Fatalf("expected 2 candidates in dry_run, got %v %v", dr, res.Content)
	}

	// Missing confirm rejected
	if _, r := callGovTool(t, s, "batch_archive_completed_subscriptions", map[string]interface{}{
		"dry_run": false,
	}); !r.IsError {
		t.Fatalf("expected confirm=true required")
	}

	arch, res := callGovTool(t, s, "batch_archive_completed_subscriptions", map[string]interface{}{
		"dry_run": false,
		"confirm": true,
		"action":  "mark_completed_and_disable",
	})
	if res.IsError || int(arch["archived"].(float64)) != 2 {
		t.Fatalf("expected 2 archived, got %v %v", arch, res.Content)
	}
	var refreshed database.Subscription
	db.First(&refreshed, subDone.ID)
	if refreshed.Enabled == nil || *refreshed.Enabled {
		t.Fatalf("expected subDone disabled")
	}
	var refreshedActive database.Subscription
	db.First(&refreshedActive, subActive.ID)
	if refreshedActive.Enabled == nil || !*refreshedActive.Enabled {
		t.Fatalf("expected subActive still enabled")
	}
}

func TestGovExtra_FullHealthCheckNoSecretLeak(t *testing.T) {
	db := setupGovExtraDB(t)
	bgm := metadata.NewBGMTVProvider("bgm_super_secret_token_xyz", nil)
	bus := notify.NewBus(db)
	s := NewServer(func() string { return "tok" })
	s.RegisterGovernanceExtraTools(GovernanceExtraDeps{
		ResolveBGMProvider: func() *metadata.BGMTVProvider { return bgm },
		NotifyBus:          bus,
		Version:            "v0.9.9-test",
	})

	out, res := callGovTool(t, s, "full_health_check", nil)
	if res.IsError {
		t.Fatalf("full_health_check error: %v", res.Content)
	}
	if strings.Contains(res.Content[0].Text, "bgm_super_secret_token_xyz") {
		t.Fatalf("full_health_check leaked BGM token!")
	}
	if out["status"] == "" {
		t.Fatalf("expected overall status")
	}
}
