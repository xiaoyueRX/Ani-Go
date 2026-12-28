package mediasync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPhase48_FnMediaAdapterErrorAndBoundaryBranches(t *testing.T) {
	// 1. Neither URL nor SQLitePath configured
	emptyAdapter := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia}, http.DefaultClient)
	if _, err := emptyAdapter.FetchWatchedEpisodes(context.TODO()); err == nil {
		t.Fatal("expected error when both URL and SQLitePath are empty")
	}

	// 2. HTTP 401 on testAPIConnection
	unauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer unauthSrv.Close()

	unauthAdapter := NewFnMediaAdapter(Config{
		Adapter: AdapterFnMedia,
		URL:     unauthSrv.URL,
		Token:   "bad-tok",
	}, http.DefaultClient)
	if res, err := unauthAdapter.testAPIConnection(context.Background(), unauthSrv.URL); err == nil || res.OK {
		t.Fatalf("expected 401 testAPIConnection error, got res=%+v err=%v", res, err)
	}
	if _, err := unauthAdapter.fetchWatchedViaAPI(context.Background(), unauthSrv.URL); err == nil {
		t.Fatal("expected 401 fetchWatchedViaAPI error")
	}

	// 3. HTTP 404 across all probePaths / endpoints & malformed JSON
	notFoundSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer notFoundSrv.Close()

	nfAdapter := NewFnMediaAdapter(Config{
		Adapter: AdapterFnMedia,
		URL:     notFoundSrv.URL,
		Token:   "tok",
	}, http.DefaultClient)
	if res, err := nfAdapter.testAPIConnection(context.Background(), notFoundSrv.URL); err == nil || res.OK {
		t.Fatalf("expected 404 testAPIConnection error, got res=%+v err=%v", res, err)
	}
	if _, err := nfAdapter.fetchWatchedViaAPI(context.Background(), notFoundSrv.URL); err == nil {
		t.Fatal("expected 404 fetchWatchedViaAPI error")
	}
	// FetchWatchedEpisodes with API error and no SQLite fallback
	if _, err := nfAdapter.FetchWatchedEpisodes(context.Background()); err == nil {
		t.Fatal("expected FetchWatchedEpisodes error when API fails without SQLite")
	}
	// FetchWatchedEpisodes with API error and nonexistent SQLite fallback
	bothFailAdapter := NewFnMediaAdapter(Config{
		Adapter:    AdapterFnMedia,
		URL:        notFoundSrv.URL,
		Token:      "tok",
		SQLitePath: "/nonexistent/phase48_missing.db",
	}, http.DefaultClient)
	if _, err := bothFailAdapter.FetchWatchedEpisodes(context.Background()); err == nil {
		t.Fatal("expected combined API+SQLite failure error")
	}

	// 4. HTTP 200 with invalid JSON on fetchWatchedViaAPI
	badJSONSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{not-json"))
	}))
	defer badJSONSrv.Close()
	badJSONAdapter := NewFnMediaAdapter(Config{
		Adapter: AdapterFnMedia,
		URL:     badJSONSrv.URL,
		Token:   "tok",
	}, http.DefaultClient)
	if _, err := badJSONAdapter.fetchWatchedViaAPI(context.Background(), badJSONSrv.URL); err == nil {
		t.Fatal("expected invalid JSON error from fetchWatchedViaAPI")
	}

	// 5. AlignWatchedState: empty items, readonly SQLite mode, 405 unsupported, 500 error
	if res, err := emptyAdapter.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "S1", Season: 1, Episode: 1}}); err != nil || res.Supported || res.Skipped != 1 {
		t.Fatalf("expected skipped unsupported in sqlite-only mode, got res=%+v err=%v", res, err)
	}
	if res, err := nfAdapter.AlignWatchedState(context.Background(), nil); err != nil || !res.Supported {
		t.Fatalf("expected supported no-op for empty items, got res=%+v err=%v", res, err)
	}
	// Canceled context
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := nfAdapter.AlignWatchedState(cctx, []StateAlignItem{{SeriesTitle: "S1", Season: 1, Episode: 1}}); err == nil {
		t.Fatal("expected context canceled error in AlignWatchedState")
	}
	// 405 Method Not Allowed marks Supported=false
	mnaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer mnaSrv.Close()
	mnaAdapter := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: mnaSrv.URL, Token: "tok"}, http.DefaultClient)
	resMNA, err := mnaAdapter.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "A"}, {SeriesTitle: "B"}})
	if err != nil || resMNA.Supported || resMNA.Skipped != 2 {
		t.Fatalf("expected Supported=false Skipped=2 for 405, got res=%+v err=%v", resMNA, err)
	}
	// 500 Internal Server Error skips item with warning
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()
	errAdapter := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: errSrv.URL, Token: "tok"}, http.DefaultClient)
	resErr, err := errAdapter.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "A", Season: 1, Episode: 2}})
	if err != nil || resErr.Skipped != 1 || len(resErr.Warnings) == 0 {
		t.Fatalf("expected Skipped=1 with warning for 500, got res=%+v err=%v", resErr, err)
	}
	// Unreachable URL error path in AlignWatchedState
	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	downURL := downSrv.URL
	downSrv.Close()
	downAdapter := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: downURL, Token: "tok"}, http.DefaultClient)
	resDown, err := downAdapter.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "A"}})
	if err != nil || resDown.Skipped != 1 || len(resDown.Warnings) == 0 {
		t.Fatalf("expected Skipped=1 with warning for network err, got res=%+v err=%v", resDown, err)
	}

	// 6. Auth failure inside AlignWatchedState (no token, no credentials)
	noCredAdapter := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: notFoundSrv.URL}, http.DefaultClient)
	resNoCred, err := noCredAdapter.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "A"}})
	if err != nil || resNoCred.Supported || resNoCred.Skipped != 1 {
		t.Fatalf("expected Supported=false Skipped=1 when ensureToken fails, got res=%+v err=%v", resNoCred, err)
	}

	// 7. TestConnection with no URL and nonexistent SQLitePath
	noBothRes := emptyAdapter.TestConnection(context.Background())
	if noBothRes.OK {
		t.Fatalf("expected TestConnection failure with empty config, got res=%+v", noBothRes)
	}
	badSQLiteAdapter := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, SQLitePath: "/nonexistent/phase48.db"}, http.DefaultClient)
	if res := badSQLiteAdapter.TestConnection(context.Background()); res.OK {
		t.Fatalf("expected TestConnection failure with missing sqlite, got res=%+v", res)
	}
}

func TestPhase48_EnsureTokenAndEmbyRefreshEdges(t *testing.T) {
	// FnMedia ensureToken branches: 401, 500, bad JSON, missing token, valid token
	cases := []struct {
		name   string
		status int
		body   string
		wantOK bool
	}{
		{"401", http.StatusUnauthorized, "", false},
		{"500", http.StatusInternalServerError, "", false},
		{"bad_json", http.StatusOK, "{broken", false},
		{"empty_token", http.StatusOK, `{"code":0,"data":{}}`, false},
		{"valid_token", http.StatusOK, `{"data":{"access_token":"tok-p48"}}`, true},
	}
	for _, tc := range cases {
		t.Run("login_"+tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			a := NewFnMediaAdapter(Config{
				Adapter:  AdapterFnMedia,
				URL:      srv.URL,
				Username: "alice",
				Password: "secret",
			}, srv.Client())
			tok, err := a.ensureToken(context.Background(), srv.URL)
			if tc.wantOK && (err != nil || tok != "tok-p48") {
				t.Fatalf("expected tok-p48, got tok=%q err=%v", tok, err)
			}
			if !tc.wantOK && err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	// Emby/Jellyfin RefreshLibrary & TriggerLibraryRefresh edge cases
	if triggered, err := TriggerLibraryRefresh(context.Background(), Config{Adapter: AdapterDisabled}, nil); triggered || err != nil {
		t.Fatalf("expected (false, nil) for disabled adapter, got (%v, %v)", triggered, err)
	}
	if triggered, err := TriggerLibraryRefresh(context.Background(), Config{Adapter: AdapterEmby}, nil); triggered || err != nil {
		t.Fatalf("expected (false, nil) for incomplete emby config, got (%v, %v)", triggered, err)
	}
	embyErrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer embyErrSrv.Close()
	if triggered, err := TriggerLibraryRefresh(context.Background(), Config{
		Adapter: AdapterJellyfin, URL: embyErrSrv.URL, Token: "tok",
	}, nil); triggered || err == nil {
		t.Fatalf("expected error for 500 refresh, got (%v, %v)", triggered, err)
	}
	emptyEmby := &embyLikeAdapter{kind: AdapterEmby, cfg: Config{Adapter: AdapterEmby}}
	if err := emptyEmby.RefreshLibrary(context.TODO()); err == nil {
		t.Fatal("expected error for incomplete emby RefreshLibrary")
	}
	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	downURL := downSrv.URL
	downSrv.Close()
	downEmby := &embyLikeAdapter{kind: AdapterEmby, cfg: Config{Adapter: AdapterEmby, URL: downURL, Token: "tok"}}
	if err := downEmby.RefreshLibrary(context.Background()); err == nil {
		t.Fatal("expected network error for unreachable emby RefreshLibrary")
	}
}

func TestPhase48_DisabledAdapterAndMoreEdges(t *testing.T) {
	// disabledAdapter coverage
	var d disabledAdapter
	if d.Type() != AdapterDisabled || d.Name() != "Disabled" {
		t.Fatalf("unexpected disabledAdapter meta: %s/%s", d.Type(), d.Name())
	}
	if res := d.TestConnection(context.Background()); !res.OK || res.Mode != "disabled" {
		t.Fatalf("unexpected disabled TestConnection: %+v", res)
	}
	if eps, err := d.FetchWatchedEpisodes(context.Background()); err != nil || len(eps) != 0 {
		t.Fatalf("unexpected disabled FetchWatchedEpisodes: %v %v", eps, err)
	}
	if res, err := d.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "A"}}); err != nil || res.Skipped != 1 || res.Supported {
		t.Fatalf("unexpected disabled AlignWatchedState: %+v %v", res, err)
	}

	// testAPIConnection auth failure & network failure
	noAuthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer noAuthSrv.Close()
	a := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: noAuthSrv.URL, Username: "u", Password: "p"}, noAuthSrv.Client())
	if res, err := a.testAPIConnection(context.Background(), noAuthSrv.URL); err == nil || res.OK {
		t.Fatalf("expected ensureToken 401 failure in testAPIConnection, got %+v %v", res, err)
	}
	if _, err := a.fetchWatchedViaAPI(context.Background(), noAuthSrv.URL); err == nil {
		t.Fatal("expected ensureToken 401 failure in fetchWatchedViaAPI")
	}

	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	downURL := downSrv.URL
	downSrv.Close()
	aDown := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, URL: downURL, Token: "tok"}, http.DefaultClient)
	if res, err := aDown.testAPIConnection(context.Background(), downURL); err == nil || res.OK {
		t.Fatalf("expected network err in testAPIConnection, got %+v %v", res, err)
	}
	if _, err := aDown.fetchWatchedViaAPI(context.Background(), downURL); err == nil {
		t.Fatal("expected network err in fetchWatchedViaAPI")
	}

	// SaveBGMTokenStatus nil DB & RecordOAuthValidStatus
	if err := SaveBGMTokenStatus(nil, BGMTokenStatus{}); err != nil {
		t.Fatalf("expected nil err for nil DB SaveBGMTokenStatus, got %v", err)
	}
	if err := RecordOAuthValidStatus(nil, "tester", 123); err != nil {
		t.Fatalf("expected nil err for nil DB RecordOAuthValidStatus, got %v", err)
	}

	// Emby/Jellyfin RefreshLibrary 204 success
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer okSrv.Close()
	if triggered, err := TriggerLibraryRefresh(context.Background(), Config{
		Adapter: AdapterEmby, URL: okSrv.URL, Token: "tok",
	}, okSrv.Client()); !triggered || err != nil {
		t.Fatalf("expected (true, nil) for 204 refresh, got (%v, %v)", triggered, err)
	}

	// ParseAdapterType all aliases
	for _, tc := range []struct {
		raw  string
		want AdapterType
		ok   bool
	}{
		{"", AdapterDisabled, true},
		{"none", AdapterDisabled, true},
		{"fnos", AdapterFnMedia, true},
		{"fntv", AdapterFnMedia, true},
		{"emby", AdapterEmby, true},
		{"jellyfin", AdapterJellyfin, true},
		{"bogus", "", false},
	} {
		got, ok := ParseAdapterType(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("ParseAdapterType(%q) = (%q,%v), want (%q,%v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}
