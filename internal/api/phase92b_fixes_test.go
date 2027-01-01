package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase92B_BatchRestoreRowsAffected(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	sub := database.Subscription{TitleCN: "待恢复番剧", Season: 1}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	if err := database.DB.Delete(&sub).Error; err != nil {
		t.Fatalf("soft delete sub: %v", err)
	}

	body := fmt.Sprintf(`{"ids":[%d,999999,888888]}`, sub.ID)
	req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	srv.handleBatchRestoreSubscriptions(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var got batchRestoreResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Restored != 1 {
		t.Fatalf("restored=%d, want 1 (body=%s)", got.Restored, w.Body.String())
	}
}

func TestPhase92B_SmartSearchNilExpander(t *testing.T) {
	setupTestDB(t)
	srv := newSmartServer(t, stubAI{})
	srv.smartExpander = nil

	w := callSmart(t, srv, `{"query":"芙莉莲","limit":10,"offset":0}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var got smartSearchResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.UsedAI {
		t.Fatalf("expected UsedAI=false when smartExpander is nil, got %+v", got)
	}
	if len(got.ExpandedQueries) != 1 || got.ExpandedQueries[0] != "芙莉莲" {
		t.Fatalf("expanded_queries=%v, want [芙莉莲]", got.ExpandedQueries)
	}
}

func TestPhase92B_CreateAndUpdateSubscriptionValidation(t *testing.T) {
	setupTestDB(t)
	srv := &Server{}

	createCases := []struct {
		name string
		body string
	}{
		{"negative total_episodes", `{"title_cn":"TestA","total_episodes":-1}`},
		{"invalid filter_json", `{"title_cn":"TestB","filter_json":"{bad"}`},
		{"invalid excluded_keywords", `{"title_cn":"TestC","excluded_keywords":"[bad"}`},
	}
	for _, tc := range createCases {
		t.Run("create/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/subscriptions", bytes.NewBufferString(tc.body))
			w := httptest.NewRecorder()
			srv.handleCreateSubscription(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("create %s: status=%d want 400 body=%s", tc.name, w.Code, w.Body.String())
			}
		})
	}

	// Create valid subscription
	req := httptest.NewRequest(http.MethodPost, "/api/subscriptions", bytes.NewBufferString(`{"title_cn":"ValidSub","total_episodes":12,"filter_json":"{\"res\":\"1080p\"}","excluded_keywords":"[\"720p\"]"}`))
	w := httptest.NewRecorder()
	srv.handleCreateSubscription(w, req)
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("valid create status=%d body=%s", w.Code, w.Body.String())
	}
	var created subscriptionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}

	updateCases := []struct {
		name string
		body string
	}{
		{"negative total_episodes", `{"total_episodes":-5}`},
		{"invalid filter_json", `{"filter_json":"{not-json"}`},
		{"invalid excluded_keywords", `{"excluded_keywords":"[oops"}`},
		{"invalid allowed_subgroups", `{"allowed_subgroups":"invalid"}`},
	}
	for _, tc := range updateCases {
		t.Run("update/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/subscriptions/%d", created.ID), bytes.NewBufferString(tc.body))
			req.SetPathValue("id", fmt.Sprintf("%d", created.ID))
			w := httptest.NewRecorder()
			srv.handleUpdateSubscription(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("update %s: status=%d want 400 body=%s", tc.name, w.Code, w.Body.String())
			}
		})
	}
}

func TestPhase92B_TestMirrorsRespectsTimeout(t *testing.T) {
	srv := &Server{mikanSrc: source.NewMikanSource("127.0.0.1:1", "", nil)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, "/api/mikan/test-mirrors", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	srv.handleTestMirrors(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d want 200 body=%s", w.Code, w.Body.String())
	}
}
