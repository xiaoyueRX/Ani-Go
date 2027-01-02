package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
	"gorm.io/gorm"
)

func setupOpsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	setupMCPTestDB(t)
	return database.DB
}

func callOpsToolJSON(t *testing.T, s *Server, name string, args map[string]interface{}) (map[string]any, *ToolCallResult) {
	t.Helper()
	res, err := s.CallTool(context.Background(), name, args)
	if err != nil {
		t.Fatalf("CallTool(%s) unexpected error: %v", name, err)
	}
	if res.IsError {
		return nil, res
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
		t.Fatalf("CallTool(%s) invalid JSON: %v (raw=%s)", name, err, res.Content[0].Text)
	}
	return out, res
}

func TestOpsTools_CountAndNoForbiddenTools(t *testing.T) {
	s := NewServer(func() string { return "tok" })
	s.RegisterOpsTools(OpsDeps{})
	tools := s.ListTools()
	if len(tools) != 13 {
		t.Fatalf("expected 13 ops tools, got %d", len(tools))
	}
	forbidden := map[string]bool{
		"download_backup":  true,
		"execute_update":   true,
		"smart_search":     true,
		"ai_parse":         true,
		"generate_mcp_tok": true,
	}
	for _, tl := range tools {
		if forbidden[tl.Name] || strings.Contains(tl.Name, "download_backup") || strings.Contains(tl.Name, "execute_update") {
			t.Fatalf("forbidden ops tool registered: %s", tl.Name)
		}
	}
}

func TestOpsTools_CustomRegexAndSandbox(t *testing.T) {
	db := setupOpsTestDB(t)
	db.Save(&database.Setting{Key: "custom_regex_0", Value: `\[TestGroup\]\s*(.+?)\s*-\s*(\d+)`})
	s := NewServer(func() string { return "tok" })
	s.RegisterOpsTools(OpsDeps{})

	got, res := callOpsToolJSON(t, s, "get_custom_regex", nil)
	if res.IsError {
		t.Fatalf("get_custom_regex error: %v", res.Content)
	}
	patterns := got["patterns"].([]any)
	if patterns[0].(string) == "" {
		t.Fatalf("expected slot 0 populated, got %v", patterns)
	}

	_, res = callOpsToolJSON(t, s, "reload_custom_regex", nil)
	if res.IsError {
		t.Fatalf("reload_custom_regex error: %v", res.Content)
	}

	// Invalid regex should be rejected on reload
	db.Save(&database.Setting{Key: "custom_regex_1", Value: `[unclosed`})
	_, res = callOpsToolJSON(t, s, "reload_custom_regex", nil)
	if !res.IsError {
		t.Fatalf("expected invalid regex reload error")
	}

	parsed, res := callOpsToolJSON(t, s, "test_custom_regex", map[string]interface{}{
		"title": "[LoliHouse] 葬送的芙莉莲 第二季 - 01 1080p",
	})
	if res.IsError {
		t.Fatalf("test_custom_regex error: %v", res.Content)
	}
	if parsed["subgroup"] != "LoliHouse" {
		t.Fatalf("expected LoliHouse subgroup, got %v", parsed["subgroup"])
	}
}

func TestOpsTools_LogsRedactionAndKeywordNoSideChannel(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "anigo.log")
	content := strings.Join([]string{
		"INFO startup complete",
		"INFO request Authorization: Bearer supersecretTOKEN999999",
		"INFO notify https://api.day.app/myBarkSecretKey/hello",
		"INFO query https://example.com?api_key=leak123&foo=bar",
		"INFO episode organized ok",
	}, "\n") + "\n"
	if err := os.WriteFile(logFile, []byte(content), 0o600); err != nil {
		t.Fatalf("write log: %v", err)
	}

	s := NewServer(func() string { return "tok" })
	s.RegisterOpsTools(OpsDeps{LogPath: logFile})

	got, res := callOpsToolJSON(t, s, "get_system_logs", map[string]interface{}{"lines": 10})
	if res.IsError {
		t.Fatalf("get_system_logs error: %v", res.Content)
	}
	rawJSON := res.Content[0].Text
	for _, secret := range []string{"supersecretTOKEN999999", "myBarkSecretKey", "leak123"} {
		if strings.Contains(rawJSON, secret) {
			t.Fatalf("log output leaked secret %q: %s", secret, rawJSON)
		}
	}
	if int(got["returned"].(float64)) != 5 {
		t.Fatalf("expected 5 lines, got %v", got["returned"])
	}

	// Keyword matching happens after redaction so probing secrets returns 0 matches
	probe, _ := callOpsToolJSON(t, s, "get_system_logs", map[string]interface{}{"keyword": "supersecretTOKEN999999"})
	if int(probe["returned"].(float64)) != 0 {
		t.Fatalf("keyword probe should not match redacted secret, got %v", probe)
	}

	// Pagination offset
	paged, _ := callOpsToolJSON(t, s, "get_system_logs", map[string]interface{}{"lines": 2, "offset": 1})
	lines := paged["lines"].([]any)
	if len(lines) != 2 || !strings.Contains(lines[1].(string), "api_key=[REDACTED]") {
		t.Fatalf("unexpected paged lines: %v", lines)
	}
}

func TestOpsTools_CacheStatsAndNilDegradation(t *testing.T) {
	s := NewServer(func() string { return "tok" })
	s.RegisterOpsTools(OpsDeps{})

	got, res := callOpsToolJSON(t, s, "get_cache_stats", nil)
	if res.IsError || got["available"].(bool) {
		t.Fatalf("expected graceful unavailable fallback, got %v %v", got, res.IsError)
	}

	s2 := NewServer(func() string { return "tok" })
	s2.RegisterOpsTools(OpsDeps{
		GetCacheStats: func() any { return map[string]any{"uptime_seconds": 42} },
	})
	got2, _ := callOpsToolJSON(t, s2, "get_cache_stats", nil)
	if int(got2["uptime_seconds"].(float64)) != 42 {
		t.Fatalf("unexpected cache stats: %v", got2)
	}
}

func TestOpsTools_BackupGuardsAndRestoreCallback(t *testing.T) {
	setupOpsTestDB(t)
	backupDir := t.TempDir()
	cfg := &config.Config{}
	cfg.Scheduler.BackupPath = backupDir
	bm := backup.NewBackupManager(cfg)

	var reloaded bool
	var mu sync.Mutex
	s := NewServer(func() string { return "tok" })
	s.RegisterOpsTools(OpsDeps{
		BackupManager: bm,
		AfterRestoreReload: func(_ context.Context) error {
			mu.Lock()
			reloaded = true
			mu.Unlock()
			return nil
		},
	})

	_, res := callOpsToolJSON(t, s, "create_backup", map[string]interface{}{"include_episodes": false})
	if res.IsError {
		t.Fatalf("create_backup error: %v", res.Content)
	}
	listOut, _ := callOpsToolJSON(t, s, "list_backups", nil)
	backups := listOut["backups"].([]any)
	if len(backups) != 1 {
		t.Fatalf("expected 1 backup, got %d", len(backups))
	}
	name := backups[0].(map[string]any)["name"].(string)

	// Path traversal rejected
	for _, bad := range []string{"../evil.json", "a/b.json", `a\b.json`} {
		if _, r := callOpsToolJSON(t, s, "delete_backup", map[string]interface{}{"name": bad}); !r.IsError {
			t.Fatalf("expected path traversal rejection for delete_backup(%q)", bad)
		}
		if _, r := callOpsToolJSON(t, s, "restore_backup", map[string]interface{}{"name": bad}); !r.IsError {
			t.Fatalf("expected path traversal rejection for restore_backup(%q)", bad)
		}
	}

	// Default dry_run=true does not delete
	dr, _ := callOpsToolJSON(t, s, "delete_backup", map[string]interface{}{"name": name})
	if !dr["dry_run"].(bool) {
		t.Fatalf("expected dry_run=true")
	}
	// Missing confirm / mismatched confirm_name blocked
	if _, r := callOpsToolJSON(t, s, "delete_backup", map[string]interface{}{"name": name, "dry_run": false}); !r.IsError {
		t.Fatalf("expected confirm=true required")
	}
	if _, r := callOpsToolJSON(t, s, "delete_backup", map[string]interface{}{"name": name, "dry_run": false, "confirm": true, "confirm_name": "wrong.json"}); !r.IsError {
		t.Fatalf("expected confirm_name mismatch rejected")
	}

	// Restore dry_run=true & guard
	rr, res := callOpsToolJSON(t, s, "restore_backup", map[string]interface{}{"name": name})
	if res.IsError || !rr["dry_run"].(bool) || !rr["header_valid"].(bool) {
		t.Fatalf("unexpected restore dry_run result: %v %v", rr, res.Content)
	}
	if _, r := callOpsToolJSON(t, s, "restore_backup", map[string]interface{}{"name": name, "dry_run": false, "confirm": true, "confirm_name": "wrong.json"}); !r.IsError {
		t.Fatalf("expected restore confirm_name mismatch rejected")
	}

	// Real restore triggers callback
	restored, res := callOpsToolJSON(t, s, "restore_backup", map[string]interface{}{
		"name":         name,
		"dry_run":      false,
		"confirm":      true,
		"confirm_name": name,
	})
	if res.IsError || !restored["reloaded"].(bool) {
		t.Fatalf("expected restore+reload ok, got %v %v", restored, res.Content)
	}
	mu.Lock()
	ok := reloaded
	mu.Unlock()
	if !ok {
		t.Fatalf("expected AfterRestoreReload callback invoked")
	}

	// Real delete succeeds with all guards satisfied
	delRes, res := callOpsToolJSON(t, s, "delete_backup", map[string]interface{}{
		"name":         name,
		"dry_run":      false,
		"confirm":      true,
		"confirm_name": name,
	})
	if res.IsError || delRes["deleted"] != name {
		t.Fatalf("expected delete ok, got %v %v", delRes, res.Content)
	}
	listAfter, _ := callOpsToolJSON(t, s, "list_backups", nil)
	if int(listAfter["count"].(float64)) != 0 {
		t.Fatalf("expected 0 backups after delete, got %v", listAfter["count"])
	}
}

func TestOpsTools_MirrorWhitelistAndReadOnlyUpdate(t *testing.T) {
	setupOpsTestDB(t)
	mikan := source.NewMikanSource("mikanani.me", "", nil)
	bgm := metadata.NewBGMTVProvider("", nil)
	s := NewServer(func() string { return "tok" })
	s.RegisterOpsTools(OpsDeps{
		MikanSource:        mikan,
		ResolveBGMProvider: func() *metadata.BGMTVProvider { return bgm },
		Version:            "v0.9.9-test",
	})

	// Reject unknown mirror
	if _, r := callOpsToolJSON(t, s, "select_mirror", map[string]interface{}{
		"target": "mikan",
		"domain": "evil.attacker.example",
	}); !r.IsError {
		t.Fatalf("expected unknown mirror domain rejected")
	}

	// Accept valid mikan & bgm mirrors
	outM, res := callOpsToolJSON(t, s, "select_mirror", map[string]interface{}{
		"target": "mikan",
		"domain": "mikanime.tv",
	})
	if res.IsError || outM["domain"] != "mikanime.tv" || mikan.GetDomain() != "mikanime.tv" {
		t.Fatalf("expected mikan mirror switched, got %v domain=%s", outM, mikan.GetDomain())
	}
	outB, res := callOpsToolJSON(t, s, "select_mirror", map[string]interface{}{
		"target": "bangumi",
		"domain": "api.chii.in",
	})
	if res.IsError || outB["domain"] != "api.chii.in" || bgm.MirrorDomains()[0] != "api.chii.in" {
		t.Fatalf("expected bgm mirror switched, got %v domains=%v", outB, bgm.MirrorDomains())
	}

	// Read-only update progress works cleanly
	prog, res := callOpsToolJSON(t, s, "get_update_progress", nil)
	if res.IsError || prog["status"] == "" {
		t.Fatalf("unexpected get_update_progress: %v %v", prog, res.Content)
	}
}
