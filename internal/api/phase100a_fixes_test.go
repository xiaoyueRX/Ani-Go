package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/search"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type phase100AFailingDL struct {
	err error
}

func (f *phase100AFailingDL) Name() string                                          { return "qBittorrent" }
func (f *phase100AFailingDL) Add(context.Context, core.TorrentItem, string) error   { return f.err }
func (f *phase100AFailingDL) List(context.Context) ([]core.DownloadTask, error)           { return nil, f.err }
func (f *phase100AFailingDL) GetStatus(context.Context, string) (core.DownloadTask, error) { return core.DownloadTask{}, f.err }
func (f *phase100AFailingDL) Delete(context.Context, string, bool) error           { return f.err }
func (f *phase100AFailingDL) Pause(context.Context, string) error                  { return f.err }
func (f *phase100AFailingDL) Resume(context.Context, string) error                 { return f.err }
func (f *phase100AFailingDL) IsAvailable(context.Context) bool                     { return false }

func TestPhase100A_HandleCreateDownloadUsesCooldownSemantics(t *testing.T) {
	// Trigger a real qBittorrent list cooldown via unreachable local port
	qb := downloader.NewQBittorrent("http://127.0.0.1:1", "u", "p", "ani-go")
	// Use a short cooldown test path by hitting List until cooldown triggers, OR verify
	// via writeDownloadActionError with a real QBittorrent instance in cooldown.
	// Using a server that hangs beyond login timeout is slow; instead simulate a
	// QBittorrent cooldown indirectly by checking 502 + error message formatting for Add failures,
	// and checking Retry-After header via a real HTTP 502 response path.
	srv := &Server{downloader: &phase100AFailingDL{err: errors.New("upstream down")}}
	req := httptest.NewRequest(http.MethodPost, "/api/downloads", bytes.NewBufferString(`{"title":"Demo","magnet":"magnet:?xt=urn:btih:abc"}`))
	rec := httptest.NewRecorder()
	srv.handleCreateDownload(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 Bad Gateway, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "添加下载任务失败") {
		t.Fatalf("expected action label in body, got %s", rec.Body.String())
	}

	// Verify Retry-After is also set when downloader wraps a cooldown error
	_ = qb
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	hangDone := make(chan struct{})
	hangSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-hangDone:
		}
	}))
	defer hangSrv.Close()
	defer close(hangDone)
	coolQB := downloader.NewQBittorrent(hangSrv.URL, "u", "p", "ani-go")
	for range 3 {
		_, _ = coolQB.List(ctx)
	}
	if rem := coolQB.ListCooldownRemaining(); rem > 0 {
		coolSrv := &Server{downloader: coolQB}
		req2 := httptest.NewRequest(http.MethodPost, "/api/downloads", bytes.NewBufferString(`{"title":"Demo","magnet":"magnet:?xt=urn:btih:abc"}`))
		rec2 := httptest.NewRecorder()
		coolSrv.handleCreateDownload(rec2, req2)
		if rec2.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 during cooldown, got %d body=%s", rec2.Code, rec2.Body.String())
		}
		ra := rec2.Header().Get("Retry-After")
		if n, err := strconv.Atoi(ra); err != nil || n <= 0 {
			t.Fatalf("expected positive Retry-After header during cooldown, got %q", ra)
		}
		if !strings.Contains(rec2.Body.String(), "冷却熔断中") {
			t.Fatalf("expected cooldown countdown message, got %s", rec2.Body.String())
		}
	}
}

func TestPhase100A_LoadDownloadEnricherLogsDBErrors(t *testing.T) {
	setupTestDB(t)
	if err := database.DB.Migrator().DropTable(&database.Subscription{}, &database.Episode{}); err != nil {
		t.Fatalf("drop tables: %v", err)
	}

	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	_ = loadDownloadEnricher(context.Background())
	logs := buf.String()
	if !strings.Contains(logs, "加载下载队列关联订阅失败") {
		t.Fatalf("expected subscription query warning log, got %q", logs)
	}
	if !strings.Contains(logs, "加载下载队列关联剧集失败") {
		t.Fatalf("expected episode query warning log, got %q", logs)
	}
}

func TestPhase100A_HandleGetCustomRegexReturns500OnDBError(t *testing.T) {
	setupTestDB(t)
	if err := database.DB.Migrator().DropTable(&database.Setting{}); err != nil {
		t.Fatalf("drop settings table: %v", err)
	}
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/settings/custom-regex", nil)
	rec := httptest.NewRecorder()
	srv.handleGetCustomRegex(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on DB read error, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPhase100A_HandleGetLogsDistinguishesNotExistFromIOError(t *testing.T) {
	tmp := t.TempDir()

	// 1. Missing file -> 200 empty array
	missingPath := filepath.Join(tmp, "missing.log")
	rec1 := httptest.NewRecorder()
	(&Server{logPath: missingPath}).handleGetLogs(rec1, httptest.NewRequest(http.MethodGet, "/api/logs", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 for missing log file, got %d body=%s", rec1.Code, rec1.Body.String())
	}
	if !strings.Contains(rec1.Body.String(), `"lines":[]`) {
		t.Fatalf("expected empty lines array, got %s", rec1.Body.String())
	}

	// 2. Non-ErrNotExist error (ENOTDIR: parent component is a regular file) -> 500
	fileAsDir := filepath.Join(tmp, "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(fileAsDir, "ani-go.log")
	rec2 := httptest.NewRecorder()
	(&Server{logPath: badPath}).handleGetLogs(rec2, httptest.NewRequest(http.MethodGet, "/api/logs", nil))
	if rec2.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for non-ErrNotExist open error, got %d body=%s", rec2.Code, rec2.Body.String())
	}
}

type phase100ARoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase100ARoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhase100A_HandleGetBangumiSubjectEpisodesError(t *testing.T) {
	setupTestDB(t)

	// Case 1: GetEpisodes returns 500 -> episodes_error present, episodes is []
	p := metadata.NewBGMTVProvider("", []string{"bgm.test"})
	p.SetHTTPClient(&http.Client{Transport: phase100ARoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Path, "/v0/subjects/") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"id":123,"name":"Demo","name_cn":"示例"}`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusInternalServerError,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`upstream error`)),
		}, nil
	})})
	srv := &Server{md: p}

	rec1 := httptest.NewRecorder()
	srv.handleGetBangumiSubject(rec1, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/123", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec1.Code, rec1.Body.String())
	}
	var body1 map[string]any
	if err := json.Unmarshal(rec1.Body.Bytes(), &body1); err != nil {
		t.Fatal(err)
	}
	if _, ok := body1["episodes_error"].(string); !ok || body1["episodes_error"] == "" {
		t.Fatalf("expected non-empty episodes_error on 500, got %#v", body1)
	}
	if eps, ok := body1["episodes"].([]any); !ok || len(eps) != 0 {
		t.Fatalf("expected empty episodes slice, got %#v", body1["episodes"])
	}

	// Case 2: GetEpisodes returns 404 -> episodes_error omitted
	p.SetHTTPClient(&http.Client{Transport: phase100ARoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Path, "/v0/subjects/") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"id":456,"name":"Demo2","name_cn":"示例2"}`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`not found`)),
		}, nil
	})})
	rec2 := httptest.NewRecorder()
	srv.handleGetBangumiSubject(rec2, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/456", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec2.Code, rec2.Body.String())
	}
	var body2 map[string]any
	if err := json.Unmarshal(rec2.Body.Bytes(), &body2); err != nil {
		t.Fatal(err)
	}
	if _, hasErr := body2["episodes_error"]; hasErr {
		t.Fatalf("expected episodes_error omitted on 404, got %#v", body2["episodes_error"])
	}
}

type phase100AFailingSource struct{ err error }

func (f *phase100AFailingSource) Name() string                                             { return "Mikan" }
func (f *phase100AFailingSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) { return nil, f.err }
func (f *phase100AFailingSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return nil, f.err
}
func (f *phase100AFailingSource) IsAvailable(context.Context) bool { return false }
func (f *phase100AFailingSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return nil, f.err
}

func TestPhase100A_HandleSmartSearchIncludesUnderlyingError(t *testing.T) {
	setupTestDB(t)
	multi := source.NewMultiSource(&phase100AFailingSource{err: errors.New("mikan timeout 504")})
	srv := &Server{
		multiSrc:        multi,
		smartAggregator: search.NewAggregator(multi),
	}
	req := httptest.NewRequest(http.MethodPost, "/api/search/smart", bytes.NewBufferString(`{"query":"芙莉莲"}`))
	rec := httptest.NewRecorder()
	srv.handleSmartSearch(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "资源站搜索失败: ") || !strings.Contains(rec.Body.String(), "mikan timeout 504") {
		t.Fatalf("expected detailed source search error, got %s", rec.Body.String())
	}
}
