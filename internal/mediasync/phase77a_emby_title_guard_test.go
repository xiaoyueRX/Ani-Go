package mediasync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase77A_EmbyFindEpisodeExactSeriesNameMatch(t *testing.T) {
	var playedIDs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/Users":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]string{{"Id": "u1", "Name": "tester"}})
		case r.Method == http.MethodGet && r.URL.Path == "/Users/u1/Items":
			term := r.URL.Query().Get("SearchTerm")
			w.Header().Set("Content-Type", "application/json")
			if term == "Target Show" {
				// 同时返回同 S01E01 的相似剧名与精确剧名
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"Id": "wrong-id", "SeriesName": "Target Show: Side Story", "ParentIndexNumber": 1, "IndexNumber": 1},
						{"Id": "exact-id", "SeriesName": "  target show  ", "ParentIndexNumber": 1, "IndexNumber": 1},
					},
				})
				return
			}
			// 仅返回不同剧名的同 S01E01
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"Id": "other-show-ep1", "SeriesName": "Completely Different Show", "ParentIndexNumber": 1, "IndexNumber": 1},
				},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/Users/u1/PlayedItems/"):
			playedIDs = append(playedIDs, strings.TrimPrefix(r.URL.Path, "/Users/u1/PlayedItems/"))
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewEmbyAdapter(Config{URL: srv.URL, Token: "tok"}, srv.Client())
	res, err := adapter.AlignWatchedState(context.Background(), []StateAlignItem{
		{SeriesTitle: "Missing Exact Show", Season: 1, Episode: 1},
		{SeriesTitle: "Target Show", Season: 1, Episode: 1},
	})
	if err != nil {
		t.Fatalf("AlignWatchedState error: %v", err)
	}
	if res.Applied != 1 || res.Skipped != 1 {
		t.Fatalf("expected Applied=1 Skipped=1, got %+v", res)
	}
	if len(playedIDs) != 1 || playedIDs[0] != "exact-id" {
		t.Fatalf("expected only exact-id to be marked played, got %v", playedIDs)
	}
}
