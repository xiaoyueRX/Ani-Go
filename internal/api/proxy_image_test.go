package api

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestAllowedImageURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://lain.bgm.tv/pic/cover/l/12/34/56.jpg", true},
		{"https://sub.hdslb.com/bfs/bangumi/test.png", true},
		{"http://img.mikanani.me:80/images/a.jpg", true},
		{"https://image.tmdb.org:443/t/p/w500/abc.jpg", true},
		{"https://evil.example.com/a.jpg", false},
		{"https://user:pass@lain.bgm.tv/a.jpg", false},
		{"https://lain.bgm.tv:8443/a.jpg", false},
		{"ftp://lain.bgm.tv/a.jpg", false},
		{"http://127.0.0.1/a.jpg", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q failed: %v", tc.raw, err)
		}
		if got := allowedImageURL(u); got != tc.want {
			t.Errorf("allowedImageURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestCheckImageRedirect(t *testing.T) {
	allowedReq, _ := http.NewRequest(http.MethodGet, "https://lain.bgm.tv/a.jpg", nil)
	if err := checkImageRedirect(allowedReq, make([]*http.Request, 1)); err != nil {
		t.Fatalf("expected allowed redirect, got %v", err)
	}
	if err := checkImageRedirect(allowedReq, make([]*http.Request, 10)); err == nil {
		t.Fatal("expected error when redirect chain reaches 10")
	}
	blockedReq, _ := http.NewRequest(http.MethodGet, "https://127.0.0.1/secret.png", nil)
	if err := checkImageRedirect(blockedReq, make([]*http.Request, 1)); err == nil {
		t.Fatal("expected blocked redirect to non-whitelisted host")
	}
}

func TestValidatePublicRSSURL(t *testing.T) {
	origLookup := lookupRSSIPs
	t.Cleanup(func() { lookupRSSIPs = origLookup })
	lookupRSSIPs = func(host string) ([]net.IP, error) {
		switch host {
		case "public.example":
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		case "private-dns.example":
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		case "fail-dns.example":
			return nil, errors.New("dns temporary failure")
		case "empty-dns.example":
			return nil, nil
		default:
			return nil, errors.New("unexpected host")
		}
	}

	mustReject := []string{
		"file:///etc/passwd",
		"ftp://public.example/rss.xml",
		"https://user:pass@public.example/rss.xml",
		"http://localhost/rss.xml",
		"http://sub.localhost/rss.xml",
		"http://nas.local/rss.xml",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://127.0.0.1/rss.xml",
		"http://192.168.1.1/rss.xml",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]/rss.xml",
		"https://private-dns.example/rss.xml",
		"https://fail-dns.example/rss.xml",
		"https://empty-dns.example/rss.xml",
	}
	for _, raw := range mustReject {
		if err := validatePublicRSSURL(raw); err == nil {
			t.Errorf("expected SSRF rejection for %q", raw)
		}
	}
	if err := validatePublicRSSURL("https://public.example/rss.xml"); err != nil {
		t.Errorf("expected public RSS URL allowed, got %v", err)
	}
}

func TestProxyImageCacheMissHit304ConsistentETag(t *testing.T) {
	resetImageCacheStats()
	cacheDir := t.TempDir()
	imageURL := "https://lain.bgm.tv/pic/cover/l/test-etag.png"
	pngBytes := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
		0x42, 0x60, 0x82,
	}

	upstreamResp := &http.Response{
		StatusCode:    http.StatusOK,
		ContentLength: int64(len(pngBytes)),
		Body:          io.NopCloser(bytes.NewReader(pngBytes)),
		Header:        make(http.Header),
	}

	wMiss := httptest.NewRecorder()
	serveAndCacheRasterImage(wMiss, upstreamResp, cacheDir, imageURL)
	if wMiss.Code != http.StatusOK {
		t.Fatalf("expected 200 on MISS, got %d", wMiss.Code)
	}
	if got := wMiss.Header().Get("X-Image-Cache"); got != "MISS" {
		t.Fatalf("expected X-Image-Cache=MISS, got %q", got)
	}
	etagMiss := wMiss.Header().Get("ETag")
	if etagMiss == "" {
		t.Fatal("expected non-empty ETag on MISS")
	}

	reqHit := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
	wHit := httptest.NewRecorder()
	if !serveCachedImage(wHit, reqHit, cacheDir, imageURL) {
		t.Fatal("expected cache HIT")
	}
	if wHit.Code != http.StatusOK {
		t.Fatalf("expected 200 on HIT, got %d", wHit.Code)
	}
	if got := wHit.Header().Get("X-Image-Cache"); got != "HIT" {
		t.Fatalf("expected X-Image-Cache=HIT, got %q", got)
	}
	etagHit := wHit.Header().Get("ETag")
	if etagHit != etagMiss {
		t.Fatalf("ETag mismatch: MISS=%q HIT=%q", etagMiss, etagHit)
	}

	req304 := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
	req304.Header.Set("If-None-Match", etagMiss)
	w304 := httptest.NewRecorder()
	if !serveCachedImage(w304, req304, cacheDir, imageURL) {
		t.Fatal("expected cache HIT on 304")
	}
	if w304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", w304.Code)
	}
	if got := w304.Header().Get("ETag"); got != etagMiss {
		t.Fatalf("ETag mismatch on 304: want %q got %q", etagMiss, got)
	}
	if imageCacheNotModified.Load() != 1 || imageCacheMisses.Load() != 1 || imageCacheHits.Load() != 2 {
		t.Fatalf("unexpected stats: hits=%d misses=%d not_mod=%d", imageCacheHits.Load(), imageCacheMisses.Load(), imageCacheNotModified.Load())
	}
}
