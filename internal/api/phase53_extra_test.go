package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
)

func TestPhase53_UpdateEpisodeStatusAndPreviewOrganize(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	// 1. handleUpdateEpisodeStatus error branches (invalid id, bad body, invalid status, 404)
	for _, tc := range []struct {
		id   string
		body string
		want int
	}{
		{"abc", `{"status":"completed"}`, http.StatusBadRequest},
		{"1", `{bad`, http.StatusBadRequest},
		{"1", `{}`, http.StatusBadRequest},
		{"1", `{"status":"weird"}`, http.StatusBadRequest},
		{"999999", `{"status":"completed"}`, http.StatusNotFound},
	} {
		req := httptest.NewRequest(http.MethodPut, "/api/episodes/"+tc.id+"/status", strings.NewReader(tc.body))
		req.SetPathValue("id", tc.id)
		w := httptest.NewRecorder()
		srv.handleUpdateEpisodeStatus(w, req)
		if w.Code != tc.want {
			t.Fatalf("id=%s body=%s: expected %d, got %d", tc.id, tc.body, tc.want, w.Code)
		}
	}

	// 2. handlePreviewOrganize nil organizer -> 503
	wNil := httptest.NewRecorder()
	srv.handlePreviewOrganize(wNil, httptest.NewRequest(http.MethodPost, "/api/organize/preview", strings.NewReader(`{}`)))
	if wNil.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when organizer is nil, got %d", wNil.Code)
	}

	// 3. handlePreviewOrganize with real organizer on TempDir (bad JSON, empty path, single preview, batch preview)
	srv.organizer = organizer.New("", "", "", t.TempDir(), t.TempDir(), true, nil)

	wBadJSON := httptest.NewRecorder()
	srv.handlePreviewOrganize(wBadJSON, httptest.NewRequest(http.MethodPost, "/api/organize/preview", strings.NewReader(`{bad`)))
	if wBadJSON.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad JSON, got %d", wBadJSON.Code)
	}

	wEmpty := httptest.NewRecorder()
	srv.handlePreviewOrganize(wEmpty, httptest.NewRequest(http.MethodPost, "/api/organize/preview", strings.NewReader(`{}`)))
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty file_path and items, got %d", wEmpty.Code)
	}

	singlePayload, _ := json.Marshal(organizePreviewRequest{
		FilePath: "/downloads/Frieren - 01.mkv",
		Anime:    core.Anime{TitleCN: "Frieren", Season: 1},
		Episode:  core.Episode{Season: 1, Number: 1},
	})
	wSingle := httptest.NewRecorder()
	srv.handlePreviewOrganize(wSingle, httptest.NewRequest(http.MethodPost, "/api/organize/preview", bytes.NewReader(singlePayload)))
	if wSingle.Code != http.StatusOK {
		t.Fatalf("expected 200 on single preview, got %d: %s", wSingle.Code, wSingle.Body.String())
	}

	batchPayload, _ := json.Marshal(organizePreviewRequest{
		Items: []organizer.PreviewItem{
			{
				FilePath: "/downloads/Frieren - 02.mkv",
				Anime:    core.Anime{TitleCN: "Frieren", Season: 1},
				Episode:  core.Episode{Season: 1, Number: 2},
			},
		},
	})
	wBatch := httptest.NewRecorder()
	srv.handlePreviewOrganize(wBatch, httptest.NewRequest(http.MethodPost, "/api/organize/preview", bytes.NewReader(batchPayload)))
	if wBatch.Code != http.StatusOK {
		t.Fatalf("expected 200 on batch preview, got %d: %s", wBatch.Code, wBatch.Body.String())
	}
}

func TestPhase53_GzipWriterAndVersionBranches(t *testing.T) {
	// 1. gzipResponseWriter non-compressible (204, already encoded, octet-stream) + double WriteHeader + Flush + Unwrap
	rec := httptest.NewRecorder()
	gw := &gzipResponseWriter{ResponseWriter: rec}
	gw.Header().Set("Content-Type", "application/json")
	gw.WriteHeader(http.StatusOK)
	gw.WriteHeader(http.StatusCreated) // ignored duplicate
	if _, err := gw.Write([]byte(`{"ok":true}`)); err != nil {
		t.Fatalf("gzip write failed: %v", err)
	}
	gw.Flush()
	if gw.gw != nil {
		_ = gw.gw.Close()
		gzipWriterPool.Put(gw.gw)
	}
	if gw.Unwrap() != rec {
		t.Fatal("Unwrap should return underlying ResponseWriter")
	}

	rec2 := httptest.NewRecorder()
	gw2 := &gzipResponseWriter{ResponseWriter: rec2}
	gw2.WriteHeader(http.StatusNoContent)
	gw2.Flush()
	if gw2.compress {
		t.Fatal("204 should not compress")
	}

	rec3 := httptest.NewRecorder()
	gw3 := &gzipResponseWriter{ResponseWriter: rec3}
	if _, err := gw3.Write([]byte("plain text body for detection")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if gw3.gw != nil {
		_ = gw3.gw.Close()
		gzipWriterPool.Put(gw3.gw)
	}

	// 2. handleGetVersion with empty version fallback
	srv := &Server{}
	wVer := httptest.NewRecorder()
	srv.handleGetVersion(wVer, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if wVer.Code != http.StatusOK || !strings.Contains(wVer.Body.String(), "v0.6.0") {
		t.Fatalf("expected default v0.6.0 version, got %d: %s", wVer.Code, wVer.Body.String())
	}
}
