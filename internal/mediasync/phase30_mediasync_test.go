package mediasync

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

func strPtr(s string) *string    { return &s }
func boolPtr(b bool) *bool       { return &b }
func floatPtr(f float64) *float64 { return &f }

func openTestSettingsDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.MediaSyncHistory{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	return db
}

func TestPhase30_HelpersTableDriven(t *testing.T) {
	// asBool
	boolCases := []struct {
		in   any
		want bool
	}{
		{true, true},
		{false, false},
		{float64(1), true},
		{float64(0), false},
		{int(2), true},
		{int(0), false},
		{int64(1), true},
		{int64(0), false},
		{"true", true},
		{"1", true},
		{"YES", true},
		{"false", false},
		{struct{}{}, false},
	}
	for _, tc := range boolCases {
		if got := asBool(tc.in); got != tc.want {
			t.Errorf("asBool(%#v) = %v, want %v", tc.in, got, tc.want)
		}
	}

	// asString
	strCases := []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"  hi  ", "hi"},
		{float64(42), "42"},
		{float64(3.5), "3.5"},
		{int(7), "7"},
		{int64(99), "99"},
		{json.Number("123"), "123"},
		{true, "true"},
	}
	for _, tc := range strCases {
		if got := asString(tc.in); got != tc.want {
			t.Errorf("asString(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// asFloat
	floatCases := []struct {
		in     any
		want   float64
		wantOK bool
	}{
		{float64(1.5), 1.5, true},
		{float32(2.5), 2.5, true},
		{int(3), 3, true},
		{int64(4), 4, true},
		{json.Number("5.5"), 5.5, true},
		{json.Number("bad"), 0, false},
		{" 6.25 ", 6.25, true},
		{"   ", 0, false},
		{"abc", 0, false},
		{struct{}{}, 0, false},
	}
	for _, tc := range floatCases {
		got, ok := asFloat(tc.in)
		if ok != tc.wantOK || (ok && math.Abs(got-tc.want) > 1e-6) {
			t.Errorf("asFloat(%#v) = (%v, %v), want (%v, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}

	// episodeIntFromBGM
	if got := episodeIntFromBGM(metadata.BGMUserEpisode{Ep: 4.0, Sort: 10}); got != 4 {
		t.Fatalf("episodeIntFromBGM Ep=4 -> %d", got)
	}
	if got := episodeIntFromBGM(metadata.BGMUserEpisode{Ep: 0, Sort: 12.0}); got != 12 {
		t.Fatalf("episodeIntFromBGM Sort=12 -> %d", got)
	}
	if got := episodeIntFromBGM(metadata.BGMUserEpisode{}); got != 0 {
		t.Fatalf("episodeIntFromBGM empty -> %d", got)
	}

	// parseSeasonEpisodeFromText
	if s, e := parseSeasonEpisodeFromText("Show S02E09"); s != 2 || e != 9 {
		t.Fatalf("parseSeasonEpisodeFromText S02E09 -> %d,%d", s, e)
	}
	if s, e := parseSeasonEpisodeFromText("Show EP11"); s != 1 || e != 11 {
		t.Fatalf("parseSeasonEpisodeFromText EP11 -> %d,%d", s, e)
	}
	if s, e := parseSeasonEpisodeFromText("no numbers here"); s != 0 || e != 0 {
		t.Fatalf("parseSeasonEpisodeFromText none -> %d,%d", s, e)
	}

	// sanitizeError
	if sanitizeError(nil) != "" {
		t.Fatalf("sanitizeError(nil) should be empty")
	}
	longErr := errors.New("http://user:pass@host.example/api?token=secret123 " + strings.Repeat("x", 300))
	sanitized := sanitizeError(longErr)
	if strings.Contains(sanitized, "pass@") || strings.Contains(sanitized, "secret123") || !strings.HasSuffix(sanitized, "...") {
		t.Fatalf("sanitizeError did not mask/truncate properly: %q", sanitized)
	}
}

func TestPhase30_MergeConfigUpdateAndNewAdapter(t *testing.T) {
	base := Config{
		Adapter:               AdapterEmby,
		URL:                   "http://emby.example:8096",
		Token:                 "secret-token",
		Username:              "alice",
		Password:              "secret-pass",
		WatchedThreshold:      85,
		SyncDirection:         DirectionBidirectional,
		SyncInterval:          "30m",
		BGMTokenCheckInterval: "6h",
	}

	// Empty password & token should preserve existing values
	next, changed, err := MergeConfigUpdate(base, ConfigUpdate{
		Token:                 strPtr("   "),
		Password:              strPtr(""),
		Username:              strPtr("bob"),
		UserID:                strPtr("uid-1"),
		SQLitePath:            strPtr("/tmp/fn.db"),
		WatchedThreshold:      floatPtr(90),
		SyncEnabled:           boolPtr(true),
		SyncDirection:         strPtr("push"),
		SyncInterval:          strPtr("1h"),
		BGMTokenCheckInterval: strPtr("12h"),
	})
	if err != nil {
		t.Fatalf("MergeConfigUpdate valid failed: %v", err)
	}
	if !changed || next.Token != "secret-token" || next.Password != "secret-pass" || next.Username != "bob" || next.WatchedThreshold != 90 {
		t.Fatalf("unexpected merged config: %+v changed=%v", next, changed)
	}

	// ClearToken / ClearPassword
	cleared, _, err := MergeConfigUpdate(next, ConfigUpdate{
		ClearToken:            true,
		ClearPassword:         true,
		SyncInterval:          strPtr(""),
		BGMTokenCheckInterval: strPtr(""),
	})
	if err != nil || cleared.Token != "" || cleared.Password != "" {
		t.Fatalf("ClearToken/ClearPassword failed: %+v err=%v", cleared, err)
	}

	// Validation errors
	badCases := []ConfigUpdate{
		{Adapter: strPtr("plex-unknown")},
		{URL: strPtr("ftp://bad-scheme.example")},
		{WatchedThreshold: floatPtr(0)},
		{WatchedThreshold: floatPtr(101)},
		{WatchedThreshold: floatPtr(math.NaN())},
		{SyncDirection: strPtr("pull-only")},
		{SyncInterval: strPtr("0s")},
		{BGMTokenCheckInterval: strPtr("-1h")},
	}
	for i, upd := range badCases {
		if _, _, err := MergeConfigUpdate(base, upd); err == nil {
			t.Errorf("case %d expected validation error, got nil", i)
		}
	}

	if _, _, err := SaveConfig(nil, ConfigUpdate{}); err == nil {
		t.Fatalf("SaveConfig(nil) should return error")
	}

	// NewAdapter & disabledAdapter
	if _, err := NewAdapter(Config{Adapter: "unknown_type"}, nil); err == nil {
		t.Fatalf("NewAdapter unknown should fail")
	}
	noop, err := NewAdapter(Config{Adapter: AdapterDisabled}, nil)
	if err != nil {
		t.Fatalf("NewAdapter disabled failed: %v", err)
	}
	if noop.Type() != AdapterDisabled || noop.Name() != "Disabled" {
		t.Fatalf("unexpected disabled adapter meta: %s %s", noop.Type(), noop.Name())
	}
	if res := noop.TestConnection(context.Background()); !res.OK || res.Mode != "disabled" {
		t.Fatalf("unexpected disabled TestConnection: %+v", res)
	}
	if eps, err := noop.FetchWatchedEpisodes(context.Background()); err != nil || len(eps) != 0 {
		t.Fatalf("unexpected disabled FetchWatchedEpisodes: %v %v", eps, err)
	}
	if ar, err := noop.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "A", Episode: 1}}); err != nil || ar.Supported || ar.Skipped != 1 {
		t.Fatalf("unexpected disabled AlignWatchedState: %+v %v", ar, err)
	}

	embyAd, err := NewAdapter(Config{Adapter: AdapterEmby}, nil)
	if err != nil || embyAd.Type() != AdapterEmby {
		t.Fatalf("NewAdapter emby failed: %v", err)
	}
	jfAd, err := NewAdapter(Config{Adapter: AdapterJellyfin}, nil)
	if err != nil || jfAd.Type() != AdapterJellyfin {
		t.Fatalf("NewAdapter jellyfin failed: %v", err)
	}
	fnAd, err := NewAdapter(Config{Adapter: AdapterFnMedia}, nil)
	if err != nil || fnAd.Type() != AdapterFnMedia {
		t.Fatalf("NewAdapter fnmedia failed: %v", err)
	}
}

func TestPhase30_EmbyAlignAndRefreshOffline(t *testing.T) {
	var failPost bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "u-1", "Name": "admin"}})
		case r.Method == http.MethodGet && r.URL.Path == "/Users/u-1/Items":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"Id": "ep-found-1", "SeriesName": "Frieren", "ParentIndexNumber": 1, "IndexNumber": 2},
				},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/Users/u-1/PlayedItems/"):
			if failPost {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/Library/Refresh":
			if failPost {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Unconfigured adapter
	emptyAd := NewEmbyAdapter(Config{Adapter: AdapterEmby}, srv.Client())
	if ar, err := emptyAd.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "Frieren", Episode: 1}}); err != nil || ar.Supported || ar.Skipped != 1 {
		t.Fatalf("unconfigured align unexpected: %+v %v", ar, err)
	}
	if err := emptyAd.(*embyLikeAdapter).RefreshLibrary(context.Background()); err == nil {
		t.Fatalf("unconfigured RefreshLibrary should fail")
	}

	cfg := Config{Adapter: AdapterEmby, URL: srv.URL, Token: "emby-tok"}
	ad := NewEmbyAdapter(cfg, srv.Client())

	// Empty items
	if ar, err := ad.AlignWatchedState(context.Background(), nil); err != nil || !ar.Supported || ar.Applied != 0 {
		t.Fatalf("empty items align unexpected: %+v %v", ar, err)
	}

	// Direct ExternalID + search lookup + missing item
	items := []StateAlignItem{
		{SeriesTitle: "Frieren", Season: 1, Episode: 1, ExternalID: "direct-id-1", Watched: true},
		{SeriesTitle: "Frieren", Season: 1, Episode: 2, Watched: true},
		{SeriesTitle: "Frieren", Season: 1, Episode: 99, Watched: true}, // not found -> skipped
	}
	ar, err := ad.AlignWatchedState(context.Background(), items)
	if err != nil || ar.Applied != 2 || ar.Skipped != 1 {
		t.Fatalf("AlignWatchedState expected applied=2 skipped=1, got %+v err=%v", ar, err)
	}

	// Non-2xx on POST PlayedItems
	failPost = true
	arFail, err := ad.AlignWatchedState(context.Background(), items[:1])
	if err != nil || arFail.Applied != 0 || arFail.Skipped != 1 || len(arFail.Warnings) == 0 {
		t.Fatalf("AlignWatchedState 500 expected warning, got %+v err=%v", arFail, err)
	}

	// RefreshLibrary & TriggerLibraryRefresh
	if ok, err := TriggerLibraryRefresh(context.Background(), Config{Adapter: AdapterFnMedia, URL: srv.URL, Token: "t"}, srv.Client()); ok || err != nil {
		t.Fatalf("TriggerLibraryRefresh non-emby should be (false, nil), got (%v, %v)", ok, err)
	}
	if ok, err := TriggerLibraryRefresh(context.Background(), cfg, srv.Client()); ok || err == nil {
		t.Fatalf("TriggerLibraryRefresh 502 should fail, got (%v, %v)", ok, err)
	}
	failPost = false
	if ok, err := TriggerLibraryRefresh(context.Background(), cfg, srv.Client()); !ok || err != nil {
		t.Fatalf("TriggerLibraryRefresh 204 should succeed, got (%v, %v)", ok, err)
	}
}

func TestPhase30_FnMediaAPIAndSQLiteOffline(t *testing.T) {
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v/api/v1/play/record":
			switch mode {
			case "ok":
				w.WriteHeader(http.StatusOK)
			case "404":
				w.WriteHeader(http.StatusNotFound)
			case "500":
				w.WriteHeader(http.StatusInternalServerError)
			}
		case "/v/api/v1/play/list":
			switch mode {
			case "401":
				w.WriteHeader(http.StatusUnauthorized)
			case "badjson":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("{not-json"))
			case "bizerr":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"code":500,"msg":"internal"}`))
			case "500":
				w.WriteHeader(http.StatusInternalServerError)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case "/v/api/v1/user/played":
			if mode == "array" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[{"series_title":"Frieren","season":1,"episode":3,"watched":true}]`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// AlignWatchedState without URL -> SQLite fallback warning
	noURL := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia}, srv.Client())
	if ar, err := noURL.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "A", Episode: 1}}); err != nil || ar.Supported || len(ar.Warnings) == 0 {
		t.Fatalf("FnMedia noURL align unexpected: %+v %v", ar, err)
	}
	if res := noURL.TestConnection(context.Background()); res.OK {
		t.Fatalf("FnMedia noURL/noSQLite TestConnection should fail")
	}

	ad := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: srv.URL, Token: "fn-tok"}, srv.Client())
	items := []StateAlignItem{{SeriesTitle: "Frieren", Season: 1, Episode: 1, Watched: true}}

	// Align ok / 404 / 500
	if ar, err := ad.AlignWatchedState(context.Background(), nil); err != nil || !ar.Supported {
		t.Fatalf("FnMedia empty items unexpected: %+v %v", ar, err)
	}
	if ar, err := ad.AlignWatchedState(context.Background(), items); err != nil || ar.Applied != 1 {
		t.Fatalf("FnMedia align ok unexpected: %+v %v", ar, err)
	}
	mode = "404"
	if ar, err := ad.AlignWatchedState(context.Background(), items); err != nil || ar.Supported || ar.Skipped != 1 {
		t.Fatalf("FnMedia align 404 unexpected: %+v %v", ar, err)
	}
	mode = "500"
	if ar, err := ad.AlignWatchedState(context.Background(), items); err != nil || ar.Skipped != 1 || len(ar.Warnings) == 0 {
		t.Fatalf("FnMedia align 500 unexpected: %+v %v", ar, err)
	}

	// fetchWatchedViaAPI error branches & array fallback
	for _, m := range []string{"401", "badjson", "bizerr", "500"} {
		mode = m
		if _, err := ad.fetchWatchedViaAPI(context.Background(), srv.URL); err == nil {
			t.Errorf("fetchWatchedViaAPI mode=%s expected error", m)
		}
	}
	mode = "array"
	eps, err := ad.fetchWatchedViaAPI(context.Background(), srv.URL)
	if err != nil || len(eps) != 1 || eps[0].Episode != 3 {
		t.Fatalf("fetchWatchedViaAPI array fallback unexpected: %+v err=%v", eps, err)
	}

	// openReadOnlySQLite error branches & valid SQLite
	if _, err := openReadOnlySQLite(""); err == nil {
		t.Fatalf("openReadOnlySQLite empty should fail")
	}
	if _, err := openReadOnlySQLite(filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatalf("openReadOnlySQLite missing should fail")
	}
	if _, err := openReadOnlySQLite(t.TempDir()); err == nil {
		t.Fatalf("openReadOnlySQLite dir should fail")
	}

	// Bad JSON tolerance in LoadLastSyncReport & LoadBGMTokenStatus
	db := openTestSettingsDB(t)
	_ = db.Save(&database.Setting{Key: SettingSyncLastReport, Value: "{corrupt-json"}).Error
	if rep := LoadLastSyncReport(db); rep != nil {
		t.Fatalf("corrupt last sync report should return nil, got %+v", rep)
	}
	_ = db.Save(&database.Setting{Key: SettingBGMGuardState, Value: "{corrupt-json"}).Error
	stNoTok := LoadBGMTokenStatus(db, false)
	if stNoTok.Status != BGMTokenStatusUnconfigured || stNoTok.Configured {
		t.Fatalf("unexpected BGMTokenStatus(false): %+v", stNoTok)
	}
	stWithTok := LoadBGMTokenStatus(db, true)
	if stWithTok.Status != BGMTokenStatusUnconfigured || !stWithTok.Configured {
		t.Fatalf("unexpected BGMTokenStatus(true) on corrupt json: %+v", stWithTok)
	}
	if err := SaveBGMTokenStatus(nil, stWithTok); err != nil {
		t.Fatalf("SaveBGMTokenStatus(nil) should return nil")
	}
	saveLastSyncReport(nil, SyncReport{})
}

func TestPhase30_FnMediaSQLiteAndEmbyErrorPaths(t *testing.T) {
	// 1. Empty SQLite DB -> fetchWatchedViaSQLite & TestConnection error
	emptyDBPath := filepath.Join(t.TempDir(), "empty.db")
	emptyGDB, err := gorm.Open(sqlite.Open(emptyDBPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open empty sqlite: %v", err)
	}
	sqlDB, _ := emptyGDB.DB()
	_ = sqlDB.Close()

	fnEmpty := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, SQLitePath: emptyDBPath}, nil)
	if res := fnEmpty.TestConnection(context.Background()); res.OK {
		t.Fatalf("empty sqlite TestConnection should fail")
	}

	// 2. Flat table SQLite DB -> TestConnection + FetchWatchedEpisodes via SQLite fallback
	flatDBPath := filepath.Join(t.TempDir(), "flat.db")
	flatGDB, err := gorm.Open(sqlite.Open(flatDBPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open flat sqlite: %v", err)
	}
	if err := flatGDB.Exec(`CREATE TABLE watch_history (
		series_title TEXT, season INTEGER, episode INTEGER,
		position REAL, duration REAL, watched INTEGER, updated_at TEXT
	)`).Error; err != nil {
		t.Fatalf("create watch_history: %v", err)
	}
	if err := flatGDB.Exec(`INSERT INTO watch_history VALUES ('Frieren', 1, 5, 1300, 1400, 1, '2026-01-01T12:00:00Z')`).Error; err != nil {
		t.Fatalf("insert watch_history: %v", err)
	}
	flatSQL, _ := flatGDB.DB()
	_ = flatSQL.Close()

	// Unreachable API + valid SQLite fallback
	deadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer deadSrv.Close()

	fnFallback := NewFnMediaAdapter(Config{
		Adapter:          AdapterFnMedia,
		URL:              deadSrv.URL,
		Token:            "tok",
		SQLitePath:       flatDBPath,
		WatchedThreshold: 80,
	}, deadSrv.Client())
	if res := fnFallback.TestConnection(context.Background()); !res.OK || res.Mode != "sqlite" {
		t.Fatalf("FnMedia SQLite fallback TestConnection unexpected: %+v", res)
	}
	eps, err := fnFallback.FetchWatchedEpisodes(context.Background())
	if err != nil || len(eps) != 1 || eps[0].Episode != 5 {
		t.Fatalf("FnMedia SQLite fallback FetchWatchedEpisodes unexpected: %+v err=%v", eps, err)
	}

	// 3. Emby TestConnection / FetchWatchedEpisodes error paths
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer errSrv.Close()
	embyErr := NewEmbyAdapter(Config{Adapter: AdapterEmby, URL: errSrv.URL, Token: "bad"}, errSrv.Client())
	if res := embyErr.TestConnection(context.Background()); res.OK {
		t.Fatalf("Emby 401 TestConnection should fail")
	}
	if _, err := embyErr.FetchWatchedEpisodes(context.Background()); err == nil {
		t.Fatalf("Emby 401 FetchWatchedEpisodes should fail")
	}
	embyEmpty := NewEmbyAdapter(Config{Adapter: AdapterEmby}, errSrv.Client())
	if res := embyEmpty.TestConnection(context.Background()); res.OK {
		t.Fatalf("Emby unconfigured TestConnection should fail")
	}
	if _, err := embyEmpty.FetchWatchedEpisodes(context.Background()); err == nil {
		t.Fatalf("Emby unconfigured FetchWatchedEpisodes should fail")
	}

	// 4. SaveConfig & ToView + saveLastSyncReport truncation (>50 details)
	db := openTestSettingsDB(t)
	saved, _, err := SaveConfig(db, ConfigUpdate{
		Adapter:  strPtr("emby"),
		URL:      strPtr("http://emby.example:8096"),
		Token:    strPtr("t1"),
		Username: strPtr("u1"),
		Password: strPtr("p1"),
	})
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	details := make([]SyncActionItem, 55)
	saveLastSyncReport(db, SyncReport{Adapter: AdapterEmby, Direction: DirectionPush, Details: details})
	view := saved.ToView(db)
	if !view.TokenConfigured || !view.PasswordConfigured || view.LastReport == nil || len(view.LastReport.Details) != 50 {
		t.Fatalf("ToView / saveLastSyncReport truncation unexpected: %+v", view)
	}
}

func TestPhase30_FnMediaTestAPIConnectionAndTokenGuard(t *testing.T) {
	status := http.StatusOK
	body := `{"code":0,"data":{"server_name":"FnOS-TV","version":"1.2.3"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	ad := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: srv.URL, Token: "fn-tok"}, srv.Client())
	if res := ad.TestConnection(context.Background()); !res.OK || res.ServerName != "FnOS-TV" {
		t.Fatalf("FnMedia API TestConnection 200 unexpected: %+v", res)
	}
	status = http.StatusUnauthorized
	if res := ad.TestConnection(context.Background()); res.OK {
		t.Fatalf("FnMedia API TestConnection 401 should fail")
	}

	// Token guard + SyncService.ListHistory
	db := openTestSettingsDB(t)
	_ = RecordOAuthValidStatus(db, "alice", 1001)
	st := MarkBGMTokenExpired(db, 0, errors.New("token expired"), "sync")
	if st.Status != BGMTokenStatusExpired || st.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("MarkBGMTokenExpired unexpected: %+v", st)
	}
	loaded := LoadBGMTokenStatus(db, true)
	if loaded.Status != BGMTokenStatusExpired {
		t.Fatalf("LoadBGMTokenStatus expected expired, got %+v", loaded)
	}
	recordSyncHistory(nil, database.MediaSyncHistory{})
	recordSyncHistory(db, database.MediaSyncHistory{SyncKey: "k1", Status: "synced", Direction: DirectionPush})
	if !hasSyncedHistory(db, "k1") {
		t.Fatalf("expected hasSyncedHistory(k1) == true")
	}
	if rows, err := ListHistory(db, 10); err != nil || len(rows) != 1 {
		t.Fatalf("ListHistory unexpected: len=%d err=%v", len(rows), err)
	}
	if rows, err := ListHistory(nil, 10); err != nil || len(rows) != 0 {
		t.Fatalf("ListHistory(nil db) unexpected: len=%d err=%v", len(rows), err)
	}
}

func TestPhase30_AdapterAliasesAndExtractInfo(t *testing.T) {
	for _, raw := range []string{"", "disabled", "none", "off", "fnmedia", "fnos", "fntv", "emby", "jellyfin"} {
		if _, ok := ParseAdapterType(raw); !ok {
			t.Errorf("ParseAdapterType(%q) expected ok", raw)
		}
	}
	if _, ok := ParseAdapterType("plex"); ok {
		t.Errorf("ParseAdapterType(plex) expected false")
	}
	name, ver := extractFnServerInfo([]byte(`{"data":{"name":"FnBox","app_version":"2.0"}}`))
	if name != "FnBox" || ver != "2.0" {
		t.Fatalf("extractFnServerInfo unexpected: %q %q", name, ver)
	}
	name2, ver2 := extractFnServerInfo([]byte(`not-json`))
	if name2 != "" || ver2 != "" {
		t.Fatalf("extractFnServerInfo bad json unexpected: %q %q", name2, ver2)
	}
	if got := (&FnMediaAdapter{cfg: Config{WatchedThreshold: 0}}).threshold(); got != DefaultWatchedThreshold {
		t.Fatalf("threshold(0) = %v, want default", got)
	}
	if got := (&FnMediaAdapter{cfg: Config{WatchedThreshold: 120}}).threshold(); got != DefaultWatchedThreshold {
		t.Fatalf("threshold(120) = %v, want default", got)
	}
}
