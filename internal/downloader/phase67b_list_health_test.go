package downloader

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestQBittorrentListSingleflightAndCache(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			atomic.AddInt32(&hits, 1)
			time.Sleep(50 * time.Millisecond)
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"hash": "0123456789abcdef0123456789abcdef01234567", "name": "Test.Show.01", "state": "downloading"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "pass", "anime")
	qb.listCacheTTL = 500 * time.Millisecond

	const concurrency = 5
	var wg sync.WaitGroup
	errs := make([]error, concurrency)
	results := make([][]core.DownloadTask, concurrency)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			tasks, err := qb.List(context.Background())
			results[idx] = tasks
			errs[idx] = err
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d failed: %v", i, err)
		}
		if len(results[i]) != 1 || results[i][0].Name != "Test.Show.01" {
			t.Fatalf("caller %d got unexpected tasks: %+v", i, results[i])
		}
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("expected 1 upstream call via singleflight, got %d", got)
	}

	// Mutating returned slice must not corrupt cached snapshot
	results[0][0].Name = "MUTATED"

	cached, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("cached List failed: %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("expected cache hit (still 1 call), got %d", got)
	}
	if cached[0].Name != "Test.Show.01" {
		t.Fatalf("cache was mutated: got %q", cached[0].Name)
	}
}

type degradedListDownloader struct {
	snap    core.QBTransferSnapshot
	listErr error
}

func (d *degradedListDownloader) Name() string                                      { return "qBittorrent" }
func (d *degradedListDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }
func (d *degradedListDownloader) List(context.Context) ([]core.DownloadTask, error) { return nil, d.listErr }
func (d *degradedListDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (d *degradedListDownloader) Delete(context.Context, string, bool) error       { return nil }
func (d *degradedListDownloader) Pause(context.Context, string) error              { return nil }
func (d *degradedListDownloader) Resume(context.Context, string) error             { return nil }
func (d *degradedListDownloader) IsAvailable(context.Context) bool                 { return true }
func (d *degradedListDownloader) GetAppVersion(context.Context) (string, error)    { return "v5.0.0", nil }
func (d *degradedListDownloader) GetTransferSnapshot(context.Context) (core.QBTransferSnapshot, error) {
	return d.snap, nil
}
func (d *degradedListDownloader) Category() string { return "anime" }

func TestInspectQBHealthListDegradedWithSnapshot(t *testing.T) {
	cdErr := &qbCooldownError{
		base:      ErrQBListCooldown,
		remaining: 18 * time.Second,
		msg:       fmt.Sprintf("%s (stage=list, 剩余 18s)", ErrQBListCooldown.Error()),
	}
	dl := &degradedListDownloader{
		snap: core.QBTransferSnapshot{
			ConnectionStatus: "connected",
			DHTNodes:         120,
			DownloadSpeed:    1024,
			UploadSpeed:      2048,
		},
		listErr: fmt.Errorf("查询下载列表失败 (stage=list): %w", cdErr),
	}

	report := InspectQBHealth(context.Background(), dl, "")
	if !report.Connected {
		t.Fatalf("expected Connected=true when GetTransferSnapshot succeeded, got false")
	}
	if report.ConnectionStatus != "connected" {
		t.Fatalf("expected ConnectionStatus=connected, got %q", report.ConnectionStatus)
	}
	if !report.ListDegraded {
		t.Fatalf("expected ListDegraded=true, got false")
	}
	if report.CooldownRemainingSec != 18 {
		t.Fatalf("expected CooldownRemainingSec=18, got %d", report.CooldownRemainingSec)
	}
}
