package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type p41RoundTripFunc func(*http.Request) (*http.Response, error)

func (f p41RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func withP41HTTPClient(t *testing.T, rt http.RoundTripper) {
	t.Helper()
	orig := newAPIHTTPClient
	newAPIHTTPClient = func(timeout time.Duration) *http.Client {
		return &http.Client{Timeout: timeout, Transport: rt}
	}
	t.Cleanup(func() { newAPIHTTPClient = orig })
}

func rewriteToServer(srv *httptest.Server) http.RoundTripper {
	target, _ := url.Parse(srv.URL)
	base := srv.Client().Transport
	return p41RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		clone.Header.Set("X-Orig-Host", req.URL.Host)
		clone.URL.Scheme = target.Scheme
		clone.URL.Host = target.Host
		return base.RoundTrip(clone)
	})
}

type p41StubParser struct {
	res core.ParseResult
	err error
}

func (p *p41StubParser) Parse(context.Context, string) (core.ParseResult, error) {
	if p.err != nil {
		return core.ParseResult{}, p.err
	}
	return p.res, nil
}
func (p *p41StubParser) Name() string { return "p41-stub" }

func TestPhase41_FetchAniListJikanAndGoogleModelsOffline(t *testing.T) {
	// 1. fetchAniListHDCover
	var anilistMode atomic.Int32
	aniSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch anilistMode.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"data":{"Media":{"coverImage":{"extraLarge":"https://s4.anilist.co/xl.jpg","large":"https://s4.anilist.co/l.jpg"}}}}`))
		case 1:
			_, _ = w.Write([]byte(`{"data":{"Media":{"coverImage":{"extraLarge":"","large":"https://s4.anilist.co/l.jpg"}}}}`))
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
		case 3:
			_, _ = w.Write([]byte(`not-json`))
		}
	}))
	defer aniSrv.Close()

	withP41HTTPClient(t, rewriteToServer(aniSrv))
	if got := fetchAniListHDCover(context.Background(), "Frieren"); got != "https://s4.anilist.co/xl.jpg" {
		t.Fatalf("expected extraLarge, got %q", got)
	}
	anilistMode.Store(1)
	if got := fetchAniListHDCover(context.Background(), "Frieren"); got != "https://s4.anilist.co/l.jpg" {
		t.Fatalf("expected large fallback, got %q", got)
	}
	anilistMode.Store(2)
	if got := fetchAniListHDCover(context.Background(), "Frieren"); got != "" {
		t.Fatalf("expected empty on 429, got %q", got)
	}
	anilistMode.Store(3)
	if got := fetchAniListHDCover(context.Background(), "Frieren"); got != "" {
		t.Fatalf("expected empty on invalid json, got %q", got)
	}

	// 2. fetchJikanHDCover
	var jikanMode atomic.Int32
	jikanSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch jikanMode.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"data":[{"images":{"jpg":{"large_image_url":"https://cdn.myanimelist.net/a.jpg"},"webp":{"large_image_url":"https://cdn.myanimelist.net/a.webp"}}}]}`))
		case 1:
			_, _ = w.Write([]byte(`{"data":[{"images":{"jpg":{"large_image_url":""},"webp":{"large_image_url":"https://cdn.myanimelist.net/a.webp"}}}]}`))
		case 2:
			_, _ = w.Write([]byte(`{"data":[]}`))
		case 3:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer jikanSrv.Close()

	withP41HTTPClient(t, rewriteToServer(jikanSrv))
	if got := fetchJikanHDCover(context.Background(), "Frieren"); got != "https://cdn.myanimelist.net/a.jpg" {
		t.Fatalf("expected jpg url, got %q", got)
	}
	jikanMode.Store(1)
	if got := fetchJikanHDCover(context.Background(), "Frieren"); got != "https://cdn.myanimelist.net/a.webp" {
		t.Fatalf("expected webp fallback, got %q", got)
	}
	jikanMode.Store(2)
	if got := fetchJikanHDCover(context.Background(), "Frieren"); got != "" {
		t.Fatalf("expected empty on empty data, got %q", got)
	}
	jikanMode.Store(3)
	if got := fetchJikanHDCover(context.Background(), "Frieren"); got != "" {
		t.Fatalf("expected empty on 500, got %q", got)
	}

	// 3. fetchGoogleModels / fetchOllamaModels / fetchAnthropicModels
	var gMode atomic.Int32
	gSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch gMode.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-pro"},{"name":"gemini-custom"}]}`))
		case 1:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`denied`))
		case 2:
			_, _ = w.Write([]byte(`{bad`))
		case 3:
			_, _ = w.Write([]byte(`{"models":[{"name":"qwen2.5:7b"},{"name":""}]}`))
		}
	}))
	defer gSrv.Close()

	s := &Server{}
	withP41HTTPClient(t, rewriteToServer(gSrv))
	models, err := s.fetchGoogleModels(context.Background(), "https://custom.local", "key123")
	if err != nil || len(models) != 2 || models[0] != "gemini-2.5-pro" || models[1] != "gemini-custom" {
		t.Fatalf("unexpected google models: %+v err=%v", models, err)
	}
	models2, err := s.fetchGoogleModels(context.Background(), "https://generativelanguage.googleapis.com/", "key123")
	if err != nil || len(models2) != 2 {
		t.Fatalf("unexpected google models (official host): %+v err=%v", models2, err)
	}
	gMode.Store(1)
	if _, err := s.fetchGoogleModels(context.Background(), "", "key123"); err == nil {
		t.Fatal("expected error on 403")
	}
	gMode.Store(2)
	if _, err := s.fetchGoogleModels(context.Background(), "", "key123"); err == nil {
		t.Fatal("expected error on invalid json")
	}
	gMode.Store(3)
	oModels, err := s.fetchOllamaModels(context.Background(), gSrv.URL)
	if err != nil || len(oModels) != 1 || oModels[0] != "qwen2.5:7b" {
		t.Fatalf("unexpected ollama models: %+v err=%v", oModels, err)
	}
	if anth, err := s.fetchAnthropicModels(context.Background(), "", ""); err != nil || len(anth) == 0 {
		t.Fatalf("unexpected anthropic models: %+v err=%v", anth, err)
	}

	// Network failure branch for all three
	withP41HTTPClient(t, p41RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	}))
	if got := fetchAniListHDCover(context.Background(), "X"); got != "" {
		t.Fatalf("expected empty on network error, got %q", got)
	}
	if got := fetchJikanHDCover(context.Background(), "X"); got != "" {
		t.Fatalf("expected empty on network error, got %q", got)
	}
	if _, err := s.fetchGoogleModels(context.Background(), "", "k"); err == nil {
		t.Fatal("expected network error")
	}
}

func TestPhase41_SetCachedHDCoverAndScheduleHDCover(t *testing.T) {
	hdCoverCacheMu.Lock()
	origCache := hdCoverCache
	hdCoverCache = make(map[string]hdCoverCacheEntry)
	hdCoverCacheMu.Unlock()
	t.Cleanup(func() {
		hdCoverCacheMu.Lock()
		hdCoverCache = origCache
		hdCoverCacheMu.Unlock()
	})

	// Normal + empty negative cache TTL
	setCachedHDCover("k-ok", "https://s4.anilist.co/ok.jpg", "anilist")
	if ent, ok := getCachedHDCover("k-ok"); !ok || ent.CoverURL != "https://s4.anilist.co/ok.jpg" {
		t.Fatalf("expected hit for k-ok, got %+v ok=%v", ent, ok)
	}
	setCachedHDCover("k-empty", "", "")
	if ent, ok := getCachedHDCover("k-empty"); !ok || ent.CoverURL != "" {
		t.Fatalf("expected hit for negative cache, got %+v ok=%v", ent, ok)
	}

	// >2000 expired eviction branch
	hdCoverCacheMu.Lock()
	past := time.Now().Add(-time.Hour)
	for i := 0; i < 2005; i++ {
		hdCoverCache[fmt.Sprintf("exp-%d", i)] = hdCoverCacheEntry{CoverURL: "u", ExpiresAt: past}
	}
	hdCoverCacheMu.Unlock()
	setCachedHDCover("after-exp", "https://s4.anilist.co/new.jpg", "anilist")
	hdCoverCacheMu.Lock()
	sizeAfterExp := len(hdCoverCache)
	hdCoverCacheMu.Unlock()
	if sizeAfterExp > 10 {
		t.Fatalf("expected expired entries evicted, got len=%d", sizeAfterExp)
	}

	// >2000 live full reset branch
	hdCoverCacheMu.Lock()
	future := time.Now().Add(time.Hour)
	for i := 0; i < 2005; i++ {
		hdCoverCache[fmt.Sprintf("live-%d", i)] = hdCoverCacheEntry{CoverURL: "u", ExpiresAt: future}
	}
	hdCoverCacheMu.Unlock()
	setCachedHDCover("after-reset", "https://s4.anilist.co/reset.jpg", "anilist")
	hdCoverCacheMu.Lock()
	sizeAfterReset := len(hdCoverCache)
	hdCoverCacheMu.Unlock()
	if sizeAfterReset != 1 {
		t.Fatalf("expected full cache reset to 1 entry, got %d", sizeAfterReset)
	}

	// handleScheduleHDCover 400 + HIT + MISS via AniList
	if err := database.Init(filepath.Join(t.TempDir(), "p41_hd.db")); err != nil {
		t.Fatal(err)
	}
	aniSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"Media":{"coverImage":{"extraLarge":"https://s4.anilist.co/hd.jpg"}}}}`))
	}))
	defer aniSrv.Close()
	withP41HTTPClient(t, rewriteToServer(aniSrv))

	s := &Server{}
	w400 := httptest.NewRecorder()
	s.handleScheduleHDCover(w400, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover", nil))
	if w400.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w400.Code)
	}

	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()
	s.md = metadata.NewBGMTVProvider("", []string{closedURL})
	wMiss := httptest.NewRecorder()
	s.handleScheduleHDCover(wMiss, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover?title=Frieren", nil))
	if wMiss.Code != http.StatusOK || !strings.Contains(wMiss.Body.String(), "anilist") {
		t.Fatalf("expected 200 anilist cover, got %d %s", wMiss.Code, wMiss.Body.String())
	}
	wHit := httptest.NewRecorder()
	s.handleScheduleHDCover(wHit, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover?title=Frieren", nil))
	if wHit.Code != http.StatusOK || !strings.Contains(wHit.Body.String(), "s4.anilist.co/hd.jpg") {
		t.Fatalf("expected cached 200 cover, got %d %s", wHit.Code, wHit.Body.String())
	}

	// Cover resolveHDCoverAcrossPlatforms: tmdb provider, bangumi by ID, and Jikan fallback
	sTMDB := &Server{md: &p41StubMeta{searchRes: []core.Anime{{CoverURL: "https://image.tmdb.org/t/p/w500/p.jpg"}}}}
	if u, src := sTMDB.resolveHDCoverAcrossPlatforms(context.Background(), "Frieren", ""); src != "tmdb" || u == "" {
		t.Fatalf("expected tmdb cover, got %q %q", u, src)
	}
	bgmCoverSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":321,"name":"X","name_cn":"X","images":{"large":"https://lain.bgm.tv/pic/cover/m/321.jpg"}}`))
	}))
	defer bgmCoverSrv.Close()
	sBGM := &Server{md: metadata.NewBGMTVProvider("", []string{bgmCoverSrv.URL})}
	if u, src := sBGM.resolveHDCoverAcrossPlatforms(context.Background(), "", "321"); src != "bangumi" || !strings.Contains(u, "/pic/cover/l/") {
		t.Fatalf("expected bangumi cover, got %q %q", u, src)
	}
	malSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Orig-Host") == "graphql.anilist.co" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"images":{"jpg":{"large_image_url":"https://cdn.myanimelist.net/mal.jpg"}}}]}`))
	}))
	defer malSrv.Close()
	withP41HTTPClient(t, rewriteToServer(malSrv))
	if u, src := s.resolveHDCoverAcrossPlatforms(context.Background(), "FallbackMAL", ""); src != "mal" || u == "" {
		t.Fatalf("expected mal cover fallback, got %q %q", u, src)
	}
}

func TestPhase41_BangumiSubjectParseTaskAndMikanGroups(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p41_handlers.db")); err != nil {
		t.Fatal(err)
	}

	// 1. handleGetBangumiSubject: success, episodes failure fallback, subject error 500, DB provider fallback
	var epFail atomic.Bool
	var subjFail atomic.Bool
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v0/subjects/100":
			if subjFail.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`{"id":100,"name":"Test JP","name_cn":"测试番剧","summary":"plot","date":"2026-04-01","eps":12,"images":{"large":"https://lain.bgm.tv/pic/cover/l/100.jpg"}}`))
		case r.URL.Path == "/v0/episodes":
			if epFail.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`{"total":1,"data":[{"id":1,"type":0,"ep":1,"sort":1,"name":"Ep1","name_cn":"第一集"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer bgmSrv.Close()

	s := &Server{md: metadata.NewBGMTVProvider("", []string{bgmSrv.URL})}
	wOK := httptest.NewRecorder()
	s.handleGetBangumiSubject(wOK, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/100", nil))
	if wOK.Code != http.StatusOK || !strings.Contains(wOK.Body.String(), "测试番剧") {
		t.Fatalf("expected 200 subject+episodes, got %d %s", wOK.Code, wOK.Body.String())
	}

	epFail.Store(true)
	wEpFallback := httptest.NewRecorder()
	s.handleGetBangumiSubject(wEpFallback, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/100", nil))
	if wEpFallback.Code != http.StatusOK || !strings.Contains(wEpFallback.Body.String(), `"episodes":[]`) {
		t.Fatalf("expected 200 with empty episodes fallback, got %d %s", wEpFallback.Code, wEpFallback.Body.String())
	}

	subjFail.Store(true)
	w500 := httptest.NewRecorder()
	s.handleGetBangumiSubject(w500, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/100", nil))
	if w500.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on subject fetch failure, got %d", w500.Code)
	}

	// getBGMProvider DB fallback when s.md is nil
	database.DB.Create(&database.Setting{Key: "BGMTV_MIRROR_DOMAINS", Value: bgmSrv.URL})
	sNoMD := &Server{}
	subjFail.Store(false)
	epFail.Store(false)
	wDB := httptest.NewRecorder()
	sNoMD.handleGetBangumiSubject(wDB, httptest.NewRequest(http.MethodGet, "/api/bangumi/subject/100", nil))
	if wDB.Code != http.StatusOK {
		t.Fatalf("expected 200 via DB fallback BGM provider, got %d %s", wDB.Code, wDB.Body.String())
	}

	// 2. handleParseTask: 405, 503, bad json 400, empty input 400, error 500, ok 200
	w405 := httptest.NewRecorder()
	s.handleParseTask(w405, httptest.NewRequest(http.MethodGet, "/api/parse", nil))
	if w405.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", w405.Code)
	}
	w503 := httptest.NewRecorder()
	s.handleParseTask(w503, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{"input":"hi"}`)))
	if w503.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when taskParser nil, got %d", w503.Code)
	}
	s.taskParser = &p41StubParser{res: core.ParseResult{Title: "Frieren", Season: 1}}
	wBadJSON := httptest.NewRecorder()
	s.handleParseTask(wBadJSON, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{bad`)))
	if wBadJSON.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad json, got %d", wBadJSON.Code)
	}
	wEmpty := httptest.NewRecorder()
	s.handleParseTask(wEmpty, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{"input":""}`)))
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 empty input, got %d", wEmpty.Code)
	}
	wParseOK := httptest.NewRecorder()
	s.handleParseTask(wParseOK, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{"input":"追番 葬送的芙莉莲"}`)))
	if wParseOK.Code != http.StatusOK || !strings.Contains(wParseOK.Body.String(), "Frieren") {
		t.Fatalf("expected 200 parse result, got %d %s", wParseOK.Code, wParseOK.Body.String())
	}
	s.taskParser = &p41StubParser{err: errors.New("parse boom")}
	wParseErr := httptest.NewRecorder()
	s.handleParseTask(wParseErr, httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(`{"input":"追番 X"}`)))
	if wParseErr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 parse err, got %d", wParseErr.Code)
	}

	// 3. handleMikanGroups: 400, 503, 200, 500
	wMG400 := httptest.NewRecorder()
	s.handleMikanGroups(wMG400, httptest.NewRequest(http.MethodGet, "/api/mikan/groups", nil))
	if wMG400.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", wMG400.Code)
	}
	wMG503 := httptest.NewRecorder()
	s.handleMikanGroups(wMG503, httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=123", nil))
	if wMG503.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", wMG503.Code)
	}

	closedMikan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	mikanHost := strings.TrimPrefix(closedMikan.URL, "http://")
	closedMikan.Close()
	s.mikanSrc = source.NewMikanSource(mikanHost, "", nil)
	wMGErr := httptest.NewRecorder()
	s.handleMikanGroups(wMGErr, httptest.NewRequest(http.MethodGet, "/api/mikan/groups?bangumi_id=123", nil))
	if wMGErr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 mikan groups error, got %d", wMGErr.Code)
	}
}

func TestPhase41_SaveCachedImageAndHandleProxyImageOffline(t *testing.T) {
	dir := t.TempDir()
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")

	// saveCachedImage guards: empty dir, empty data, oversized data, unwritable dir, valid write + 304 hit
	saveCachedImage("", "https://lain.bgm.tv/x.png", "image/png", pngBytes)
	saveCachedImage(dir, "https://lain.bgm.tv/x.png", "image/png", nil)
	saveCachedImage(dir, "https://lain.bgm.tv/big.png", "image/png", make([]byte, imageDiskCacheMaxFile+1))
	blocker := filepath.Join(dir, "file-blocker")
	_ = os.WriteFile(blocker, []byte("x"), 0600)
	saveCachedImage(blocker, "https://lain.bgm.tv/err.png", "image/png", pngBytes)

	cachedURL := "https://lain.bgm.tv/pic/cover/l/saved.png"
	saveCachedImage(dir, cachedURL, "image/png", pngBytes)
	wHit := httptest.NewRecorder()
	if !serveCachedImage(wHit, httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil), dir, cachedURL) {
		t.Fatal("expected serveCachedImage HIT")
	}
	etag := wHit.Header().Get("ETag")
	req304 := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
	req304.Header.Set("If-None-Match", etag)
	w304 := httptest.NewRecorder()
	if !serveCachedImage(w304, req304, dir, cachedURL) || w304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 NotModified, got %d", w304.Code)
	}

	// checkImageRedirect & validatePublicRSSURL
	uOK, _ := url.Parse("https://lain.bgm.tv/a.png")
	uBad, _ := url.Parse("https://evil.invalid/a.png")
	if err := checkImageRedirect(&http.Request{URL: uOK}, nil); err != nil {
		t.Fatalf("expected valid redirect, got %v", err)
	}
	if err := checkImageRedirect(&http.Request{URL: uBad}, nil); err == nil {
		t.Fatal("expected disallowed redirect error")
	}
	if err := checkImageRedirect(&http.Request{URL: uOK}, make([]*http.Request, 10)); err == nil {
		t.Fatal("expected too many redirects error")
	}

	origLookup := lookupRSSIPs
	t.Cleanup(func() { lookupRSSIPs = origLookup })
	lookupRSSIPs = func(host string) ([]net.IP, error) {
		if host == "pub.example" {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		}
		if host == "priv.example" {
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		}
		return nil, errors.New("nxdomain")
	}
	if err := validatePublicRSSURL("ftp://pub.example/rss"); err == nil {
		t.Fatal("expected ftp scheme rejected")
	}
	if err := validatePublicRSSURL("http://localhost/rss"); err == nil {
		t.Fatal("expected localhost rejected")
	}
	if err := validatePublicRSSURL("http://127.0.0.1/rss"); err == nil {
		t.Fatal("expected loopback IP rejected")
	}
	if err := validatePublicRSSURL("https://priv.example/rss"); err == nil {
		t.Fatal("expected private resolved IP rejected")
	}
	if err := validatePublicRSSURL("https://missing.example/rss"); err == nil {
		t.Fatal("expected dns failure rejected")
	}
	if err := validatePublicRSSURL("https://pub.example/rss"); err != nil {
		t.Fatalf("expected public rss url allowed, got %v", err)
	}

	// handleProxyImage full offline branches (referers, mikan alt-host fallback, 502, 415, cache miss -> hit)
	var seenReferers []string
	var imgMode atomic.Int32
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenReferers = append(seenReferers, r.Header.Get("Referer"))
		origHost := r.Header.Get("X-Orig-Host")
		switch imgMode.Load() {
		case 0:
			// Fail primary mikanani.me so alt-host mikanani.kas.pub succeeds
			if origHost == "mikanani.me" {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(pngBytes)
		case 1:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>not an image</html>"))
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer imgSrv.Close()

	s := &Server{logPath: filepath.Join(dir, "proxy.log")}
	withP41HTTPClient(t, rewriteToServer(imgSrv))

	for _, rawURL := range []string{
		"https://i0.hdslb.com/bfs/bangumi/cover1.png",
		"https://lain.bgm.tv/pic/cover/l/cover2.png",
		"https://mikanani.me/images/Bangumi/cover3.png",
		"https://yuc.wiki/upload/cover4.png",
	} {
		w := httptest.NewRecorder()
		s.handleProxyImage(w, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+url.QueryEscape(rawURL), nil))
		if w.Code != http.StatusOK || w.Header().Get("X-Image-Cache") != "MISS" {
			t.Fatalf("proxy %s expected 200 MISS, got %d cache=%q", rawURL, w.Code, w.Header().Get("X-Image-Cache"))
		}
		// Second request hits disk cache
		w2 := httptest.NewRecorder()
		s.handleProxyImage(w2, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+url.QueryEscape(rawURL), nil))
		if w2.Code != http.StatusOK || w2.Header().Get("X-Image-Cache") != "HIT" {
			t.Fatalf("proxy %s 2nd req expected 200 HIT, got %d cache=%q", rawURL, w2.Code, w2.Header().Get("X-Image-Cache"))
		}
	}
	refJoined := strings.Join(seenReferers, ",")
	for _, want := range []string{"bilibili.com", "bgm.tv", "mikanime.tv", "mikanani.kas.pub", "yuc.wiki"} {
		if !strings.Contains(refJoined, want) {
			t.Fatalf("expected referer %q in %q", want, refJoined)
		}
	}

	// Unsupported media type -> 415
	imgMode.Store(1)
	w415 := httptest.NewRecorder()
	s.handleProxyImage(w415, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+url.QueryEscape("https://lain.bgm.tv/html.png"), nil))
	if w415.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d", w415.Code)
	}

	// Upstream 500 -> 502
	imgMode.Store(2)
	w502 := httptest.NewRecorder()
	s.handleProxyImage(w502, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+url.QueryEscape("https://lain.bgm.tv/err500.png"), nil))
	if w502.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", w502.Code)
	}

	// Transport error -> 502
	withP41HTTPClient(t, p41RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial failed")
	}))
	wNet := httptest.NewRecorder()
	s.handleProxyImage(wNet, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+url.QueryEscape("https://lain.bgm.tv/netfail.png"), nil))
	if wNet.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on network error, got %d", wNet.Code)
	}
	_ = bytes.NewReader
}


type p41StubMeta struct {
	searchRes []core.Anime
}

func (m *p41StubMeta) Name() string { return "TMDB" }
func (m *p41StubMeta) SearchAnime(context.Context, string) ([]core.Anime, error) {
	return m.searchRes, nil
}
func (m *p41StubMeta) GetAnime(context.Context, string) (core.Anime, error) {
	return core.Anime{}, nil
}
func (m *p41StubMeta) GetEpisodes(context.Context, string, int) ([]core.Episode, error) {
	return nil, nil
}
func (m *p41StubMeta) GetCollections(context.Context, string) ([]core.Anime, error) {
	return nil, nil
}

type p41StubDownloader struct {
	core.Downloader
	addErr error
	added  []core.TorrentItem
}

func (d *p41StubDownloader) Add(_ context.Context, item core.TorrentItem, _ string) error {
	if d.addErr != nil {
		return d.addErr
	}
	d.added = append(d.added, item)
	return nil
}

func TestPhase41_CreateDownloadMigrateAndScheduleWarmOffline(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p41_extra.db")); err != nil {
		t.Fatal(err)
	}
	s := &Server{logPath: filepath.Join(t.TempDir(), "api.log")}

	// 1. handleCreateDownload: 503, bad json, missing url/magnet, magnet default title, url default title, add error 500
	w503 := httptest.NewRecorder()
	s.handleCreateDownload(w503, httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{}`)))
	if w503.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w503.Code)
	}

	dl := &p41StubDownloader{}
	s.downloader = dl
	wBad := httptest.NewRecorder()
	s.handleCreateDownload(wBad, httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{bad`)))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad json, got %d", wBad.Code)
	}
	wMissing := httptest.NewRecorder()
	s.handleCreateDownload(wMissing, httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{"title":"x"}`)))
	if wMissing.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 missing link, got %d", wMissing.Code)
	}
	wMag := httptest.NewRecorder()
	s.handleCreateDownload(wMag, httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{"magnet":"magnet:?xt=urn:btih:123456"}`)))
	if wMag.Code != http.StatusOK && wMag.Code != http.StatusCreated {
		t.Fatalf("expected 200/201 for magnet, got %d %s", wMag.Code, wMag.Body.String())
	}
	wURL := httptest.NewRecorder()
	s.handleCreateDownload(wURL, httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{"url":"https://example.invalid/a.torrent"}`)))
	if wURL.Code != http.StatusOK && wURL.Code != http.StatusCreated {
		t.Fatalf("expected 200/201 for url, got %d %s", wURL.Code, wURL.Body.String())
	}
	if len(dl.added) != 2 || dl.added[0].Title != "Magnet Download" || dl.added[1].Title != "Direct Download" {
		t.Fatalf("unexpected default titles: %+v", dl.added)
	}
	dl.addErr = errors.New("qb offline")
	w500 := httptest.NewRecorder()
	s.handleCreateDownload(w500, httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{"url":"https://example.invalid/b.torrent"}`)))
	if w500.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on downloader error, got %d", w500.Code)
	}

	// 2. handleMigrateData offline validation branches
	wMig405 := httptest.NewRecorder()
	s.handleMigrateData(wMig405, httptest.NewRequest(http.MethodGet, "/api/migrate", nil))
	if wMig405.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", wMig405.Code)
	}
	wMigBad := httptest.NewRecorder()
	s.handleMigrateData(wMigBad, httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader(`{bad`)))
	if wMigBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", wMigBad.Code)
	}
	wMigEmpty := httptest.NewRecorder()
	s.handleMigrateData(wMigEmpty, httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader(`{"source_path":""}`)))
	if wMigEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 empty source_path, got %d", wMigEmpty.Code)
	}
	wMigNoFile := httptest.NewRecorder()
	s.handleMigrateData(wMigNoFile, httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader(`{"source_path":"data/nonexistent_p41.db"}`)))
	if wMigNoFile.Code < 400 {
		t.Fatalf("expected 4xx/5xx for nonexistent migrate path, got %d", wMigNoFile.Code)
	}
	reqMP := httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader("--b--\r\n"))
	reqMP.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	wMP := httptest.NewRecorder()
	s.handleMigrateData(wMP, reqMP)
	if wMP.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 missing multipart file, got %d", wMP.Code)
	}
	mpBody := strings.Join([]string{"--b", `Content-Disposition: form-data; name="file"; filename="bad.txt"`, "", "hi", "--b--", ""}, "\r\n")
	reqMPExt := httptest.NewRequest(http.MethodPost, "/api/migrate", strings.NewReader(mpBody))
	reqMPExt.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	wMPExt := httptest.NewRecorder()
	s.handleMigrateData(wMPExt, reqMPExt)
	if wMPExt.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 bad ext, got %d", wMPExt.Code)
	}

	// 3. warmCurrentSeasonSchedules & startScheduleRefresher offline
	bgmCalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"weekday":{"id":1,"cn":"星期一"},"items":[{"id":1,"name":"Test","name_cn":"测试","images":{"large":"https://lain.bgm.tv/pic/cover/l/1.jpg"}}]}]`))
	}))
	defer bgmCalSrv.Close()
	closedMikan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	mHost := strings.TrimPrefix(closedMikan.URL, "http://")
	closedMikan.Close()

	sWarm := &Server{
		logPath:  filepath.Join(t.TempDir(), "warm.log"),
		md:       metadata.NewBGMTVProvider("", []string{bgmCalSrv.URL}),
		mikanSrc: source.NewMikanSource(mHost, "", nil),
	}
	sWarm.warmCurrentSeasonSchedules(context.Background())

	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	sWarm.startScheduleRefresher(cctx, done)
	<-done

	// 4. handleGenerateMCPToken + handleMe + handleGetWashConfig + handleListMediaSyncHistory
	wMCP := httptest.NewRecorder()
	s.handleGenerateMCPToken(wMCP, httptest.NewRequest(http.MethodPost, "/api/system/mcp-token", nil))
	if wMCP.Code != http.StatusOK || !strings.Contains(wMCP.Body.String(), "token") {
		t.Fatalf("expected 200 mcp token, got %d %s", wMCP.Code, wMCP.Body.String())
	}

	wMe := httptest.NewRecorder()
	handleMe(wMe, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	if wMe.Code != http.StatusUnauthorized && wMe.Code != http.StatusOK {
		t.Fatalf("unexpected handleMe status: %d", wMe.Code)
	}

	wWash := httptest.NewRecorder()
	s.handleGetWashConfig(wWash, httptest.NewRequest(http.MethodGet, "/api/wash/config", nil))
	if wWash.Code != http.StatusOK {
		t.Fatalf("expected 200 wash config, got %d", wWash.Code)
	}

	wHist := httptest.NewRecorder()
	s.handleListMediaSyncHistory(wHist, httptest.NewRequest(http.MethodGet, "/api/media-sync/history?limit=10", nil))
	if wHist.Code != http.StatusOK {
		t.Fatalf("expected 200 media sync history, got %d", wHist.Code)
	}
	_ = json.Marshal
}
