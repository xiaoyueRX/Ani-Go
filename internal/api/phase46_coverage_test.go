package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestPhase46_ScheduleSnapshotStore_EvictionAndRefresh(t *testing.T) {
	var nilStore *scheduleSnapshotStore
	if nilStore.beginRefresh("k") {
		t.Fatalf("nil store beginRefresh should return false")
	}
	nilStore.endRefresh("k")

	st := &scheduleSnapshotStore{
		diskPath: filepath.Join(t.TempDir(), "snap.json"),
		entries:  make(map[string]scheduleSnapshot),
		inflight: make(map[string]struct{}),
	}
	if !st.beginRefresh("k1") {
		t.Fatalf("first beginRefresh should succeed")
	}
	if st.beginRefresh("k1") {
		t.Fatalf("duplicate beginRefresh should return false")
	}
	st.endRefresh("k1")
	if !st.beginRefresh("k1") {
		t.Fatalf("beginRefresh after endRefresh should succeed")
	}
	st.endRefresh("k1")

	base := time.Now().Add(-time.Hour)
	for i := 0; i <= scheduleSnapshotMaxCount+2; i++ {
		key := string(rune('a' + i))
		st.set(key, scheduleSnapshot{
			UpdatedAt: base.Add(time.Duration(i) * time.Minute),
			Days:      []source.WeekDayItem{},
		})
	}
	st.mu.RLock()
	n := len(st.entries)
	st.mu.RUnlock()
	if n > scheduleSnapshotMaxCount {
		t.Fatalf("expected eviction <= %d, got %d", scheduleSnapshotMaxCount, n)
	}
}

func TestPhase46_Cloud115_And_MediaSync_EdgeCases(t *testing.T) {
	origDB := database.DB
	database.DB = nil
	defer func() { database.DB = origDB }()

	cfg := loadCloud115StrmConfig()
	if cfg.Enabled {
		t.Fatalf("expected default disabled strm config when DB is nil")
	}
	st := loadCloud115StrmAutoState()
	if st.LastRefreshed {
		t.Fatalf("expected empty auto state when DB is nil")
	}

	s := &Server{}
	req := httptest.NewRequest(http.MethodPost, "/api/mediasync/run", nil)
	rec := httptest.NewRecorder()
	s.handleRunMediaSync(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when DB is nil, got %d", rec.Code)
	}

	if err := database.Init(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatal(err)
	}
	s.mediaSyncRunning.Store(true)
	req2 := httptest.NewRequest(http.MethodPost, "/api/mediasync/run", nil)
	rec2 := httptest.NewRecorder()
	s.handleRunMediaSync(rec2, req2)
	s.mediaSyncRunning.Store(false)
	if rec2.Code != http.StatusConflict {
		t.Fatalf("expected 409 when media sync already running, got %d", rec2.Code)
	}
}

func TestPhase46_SubscriptionHandlers_ValidationBranches(t *testing.T) {
	origDB := database.DB
	if err := database.Init(filepath.Join(t.TempDir(), "subs.db")); err != nil {
		t.Fatal(err)
	}
	defer func() { database.DB = origDB }()

	s := &Server{}
	// Invalid ID
	req := httptest.NewRequest(http.MethodGet, "/api/subscriptions/notanid", nil)
	req.SetPathValue("id", "notanid")
	rec := httptest.NewRecorder()
	s.handleGetSubscription(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid id, got %d", rec.Code)
	}

	// Empty update payload
	body, _ := json.Marshal(map[string]any{})
	reqUp := httptest.NewRequest(http.MethodPut, "/api/subscriptions/1", bytes.NewReader(body))
	reqUp.SetPathValue("id", "1")
	recUp := httptest.NewRecorder()
	s.handleUpdateSubscription(recUp, reqUp)
	if recUp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty update, got %d", recUp.Code)
	}

	// Invalid custom_path JSON type
	badPath := `{"custom_path": 12345}`
	reqPath := httptest.NewRequest(http.MethodPut, "/api/subscriptions/1", bytes.NewReader([]byte(badPath)))
	reqPath.SetPathValue("id", "1")
	recPath := httptest.NewRecorder()
	s.handleUpdateSubscription(recPath, reqPath)
	if recPath.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-string custom_path, got %d", recPath.Code)
	}

	// Invalid wash_policy_json
	badWash := `{"wash_policy_json": "{not-json"}`
	reqWash := httptest.NewRequest(http.MethodPut, "/api/subscriptions/1", bytes.NewReader([]byte(badWash)))
	reqWash.SetPathValue("id", "1")
	recWash := httptest.NewRecorder()
	s.handleUpdateSubscription(recWash, reqWash)
	if recWash.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid wash_policy_json, got %d", recWash.Code)
	}
}
