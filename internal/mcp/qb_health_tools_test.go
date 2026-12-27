package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

type mcpQBStub struct {
	tasks   []core.DownloadTask
	deleted int
}

func (m *mcpQBStub) Name() string                                          { return "qBittorrent" }
func (m *mcpQBStub) Category() string                                      { return "ani-go" }
func (m *mcpQBStub) Add(context.Context, core.TorrentItem, string) error   { return nil }
func (m *mcpQBStub) List(context.Context) ([]core.DownloadTask, error)     { return m.tasks, nil }
func (m *mcpQBStub) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (m *mcpQBStub) Delete(context.Context, string, bool) error {
	m.deleted++
	return nil
}
func (m *mcpQBStub) Pause(context.Context, string) error  { return nil }
func (m *mcpQBStub) Resume(context.Context, string) error { return nil }
func (m *mcpQBStub) IsAvailable(context.Context) bool     { return true }
func (m *mcpQBStub) GetAppVersion(context.Context) (string, error) {
	return "v5.3.1", nil
}
func (m *mcpQBStub) GetTransferSnapshot(context.Context) (core.QBTransferSnapshot, error) {
	return core.QBTransferSnapshot{
		ConnectionStatus: "connected",
		DHTNodes:         55,
		DownloadSpeed:    4096,
		UploadSpeed:      1024,
	}, nil
}

func TestQBHealthAndOrphanPreviewMCPTools(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.Episode{}, &database.DownloadRecord{}, &database.Setting{}); err != nil {
		t.Fatal(err)
	}
	origDB := database.DB
	database.DB = db
	defer func() { database.DB = origDB }()

	oldTime := time.Now().Add(-2 * time.Hour).UTC()
	hOrphan := strings.Repeat("c", 40)
	stub := &mcpQBStub{
		tasks: []core.DownloadTask{
			{Hash: hOrphan, Name: "orphan-preview-item", Status: "stoppedDL", Category: "ani-go", Progress: 0.1, AddedAt: &oldTime},
		},
	}

	srv := NewServer(func() string { return "test-token" })
	srv.RegisterGovernanceTools(GovernanceDeps{Downloader: stub, Version: "0.8.0"})

	// 1. qb_health_check
	res, err := srv.CallTool(context.Background(), "qb_health_check", map[string]interface{}{})
	if err != nil || res == nil || res.IsError || !strings.Contains(res.Content[0].Text, "v5.3.1") || !strings.Contains(res.Content[0].Text, "DHT: 55") {
		t.Fatalf("qb_health_check 输出异常: res=%+v err=%v", res, err)
	}

	// 2. qb_orphan_preview（严格 dry-run，绝不调用 Delete）
	res, err = srv.CallTool(context.Background(), "qb_orphan_preview", map[string]interface{}{"limit": float64(10)})
	if err != nil || res == nil || res.IsError || !strings.Contains(res.Content[0].Text, "orphan-preview-item") || stub.deleted != 0 {
		t.Fatalf("qb_orphan_preview 输出异常: res=%+v err=%v deleted=%d", res, err, stub.deleted)
	}
}
