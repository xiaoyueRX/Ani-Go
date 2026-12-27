package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type stubMCPSource struct {
	items []core.TorrentItem
	err   error
}

func (s *stubMCPSource) Name() string { return "Stub" }
func (s *stubMCPSource) SearchAnime(ctx context.Context, keyword string) ([]core.TorrentItem, error) {
	return s.items, s.err
}
func (s *stubMCPSource) FetchRSS(ctx context.Context, url string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *stubMCPSource) FetchHistory(ctx context.Context, bangumiID string, filter core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *stubMCPSource) IsAvailable(ctx context.Context) bool { return true }

type stubMCPDownloader struct {
	tasks []core.DownloadTask
	err   error
}

func (d *stubMCPDownloader) Name() string                                                   { return "StubDL" }
func (d *stubMCPDownloader) Add(ctx context.Context, item core.TorrentItem, p string) error { return nil }
func (d *stubMCPDownloader) List(ctx context.Context) ([]core.DownloadTask, error)          { return d.tasks, d.err }
func (d *stubMCPDownloader) GetStatus(ctx context.Context, id string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (d *stubMCPDownloader) Delete(ctx context.Context, id string, del bool) error { return nil }
func (d *stubMCPDownloader) Pause(ctx context.Context, id string) error            { return nil }
func (d *stubMCPDownloader) Resume(ctx context.Context, id string) error           { return nil }
func (d *stubMCPDownloader) IsAvailable(ctx context.Context) bool                  { return true }

func callRegisteredTool(t *testing.T, s *Server, name string, args map[string]any) *ToolCallResult {
	t.Helper()
	res, err := s.CallTool(context.Background(), name, args)
	if err != nil {
		t.Fatalf("CallTool(%s) unexpected error: %v", name, err)
	}
	if res == nil || len(res.Content) == 0 {
		t.Fatalf("expected non-empty ToolCallResult content for %s, got %+v", name, res)
	}
	return res
}

func TestMCPTools_ParamValidationAuthAndResultContract(t *testing.T) {
	s := NewServer(func() string { return "secret-mcp-token" })
	s.RegisterAnimeOpsTools(AnimeOpsDeps{
		MultiSource: &stubMCPSource{
			items: []core.TorrentItem{
				{Title: "[LoliHouse] Frieren - 01", SourceName: "Mikan", GroupName: "LoliHouse", Size: 512 * 1024 * 1024, MagnetURL: "magnet:?xt=urn:btih:1234"},
				{Title: "[ANi] Frieren - 02", SourceName: "Nyaa", GroupName: "ANi", Size: 256 * 1024 * 1024, URL: "https://example.com/2"},
			},
		},
		Downloader: &stubMCPDownloader{
			tasks: []core.DownloadTask{
				{Name: "Active Ep", Status: "downloading", Progress: 0.4, SpeedDown: 10240},
				{Name: "Done Ep", Status: "completed", Progress: 1.0},
			},
		},
	})

	unauthReq := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil)
	if s.VerifyAuth(unauthReq) {
		t.Fatal("expected unauthenticated request to be rejected")
	}
	wrongReq := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil)
	wrongReq.Header.Set("Authorization", "Bearer wrong")
	if s.VerifyAuth(wrongReq) {
		t.Fatal("expected wrong bearer token to be rejected")
	}
	okReq := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil)
	okReq.Header.Set("Authorization", "Bearer secret-mcp-token")
	if !s.VerifyAuth(okReq) {
		t.Fatal("expected valid bearer token to pass VerifyAuth")
	}

	res := callRegisteredTool(t, s, "search_anime", map[string]any{"keyword": "   "})
	if !res.IsError || res.Content[0].Type != "text" {
		t.Fatalf("expected IsError text result for empty keyword, got %+v", res)
	}
	res = callRegisteredTool(t, s, "search_anime", map[string]any{"keyword": strings.Repeat("a", 201)})
	if !res.IsError {
		t.Fatalf("expected IsError for oversized keyword, got %+v", res)
	}
	res = callRegisteredTool(t, s, "search_anime", map[string]any{"keyword": "Frieren", "source": "mikan", "limit": 1})
	if res.IsError || !strings.Contains(res.Content[0].Text, "LoliHouse") || strings.Contains(res.Content[0].Text, "ANi") {
		t.Fatalf("unexpected filtered search result: %+v", res)
	}

	res = callRegisteredTool(t, s, "get_downloads", map[string]any{"status": "bogus"})
	if !res.IsError {
		t.Fatalf("expected IsError for invalid status filter, got %+v", res)
	}
	res = callRegisteredTool(t, s, "get_downloads", map[string]any{"status": "completed"})
	if res.IsError || !strings.Contains(res.Content[0].Text, "Done Ep") || strings.Contains(res.Content[0].Text, "Active Ep") {
		t.Fatalf("unexpected get_downloads completed result: %+v", res)
	}

	res = callRegisteredTool(t, s, "add_subscription", map[string]any{"title": "Test", "season": 999})
	if !res.IsError {
		t.Fatalf("expected IsError for out-of-range season or missing DB, got %+v", res)
	}
	res = callRegisteredTool(t, s, "remove_subscription", map[string]any{"subscription_id": -1})
	if !res.IsError {
		t.Fatalf("expected IsError for negative subscription_id, got %+v", res)
	}
	res = callRegisteredTool(t, s, "trigger_refresh", map[string]any{})
	if !res.IsError {
		t.Fatalf("expected IsError when TriggerRefresh is nil, got %+v", res)
	}
}

func TestMCPArgHelpers_BoundaryValidation(t *testing.T) {
	if _, _, err := parseStringArg(map[string]any{"k": 123}, "k"); err == nil {
		t.Fatal("expected error for non-string arg")
	}
	if _, err := parseBoolArg(map[string]any{"b": "true"}, "b", false); err == nil {
		t.Fatal("expected error for non-bool arg")
	}
	if v, _, err := parseBoundedIntArg(map[string]any{"n": float64(150)}, "n", 10, 1, 50, true); err != nil || v != 50 {
		t.Fatalf("expected clamped 50, got v=%d err=%v", v, err)
	}
	if _, _, err := parseBoundedIntArg(map[string]any{"n": float64(1.5)}, "n", 10, 1, 50, true); err == nil {
		t.Fatal("expected error for fractional float")
	}
	if _, err := parseRequiredPositiveUint(map[string]any{"id": float64(0)}, "id"); err == nil {
		t.Fatal("expected error for zero id")
	}
	if id, err := parseRequiredPositiveUint(map[string]any{"id": float64(7)}, "id"); err != nil || id != 7 {
		t.Fatalf("expected id=7, got %d err=%v", id, err)
	}
}
