package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

// minimalPNG is a valid 1x1 transparent PNG for raster image proxy tests.
var minimalPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func setupPhase27AuthUser(t *testing.T, username, password string) database.User {
	t.Helper()
	setupTestDB(t)
	if err := database.DB.AutoMigrate(&database.User{}); err != nil {
		t.Fatalf("migrate user failed: %v", err)
	}
	if err := auth.InitSecret(); err != nil {
		t.Fatalf("init jwt secret failed: %v", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password failed: %v", err)
	}
	user := database.User{
		Username:     username,
		PasswordHash: hash,
		TokenVersion: 1,
	}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	return user
}

func TestPhase27_HandleHealth(t *testing.T) {
	s := &Server{version: "v0.8.0-p27"}
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	w := httptest.NewRecorder()
	s.handleHealth(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("expected application/json Content-Type, got %q", ct)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode health json failed: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("expected status=ok, got %q", body["status"])
	}
	if body["version"] != "v0.8.0-p27" {
		t.Fatalf("expected version=v0.8.0-p27, got %q", body["version"])
	}
	if _, err := time.Parse(time.RFC3339, body["time"]); err != nil {
		t.Fatalf("expected RFC3339 time, got %q: %v", body["time"], err)
	}
}

func TestPhase27_HandleLogin(t *testing.T) {
	setupPhase27AuthUser(t, "tester", "Secret123!")

	cases := []struct {
		name     string
		method   string
		body     string
		wantCode int
	}{
		{"reject GET method", http.MethodGet, "", http.StatusMethodNotAllowed},
		{"reject invalid JSON", http.MethodPost, "{bad-json", http.StatusBadRequest},
		{"reject empty username", http.MethodPost, `{"username":"","password":"Secret123!"}`, http.StatusBadRequest},
		{"reject empty password", http.MethodPost, `{"username":"tester","password":""}`, http.StatusBadRequest},
		{"reject unknown user", http.MethodPost, `{"username":"ghost","password":"Secret123!"}`, http.StatusUnauthorized},
		{"reject wrong password", http.MethodPost, `{"username":"tester","password":"wrong"}`, http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/login", strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			handleLogin(w, req)
			if w.Code != tc.wantCode {
				t.Fatalf("expected %d, got %d (body=%s)", tc.wantCode, w.Code, w.Body.String())
			}
		})
	}

	t.Run("valid credentials return JWT", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"tester","password":"Secret123!"}`))
		w := httptest.NewRecorder()
		handleLogin(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (body=%s)", w.Code, w.Body.String())
		}
		var resp loginResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode login response failed: %v", err)
		}
		if resp.Token == "" || resp.Username != "tester" {
			t.Fatalf("unexpected login response: %+v", resp)
		}
		claims, err := auth.ValidateToken(resp.Token)
		if err != nil || claims.Username != "tester" {
			t.Fatalf("token validation failed: claims=%+v err=%v", claims, err)
		}
	})
}

func TestPhase27_HandleBatchRestoreSubscriptions(t *testing.T) {
	setupTestDB(t)
	s := newTestServer()

	t.Run("invalid JSON returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", strings.NewReader("{bad"))
		w := httptest.NewRecorder()
		s.handleBatchRestoreSubscriptions(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	})

	t.Run("empty ids returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", strings.NewReader(`{"ids":[]}`))
		w := httptest.NewRecorder()
		s.handleBatchRestoreSubscriptions(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	})

	t.Run("over 100 ids returns 400", func(t *testing.T) {
		ids := make([]uint, 101)
		for i := range ids {
			ids[i] = uint(i + 1)
		}
		payload, _ := json.Marshal(batchRestoreRequest{IDs: ids})
		req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", bytes.NewReader(payload))
		w := httptest.NewRecorder()
		s.handleBatchRestoreSubscriptions(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	})

	t.Run("restores soft-deleted subscriptions and episodes", func(t *testing.T) {
		enabled := true
		sub1 := seedSubscription(t, database.Subscription{TitleCN: "番剧甲", BangumiID: "p27-1", Enabled: &enabled})
		sub2 := seedSubscription(t, database.Subscription{TitleCN: "番剧乙", BangumiID: "p27-2", Enabled: &enabled})
		ep1 := database.Episode{SubscriptionID: sub1.ID, Season: 1, Number: 1, Title: "EP1", Status: "organized"}
		if err := database.DB.Create(&ep1).Error; err != nil {
			t.Fatalf("create episode failed: %v", err)
		}
		if err := database.DB.Delete(&ep1).Error; err != nil {
			t.Fatalf("soft-delete episode failed: %v", err)
		}
		if err := database.DB.Delete(&sub1).Error; err != nil {
			t.Fatalf("soft-delete sub1 failed: %v", err)
		}
		if err := database.DB.Delete(&sub2).Error; err != nil {
			t.Fatalf("soft-delete sub2 failed: %v", err)
		}

		payload, _ := json.Marshal(batchRestoreRequest{IDs: []uint{sub1.ID, sub2.ID}})
		req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-restore", bytes.NewReader(payload))
		w := httptest.NewRecorder()
		s.handleBatchRestoreSubscriptions(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (body=%s)", w.Code, w.Body.String())
		}
		var resp batchRestoreResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response failed: %v", err)
		}
		if resp.Restored != 2 {
			t.Fatalf("expected restored=2, got %d", resp.Restored)
		}

		var subCount int64
		database.DB.Model(&database.Subscription{}).Where("id IN ?", []uint{sub1.ID, sub2.ID}).Count(&subCount)
		if subCount != 2 {
			t.Fatalf("expected 2 active subscriptions after restore, got %d", subCount)
		}
		var epCount int64
		database.DB.Model(&database.Episode{}).Where("id = ?", ep1.ID).Count(&epCount)
		if epCount != 1 {
			t.Fatalf("expected 1 active episode after restore, got %d", epCount)
		}
	})
}

func TestPhase27_HandleProxyImage(t *testing.T) {
	tmpDir := t.TempDir()
	s := &Server{logPath: filepath.Join(tmpDir, "ani-go.log")}

	t.Run("missing url returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/proxy/image", nil)
		w := httptest.NewRecorder()
		s.handleProxyImage(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	})

	blockedURLs := []struct {
		name string
		raw  string
	}{
		{"file scheme", "file:///etc/passwd"},
		{"ftp scheme", "ftp://lain.bgm.tv/pic.jpg"},
		{"javascript scheme", "javascript:alert(1)"},
		{"loopback ipv4", "http://127.0.0.1/cover.jpg"},
		{"localhost", "http://localhost/cover.jpg"},
		{"private rfc1918", "http://10.0.0.1/cover.jpg"},
		{"cloud metadata ip", "http://169.254.169.254/latest/meta-data/"},
		{"non-standard port on allowed host", "https://lain.bgm.tv:8443/cover.jpg"},
		{"userinfo injection", "https://user:pass@lain.bgm.tv/cover.jpg"},
	}
	for _, tc := range blockedURLs {
		t.Run("block "+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+tc.raw, nil)
			w := httptest.NewRecorder()
			s.handleProxyImage(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("expected 403 for %s, got %d", tc.raw, w.Code)
			}
		})
	}

	t.Run("httptest raster proxy sets cache & security headers and serves disk cache HIT/304", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/ok.png":
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(minimalPNG)
			case "/text":
				w.Header().Set("Content-Type", "text/plain")
				_, _ = w.Write([]byte("not an image"))
			default:
				http.Error(w, "upstream error", http.StatusInternalServerError)
			}
		}))
		defer upstream.Close()

		// 1. Valid PNG via httptest -> 200 + cache/security headers + disk cache write
		targetURL := "https://lain.bgm.tv/pic/cover/c/p27-test.png"
		resp, err := upstream.Client().Get(upstream.URL + "/ok.png")
		if err != nil {
			t.Fatalf("fetch upstream png failed: %v", err)
		}
		w := httptest.NewRecorder()
		serveAndCacheRasterImage(w, resp, s.cacheDir(), targetURL)
		resp.Body.Close()

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("missing nosniff header")
		}
		if !strings.Contains(w.Header().Get("Cache-Control"), "max-age=604800") {
			t.Fatalf("unexpected Cache-Control: %q", w.Header().Get("Cache-Control"))
		}
		if w.Header().Get("X-Image-Cache") != "MISS" {
			t.Fatalf("expected X-Image-Cache=MISS, got %q", w.Header().Get("X-Image-Cache"))
		}
		etag := w.Header().Get("ETag")
		if etag == "" {
			t.Fatalf("expected non-empty ETag")
		}

		// 2. Subsequent handleProxyImage request hits local disk cache -> 200 HIT
		hitReq := httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+targetURL, nil)
		hitW := httptest.NewRecorder()
		s.handleProxyImage(hitW, hitReq)
		if hitW.Code != http.StatusOK || hitW.Header().Get("X-Image-Cache") != "HIT" {
			t.Fatalf("expected 200 HIT, got code=%d cache=%q", hitW.Code, hitW.Header().Get("X-Image-Cache"))
		}
		if !bytes.Equal(hitW.Body.Bytes(), minimalPNG) {
			t.Fatalf("cached image payload mismatch")
		}

		// 3. Conditional request with matching ETag -> 304 Not Modified
		condReq := httptest.NewRequest(http.MethodGet, "/api/proxy/image?url="+targetURL, nil)
		condReq.Header.Set("If-None-Match", etag)
		condW := httptest.NewRecorder()
		s.handleProxyImage(condW, condReq)
		if condW.Code != http.StatusNotModified {
			t.Fatalf("expected 304, got %d", condW.Code)
		}

		// 4. Non-image content-type rejected with 415
		textResp, err := upstream.Client().Get(upstream.URL + "/text")
		if err != nil {
			t.Fatalf("fetch upstream text failed: %v", err)
		}
		textW := httptest.NewRecorder()
		serveAndCacheRasterImage(textW, textResp, s.cacheDir(), "")
		textResp.Body.Close()
		if textW.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("expected 415 for non-image, got %d", textW.Code)
		}

		// 5. Upstream 500 -> 502 Bad Gateway
		errResp, err := upstream.Client().Get(upstream.URL + "/fail")
		if err != nil {
			t.Fatalf("fetch upstream error failed: %v", err)
		}
		errW := httptest.NewRecorder()
		serveAndCacheRasterImage(errW, errResp, s.cacheDir(), "")
		errResp.Body.Close()
		if errW.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 for upstream error, got %d", errW.Code)
		}
	})
}

func TestPhase27_AuthAndGzipMiddlewareChain(t *testing.T) {
	user := setupPhase27AuthUser(t, "chainuser", "Pass456!")
	s := &Server{version: "v0.8.0-chain"}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"payload": strings.Repeat("ani-go-protected-", 8),
		})
	})

	handler := gzipMiddleware(auth.AuthMiddleware(mux))

	// 1. /api/health bypasses auth and compresses with gzip
	healthReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	healthReq.Header.Set("Accept-Encoding", "gzip")
	healthW := httptest.NewRecorder()
	handler.ServeHTTP(healthW, healthReq)

	if healthW.Code != http.StatusOK {
		t.Fatalf("expected /api/health 200 without token, got %d", healthW.Code)
	}
	if healthW.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding on /api/health, got %q", healthW.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(healthW.Body)
	if err != nil {
		t.Fatalf("gzip reader failed: %v", err)
	}
	rawHealth, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		t.Fatalf("read gzip health failed: %v", err)
	}
	var healthBody map[string]string
	if err := json.Unmarshal(rawHealth, &healthBody); err != nil || healthBody["status"] != "ok" {
		t.Fatalf("unexpected decompressed /api/health body: %s (err=%v)", string(rawHealth), err)
	}

	// 2. Protected route without token returns 401
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	unauthW := httptest.NewRecorder()
	handler.ServeHTTP(unauthW, unauthReq)
	if unauthW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on protected route without token, got %d", unauthW.Code)
	}

	// 3. Protected route with valid Bearer token + gzip returns 200 compressed JSON
	token, err := auth.GenerateToken(user.Username, user.TokenVersion)
	if err != nil {
		t.Fatalf("generate token failed: %v", err)
	}
	authReq := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	authReq.Header.Set("Authorization", "Bearer "+token)
	authReq.Header.Set("Accept-Encoding", "gzip")
	authW := httptest.NewRecorder()
	handler.ServeHTTP(authW, authReq)

	if authW.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d (body=%s)", authW.Code, authW.Body.String())
	}
	if authW.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding on protected JSON, got %q", authW.Header().Get("Content-Encoding"))
	}
	zr2, err := gzip.NewReader(authW.Body)
	if err != nil {
		t.Fatalf("gzip reader failed on protected route: %v", err)
	}
	rawProtected, err := io.ReadAll(zr2)
	_ = zr2.Close()
	if err != nil || !strings.Contains(string(rawProtected), "ani-go-protected-") {
		t.Fatalf("unexpected decompressed protected body: %s (err=%v)", string(rawProtected), err)
	}
}
