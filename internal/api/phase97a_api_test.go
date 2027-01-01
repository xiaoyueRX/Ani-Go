package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/search"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type phase97aSlowDL struct {
	core.Downloader
}

func (d *phase97aSlowDL) Name() string { return "qBittorrent" }
func (d *phase97aSlowDL) List(ctx context.Context) ([]core.DownloadTask, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type phase97aSmartSource struct {
	gotSources []string
}

func (s *phase97aSmartSource) Name() string                                            { return "MultiSource" }
func (s *phase97aSmartSource) IsAvailable(context.Context) bool                        { return true }
func (s *phase97aSmartSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *phase97aSmartSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *phase97aSmartSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *phase97aSmartSource) SearchAnimeFilteredWithWarnings(_ context.Context, _ string, onlySources []string) ([]core.TorrentItem, []source.SourceWarning, error) {
	s.gotSources = append([]string(nil), onlySources...)
	return []core.TorrentItem{{Title: "[Sub] Test - 01", SourceName: "ACG.RIP"}}, nil, nil
}

func TestPhase97A_HandleSmartSearch_NormalizesSources(t *testing.T) {
	src := &phase97aSmartSource{}
	ms := source.NewMultiSource()
	srv := &Server{
		multiSrc:        ms,
		smartAggregator: search.NewAggregator(src),
	}

	body, _ := json.Marshal(map[string]any{
		"query":   "Test",
		"sources": []string{"ACG.RIP"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/search/smart", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.handleSmartSearch(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(src.gotSources) != 1 || src.gotSources[0] != "acgrip" {
		t.Fatalf("expected normalized source [acgrip], got %v", src.gotSources)
	}

	badBody, _ := json.Marshal(map[string]any{
		"query":   "Test",
		"sources": []string{"unknown-source"},
	})
	badReq := httptest.NewRequest(http.MethodPost, "/api/search/smart", bytes.NewReader(badBody))
	badRec := httptest.NewRecorder()
	srv.handleSmartSearch(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid source filter, got %d: %s", badRec.Code, badRec.Body.String())
	}
}

func TestPhase97A_HandleQBHealth_TimeoutDegraded(t *testing.T) {
	old := qbHealthCheckTimeout
	qbHealthCheckTimeout = 40 * time.Millisecond
	defer func() { qbHealthCheckTimeout = old }()

	srv := &Server{downloader: &phase97aSlowDL{}}
	req := httptest.NewRequest(http.MethodGet, "/api/downloads/qb/health", nil)
	rec := httptest.NewRecorder()
	srv.handleQBHealth(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 degraded report, got %d: %s", rec.Code, rec.Body.String())
	}
	var report core.QBHealthReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal health report failed: %v", err)
	}
	if !report.ListDegraded {
		t.Fatalf("expected list_degraded=true, got %+v", report)
	}
	if !strings.Contains(strings.Join(report.Warnings, " "), "超时") {
		t.Fatalf("expected timeout warning, got %v", report.Warnings)
	}
}
