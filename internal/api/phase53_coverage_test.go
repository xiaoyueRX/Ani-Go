package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/backup"
	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/organizer"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type phase53RoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase53RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type phase53ErrReader struct{}

func (phase53ErrReader) Read([]byte) (int, error) { return 0, errors.New("read boom") }
func (phase53ErrReader) Close() error             { return nil }

func makePhase53PNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPhase53_ProxyImageCacheAndRedirectBranches(t *testing.T) {
	resetImageCacheStats()
	pngData := makePhase53PNG(t)
	cacheDir := t.TempDir()
	imgURL := "https://lain.bgm.tv/pic/cover/l/test53.png"

	// 1. serveCachedImage empty cacheDir & missing file
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
	if serveCachedImage(rec, req, "", imgURL) {
		t.Fatal("expected false for empty cacheDir")
	}
	if serveCachedImage(rec, req, cacheDir, imgURL) {
		t.Fatal("expected false for cache miss")
	}

	// 2. saveCachedImage guards (empty / >5MB / blocked dir)
	saveCachedImage("", imgURL, "image/png", pngData)
	saveCachedImage(cacheDir, imgURL, "image/png", nil)
	blockedCache := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blockedCache, []byte("file-not-dir"), 0600); err != nil {
		t.Fatal(err)
	}
	saveCachedImage(blockedCache, imgURL, "image/png", pngData)
	if imageCacheErrors.Load() == 0 {
		t.Fatal("expected imageCacheErrors to increment on unwritable cache dir")
	}

	// 3. Corrupted cache: .img exists, missing .mime -> error & false
	imgPath, mimePath := imageCachePaths(cacheDir, imgURL)
	if err := os.MkdirAll(filepath.Dir(imgPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, pngData, 0600); err != nil {
		t.Fatal(err)
	}
	if serveCachedImage(httptest.NewRecorder(), req, cacheDir, imgURL) {
		t.Fatal("expected false when .mime is missing")
	}
	// Empty .mime -> error & false
	if err := os.WriteFile(mimePath, []byte("   "), 0600); err != nil {
		t.Fatal(err)
	}
	if serveCachedImage(httptest.NewRecorder(), req, cacheDir, imgURL) {
		t.Fatal("expected false when .mime is blank")
	}

	// 4. Valid cache HIT & ETag 304
	saveCachedImage(cacheDir, imgURL, "image/png", pngData)
	recHit := httptest.NewRecorder()
	if !serveCachedImage(recHit, req, cacheDir, imgURL) || recHit.Code != http.StatusOK || recHit.Header().Get("X-Image-Cache") != "HIT" {
		t.Fatalf("expected 200 HIT, got %d %q", recHit.Code, recHit.Header().Get("X-Image-Cache"))
	}
	etag := recHit.Header().Get("ETag")
	req304 := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	if !serveCachedImage(rec304, req304, cacheDir, imgURL) || rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 NotModified, got %d", rec304.Code)
	}

	// 5. serveAndCacheRasterImage error branches
	for _, tc := range []struct {
		name   string
		resp   *http.Response
		expect int
	}{
		{"non_200", &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, http.StatusBadGateway},
		{"too_large", &http.Response{StatusCode: http.StatusOK, ContentLength: 25 << 20, Body: io.NopCloser(strings.NewReader(""))}, http.StatusBadGateway},
		{"read_err", &http.Response{StatusCode: http.StatusOK, Body: phase53ErrReader{}}, http.StatusBadGateway},
		{"non_image", &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("<html>not an image</html>"))}, http.StatusUnsupportedMediaType},
	} {
		w := httptest.NewRecorder()
		serveAndCacheRasterImage(w, tc.resp, cacheDir, imgURL)
		if w.Code != tc.expect {
			t.Fatalf("%s: expected %d, got %d", tc.name, tc.expect, w.Code)
		}
	}

	// 6. serveAndCacheRasterImage without cacheDir (direct stream) & with cacheDir (MISS + save)
	wNoCache := httptest.NewRecorder()
	serveAndCacheRasterImage(wNoCache, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(pngData))}, "", imgURL)
	if wNoCache.Code != http.StatusOK || wNoCache.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected 200 image/png without cacheDir, got %d", wNoCache.Code)
	}

	// 7. handleProxyImage end-to-end offline (missing url, forbidden host, redirect blocked, Mikan altHost fallback)
	srv := &Server{logPath: filepath.Join(t.TempDir(), "ani-go.log")}
	wMissing := httptest.NewRecorder()
	srv.handleProxyImage(wMissing, httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil))
	if wMissing.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing url, got %d", wMissing.Code)
	}
	wForbid := httptest.NewRecorder()
	srv.handleProxyImage(wForbid, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url=http://127.0.0.1/a.png", nil))
	if wForbid.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for private host, got %d", wForbid.Code)
	}

	origClient := newAPIHTTPClient
	t.Cleanup(func() { newAPIHTTPClient = origClient })

	// Redirect to disallowed host blocked
	newAPIHTTPClient = func(timeout time.Duration) *http.Client {
		return &http.Client{
			Timeout: timeout,
			Transport: phase53RoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Hostname() == "lain.bgm.tv" {
					h := make(http.Header)
					h.Set("Location", "http://127.0.0.1/evil.png")
					return &http.Response{StatusCode: http.StatusFound, Header: h, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(pngData)), Request: r}, nil
			}),
		}
	}
	wRedir := httptest.NewRecorder()
	srv.handleProxyImage(wRedir, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+url.QueryEscape("https://lain.bgm.tv/pic/cover/l/redir.png"), nil))
	if wRedir.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when redirect target is disallowed, got %d", wRedir.Code)
	}

	// Mikan primary fails -> altHost succeeds
	newAPIHTTPClient = func(timeout time.Duration) *http.Client {
		return &http.Client{
			Timeout: timeout,
			Transport: phase53RoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Hostname() == "mikanani.me" {
					return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(pngData)), Request: r}, nil
			}),
		}
	}
	wMikan := httptest.NewRecorder()
	srv.handleProxyImage(wMikan, httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+url.QueryEscape("https://mikanani.me/images/Bangumi/1.png"), nil))
	if wMikan.Code != http.StatusOK || wMikan.Header().Get("X-Image-Cache") != "MISS" {
		t.Fatalf("expected 200 MISS via mikan altHost, got %d", wMikan.Code)
	}
}

func TestPhase53_RSSPreviewOfflineBranches(t *testing.T) {
	srv := &Server{}

	// 1. Bad JSON / empty URL / private URL
	for _, body := range []string{"{bad", `{"url":""}`, `{"url":"http://127.0.0.1/rss"}`, `{"url":"http://10.0.0.1/rss"}`, `{"url":"http://metadata.google.internal/rss"}`, `{"url":"ftp://example.com/rss"}`} {
		w := httptest.NewRecorder()
		srv.handlePreviewRSS(w, httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("body=%s expected 400, got %d", body, w.Code)
		}
	}

	// Stub DNS lookup so example.com resolves to a public IP offline
	origLookup := lookupRSSIPs
	origRSSClient := rssPreviewClientFactory
	t.Cleanup(func() {
		lookupRSSIPs = origLookup
		rssPreviewClientFactory = origRSSClient
	})
	lookupRSSIPs = func(host string) ([]net.IP, error) {
		if host == "err.example.com" {
			return nil, errors.New("dns fail")
		}
		if host == "priv.example.com" {
			return []net.IP{net.ParseIP("192.168.1.5")}, nil
		}
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	if err := validatePublicRSSURL("https://err.example.com/rss"); err == nil {
		t.Fatal("expected dns error")
	}
	if err := validatePublicRSSURL("https://priv.example.com/rss"); err == nil {
		t.Fatal("expected private IP error")
	}

	// 2. Upstream 500 -> 502
	rssPreviewClientFactory = func() *http.Client {
		return &http.Client{Transport: phase53RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		})}
	}
	w502 := httptest.NewRecorder()
	srv.handlePreviewRSS(w502, httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://mikanani.me/RSS/Bangumi?bangumiId=1"}`)))
	if w502.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream 500, got %d", w502.Code)
	}

	// 3. Empty/malformed XML -> 400
	rssPreviewClientFactory = func() *http.Client {
		return &http.Client{Transport: phase53RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("<rss><broken")), Request: r}, nil
		})}
	}
	wXML := httptest.NewRecorder()
	srv.handlePreviewRSS(wXML, httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://feed.example.com/rss"}`)))
	if wXML.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on malformed XML, got %d", wXML.Code)
	}

	// 4. Valid XML with magnet in torrent, enclosure, and description
	validXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Test Feed</title>
<item><title>[SubA] Show - 01 [1080p]</title><link>https://feed.example.com/1</link><torrent><magnetURI>magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</magnetURI></torrent></item>
<item><title>[SubA] Show - 02 [1080p]</title><enclosure url="magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" length="12345" /></item>
<item><title>[SubA] Show - 03 [1080p]</title><description>link magnet:?xt=urn:btih:cccccccccccccccccccccccccccccccccccccccc end</description></item>
</channel></rss>`
	rssPreviewClientFactory = func() *http.Client {
		return &http.Client{Transport: phase53RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(validXML)), Request: r}, nil
		})}
	}
	wOK := httptest.NewRecorder()
	srv.handlePreviewRSS(wOK, httptest.NewRequest(http.MethodPost, "/api/rss/preview", strings.NewReader(`{"url":"https://feed.example.com/rss"}`)))
	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid RSS, got %d %s", wOK.Code, wOK.Body.String())
	}
	var parsed struct {
		Success bool             `json:"success"`
		Total   int              `json:"total"`
		Items   []rssPreviewItem `json:"items"`
	}
	if err := json.Unmarshal(wOK.Body.Bytes(), &parsed); err != nil || !parsed.Success || parsed.Total != 3 {
		t.Fatalf("unexpected rss preview response: %+v err=%v", parsed, err)
	}
	for i, it := range parsed.Items {
		if !strings.HasPrefix(it.Magnet, "magnet:?xt=") {
			t.Fatalf("item %d missing magnet: %+v", i, it)
		}
	}
}

func TestPhase53_SchedulePosterAndCoverHealOffline(t *testing.T) {
	setupTestDB(t)

	// 1. UpgradePosterURL all platforms
	cases := map[string]string{
		"":                                                         "",
		"//lain.bgm.tv/pic/cover/m/12/34.jpg":                      "https://lain.bgm.tv/pic/cover/l/12/34.jpg",
		"http://mikanani.me/images/Bangumi/1.jpg?width=400":        "https://mikanani.me/images/Bangumi/1.jpg",
		"http://i0.hdslb.com/bfs/bangumi/a.jpg@220w_300h.webp":     "https://i0.hdslb.com/bfs/bangumi/a.jpg",
		"http://image.tmdb.org/t/p/w342/abc.jpg":                   "https://image.tmdb.org/t/p/w780/abc.jpg",
		"http://s4.anilist.co/file/anilistcdn/media/anime/cover/medium/1.jpg": "https://s4.anilist.co/file/anilistcdn/media/anime/cover/large/1.jpg",
		"http://cdn.myanimelist.net/images/anime/1/1t.jpg":         "https://cdn.myanimelist.net/images/anime/1/1l.jpg",
		"http://cdn.myanimelist.net/images/anime/1/1t.webp":        "https://cdn.myanimelist.net/images/anime/1/1l.webp",
		"https://other.example.com/poster.png":                     "https://other.example.com/poster.png",
	}
	for in, want := range cases {
		if got := UpgradePosterURL(in); got != want {
			t.Fatalf("UpgradePosterURL(%q) = %q, want %q", in, got, want)
		}
	}

	// 2. needsCoverHeal
	if !needsCoverHeal("") || !needsCoverHeal("https://mikanime.tv/a.jpg") || !needsCoverHeal("https://mikanani.me/a.jpg") || needsCoverHeal("https://image.tmdb.org/t/p/w780/a.jpg") {
		t.Fatal("needsCoverHeal mismatch")
	}

	// 3. enrichSchedulePosters
	srv := &Server{}
	subs := []database.Subscription{
		{TitleCN: "番剧A", MikanID: "m1", CoverURL: "https://image.tmdb.org/t/p/w342/a.jpg"},
		{TitleEN: "Anime B", BangumiID: "b2", CoverURL: "https://lain.bgm.tv/pic/cover/m/b.jpg"},
		{TitleJP: "アニメC", CoverURL: "https://image.tmdb.org/t/p/w500/c.jpg"},
	}
	sched := []source.WeekDayItem{{
		DayOfWeek: 1,
		Items: []core.TorrentItem{
			{Title: "番剧A", SourceName: "Mikan", BangumiID: "m1", CoverURL: "https://mikanani.me/images/1.jpg"},
			{Title: "Other", BangumiID: "b2", CoverURL: ""},
			{Title: "アニメC", CoverURL: ""},
		},
	}}
	enriched := srv.enrichSchedulePosters(sched, subs)
	if enriched[0].Items[0].CoverURL != "https://image.tmdb.org/t/p/w780/a.jpg" ||
		enriched[0].Items[1].CoverURL != "https://lain.bgm.tv/pic/cover/l/b.jpg" ||
		enriched[0].Items[2].CoverURL != "https://image.tmdb.org/t/p/w780/c.jpg" {
		t.Fatalf("unexpected enriched posters: %+v", enriched[0].Items)
	}

	// 4. countSubscriptionCoversNeedingHeal & handleGetHealCoversStatus
	for _, s := range []database.Subscription{
		{TitleCN: "MissingCover", RSSURL: "https://example.com/1", CoverURL: ""},
		{TitleCN: "MikanCover", RSSURL: "https://example.com/2", CoverURL: "https://mikanani.me/images/2.jpg"},
		{TitleCN: "TMDBCover", RSSURL: "https://example.com/3", CoverURL: "https://image.tmdb.org/t/p/w780/3.jpg"},
	} {
		if err := database.DB.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	wStatus := httptest.NewRecorder()
	srv.handleGetHealCoversStatus(wStatus, httptest.NewRequest(http.MethodGet, "/api/subscriptions/heal-covers/status", nil))
	if wStatus.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", wStatus.Code)
	}
	var st coverHealStatusResult
	if err := json.Unmarshal(wStatus.Body.Bytes(), &st); err != nil || st.TotalSubscriptions != 3 || st.MissingCount != 1 || st.MikanCount != 1 || st.TotalNeedsHeal != 2 {
		t.Fatalf("unexpected heal status: %+v err=%v", st, err)
	}

	// 5. handleScheduleHDCover missing params + offline AniList/Jikan fallback
	wBad := httptest.NewRecorder()
	srv.handleScheduleHDCover(wBad, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover", nil))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing params, got %d", wBad.Code)
	}

	origClient := newAPIHTTPClient
	t.Cleanup(func() { newAPIHTTPClient = origClient })
	newAPIHTTPClient = func(timeout time.Duration) *http.Client {
		return &http.Client{Transport: phase53RoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "graphql.anilist.co" {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":{"Media":{"coverImage":{"large":"https://s4.anilist.co/file/anilistcdn/media/anime/cover/medium/99.jpg"}}}}`)), Request: r}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":[{"images":{"webp":{"large_image_url":"https://cdn.myanimelist.net/images/anime/9/9t.webp"}}}]}`)), Request: r}, nil
		})}
	}
	wHD := httptest.NewRecorder()
	srv.handleScheduleHDCover(wHD, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover?title=Phase53UniqueTitle", nil))
	if wHD.Code != http.StatusOK || !strings.Contains(wHD.Body.String(), "large/99.jpg") {
		t.Fatalf("expected upgraded anilist cover, got %d %s", wHD.Code, wHD.Body.String())
	}
	// Second call hits memory cache
	wHDCached := httptest.NewRecorder()
	srv.handleScheduleHDCover(wHDCached, httptest.NewRequest(http.MethodGet, "/api/schedule/hd-cover?title=Phase53UniqueTitle", nil))
	if wHDCached.Code != http.StatusOK || !strings.Contains(wHDCached.Body.String(), "large/99.jpg") {
		t.Fatalf("expected cached cover, got %d %s", wHDCached.Code, wHDCached.Body.String())
	}
	// Jikan webp fallback directly
	if got := fetchJikanHDCover(context.Background(), "Phase53Jikan"); !strings.Contains(got, "9t.webp") {
		t.Fatalf("expected jikan webp fallback, got %q", got)
	}
}

type phase53RestoreMockDL struct {
	task       core.DownloadTask
	statusErr  error
	files      downloader.FileSelection
	filesErr   error
}

func (m *phase53RestoreMockDL) Name() string                                             { return "mock" }
func (m *phase53RestoreMockDL) Add(context.Context, core.TorrentItem, string) error      { return nil }
func (m *phase53RestoreMockDL) List(context.Context) ([]core.DownloadTask, error)        { return nil, nil }
func (m *phase53RestoreMockDL) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return m.task, m.statusErr
}
func (m *phase53RestoreMockDL) Delete(context.Context, string, bool) error { return nil }
func (m *phase53RestoreMockDL) Pause(context.Context, string) error        { return nil }
func (m *phase53RestoreMockDL) Resume(context.Context, string) error       { return nil }
func (m *phase53RestoreMockDL) IsAvailable(context.Context) bool           { return true }
func (m *phase53RestoreMockDL) CompletedFiles(context.Context, core.DownloadTask) (downloader.FileSelection, error) {
	return m.files, m.filesErr
}

func TestPhase53_RestoreFileHandlerAndHelpers(t *testing.T) {
	setupTestDB(t)

	// 1. repairSource error branches
	dlDir := t.TempDir()
	srcFile := filepath.Join(dlDir, "ep01.mkv")
	if err := os.WriteFile(srcFile, []byte("video-data"), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(srcFile)
	if err != nil {
		t.Fatal(err)
	}
	baseEp := database.Episode{
		Status:        "organized",
		FinalPath:     filepath.Join(t.TempDir(), "Show S01E01.mkv"),
		TorrentHash:   "0123456789abcdef0123456789abcdef01234567",
		DownloadRoot:  dlDir,
		SourceFile:    "ep01.mkv",
		SourceModTime: st.ModTime().UnixNano(),
		FileSize:      st.Size(),
	}
	// Invalid status
	badEp := baseEp
	badEp.Status = "downloading"
	if _, err := repairSource(context.Background(), &phase53RestoreMockDL{}, badEp, "tv"); err != errRepairSource {
		t.Fatalf("expected errRepairSource for non-organized, got %v", err)
	}
	// Non-FileLister downloader
	if _, err := repairSource(context.Background(), &phase52MockDownloader{}, baseEp, "tv"); err != errRepairSource {
		t.Fatalf("expected errRepairSource for non-FileLister, got %v", err)
	}
	// CompletedFiles size mismatch
	dl := &phase53RestoreMockDL{
		task: core.DownloadTask{
			Hash:     baseEp.TorrentHash,
			SavePath: dlDir,
			Status:   "completed",
			Progress: 1.0,
		},
		files: downloader.FileSelection{
			Files: []downloader.CompletedFile{{Path: srcFile, Size: st.Size() + 1}},
		},
	}
	if _, err := repairSource(context.Background(), dl, baseEp, "tv"); err != errRepairSource {
		t.Fatalf("expected errRepairSource for size mismatch, got %v", err)
	}
	// Invalid ConfirmedIdentity on movie
	movieEp := baseEp
	movieEp.ConfirmedIdentity = "wrong-identity"
	if _, err := repairSource(context.Background(), dl, movieEp, "movie"); err != errRepairSource {
		t.Fatalf("expected errRepairSource for invalid movie identity, got %v", err)
	}

	// 2. checkRepairOwner: missing parent dir & shared target path
	missingEp := database.Episode{FinalPath: filepath.Join(t.TempDir(), "no-such-dir", "ep01.mkv")}
	missingEp.ID = 1
	if err := checkRepairOwner(database.DB, missingEp); err != errRepairTarget {
		t.Fatalf("expected errRepairTarget for missing parent dir, got %v", err)
	}
	sharedDir := t.TempDir()
	sharedPath := filepath.Join(sharedDir, "Show S01E01.mkv")
	sub := database.Subscription{TitleCN: "RestoreSub", RSSURL: "https://example.com/r"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep1 := database.Episode{SubscriptionID: sub.ID, Number: 1, FinalPath: sharedPath, Status: "organized"}
	ep2 := database.Episode{SubscriptionID: sub.ID, Number: 2, FinalPath: sharedPath, Status: "organized"}
	if err := database.DB.Create(&ep1).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&ep2).Error; err != nil {
		t.Fatal(err)
	}
	if err := checkRepairOwner(database.DB, ep1); err != errRepairShared {
		t.Fatalf("expected errRepairShared for duplicate target path, got %v", err)
	}

	// 3. handleRestoreFile HTTP status mapping
	srv := &Server{}
	subID := strconv.FormatUint(uint64(sub.ID), 10)
	epID := strconv.FormatUint(uint64(ep1.ID), 10)

	// Invalid IDs / bad JSON / unknown field / non-bool confirm
	for _, tc := range []struct {
		sid, eid, body string
	}{
		{"abc", epID, `{}`},
		{subID, "0", `{}`},
		{subID, epID, `{"unknown":1}`},
		{subID, epID, `{}{}`},
		{subID, epID, `{"confirm_unmarked_volume":"yes"}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/"+tc.sid+"/episodes/"+tc.eid+"/restore", strings.NewReader(tc.body))
		req.SetPathValue("id", tc.sid)
		req.SetPathValue("episodeID", tc.eid)
		srv.handleRestoreFile(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("tc=%+v expected 400, got %d", tc, w.Code)
		}
	}

	// 404 missing subscription
	w404 := httptest.NewRecorder()
	req404 := httptest.NewRequest(http.MethodPost, "/api/subscriptions/99999/episodes/1/restore", strings.NewReader(`{}`))
	req404.SetPathValue("id", "99999")
	req404.SetPathValue("episodeID", "1")
	srv.handleRestoreFile(w404, req404)
	if w404.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w404.Code)
	}

	// 503 nil organizer
	w503 := httptest.NewRecorder()
	req503 := httptest.NewRequest(http.MethodPost, "/api/subscriptions/"+subID+"/episodes/"+epID+"/restore", strings.NewReader(`{}`))
	req503.SetPathValue("id", subID)
	req503.SetPathValue("episodeID", epID)
	srv.handleRestoreFile(w503, req503)
	if w503.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil organizer, got %d", w503.Code)
	}

	// 409 unmarked volume when organizer is set with unmarked temp root
	mediaRoot := t.TempDir()
	srv.organizer = organizer.New("", "", "", mediaRoot, mediaRoot, true, nil)
	w409 := httptest.NewRecorder()
	req409 := httptest.NewRequest(http.MethodPost, "/api/subscriptions/"+subID+"/episodes/"+epID+"/restore", strings.NewReader(`{}`))
	req409.SetPathValue("id", subID)
	req409.SetPathValue("episodeID", epID)
	srv.handleRestoreFile(w409, req409)
	if w409.Code != http.StatusConflict {
		t.Fatalf("expected 409 for unmarked volume, got %d %s", w409.Code, w409.Body.String())
	}
}

func TestPhase53_BackupMCPPasswordAndCacheStats(t *testing.T) {
	setupTestDB(t)

	// 1. Nil backupManager 503 branches
	nilSrv := &Server{}
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		h      http.HandlerFunc
	}{
		{"list", http.MethodGet, "/api/backup/list", "", nilSrv.handleListBackups},
		{"create", http.MethodPost, "/api/backup/create", `{}`, nilSrv.handleCreateBackup},
		{"restore", http.MethodPost, "/api/backup/restore", `{"name":"x.json"}`, nilSrv.handleRestoreBackup},
		{"delete", http.MethodDelete, "/api/backup/x.json", "", nilSrv.handleDeleteBackup},
		{"download", http.MethodGet, "/api/backup/download/x.json", "", nilSrv.handleDownloadBackup},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.SetPathValue("name", "x.json")
		tc.h(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s nil bm: expected 503, got %d", tc.name, w.Code)
		}
	}

	// 2. Real BackupManager: create, list, download, restore bad/missing, delete missing/real
	cfg := &config.Config{}
	cfg.Scheduler.BackupPath = t.TempDir()
	srv := &Server{
		backupManager: backup.NewBackupManager(cfg),
		logPath:       filepath.Join(t.TempDir(), "ani-go.log"),
	}

	// Bad create JSON
	wBadCreate := httptest.NewRecorder()
	srv.handleCreateBackup(wBadCreate, httptest.NewRequest(http.MethodPost, "/api/backup/create", strings.NewReader("{bad")))
	if wBadCreate.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad create json, got %d", wBadCreate.Code)
	}
	// Valid create
	wCreate := httptest.NewRecorder()
	srv.handleCreateBackup(wCreate, httptest.NewRequest(http.MethodPost, "/api/backup/create", strings.NewReader(`{"include_episodes":false}`)))
	if wCreate.Code != http.StatusOK {
		t.Fatalf("expected 200 on create backup, got %d %s", wCreate.Code, wCreate.Body.String())
	}
	// List backups
	wList := httptest.NewRecorder()
	srv.handleListBackups(wList, httptest.NewRequest(http.MethodGet, "/api/backup/list", nil))
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 on list backups, got %d", wList.Code)
	}
	var backups []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &backups); err != nil || len(backups) == 0 {
		t.Fatalf("expected >=1 backup, got %+v err=%v", backups, err)
	}
	bName := backups[0].Name

	// Download empty / missing / valid
	wDlEmpty := httptest.NewRecorder()
	srv.handleDownloadBackup(wDlEmpty, httptest.NewRequest(http.MethodGet, "/api/backup/download/", nil))
	if wDlEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty download name, got %d", wDlEmpty.Code)
	}
	wDlMissing := httptest.NewRecorder()
	reqDlMissing := httptest.NewRequest(http.MethodGet, "/api/backup/download/missing.json", nil)
	reqDlMissing.SetPathValue("name", "missing.json")
	srv.handleDownloadBackup(wDlMissing, reqDlMissing)
	if wDlMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing download, got %d", wDlMissing.Code)
	}
	wDlOK := httptest.NewRecorder()
	reqDlOK := httptest.NewRequest(http.MethodGet, "/api/backup/download/"+bName, nil)
	reqDlOK.SetPathValue("name", bName)
	srv.handleDownloadBackup(wDlOK, reqDlOK)
	if wDlOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid download, got %d", wDlOK.Code)
	}

	// Restore bad json / empty name / missing file / invalid archive
	for _, tc := range []struct {
		body   string
		expect int
	}{
		{"{bad", http.StatusBadRequest},
		{`{"name":""}`, http.StatusBadRequest},
		{`{"name":"missing.json"}`, http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		srv.handleRestoreBackup(w, httptest.NewRequest(http.MethodPost, "/api/backup/restore", strings.NewReader(tc.body)))
		if w.Code != tc.expect {
			t.Fatalf("restore body=%s expected %d, got %d", tc.body, tc.expect, w.Code)
		}
	}

	// Delete empty / missing / valid
	wDelEmpty := httptest.NewRecorder()
	srv.handleDeleteBackup(wDelEmpty, httptest.NewRequest(http.MethodDelete, "/api/backup/", nil))
	if wDelEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty delete name, got %d", wDelEmpty.Code)
	}
	wDelMissing := httptest.NewRecorder()
	reqDelMissing := httptest.NewRequest(http.MethodDelete, "/api/backup/missing.json", nil)
	reqDelMissing.SetPathValue("name", "missing.json")
	srv.handleDeleteBackup(wDelMissing, reqDelMissing)
	if wDelMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing delete, got %d", wDelMissing.Code)
	}
	wDelOK := httptest.NewRecorder()
	reqDelOK := httptest.NewRequest(http.MethodDelete, "/api/backup/"+bName, nil)
	reqDelOK.SetPathValue("name", bName)
	srv.handleDeleteBackup(wDelOK, reqDelOK)
	if wDelOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid delete, got %d", wDelOK.Code)
	}

	// 3. handleGenerateMCPToken & handleChangePassword validation branches
	wMCP := httptest.NewRecorder()
	srv.handleGenerateMCPToken(wMCP, httptest.NewRequest(http.MethodPost, "/api/mcp/token/generate", nil))
	if wMCP.Code != http.StatusOK || wMCP.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected 200 no-store for MCP token, got %d", wMCP.Code)
	}
	for _, tc := range []struct {
		body   string
		expect int
	}{
		{"{bad", http.StatusBadRequest},
		{`{"old_password":"","new_password":"123456"}`, http.StatusBadRequest},
		{`{"old_password":"oldpass","new_password":"123"}`, http.StatusBadRequest},
		{`{"old_password":"samepass","new_password":"samepass"}`, http.StatusBadRequest},
		{`{"old_password":"oldpass","new_password":"newpass1"}`, http.StatusUnauthorized},
	} {
		w := httptest.NewRecorder()
		srv.handleChangePassword(w, httptest.NewRequest(http.MethodPost, "/api/password", strings.NewReader(tc.body)))
		if w.Code != tc.expect {
			t.Fatalf("changePassword body=%s expected %d, got %d", tc.body, tc.expect, w.Code)
		}
	}

	// 4. cache_stats helpers: imageCacheDiskStats (subdir, .tmp, .img) & maybeLogLowCacheHitRate
	imgDir := filepath.Join(srv.cacheDir(), "images")
	if err := os.MkdirAll(filepath.Join(imgDir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(imgDir, "a.tmp"), []byte("tmp"), 0600)
	_ = os.WriteFile(filepath.Join(imgDir, "b.img"), []byte("12345"), 0600)
	bytesTotal, count := imageCacheDiskStats(srv.cacheDir())
	if bytesTotal != 5 || count != 1 {
		t.Fatalf("expected 5 bytes / 1 img, got %d / %d", bytesTotal, count)
	}
	if b, c := imageCacheDiskStats(""); b != 0 || c != 0 {
		t.Fatalf("expected 0/0 for empty cacheDir, got %d/%d", b, c)
	}
	prevLogf := cacheLowHitLogf
	cacheLowHitLogf = func(string, ...any) {}
	t.Cleanup(func() { cacheLowHitLogf = prevLogf })
	if !maybeLogLowCacheHitRate("phase53_test_layer", CacheLayerStats{Hits: 2, Misses: 25, HitRate: 7.4}) {
		t.Fatal("expected first low hit rate log to fire")
	}
	if maybeLogLowCacheHitRate("phase53_test_layer", CacheLayerStats{Hits: 2, Misses: 25, HitRate: 7.4}) {
		t.Fatal("expected second immediate low hit rate log to be throttled")
	}
}

func TestPhase53_ScheduleCacheAndCloud115StrmBranches(t *testing.T) {
	setupTestDB(t)

	// 1. scheduleSnapshotStore nil guards, eviction (>scheduleSnapshotMaxCount), disk reload/stale skip
	var nilStore *scheduleSnapshotStore
	if _, ok := nilStore.get("k"); ok {
		t.Fatal("nil store get should be false")
	}
	nilStore.set("k", scheduleSnapshot{})
	if nilStore.beginRefresh("k") {
		t.Fatal("nil store beginRefresh should be false")
	}
	nilStore.endRefresh("k")
	nilStore.loadFromDisk()
	nilStore.saveToDisk()

	cacheDir := t.TempDir()
	diskFile := filepath.Join(cacheDir, scheduleSnapshotFileName)
	st := newScheduleSnapshotStore(cacheDir)
	day := []source.WeekDayItem{{DayOfWeek: 1, Label: "Mon", Items: []core.TorrentItem{{Title: "A"}}}}
	for i := 0; i <= scheduleSnapshotMaxCount+2; i++ {
		st.set("src:"+strconv.Itoa(i), scheduleSnapshot{
			Days:      day,
			UpdatedAt: time.Now().Add(-time.Duration(scheduleSnapshotMaxCount+5-i) * time.Minute),
		})
	}
	if !st.beginRefresh("src:0") || st.beginRefresh("src:0") {
		t.Fatal("beginRefresh should succeed once then return false while busy")
	}
	st.endRefresh("src:0")
	// Reload from disk with one expired entry (>7d) and one fresh entry
	rawMap := map[string]scheduleSnapshot{
		"stale": {Days: day, UpdatedAt: time.Now().Add(-10 * 24 * time.Hour)},
		"fresh": {Days: day, UpdatedAt: time.Now()},
	}
	b, _ := json.Marshal(rawMap)
	_ = os.WriteFile(diskFile, b, 0600)
	st2 := newScheduleSnapshotStore(cacheDir)
	if _, ok := st2.get("stale"); ok {
		t.Fatal("stale >7d disk snapshot should be skipped")
	}
	if _, ok := st2.get("fresh"); !ok {
		t.Fatal("fresh disk snapshot should be loaded")
	}
	// Corrupted disk JSON safely ignored
	_ = os.WriteFile(diskFile, []byte("{corrupt"), 0600)
	_ = newScheduleSnapshotStore(cacheDir)

	// 2. cloud115 strm config & auto state handlers (offline)
	srv := &Server{}
	wGet := httptest.NewRecorder()
	srv.handleCloud115StrmConfig(wGet, httptest.NewRequest(http.MethodGet, "/api/plugins/cloud115/strm-config", nil), nil, nil)
	if wGet.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET strm-config, got %d", wGet.Code)
	}
	w405 := httptest.NewRecorder()
	srv.handleCloud115StrmConfig(w405, httptest.NewRequest(http.MethodPost, "/api/plugins/cloud115/strm-config", nil), nil, nil)
	if w405.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on POST strm-config, got %d", w405.Code)
	}
	wBadJSON := httptest.NewRecorder()
	srv.handleCloud115StrmConfig(wBadJSON, httptest.NewRequest(http.MethodPut, "/api/plugins/cloud115/strm-config", strings.NewReader("{bad")), nil, nil)
	if wBadJSON.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad strm-config json, got %d", wBadJSON.Code)
	}
	wBadCfg := httptest.NewRecorder()
	srv.handleCloud115StrmConfig(wBadCfg, httptest.NewRequest(http.MethodPut, "/api/plugins/cloud115/strm-config", strings.NewReader(`{"enabled":true,"output_dir":"","base_url":"not-a-url"}`)), nil, nil)
	if wBadCfg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid strm-config, got %d", wBadCfg.Code)
	}
	validCfg := cloud115.StrmConfig{
		Enabled:    true,
		Preset:     "openlist",
		OutputDir:  t.TempDir(),
		BasePrefix: "https://alist.example.com/d",
		AutoExport: true,
	}
	cfgBytes, _ := json.Marshal(validCfg)
	wPut := httptest.NewRecorder()
	srv.handleCloud115StrmConfig(wPut, httptest.NewRequest(http.MethodPut, "/api/plugins/cloud115/strm-config", bytes.NewReader(cfgBytes)), nil, nil)
	if wPut.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid PUT strm-config, got %d %s", wPut.Code, wPut.Body.String())
	}
	loadedCfg := loadCloud115StrmConfig()
	if !loadedCfg.Enabled || loadedCfg.BasePrefix != "https://alist.example.com/d" {
		t.Fatalf("unexpected loaded strm config: %+v", loadedCfg)
	}

	// saveCloud115StrmAutoState + loadCloud115StrmAutoState
	var autoSt cloud115.StrmAutoState
	autoSt.RecordExported(cloud115.Task{InfoHash: "hash1", FileID: "f1"}, cloud115.StrmExportResult{}, time.Now())
	srv.saveCloud115StrmAutoState(autoSt)
	loadedAuto := loadCloud115StrmAutoState()
	if len(loadedAuto.Records) != 1 {
		t.Fatalf("expected 1 exported record, got %+v", loadedAuto)
	}

	// Nil DB guards on strm config helpers
	prevDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = prevDB })
	_ = loadCloud115StrmConfig()
	_ = loadCloud115StrmAutoState()
	srv.saveCloud115StrmAutoState(autoSt)
	wNilDB := httptest.NewRecorder()
	srv.handleCloud115StrmConfig(wNilDB, httptest.NewRequest(http.MethodPut, "/api/plugins/cloud115/strm-config", bytes.NewReader(cfgBytes)), nil, nil)
	if wNilDB.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on nil DB strm-config PUT, got %d", wNilDB.Code)
	}
	database.DB = prevDB

	// 3. handleGetRelayConfig & handleGetNotificationStats
	wRelay := httptest.NewRecorder()
	srv.handleGetRelayConfig(wRelay, httptest.NewRequest(http.MethodGet, "/api/relay/config", nil))
	if wRelay.Code != http.StatusOK {
		t.Fatalf("expected 200 on handleGetRelayConfig, got %d", wRelay.Code)
	}
	wNotifyStats := httptest.NewRecorder()
	srv.handleGetNotificationStats(wNotifyStats, httptest.NewRequest(http.MethodGet, "/api/notifications/stats", nil))
	if wNotifyStats.Code != http.StatusOK {
		t.Fatalf("expected 200 on handleGetNotificationStats, got %d", wNotifyStats.Code)
	}
}

func TestPhase53_AvatarAndCacheStatsMultiSourceBranches(t *testing.T) {
	setupTestDB(t)

	// 1. isAvatarImage SVG & WebP edge cases
	if !isAvatarImage([]byte("\ufeff<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>"), ".svg") {
		t.Fatal("valid BOM svg should pass")
	}
	for _, badSVG := range [][]byte{
		[]byte("<!DOCTYPE svg><svg></svg>"),
		[]byte("leading-text<svg></svg>"),
		[]byte("<html></html>"),
		[]byte("<svg"),
		[]byte("<svg></svg><svg></svg>"),
	} {
		if isAvatarImage(badSVG, ".svg") {
			t.Fatalf("expected invalid svg to fail: %q", string(badSVG))
		}
	}
	// WebP malformed vs valid VP8 header
	makeWebP := func(riffSize uint32, chunkTag string, chunkSize uint32, extra int) []byte {
		buf := make([]byte, 20+extra)
		copy(buf[0:4], "RIFF")
		binary.LittleEndian.PutUint32(buf[4:8], riffSize)
		copy(buf[8:12], "WEBP")
		copy(buf[12:16], chunkTag)
		binary.LittleEndian.PutUint32(buf[16:20], chunkSize)
		return buf
	}
	if isAvatarImage([]byte("RIFF\x04\x00\x00\x00WEBPVP8 "), ".webp") {
		t.Fatal("short webp should fail")
	}
	if isAvatarImage(makeWebP(999, "VP8 ", 4, 4), ".webp") {
		t.Fatal("mismatched RIFF size webp should fail")
	}
	if isAvatarImage(makeWebP(16, "VP8 ", 0, 4), ".webp") {
		t.Fatal("zero chunk size webp should fail")
	}
	if isAvatarImage(makeWebP(16, "VP99", 4, 4), ".webp") {
		t.Fatal("unknown chunk tag webp should fail")
	}
	if !isAvatarImage(makeWebP(16, "VP8 ", 4, 4), ".webp") {
		t.Fatal("valid VP8 webp header should pass")
	}

	// 2. handleUploadAvatar error branches
	srv := &Server{
		logPath:  filepath.Join(t.TempDir(), "ani-go.log"),
		mikanSrc: source.NewMikanSource("https://mikan.invalid", "", nil),
	}
	wNoAuth := httptest.NewRecorder()
	srv.handleUploadAvatar(wNoAuth, httptest.NewRequest(http.MethodPost, "/api/user/avatar", nil))
	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without claims, got %d", wNoAuth.Code)
	}
	authedCtx := context.WithValue(context.Background(), "claims", &auth.Claims{Username: "admin"})
	wBadMP := httptest.NewRecorder()
	srv.handleUploadAvatar(wBadMP, httptest.NewRequest(http.MethodPost, "/api/user/avatar", strings.NewReader("not-multipart")).WithContext(authedCtx))
	if wBadMP.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad multipart, got %d", wBadMP.Code)
	}
	// Missing avatar form field
	var mpBuf bytes.Buffer
	mpw := multipart.NewWriter(&mpBuf)
	_ = mpw.WriteField("other", "value")
	_ = mpw.Close()
	reqMissing := httptest.NewRequest(http.MethodPost, "/api/user/avatar", &mpBuf).WithContext(authedCtx)
	reqMissing.Header.Set("Content-Type", mpw.FormDataContentType())
	wMissing := httptest.NewRecorder()
	srv.handleUploadAvatar(wMissing, reqMissing)
	if wMissing.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing avatar field, got %d", wMissing.Code)
	}
	// Invalid image payload in avatar field
	var mpBadImg bytes.Buffer
	mpw2 := multipart.NewWriter(&mpBadImg)
	part, _ := mpw2.CreateFormFile("avatar", "fake.png")
	_, _ = part.Write([]byte("not-a-png"))
	_ = mpw2.Close()
	reqBadImg := httptest.NewRequest(http.MethodPost, "/api/user/avatar", &mpBadImg).WithContext(authedCtx)
	reqBadImg.Header.Set("Content-Type", mpw2.FormDataContentType())
	wBadImg := httptest.NewRecorder()
	srv.handleUploadAvatar(wBadImg, reqBadImg)
	if wBadImg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on mismatched image content, got %d", wBadImg.Code)
	}

	// 3. handleGetAvatar version mismatch & missing file 404
	_ = database.DB.Save(&database.Setting{Key: avatarSettingKey, Value: avatarURLPrefix + "avatar-12345.png"}).Error
	wWrongVer := httptest.NewRecorder()
	srv.handleGetAvatar(wWrongVer, httptest.NewRequest(http.MethodGet, "/api/user/avatar?v=wrong.png", nil))
	if wWrongVer.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on mismatched avatar version, got %d", wWrongVer.Code)
	}
	wMissingFile := httptest.NewRecorder()
	srv.handleGetAvatar(wMissingFile, httptest.NewRequest(http.MethodGet, "/api/user/avatar", nil))
	if wMissingFile.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing avatar file, got %d", wMissingFile.Code)
	}

	// 4. buildCacheStatsResponse across MultiSource, ACGRIPSource, AnimeToshoSource
	acgrip := source.NewACGRIPSource("https://acgrip.invalid")
	tosho := source.NewAnimeToshoSource("https://tosho.invalid")
	for _, ms := range []core.Source{
		source.NewMultiSource(acgrip, tosho),
		acgrip,
		tosho,
	} {
		srv.multiSrc = ms
		resp := srv.buildCacheStatsResponse()
		if resp.MikanSource == nil || resp.SourceHealth == nil {
			t.Fatalf("expected MikanCache and SourceHealth populated: %+v", resp)
		}
	}

	// 5. cloneScheduleDays empty guard & startScheduleRefresher immediate cancel
	if cloneScheduleDays(nil) != nil {
		t.Fatal("cloneScheduleDays(nil) should return nil")
	}
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	doneCh := make(chan struct{})
	srv.startScheduleRefresher(cancelCtx, doneCh)
	<-doneCh
}

func TestPhase53_ScheduleCacheAndCacheStatsExtra(t *testing.T) {
	var nilStore *scheduleSnapshotStore
	if _, ok := nilStore.get("k"); ok {
		t.Fatal("nil store get should return false")
	}
	nilStore.set("k", scheduleSnapshot{Days: []source.WeekDayItem{{DayOfWeek: 1}}})
	if nilStore.beginRefresh("k") {
		t.Fatal("nil store beginRefresh should return false")
	}
	nilStore.endRefresh("k")
	nilStore.loadFromDisk()
	nilStore.saveToDisk()
	if cloneScheduleDays(nil) != nil {
		t.Fatal("cloneScheduleDays(nil) should return nil")
	}

	tmpDir := t.TempDir()
	st := newScheduleSnapshotStore(tmpDir)
	st.set("empty", scheduleSnapshot{})
	baseTime := time.Now().Add(-2 * time.Hour)
	for i := 0; i < scheduleSnapshotMaxCount+3; i++ {
		st.set("key-"+strconv.Itoa(i), scheduleSnapshot{
			Days:      []source.WeekDayItem{{DayOfWeek: 1, Label: "Mon", Items: []core.TorrentItem{{Title: "A"}}}},
			UpdatedAt: baseTime.Add(time.Duration(i) * time.Minute),
		})
	}
	st.mu.RLock()
	entryCount := len(st.entries)
	st.mu.RUnlock()
	if entryCount > scheduleSnapshotMaxCount {
		t.Fatalf("expected eviction cap %d, got %d", scheduleSnapshotMaxCount, entryCount)
	}
	if !st.beginRefresh("k1") {
		t.Fatal("first beginRefresh should succeed")
	}
	if st.beginRefresh("k1") {
		t.Fatal("second beginRefresh while inflight should fail")
	}
	st.endRefresh("k1")
	if !st.beginRefresh("k1") {
		t.Fatal("beginRefresh after endRefresh should succeed")
	}
	st.endRefresh("k1")

	corruptDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(corruptDir, scheduleSnapshotFileName), []byte("{bad json"), 0600)
	_ = newScheduleSnapshotStore(corruptDir)

	mixedDir := t.TempDir()
	mixedPayload, _ := json.Marshal(map[string]scheduleSnapshot{
		"expired": {Days: []source.WeekDayItem{{DayOfWeek: 1}}, UpdatedAt: time.Now().Add(-8 * 24 * time.Hour)},
		"empty":   {Days: nil, UpdatedAt: time.Now()},
		"fresh":   {Days: []source.WeekDayItem{{DayOfWeek: 2, Label: "Tue"}}, UpdatedAt: time.Now()},
	})
	_ = os.WriteFile(filepath.Join(mixedDir, scheduleSnapshotFileName), mixedPayload, 0600)
	mixedStore := newScheduleSnapshotStore(mixedDir)
	if _, ok := mixedStore.get("expired"); ok {
		t.Fatal("expired snapshot should be discarded")
	}
	if _, ok := mixedStore.get("fresh"); !ok {
		t.Fatal("fresh snapshot should be loaded")
	}

	blockerFile := filepath.Join(t.TempDir(), "blocker")
	_ = os.WriteFile(blockerFile, []byte("x"), 0600)
	badStore := &scheduleSnapshotStore{
		entries:  map[string]scheduleSnapshot{"k": {Days: []source.WeekDayItem{{DayOfWeek: 1}}, UpdatedAt: time.Now()}},
		inflight: map[string]struct{}{},
		diskPath: filepath.Join(blockerFile, "sub", scheduleSnapshotFileName),
	}
	badStore.saveToDisk()

	srv := &Server{}
	if srv.cacheDir() != "" {
		t.Fatalf("expected empty cacheDir, got %q", srv.cacheDir())
	}
	srv.logPath = filepath.Join(t.TempDir(), "ani-go.log")
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	srv.startScheduleRefresher(canceledCtx, done)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("startScheduleRefresher should exit on canceled ctx")
	}
	srv.warmCurrentSeasonSchedules(canceledCtx)

	srv.startedAt = time.Now().Add(time.Hour)
	srv.multiSrc = source.NewACGRIPSource("https://acg.rip")
	res1 := srv.buildCacheStatsResponse()
	if res1.UptimeSeconds != 0 {
		t.Fatalf("expected future startedAt clamped to 0, got %d", res1.UptimeSeconds)
	}
	srv.multiSrc = source.NewAnimeToshoSource("https://feed.animetosho.org")
	w := httptest.NewRecorder()
	srv.handleGetCacheStats(w, httptest.NewRequest(http.MethodGet, "/api/system/cache-stats", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on handleGetCacheStats, got %d", w.Code)
	}
}
