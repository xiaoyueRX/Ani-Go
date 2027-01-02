package mcp

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestEpisodeTools_SafetyOwnershipAndNilDeps(t *testing.T) {
	setupMCPTestDB(t)
	enabled := true
	sub1 := database.Subscription{TitleCN: "Sub1", Season: 1, Enabled: &enabled}
	sub2 := database.Subscription{TitleCN: "Sub2", Season: 1, Enabled: &enabled}
	if err := database.DB.Create(&sub1).Error; err != nil {
		t.Fatalf("create sub1: %v", err)
	}
	if err := database.DB.Create(&sub2).Error; err != nil {
		t.Fatalf("create sub2: %v", err)
	}

	old := time.Now().Add(-72 * time.Hour)
	epPendingOld := database.Episode{SubscriptionID: sub1.ID, Season: 1, Number: 1, Status: "pending"}
	epOrganized := database.Episode{SubscriptionID: sub1.ID, Season: 1, Number: 1, Status: "organized", FinalPath: "/media/s1e1.mkv"}
	epStalledOnly := database.Episode{SubscriptionID: sub1.ID, Season: 1, Number: 2, Status: "pending"}
	epOtherSub := database.Episode{SubscriptionID: sub2.ID, Season: 1, Number: 1, Status: "pending"}
	for _, ep := range []*database.Episode{&epPendingOld, &epOrganized, &epStalledOnly, &epOtherSub} {
		if err := database.DB.Create(ep).Error; err != nil {
			t.Fatalf("create ep: %v", err)
		}
	}
	database.DB.Model(&database.Episode{}).Where("id IN ?", []uint{epPendingOld.ID, epStalledOnly.ID}).UpdateColumn("created_at", old)

	srv := NewServer(func() string { return "tok" })
	srv.RegisterEpisodeTools(EpisodeDeps{DeleteMu: &sync.Mutex{}})

	// 1. list_episodes
	res := callRegisteredTool(t, srv, "list_episodes", map[string]any{"subscription_id": float64(sub1.ID)})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"total": 3`) {
		t.Fatalf("unexpected list_episodes: %+v", res)
	}
	res = callRegisteredTool(t, srv, "list_episodes", map[string]any{"subscription_id": float64(sub1.ID), "stalled_only": true})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"total": 2`) {
		t.Fatalf("unexpected stalled_only list_episodes: %+v", res)
	}

	// 2. update_episode_status (writes manual_status only)
	res = callRegisteredTool(t, srv, "update_episode_status", map[string]any{"episode_id": float64(epStalledOnly.ID), "status": "failed"})
	if res.IsError {
		t.Fatalf("update_episode_status failed: %+v", res)
	}
	var refreshed database.Episode
	database.DB.First(&refreshed, epStalledOnly.ID)
	if refreshed.ManualStatus != "failed" || refreshed.Status != "pending" {
		t.Fatalf("expected manual_status=failed and status=pending preserved, got %+v", refreshed)
	}
	// Clear manual_status back for cleanup test
	callRegisteredTool(t, srv, "update_episode_status", map[string]any{"episode_id": float64(epStalledOnly.ID), "status": ""})

	// 3. cleanup_stalled_episodes: default dry_run=true, missing confirm blocked, superseded_only protects organized & non-superseded
	res = callRegisteredTool(t, srv, "cleanup_stalled_episodes", map[string]any{"subscription_id": float64(sub1.ID), "mode": "superseded_only"})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"dry_run": true`) || !strings.Contains(res.Content[0].Text, `"affected_count": 1`) {
		t.Fatalf("unexpected cleanup dry_run: %+v", res)
	}
	res = callRegisteredTool(t, srv, "cleanup_stalled_episodes", map[string]any{"subscription_id": float64(sub1.ID), "mode": "superseded_only", "dry_run": false})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "confirm=true") {
		t.Fatalf("expected missing confirm blocked, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "cleanup_stalled_episodes", map[string]any{"subscription_id": float64(sub1.ID), "mode": "superseded_only", "dry_run": false, "confirm": true})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"affected_count": 1`) {
		t.Fatalf("expected superseded cleanup ok, got: %+v", res)
	}
	var checkOrg database.Episode
	if err := database.DB.First(&checkOrg, epOrganized.ID).Error; err != nil {
		t.Fatalf("organized episode must never be deleted: %v", err)
	}

	// 4. batch_delete_episodes: cross-subscription block, default dry_run, missing confirm, real delete
	res = callRegisteredTool(t, srv, "batch_delete_episodes", map[string]any{
		"subscription_id": float64(sub1.ID),
		"ids":             []any{float64(epStalledOnly.ID), float64(epOtherSub.ID)},
		"dry_run":         true,
	})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "安全拦截") {
		t.Fatalf("expected cross-subscription delete blocked, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_delete_episodes", map[string]any{
		"subscription_id": float64(sub1.ID),
		"ids":             []any{float64(epStalledOnly.ID)},
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"dry_run": true`) {
		t.Fatalf("expected dry_run default true, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_delete_episodes", map[string]any{
		"subscription_id": float64(sub1.ID),
		"ids":             []any{float64(epStalledOnly.ID)},
		"dry_run":         false,
	})
	if !res.IsError {
		t.Fatalf("expected missing confirm blocked, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_delete_episodes", map[string]any{
		"subscription_id": float64(sub1.ID),
		"ids":             []any{float64(epStalledOnly.ID)},
		"dry_run":         false,
		"delete_files":    true,
		"confirm":         true,
	})
	if !res.IsError {
		t.Fatalf("expected delete_files without callback blocked, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "batch_delete_episodes", map[string]any{
		"subscription_id": float64(sub1.ID),
		"ids":             []any{float64(epStalledOnly.ID)},
		"dry_run":         false,
		"confirm":         true,
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, `"deleted_episodes": 1`) {
		t.Fatalf("expected real batch_delete_episodes ok, got: %+v", res)
	}

	// 5. retry_episode_organize conflict & nil deps
	res = callRegisteredTool(t, srv, "retry_episode_organize", map[string]any{
		"episode_id":    float64(epOrganized.ID),
		"number":        float64(2),
		"confirm_movie": true,
	})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "互斥") {
		t.Fatalf("expected confirm_movie + number conflict blocked, got: %+v", res)
	}

	// 6. verify_episode_files & restore_episode_file nil Deps graceful degradation
	res = callRegisteredTool(t, srv, "verify_episode_files", map[string]any{
		"subscription_id": float64(sub1.ID),
		"ids":             []any{float64(epOrganized.ID)},
	})
	if !res.IsError {
		t.Fatalf("expected verify_episode_files nil organizer error, got: %+v", res)
	}
	res = callRegisteredTool(t, srv, "restore_episode_file", map[string]any{
		"subscription_id": float64(sub1.ID),
		"episode_id":      float64(epOrganized.ID),
	})
	if !res.IsError {
		t.Fatalf("expected restore_episode_file nil callback error, got: %+v", res)
	}
	// Cross-subscription lookup on restore_episode_file
	res = callRegisteredTool(t, srv, "restore_episode_file", map[string]any{
		"subscription_id": float64(sub1.ID),
		"episode_id":      float64(epOtherSub.ID),
	})
	if !res.IsError {
		t.Fatalf("expected cross-subscription restore_episode_file error, got: %+v", res)
	}
	_ = context.Background()
}
