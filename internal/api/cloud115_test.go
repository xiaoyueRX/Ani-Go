package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

func TestCloud115PluginConfigurationAndLifecycle(t *testing.T) {
	setupTestDB(t)
	const envKey = "CLOUD115_ACCESS_TOKEN"
	t.Setenv(envKey, "")
	mgr := plugin.NewManager(&dummyEventBus{})
	mgr.Load()
	t.Cleanup(mgr.StopAll)
	mux := http.NewServeMux()
	(&Server{pluginManager: mgr}).registerRoutes(mux)
	call := func(method, path, body string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		if strings.Contains(w.Body.String(), "sample-secret-115") {
			t.Fatalf("%s %s disclosed the test credential", method, path)
		}
		return w.Body.String()
	}
	const root = "/api/plugins/cloud-115/"
	call("GET", root+"config", "", 409)
	if err := mgr.TogglePlugin("cloud-115", true); err != nil {
		t.Fatal(err)
	}
	checkSource := func(source string, configured bool) {
		t.Helper()
		var result struct {
			Source     string
			Configured bool
		}
		if err := json.Unmarshal([]byte(call("GET", root+"config", "", 200)), &result); err != nil || result.Source != source || result.Configured != configured {
			t.Fatalf("config = %+v, err %v, want %s/%t", result, err, source, configured)
		}
	}
	checkSource("none", false)
	call("HEAD", root+"config", `{"access_token":"must-not-be-stored"}`, 200)
	checkSource("none", false)
	call("GET", root+"tasks", "", 409)
	call("PUT", root+"config", `{"access_token":"sample-secret-115"}`, 200)
	checkSource("stored", true)
	call("GET", "/api/settings", "", 200)
	call("POST", root+"tasks", `{"magnet":"not a magnet"}`, 400)
	call("GET", root+"tasks?page=0", "", 400)
	t.Setenv(envKey, "sample-secret-115-env")
	checkSource("environment", true)
	call("PUT", root+"config", `{"access_token":"other"}`, 409)
	call("DELETE", root+"config", "", 409)
	t.Setenv(envKey, "")
	call("DELETE", root+"config", "", 200)
	checkSource("none", false)
	if err := mgr.TogglePlugin("cloud-115", false); err != nil {
		t.Fatal(err)
	}
	call("GET", root+"tasks", "", 409)
}

type pendingCloudRequest struct{ started chan struct{} }

func (p pendingCloudRequest) Add(ctx context.Context, _, _ string) error {
	close(p.started)
	<-ctx.Done()
	return ctx.Err()
}

func (p pendingCloudRequest) List(context.Context, string, int) (cloud115.TaskPage, error) {
	return cloud115.TaskPage{}, nil
}

func TestDisablingCloud115CancelsAnInFlightSubmission(t *testing.T) {
	setupTestDB(t)
	t.Setenv("CLOUD115_ACCESS_TOKEN", "fixture-token")
	mgr := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(mgr.StopAll)
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatal(err)
	}
	client := pendingCloudRequest{started: make(chan struct{})}
	mgr.GetPluginContext(plugin.Cloud115ID).SetService(plugin.Cloud115Service, client)
	mux := http.NewServeMux()
	(&Server{pluginManager: mgr}).registerRoutes(mux)
	result := make(chan int, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/plugins/cloud-115/tasks", strings.NewReader(`{"magnet":"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"}`))
		mux.ServeHTTP(w, req.WithContext(ctx))
		result <- w.Code
	}()
	select {
	case <-client.started:
	case <-time.After(3 * time.Second):
		t.Fatal("submission did not reach the active plugin")
	}
	if err := mgr.Disable(plugin.Cloud115ID); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-result:
		if code != http.StatusConflict {
			t.Fatalf("canceled submission returned %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("plugin disable did not cancel the provider request")
	}
}

type mockCloud115StrmClient struct {
	tasks  []cloud115.Task
	videos map[string][]cloud115.CloudFile
}

func (m mockCloud115StrmClient) Add(context.Context, string, string) error { return nil }

func (m mockCloud115StrmClient) List(context.Context, string, int) (cloud115.TaskPage, error) {
	return cloud115.TaskPage{Page: 1, PageCount: 1, Tasks: m.tasks}, nil
}

func (m mockCloud115StrmClient) CollectTaskVideos(_ context.Context, _, fileID string) ([]cloud115.CloudFile, error) {
	return m.videos[fileID], nil
}

func TestCloud115StrmConfigAndExport(t *testing.T) {
	setupTestDB(t)
	t.Setenv("CLOUD115_ACCESS_TOKEN", "fixture-token")
	mgr := plugin.NewManager(&dummyEventBus{})
	t.Cleanup(mgr.StopAll)
	if err := mgr.Enable(plugin.Cloud115ID); err != nil {
		t.Fatal(err)
	}
	mock := mockCloud115StrmClient{
		tasks: []cloud115.Task{{
			InfoHash: "0123456789abcdef0123456789abcdef01234567",
			Name:     "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
			Status:   "completed",
			Progress: 100,
			FileID:   "file-9001",
		}},
		videos: map[string][]cloud115.CloudFile{
			"file-9001": {{
				FileID:    "file-9001",
				Name:      "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
				PickCode:  "pc9001",
				SHA1:      "sha9001",
				CloudPath: "/云下载/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
			}},
		},
	}
	mgr.GetPluginContext(plugin.Cloud115ID).SetService(plugin.Cloud115Service, mock)

	tvDir := t.TempDir()
	org := organizer.New(
		"{title_cn}/Season {season}/{title_cn} S{season:02}E{ep:02}{ext}",
		"{title_cn}/{title_cn}{ext}",
		"{title_cn}/Specials/{title_cn} S00E{ep:02}{ext}",
		tvDir, t.TempDir(), true, nil, t.TempDir(),
	)
	mux := http.NewServeMux()
	(&Server{
		pluginManager: mgr,
		organizer:     org,
		taskParser:    parser.NewRegexParser(),
	}).registerRoutes(mux)

	// 1. Default config GET
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/plugins/cloud-115/strm/config", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET strm config = %d: %s", w.Code, w.Body)
	}

	// 2. Reject invalid OpenList URL
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("PUT", "/api/plugins/cloud-115/strm/config", strings.NewReader(`{"enabled":true,"preset":"openlist","base_prefix":"ftp://bad"}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid openlist = %d, want 400", w.Code)
	}

	// 3. Save valid local_mount config
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("PUT", "/api/plugins/cloud-115/strm/config", strings.NewReader(`{"enabled":true,"preset":"local_mount","base_prefix":"/mnt/115","strip_prefix":"/云下载","overwrite":true}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT valid strm config = %d: %s", w.Code, w.Body)
	}

	// 4. Export by info_hash (resolves file_id via List -> CollectTaskVideos -> writes .strm)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/plugins/cloud-115/strm/export", strings.NewReader(`{"info_hash":"0123456789abcdef0123456789abcdef01234567","dry_run":false}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("POST strm export = %d: %s", w.Code, w.Body)
	}
	var out cloud115.StrmExportResult
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode export result: %v", err)
	}
	if out.Generated != 1 || len(out.Items) != 1 {
		t.Fatalf("unexpected export result: %+v", out)
	}
	content, err := os.ReadFile(out.Items[0].StrmPath)
	if err != nil {
		t.Fatalf("read written strm: %v", err)
	}
	want := "/mnt/115/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv"
	if strings.TrimSpace(string(content)) != want {
		t.Fatalf("strm content = %q, want %q", string(content), want)
	}
}
