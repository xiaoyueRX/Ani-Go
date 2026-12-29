package cloud115

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newPhase53OfflineClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient()
	base := srv.Client().Transport
	c.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		cloned := r.Clone(r.Context())
		cloned.URL.Scheme = target.Scheme
		cloned.URL.Host = target.Host
		return base.RoundTrip(cloned)
	})
	return c
}

func TestPhase53_ResultCheckBusinessErrorAndTaskParsers(t *testing.T) {
	zero := 0
	codeAuth := 40140123
	codeRate := 590075
	codeOther := 99999

	if err := (result{Errno: 401}).check(); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for errno 401, got %v", err)
	}
	if err := (result{Code: nil, State: json.RawMessage(`true`)}).check(); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply for nil code, got %v", err)
	}
	if err := (result{Code: &codeAuth, State: json.RawMessage(`true`)}).check(); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
	if err := (result{Code: &codeRate, State: json.RawMessage(`true`)}).check(); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	if err := (result{Code: &codeOther, State: json.RawMessage(`true`)}).check(); err == nil || !strings.Contains(err.Error(), "99999") {
		t.Fatalf("expected generic business error, got %v", err)
	}
	if err := (result{Code: &zero, State: json.RawMessage(`false`)}).check(); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply for false state, got %v", err)
	}
	if err := (result{Code: &zero, State: json.RawMessage(`1`)}).check(); err != nil {
		t.Fatalf("expected state=1 to pass, got %v", err)
	}

	if got := taskString(nil); got != "" {
		t.Fatalf("expected empty for nil, got %q", got)
	}
	if got := taskString(json.RawMessage(`null`)); got != "" {
		t.Fatalf("expected empty for null, got %q", got)
	}
	if got := taskString(json.RawMessage(`"  abc  "`)); got != "abc" {
		t.Fatalf("expected abc, got %q", got)
	}
	if got := taskString(json.RawMessage(`12345`)); got != "12345" {
		t.Fatalf("expected 12345, got %q", got)
	}
	if got := taskString(json.RawMessage(`{"x":1}`)); got != "" {
		t.Fatalf("expected empty for object, got %q", got)
	}
	if _, ok := taskNumber(json.RawMessage(`{"x":1}`)); ok {
		t.Fatal("expected false for object in taskNumber")
	}
	if v, ok := taskNumber(json.RawMessage(`"42.5"`)); !ok || v != 42.5 {
		t.Fatalf("expected 42.5, got %v %v", v, ok)
	}
}

func TestPhase53_GetFileInfoAndListFolderFilesOffline(t *testing.T) {
	c := newPhase53OfflineClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open/folder/get_info":
			switch r.URL.Query().Get("file_id") {
			case "bad_json":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":"not-an-object"}`))
			case "empty_name":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"file_id":"empty_name","file_name":"  "}}`))
			case "dir_fallback_id":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"file_name":"AnimeDir","file_category":0,"size_byte":0,"paths":[{"file_id":0,"file_name":"根目录"},{"file_id":"10","file_name":"Downloads"}]}}`))
			case "file_single":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"file_id":"file_single","file_name":"readme.txt","pick_code":"pc1","sha1":"s1","size_byte":128,"file_category":"1","paths":[{"file_id":"0","file_name":"根目录"}]}}`))
			default:
				w.WriteHeader(http.StatusBadGateway)
			}
		case "/open/ufile/files":
			cid := r.URL.Query().Get("cid")
			if cid == "bad_json" {
				_, _ = w.Write([]byte(`{"state":true,"code":0,"count":"x","data":"not-array"}`))
				return
			}
			_, _ = w.Write([]byte(`{"state":true,"code":0,"count":2,"path":[{"cid":0,"name":"根目录"},{"cid":"10","name":"Downloads"}],"data":[{"fid":"101","pid":"10","fc":"1","fn":"  ","pc":"p0","fs":10},{"fid":"102","pid":"10","fc":"1","fn":"ep01.mkv","pc":"p1","sha1":"h1","fs":1024},{"fid":"103","pid":"10","fc":"0","fn":"SubDir","pc":"p2","fs":0}]}`))
		case "/open/offline/get_task_list":
			_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"page":1,"page_count":1,"tasks":[{"name":"no-hash"}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	if _, err := c.GetFileInfo(context.Background(), token, "   "); err == nil {
		t.Fatal("expected error for blank file_id")
	}
	if _, err := c.GetFileInfo(context.Background(), token, "bad_json"); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply, got %v", err)
	}
	if _, err := c.GetFileInfo(context.Background(), token, "empty_name"); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply for empty file_name, got %v", err)
	}
	info, err := c.GetFileInfo(context.Background(), token, "dir_fallback_id")
	if err != nil || info.FileID != "dir_fallback_id" || !info.IsDir || info.ParentID != "10" || info.CloudPath != "/Downloads/AnimeDir" {
		t.Fatalf("unexpected GetFileInfo dir: %+v err=%v", info, err)
	}

	// ListFolderFiles defaults (empty cid, invalid limit/offset) & bad json
	items, total, err := c.ListFolderFiles(context.Background(), token, "", -5, 9999)
	if err != nil || total != 2 || len(items) != 2 || items[0].CloudPath != "/Downloads/ep01.mkv" || !items[1].IsDir {
		t.Fatalf("unexpected ListFolderFiles: items=%+v total=%d err=%v", items, total, err)
	}
	if _, _, err := c.ListFolderFiles(context.Background(), token, "bad_json", 0, 10); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply for bad list json, got %v", err)
	}

	// List edge cases: page < 1, all rows skipped -> errInvalidReply, invalid token with space, canceled ctx
	if _, err := c.List(context.Background(), token, 0); err == nil {
		t.Fatal("expected error for page 0")
	}
	if _, err := c.List(context.Background(), token, 1); !errors.Is(err, errInvalidReply) {
		t.Fatalf("expected errInvalidReply when all rows lack info_hash, got %v", err)
	}
	if _, err := c.List(context.Background(), "bad token", 1); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for token with space, got %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.List(canceled, token, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestPhase53_CollectTaskVideosOfflineTraversal(t *testing.T) {
	c := newPhase53OfflineClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open/folder/get_info":
			fid := r.URL.Query().Get("file_id")
			switch fid {
			case "non_video":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"file_id":"non_video","file_name":"cover.jpg","file_category":"1","size_byte":500,"paths":[]}}`))
			case "single_video":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"file_id":"single_video","file_name":"ep01.mp4","file_category":"1","size_byte":5000,"paths":[]}}`))
			case "root_dir":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"file_id":"root_dir","file_name":"Show","file_category":"0","paths":[{"file_id":"0","file_name":"根目录"}]}}`))
			case "err_dir":
				_, _ = w.Write([]byte(`{"state":true,"code":0,"data":{"file_id":"err_dir","file_name":"ErrShow","file_category":"0","paths":[]}}`))
			default:
				w.WriteHeader(http.StatusInternalServerError)
			}
		case "/open/ufile/files":
			cid := r.URL.Query().Get("cid")
			offset := r.URL.Query().Get("offset")
			switch cid {
			case "err_dir":
				w.WriteHeader(http.StatusTooManyRequests)
			case "root_dir":
				if offset == "0" {
					// Page 1 of 2: includes a video, a non-video, a cyclic ref back to root_dir, and d1
					_, _ = w.Write([]byte(`{"state":true,"code":0,"count":2,"path":[],"data":[{"fid":"v1","pid":"root_dir","fc":"1","fn":"ep01.mkv","fs":100},{"fid":"n1","pid":"root_dir","fc":"1","fn":"readme.nfo","fs":10},{"fid":"root_dir","pid":"root_dir","fc":"0","fn":"CycleBack","fs":0},{"fid":"d1","pid":"root_dir","fc":"0","fn":"D1","fs":0}]}`))
				} else {
					// Page 2
					_, _ = w.Write([]byte(`{"state":true,"code":0,"count":2,"path":[],"data":[{"fid":"v2","pid":"root_dir","fc":"1","fn":"ep02.mp4","fs":200}]}`))
				}
			case "d1", "d2", "d3", "d4", "d5", "d6":
				var lvl int
				_, _ = fmt.Sscanf(cid, "d%d", &lvl)
				next := fmt.Sprintf("d%d", lvl+1)
				// Place a video at each level and a deeper subdir; d7 should be truncated by maxDepth=6
				_, _ = fmt.Fprintf(w, `{"state":true,"code":0,"count":2,"path":[],"data":[{"fid":"vd%d","pid":"%s","fc":"1","fn":"lvl%d.mkv","fs":100},{"fid":"%s","pid":"%s","fc":"0","fn":"D%d","fs":0}]}`, lvl, cid, lvl, next, cid, lvl+1)
			case "d7":
				t.Errorf("maxDepth=6 violated: d7 should not be listed")
				_, _ = w.Write([]byte(`{"state":true,"code":0,"count":0,"path":[],"data":[]}`))
			default:
				_, _ = w.Write([]byte(`{"state":true,"code":0,"count":0,"path":[],"data":[]}`))
			}
		}
	})

	// 1. Single non-video file -> empty slice
	vids, err := c.CollectTaskVideos(context.Background(), token, "non_video")
	if err != nil || len(vids) != 0 {
		t.Fatalf("expected 0 videos for non_video, got %+v err=%v", vids, err)
	}
	// 2. Single video file -> 1 item
	vids, err = c.CollectTaskVideos(context.Background(), token, "single_video")
	if err != nil || len(vids) != 1 || vids[0].FileID != "single_video" {
		t.Fatalf("expected 1 video for single_video, got %+v err=%v", vids, err)
	}
	// 3. Multi-level + pagination + cycle dedup + maxDepth=6 truncation
	vids, err = c.CollectTaskVideos(context.Background(), token, "root_dir")
	if err != nil {
		t.Fatalf("CollectTaskVideos root_dir failed: %v", err)
	}
	// root_dir has v1 (page 1; offset becomes 4 >= count 2 so stops after page 1) + d1..d6 each have 1 video = 7 videos
	if len(vids) < 7 {
		t.Fatalf("expected at least 7 videos across 6 levels, got %d: %+v", len(vids), vids)
	}
	// 4. ListFolderFiles 429 error propagation
	if _, err := c.CollectTaskVideos(context.Background(), token, "err_dir"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	// 5. GetFileInfo error propagation
	if _, err := c.CollectTaskVideos(context.Background(), token, "missing_id"); err == nil {
		t.Fatal("expected error for missing_id")
	}
}
