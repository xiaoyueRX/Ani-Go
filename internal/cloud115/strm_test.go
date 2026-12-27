package cloud115

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newMockClient(fn roundTripFunc) *Client {
	return &Client{http: &http.Client{Transport: fn}}
}

func jsonResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestRenderStrmTargetPresets(t *testing.T) {
	file := CloudFile{
		FileID:    "3001",
		Name:      "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
		PickCode:  "pc123456",
		SHA1:      "abcdef0123456789",
		CloudPath: "/云下载/葬送的芙莉莲/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv",
	}

	// 1. Local mount preset with strip prefix
	localCfg, err := NormalizeAndValidateStrmConfig(StrmConfig{
		Enabled:     true,
		Preset:      StrmPresetLocalMount,
		BasePrefix:  "/mnt/115",
		StripPrefix: "/云下载",
	})
	if err != nil {
		t.Fatalf("local config error: %v", err)
	}
	got, err := RenderStrmTarget(localCfg, file)
	if err != nil {
		t.Fatalf("local render error: %v", err)
	}
	wantLocal := "/mnt/115/葬送的芙莉莲/[ANi] 葬送的芙莉莲 - 01 [1080P].mkv"
	if got != wantLocal {
		t.Fatalf("local got %q, want %q", got, wantLocal)
	}

	// 2. OpenList HTTP preset with URL encoding
	olCfg, err := NormalizeAndValidateStrmConfig(StrmConfig{
		Enabled:    true,
		Preset:     StrmPresetOpenList,
		BasePrefix: "http://127.0.0.1:5244/d/115/",
		URLEncode:  true,
	})
	if err != nil {
		t.Fatalf("openlist config error: %v", err)
	}
	got, err = RenderStrmTarget(olCfg, file)
	if err != nil {
		t.Fatalf("openlist render error: %v", err)
	}
	if !strings.HasPrefix(got, "http://127.0.0.1:5244/d/115/%E4%BA%91%E4%B8%8B%E8%BD%BD/") || !strings.HasSuffix(got, ".mkv") {
		t.Fatalf("unexpected openlist target: %q", got)
	}

	// 3. Custom 302 template preset
	customCfg, err := NormalizeAndValidateStrmConfig(StrmConfig{
		Enabled:     true,
		Preset:      StrmPresetCustom,
		URLTemplate: "http://127.0.0.1:8095/play?pick_code={pick_code}&fid={file_id}&sha1={sha1}",
	})
	if err != nil {
		t.Fatalf("custom config error: %v", err)
	}
	got, err = RenderStrmTarget(customCfg, file)
	if err != nil {
		t.Fatalf("custom render error: %v", err)
	}
	wantCustom := "http://127.0.0.1:8095/play?pick_code=pc123456&fid=3001&sha1=abcdef0123456789"
	if got != wantCustom {
		t.Fatalf("custom got %q, want %q", got, wantCustom)
	}

	// 4. Reject invalid output_dir traversal
	if _, err := NormalizeAndValidateStrmConfig(StrmConfig{
		Enabled:    true,
		Preset:     StrmPresetLocalMount,
		BasePrefix: "/mnt/115",
		OutputDir:  "/tmp/../etc",
	}); err == nil {
		t.Fatal("expected traversal output_dir to be rejected")
	}
}

func TestCollectTaskVideosAndExportStrm(t *testing.T) {
	client := newMockClient(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/open/folder/get_info":
			return jsonResp(200, `{
				"state": true,
				"code": 0,
				"data": {
					"file_id": "dir-100",
					"file_name": "Frieren",
					"file_category": "0",
					"paths": [{"file_id": 0, "file_name": "根目录"}, {"file_id": 10, "file_name": "云下载"}]
				}
			}`), nil
		case "/open/ufile/files":
			cid := r.URL.Query().Get("cid")
			if cid == "dir-100" {
				return jsonResp(200, `{
					"state": true,
					"code": 0,
					"count": 3,
					"path": [{"cid": 0, "name": "根目录"}, {"cid": 10, "name": "云下载"}, {"cid": "dir-100", "name": "Frieren"}],
					"data": [
						{"fid": "f1", "pid": "dir-100", "fc": "1", "fn": "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv", "pc": "pc01", "sha1": "s1", "fs": 1024},
						{"fid": "f2", "pid": "dir-100", "fc": "1", "fn": "readme.txt", "pc": "pc02", "sha1": "s2", "fs": 12},
						{"fid": "dir-101", "pid": "dir-100", "fc": "0", "fn": "SP", "pc": "pc03", "sha1": "", "fs": 0}
					]
				}`), nil
			}
			return jsonResp(200, `{
				"state": true,
				"code": 0,
				"count": 1,
				"path": [{"cid": 0, "name": "根目录"}, {"cid": 10, "name": "云下载"}, {"cid": "dir-100", "name": "Frieren"}, {"cid": "dir-101", "name": "SP"}],
				"data": [
					{"fid": "f3", "pid": "dir-101", "fc": "1", "fn": "[ANi] 葬送的芙莉莲 - 02 [1080P].mp4", "pc": "pc04", "sha1": "s4", "fs": 2048}
				]
			}`), nil
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
			return nil, nil
		}
	})

	videos, err := client.CollectTaskVideos(context.Background(), "valid-token", "dir-100")
	if err != nil {
		t.Fatalf("CollectTaskVideos error: %v", err)
	}
	if len(videos) != 2 {
		t.Fatalf("got %d videos, want 2: %+v", len(videos), videos)
	}

	tvRoot := t.TempDir()
	resolvePath := func(_ context.Context, filePath string, anime core.Anime, ep core.Episode) (StrmPathPlan, error) {
		rel := fmt.Sprintf("%s/Season %d/%s S%02dE%02d%s", anime.TitleCN, ep.Season, anime.TitleCN, ep.Season, int(ep.Number), filepath.Ext(filePath))
		return StrmPathPlan{
			RenderedPath: rel,
			FinalPath:    filepath.Join(tvRoot, filepath.FromSlash(rel)),
		}, nil
	}

	cfg := StrmConfig{
		Enabled:     true,
		Preset:      StrmPresetLocalMount,
		BasePrefix:  "/mnt/115",
		StripPrefix: "/云下载",
		Overwrite:   true,
	}

	// Dry-run preview must not write files
	previewRes, err := ExportStrmFiles(context.Background(), cfg, resolvePath, parser.NewRegexParser(), StrmExportRequest{
		FileID: "dir-100",
		DryRun: true,
	}, videos)
	if err != nil {
		t.Fatalf("preview error: %v", err)
	}
	if previewRes.Generated != 2 || previewRes.Failed != 0 {
		t.Fatalf("unexpected preview result: %+v", previewRes)
	}
	if _, err := os.Stat(previewRes.Items[0].StrmPath); !os.IsNotExist(err) {
		t.Fatalf("dry-run unexpectedly created file %s", previewRes.Items[0].StrmPath)
	}

	// Real export writes atomic .strm files
	realRes, err := ExportStrmFiles(context.Background(), cfg, resolvePath, parser.NewRegexParser(), StrmExportRequest{
		FileID: "dir-100",
		DryRun: false,
	}, videos)
	if err != nil {
		t.Fatalf("real export error: %v", err)
	}
	if realRes.Generated != 2 || realRes.Failed != 0 {
		t.Fatalf("unexpected export result: %+v", realRes)
	}
	for _, item := range realRes.Items {
		if filepath.Ext(item.StrmPath) != ".strm" {
			t.Fatalf("expected .strm extension, got %s", item.StrmPath)
		}
		raw, err := os.ReadFile(item.StrmPath)
		if err != nil {
			t.Fatalf("read strm %s failed: %v", item.StrmPath, err)
		}
		if strings.TrimSpace(string(raw)) != item.TargetURL {
			t.Fatalf("strm content %q != target %q", string(raw), item.TargetURL)
		}
	}

	// Overwrite=false skips existing .strm
	cfg.Overwrite = false
	skipRes, err := ExportStrmFiles(context.Background(), cfg, resolvePath, parser.NewRegexParser(), StrmExportRequest{
		FileID: "dir-100",
		DryRun: false,
	}, videos)
	if err != nil {
		t.Fatalf("skip export error: %v", err)
	}
	if skipRes.Skipped != 2 || skipRes.Generated != 0 {
		t.Fatalf("expected 2 skipped, got %+v", skipRes)
	}
}
