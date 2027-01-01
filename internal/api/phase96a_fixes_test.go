package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

func TestPhase96A_ResolveTMDBProviderFallback(t *testing.T) {
	setupPhase2TestDB(t)
	s := &Server{md: metadata.NewBGMTVProvider("", nil)}
	t.Setenv("TMDB_API_KEY", "")

	if got := s.resolveTMDBProvider(); got != nil {
		t.Fatalf("expected nil TMDBProvider when unconfigured, got %v", got)
	}

	t.Setenv("TMDB_API_KEY", "env-tmdb-key-123")
	if got := s.resolveTMDBProvider(); got == nil {
		t.Fatal("expected TMDBProvider built from TMDB_API_KEY env fallback")
	}

	t.Setenv("TMDB_API_KEY", "")
	for _, kv := range []database.Setting{
		{Key: "TMDB_API_KEY", Value: "db-tmdb-key-456"},
		{Key: "TMDB_LANGUAGE", Value: "ja-JP"},
		{Key: "TMDB_MIRROR_DOMAINS", Value: "tmdb-mirror.example.test"},
	} {
		if err := database.DB.Save(&kv).Error; err != nil {
			t.Fatalf("save setting %s: %v", kv.Key, err)
		}
	}
	if got := s.resolveTMDBProvider(); got == nil {
		t.Fatal("expected TMDBProvider built from DB fallback")
	}
}

func TestPhase96A_MarkFailedExcludesStalledPredicates(t *testing.T) {
	setupPhase2TestDB(t)
	sub := database.Subscription{TitleCN: "Manual Terminal Test", Season: 1, StallTimeoutHours: 1}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatalf("create sub: %v", err)
	}
	oldTime := time.Now().Add(-48 * time.Hour)
	eps := []database.Episode{
		{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "pending", ManualStatus: "failed"},
		{SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "downloading", DownloadStartedAt: &oldTime, ManualStatus: "completed"},
		{SubscriptionID: sub.ID, Season: 1, Number: 3, Status: "pending", ManualStatus: "skipped"},
		{SubscriptionID: sub.ID, Season: 1, Number: 4, Status: "pending"},
	}
	for i := range eps {
		eps[i].CreatedAt = oldTime
		if err := database.DB.Create(&eps[i]).Error; err != nil {
			t.Fatalf("create ep %d: %v", i, err)
		}
	}
	timeout := time.Hour
	for i, ep := range eps {
		want := i == 3
		if got := isEpisodeStalled(ep, timeout); got != want {
			t.Fatalf("ep %v manual_status=%q isEpisodeStalled=%v, want %v", ep.Number, ep.ManualStatus, got, want)
		}
	}
	if got := countStalledEpisodes(sub.ID, timeout); got != 1 {
		t.Fatalf("countStalledEpisodes=%d, want 1", got)
	}
	if got := batchStalledCounts([]uint{sub.ID}, timeout)[sub.ID]; got != 1 {
		t.Fatalf("batchStalledCounts=%d, want 1", got)
	}
}

func TestPhase96A_OAuthCallbackUsesMirrorConfig(t *testing.T) {
	setupPhase2TestDB(t)
	if err := database.DB.Create(&database.User{Username: "admin", PasswordHash: "x", TokenVersion: 1}).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	t.Setenv("BANGUMI_CLIENT_ID", "cid")
	t.Setenv("BANGUMI_CLIENT_SECRET", "csec")
	mirrorHost := "mirror.bgm.example.test"
	if err := database.DB.Save(&database.Setting{Key: "BGMTV_DOMAIN", Value: "https://" + mirrorHost}).Error; err != nil {
		t.Fatalf("save BGMTV_DOMAIN: %v", err)
	}
	var seenMeHost string
	origClient := bangumiOAuthHTTPClient
	t.Cleanup(func() { bangumiOAuthHTTPClient = origClient })
	bangumiOAuthHTTPClient = func() *http.Client {
		return &http.Client{Transport: apiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.Path, "access_token") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"tok_mirror_96a"}`)),
					Header:     make(http.Header),
				}, nil
			}
			if req.URL.Path == "/v0/me" {
				seenMeHost = req.URL.Host
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"username":"mirror_user","id":96}`)),
					Header:     make(http.Header),
				}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		})}
	}
	s := newTestServer()
	rec := httptest.NewRecorder()
	state, err := s.bgmFlows.start(rec, &auth.Claims{Username: "admin", TokenVersion: 1}, "http://example.test"+bangumiCallbackPath)
	if err != nil {
		t.Fatal(err)
	}
	ck := rec.Result().Cookies()[0]
	req := httptest.NewRequest(http.MethodGet, "http://example.test"+bangumiCallbackPath+"?code=abc&state="+state, nil)
	req.AddCookie(ck)
	w := httptest.NewRecorder()
	s.handleBangumiAuthCallback(w, req)
	if w.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d (body=%s)", w.Code, w.Body.String())
	}
	if seenMeHost != mirrorHost {
		t.Fatalf("expected /v0/me to use configured mirror host %q, got %q", mirrorHost, seenMeHost)
	}
}
