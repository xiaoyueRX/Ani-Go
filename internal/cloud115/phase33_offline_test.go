package cloud115

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type p33StubParser struct {
	results map[string]core.ParseResult
}

func (p p33StubParser) Name() string { return "p33-stub" }
func (p p33StubParser) Parse(_ context.Context, raw string) (core.ParseResult, error) {
	if r, ok := p.results[raw]; ok {
		return r, nil
	}
	return core.ParseResult{}, nil
}

func TestPhase33_InferAnimeAndEpisode_AllBranches(t *testing.T) {
	ctx := context.Background()
	p := p33StubParser{
		results: map[string]core.ParseResult{
			"task_with_title": {Title: "ParsedFromTask", Season: 2},
		},
	}

	// 1. Fallback to TaskName via parser + movie type + fallbackEp
	anime, ep := inferAnimeAndEpisode(ctx, p, "clip_without_num.mkv", StrmExportRequest{
		TaskName:  "task_with_title",
		AnimeType: "movie",
	}, 7)
	if anime.TitleCN != "ParsedFromTask" || anime.Type != "Movie" || ep.Number != 7 || anime.Season != 1 {
		t.Fatalf("unexpected movie fallback: anime=%+v ep=%+v", anime, ep)
	}

	// 2. Fallback to raw TaskName when parser returns empty + OVA sets season=0
	anime, ep = inferAnimeAndEpisode(ctx, p, "special.mkv", StrmExportRequest{
		TaskName:  "RawTaskTitle",
		AnimeType: "ova",
	}, 1)
	if anime.TitleCN != "RawTaskTitle" || anime.Type != "OVA" || anime.Season != 0 || ep.Season != 0 {
		t.Fatalf("unexpected ova fallback: anime=%+v ep=%+v", anime, ep)
	}

	// 3. Fallback to fileName without extension + special type
	anime, ep = inferAnimeAndEpisode(ctx, p, "StandaloneFile.mp4", StrmExportRequest{
		AnimeType: "special",
	}, 3)
	if anime.TitleCN != "StandaloneFile" || anime.Type != "OVA" || anime.Season != 0 || ep.Number != 3 {
		t.Fatalf("unexpected filename fallback: anime=%+v ep=%+v", anime, ep)
	}

	// 4. Explicit Season from parsed fileName
	p2 := p33StubParser{results: map[string]core.ParseResult{
		"Show.S03E05.mkv": {Title: "MyShow", Season: 3},
	}}
	anime, ep = inferAnimeAndEpisode(ctx, p2, "Show.S03E05.mkv", StrmExportRequest{}, 1)
	if anime.TitleCN != "MyShow" || anime.Season != 3 || ep.Number != 5 {
		t.Fatalf("unexpected parsed season/ep: anime=%+v ep=%+v", anime, ep)
	}
}

func TestPhase33_RenderStrmTarget_EdgeAndErrorBranches(t *testing.T) {
	// Missing both CloudPath and Name
	if _, err := RenderStrmTarget(StrmConfig{Preset: StrmPresetLocalMount, BasePrefix: "/mnt"}, CloudFile{}); err == nil {
		t.Fatal("expected error for empty cloud path and name")
	}

	// Fallback to Name when CloudPath is empty
	got, err := RenderStrmTarget(StrmConfig{Preset: StrmPresetLocalMount, BasePrefix: "/mnt/115"}, CloudFile{Name: "ep01.mkv"})
	if err != nil || got != "/mnt/115/ep01.mkv" {
		t.Fatalf("expected /mnt/115/ep01.mkv, got %q err=%v", got, err)
	}

	// Parent traversal blocked (via Name fallback when CloudPath is empty)
	if _, err := RenderStrmTarget(StrmConfig{Preset: StrmPresetLocalMount, BasePrefix: "/mnt"}, CloudFile{Name: "../etc/passwd"}); err == nil {
		t.Fatal("expected parent traversal error")
	}

	// LocalMount Windows backslash + empty BasePrefix
	got, err = RenderStrmTarget(StrmConfig{
		Preset:      StrmPresetLocalMount,
		BasePrefix:  `Z:\115`,
		StripPrefix: "/云下载",
	}, CloudFile{CloudPath: "/云下载/Anime/01.mkv", Name: "01.mkv"})
	if err != nil || got != `Z:\115\Anime\01.mkv` {
		t.Fatalf("expected windows backslash path, got %q err=%v", got, err)
	}
	if _, err := RenderStrmTarget(StrmConfig{Preset: StrmPresetLocalMount}, CloudFile{CloudPath: "/a.mkv"}); err == nil {
		t.Fatal("expected empty local mount prefix error")
	}

	// StripPrefix exact match
	got, err = RenderStrmTarget(StrmConfig{
		Preset:      StrmPresetOpenList,
		BasePrefix:  "http://127.0.0.1:5244/d",
		StripPrefix: "/root",
		URLEncode:   false,
	}, CloudFile{CloudPath: "/root", Name: "root"})
	if err != nil || got != "http://127.0.0.1:5244/d/" {
		t.Fatalf("expected exact strip prefix result, got %q err=%v", got, err)
	}

	// OpenList empty BasePrefix
	if _, err := RenderStrmTarget(StrmConfig{Preset: StrmPresetOpenList}, CloudFile{CloudPath: "/a.mkv"}); err == nil {
		t.Fatal("expected empty OpenList prefix error")
	}

	// Custom preset errors (empty template & newline in rendered output)
	if _, err := RenderStrmTarget(StrmConfig{Preset: StrmPresetCustom}, CloudFile{CloudPath: "/a.mkv"}); err == nil {
		t.Fatal("expected empty custom template error")
	}
	if _, err := RenderStrmTarget(StrmConfig{Preset: StrmPresetCustom, URLTemplate: "http://x/{name}\nbad"}, CloudFile{CloudPath: "/a.mkv", Name: "a.mkv"}); err == nil {
		t.Fatal("expected invalid newline template error")
	}

	// Unsupported preset
	if _, err := RenderStrmTarget(StrmConfig{Preset: "unknown"}, CloudFile{CloudPath: "/a.mkv"}); err == nil {
		t.Fatal("expected unsupported preset error")
	}
}

func TestPhase33_WriteStrmAtomic_ErrorsAndCleanup(t *testing.T) {
	tmp := t.TempDir()

	// 1. Parent path occupied by regular file -> MkdirAll fails
	blocker := filepath.Join(tmp, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeStrmAtomic(filepath.Join(blocker, "sub", "ep01.strm"), "http://ex/1"); err == nil {
		t.Fatal("expected MkdirAll error when parent is a file")
	}

	// 2. Destination path is an existing directory -> Rename fails and cleans up temp file
	dstDir := filepath.Join(tmp, "occupied.strm")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeStrmAtomic(dstDir, "http://ex/1"); err == nil {
		t.Fatal("expected Rename error when dstPath is a directory")
	}
	entries, _ := os.ReadDir(tmp)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".anigo-strm-") {
			t.Fatalf("expected temp file cleaned up, found %s", e.Name())
		}
	}

	// 3. Normal write succeeds
	okPath := filepath.Join(tmp, "show", "S01E01.strm")
	if err := writeStrmAtomic(okPath, "http://ex/ok\n"); err != nil {
		t.Fatalf("unexpected write error: %v", err)
	}
	raw, err := os.ReadFile(okPath)
	if err != nil || string(raw) != "http://ex/ok\n" {
		t.Fatalf("unexpected written content: %q err=%v", string(raw), err)
	}
}

func TestPhase33_CollectTaskVideos_BusinessErrorAndAutoExport(t *testing.T) {
	// businessError & result.check
	if !errors.Is(businessError(401), ErrUnauthorized) {
		t.Fatal("expected ErrUnauthorized for 401")
	}
	if !errors.Is(businessError(429), ErrRateLimited) {
		t.Fatal("expected ErrRateLimited for 429")
	}
	if err := businessError(99999); err == nil || !strings.Contains(err.Error(), "99999") {
		t.Fatalf("expected generic error for 99999, got %v", err)
	}
	zero := 0
	badCode := 40140117
	if err := (result{Errno: 401}).check(); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized from errno, got %v", err)
	}
	if err := (result{}).check(); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply for nil code, got %v", err)
	}
	if err := (result{Code: &badCode}).check(); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited from code, got %v", err)
	}
	if err := (result{Code: &zero, State: json.RawMessage(`false`)}).check(); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply for state=false, got %v", err)
	}

	// CollectTaskVideos via offline RoundTripper (single non-video, single video, paginated nested dir)
	c := newMockClient(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		switch {
		case strings.Contains(r.URL.Path, "folder/get_info"):
			fid := q.Get("file_id")
			switch fid {
			case "single-txt":
				return jsonResp(http.StatusOK, `{"state":true,"code":0,"data":{"file_id":"single-txt","file_name":"readme.txt","file_category":"1","pick_code":"p0","paths":[]}}`), nil
			case "single-mkv":
				return jsonResp(http.StatusOK, `{"state":true,"code":0,"data":{"file_id":"single-mkv","file_name":"ep01.mkv","file_category":"1","pick_code":"p1","paths":[{"name":"Anime"}]}}`), nil
			case "dir-root":
				return jsonResp(http.StatusOK, `{"state":true,"code":0,"data":{"file_id":"dir-root","file_name":"Season1","file_category":"0","pick_code":"pd","paths":[{"name":"Anime"}]}}`), nil
			default:
				return jsonResp(http.StatusOK, `{"state":false,"code":401,"errno":401}`), nil
			}
		case strings.Contains(r.URL.Path, "ufile/files"):
			cid := q.Get("cid")
			offset := q.Get("offset")
			if cid == "dir-root" && offset == "0" {
				return jsonResp(http.StatusOK, `{"state":true,"code":0,"count":3,"data":[{"fid":"v1","fn":"ep01.mkv","fc":"1","pc":"pc1"},{"fid":"sub1","fn":"Extras","fc":"0","pc":"pcs"}]}`), nil
			}
			if cid == "dir-root" {
				return jsonResp(http.StatusOK, `{"state":true,"code":0,"count":3,"data":[{"fid":"nfo1","fn":"info.nfo","fc":"1","pc":"pn"}]}`), nil
			}
			if cid == "sub1" {
				return jsonResp(http.StatusOK, `{"state":true,"code":0,"count":1,"data":[{"fid":"v2","fn":"ova01.mp4","fc":"1","pc":"pc2"}]}`), nil
			}
			return jsonResp(http.StatusOK, `{"state":true,"code":0,"count":0,"data":[]}`), nil
		default:
			return jsonResp(http.StatusNotFound, `{}`), nil
		}
	})

	// Single non-video -> empty
	vids, err := c.CollectTaskVideos(context.Background(), "tok", "single-txt")
	if err != nil || len(vids) != 0 {
		t.Fatalf("expected 0 videos for txt, got %d err=%v", len(vids), err)
	}
	// Single video -> 1
	vids, err = c.CollectTaskVideos(context.Background(), "tok", "single-mkv")
	if err != nil || len(vids) != 1 {
		t.Fatalf("expected 1 video for mkv, got %d err=%v", len(vids), err)
	}
	// Nested dir with pagination -> 2 videos
	vids, err = c.CollectTaskVideos(context.Background(), "tok", "dir-root")
	if err != nil || len(vids) != 2 {
		t.Fatalf("expected 2 videos from nested dir, got %d err=%v", len(vids), err)
	}
	// Auth error
	if _, err := c.CollectTaskVideos(context.Background(), "tok", "bad-id"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	// ShouldAutoExportTask branches
	if _, ok := ShouldAutoExportTask(StrmAutoState{}, Task{Status: "running", FileID: "f1"}, 3); ok {
		t.Fatal("running task should not auto export")
	}
	if _, ok := ShouldAutoExportTask(StrmAutoState{}, Task{Status: "completed", FileID: ""}, 3); ok {
		t.Fatal("empty file_id should not auto export")
	}
	completedTask := Task{Status: "completed", InfoHash: "abc", FileID: "f1"}
	key := StrmTaskDedupKey(completedTask)
	st := StrmAutoState{Records: map[string]StrmAutoTaskRecord{
		key: {Status: AutoRecordStatusExported},
	}}
	if _, ok := ShouldAutoExportTask(st, completedTask, 0); ok {
		t.Fatal("already exported task should skip")
	}
	st.Records[key] = StrmAutoTaskRecord{Status: AutoRecordStatusFailed, Retries: 2}
	if _, ok := ShouldAutoExportTask(st, completedTask, 3); !ok {
		t.Fatal("failed task below maxRetries should retry")
	}
	st.Records[key] = StrmAutoTaskRecord{Status: AutoRecordStatusFailed, Retries: 3}
	if _, ok := ShouldAutoExportTask(st, completedTask, 3); ok {
		t.Fatal("failed task at maxRetries should skip")
	}
	st.Records[key] = StrmAutoTaskRecord{Status: "custom_pending"}
	if _, ok := ShouldAutoExportTask(st, completedTask, 3); !ok {
		t.Fatal("unknown status should default to export")
	}
}
