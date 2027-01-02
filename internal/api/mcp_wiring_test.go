package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mcp"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/notify"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func setupMCPWiringTestServer(t *testing.T) (*Server, *mcp.Server) {
	t.Helper()
	origDB := database.DB
	if err := database.Init(":memory:"); err != nil {
		t.Fatalf("database.Init: %v", err)
	}
	if err := notify.EnsureSchema(database.DB); err != nil {
		t.Fatalf("notify.EnsureSchema: %v", err)
	}
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = origDB
	})
	db := database.DB

	db.Save(&database.Setting{Key: "MCP_TOKEN", Value: "test-mcp-secret-token-123"})

	mcpSrv := mcp.NewServer(func() string {
		var st database.Setting
		if err := database.DB.Where("key = ?", "MCP_TOKEN").First(&st).Error; err == nil {
			return strings.TrimSpace(st.Value)
		}
		return ""
	})
	mcpSrv.RegisterAnimeOpsTools(mcp.AnimeOpsDeps{})
	mcpSrv.RegisterGovernanceTools(mcp.GovernanceDeps{Version: "v0.9.9-test"})

	cfg := &config.Config{}
	cfg.Scheduler.BackupPath = t.TempDir()
	s := &Server{
		appContext:    context.Background(),
		version:       "v0.9.9-test",
		logPath:       "",
		mikanSrc:      source.NewMikanSource("mikanani.me", "", nil),
		md:            metadata.NewBGMTVProvider("", nil),
		backupManager: backup.NewBackupManager(cfg),
		organizer:     organizer.New("", "", "", t.TempDir(), t.TempDir(), false, nil),
		eventNotify:   notify.NewBus(db),
		mcpServer:     mcpSrv,
	}
	s.registerExtraMCPTools()
	return s, mcpSrv
}

func TestMCPWiring_FullRegistryNoDuplicatesAndBlacklist(t *testing.T) {
	_, mcpSrv := setupMCPWiringTestServer(t)
	tools := mcpSrv.ListTools()

	seen := make(map[string]bool, len(tools))
	for _, tl := range tools {
		if tl.Name == "" {
			t.Fatalf("empty tool name registered")
		}
		if seen[tl.Name] {
			t.Fatalf("duplicate tool name registered: %s", tl.Name)
		}
		seen[tl.Name] = true
	}

	t.Logf("Total wired MCP tools: %d", len(tools))
	if len(tools) != 111 {
		names := make([]string, len(tools))
		for i, tl := range tools {
			names[i] = tl.Name
		}
		t.Fatalf("expected 111 wired MCP tools, got %d: %s", len(tools), strings.Join(names, ", "))
	}

	// Verify key Module G & H tools exist
	required := []string{
		"get_custom_regex", "reload_custom_regex", "test_custom_regex",
		"get_system_logs", "get_cache_stats",
		"list_backups", "create_backup", "delete_backup", "restore_backup",
		"test_mirrors", "select_mirror",
		"check_update", "get_update_progress",
		"media_library_audit", "media_library_cleanup",
		"batch_archive_completed_subscriptions", "full_health_check",
	}
	for _, name := range required {
		if !seen[name] {
			t.Fatalf("required tool missing: %s", name)
		}
	}

	// Verify strict blacklist: zero AI nesting, zero credential/backup-download/update-execute/cloud115-config writes
	forbiddenExact := []string{
		"smart_search", "ai_search", "ai_models", "ai_parse", "parse_task",
		"download_backup", "backup_download",
		"execute_update", "update_execute",
		"login", "change_password", "generate_mcp_token",
		"cloud115_update_config", "cloud115_set_config", "cloud115_delete_config", "cloud115_get_config",
		"plugin_panel_credential", "set_plugin_credential", "update_plugin_credential",
	}
	for _, bad := range forbiddenExact {
		if seen[bad] {
			t.Fatalf("blacklisted tool registered: %s", bad)
		}
	}
	for name := range seen {
		if strings.Contains(name, "credential") ||
			strings.Contains(name, "smart_search") ||
			strings.Contains(name, "download_backup") ||
			strings.Contains(name, "execute_update") ||
			strings.Contains(name, "change_password") ||
			strings.Contains(name, "mcp_token") ||
			strings.Contains(name, "cloud115_config") {
			t.Fatalf("blacklisted pattern matched tool: %s", name)
		}
	}
}

func TestMCPWiring_VerifyAuthRejectsUnauthenticated(t *testing.T) {
	_, mcpSrv := setupMCPWiringTestServer(t)

	// No auth header
	reqNoAuth := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	if mcpSrv.VerifyAuth(reqNoAuth) {
		t.Fatalf("expected unauthenticated request rejected")
	}
	// Wrong token
	reqWrong := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	reqWrong.Header.Set("Authorization", "Bearer wrong-token")
	if mcpSrv.VerifyAuth(reqWrong) {
		t.Fatalf("expected wrong token rejected")
	}
	// Valid token
	reqOK := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	reqOK.Header.Set("Authorization", "Bearer test-mcp-secret-token-123")
	if !mcpSrv.VerifyAuth(reqOK) {
		t.Fatalf("expected valid bearer token accepted")
	}
}
