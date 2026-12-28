package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/golang-jwt/jwt/v5"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(&database.User{}, &database.Setting{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = prev })
	return db
}

func TestProxyHeadersMiddleware(t *testing.T) {
	var gotScheme, gotHost, gotRemote string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotScheme = r.URL.Scheme
		gotHost = r.Host
		gotRemote = r.RemoteAddr
		w.WriteHeader(http.StatusOK)
	})
	handler := ProxyHeadersMiddleware(next)

	// 1. All proxy headers present
	req := httptest.NewRequest(http.MethodGet, "http://internal.local/api/health", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "anigo.example.test")
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if gotScheme != "https" || gotHost != "anigo.example.test" || gotRemote != "203.0.113.9" {
		t.Fatalf("unexpected proxy headers propagation: scheme=%q host=%q remote=%q", gotScheme, gotHost, gotRemote)
	}

	// 2. Fallback to X-Real-IP when X-Forwarded-For absent
	req2 := httptest.NewRequest(http.MethodGet, "http://internal.local/api/health", nil)
	req2.RemoteAddr = "127.0.0.1:22222"
	req2.Header.Set("X-Real-IP", "198.51.100.7")
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if gotRemote != "198.51.100.7" {
		t.Fatalf("expected X-Real-IP fallback, got %q", gotRemote)
	}

	// 3. Missing headers preserve originals
	req3 := httptest.NewRequest(http.MethodGet, "http://orig.local/api/health", nil)
	req3.RemoteAddr = "127.0.0.1:33333"
	w3 := httptest.NewRecorder()
	handler.ServeHTTP(w3, req3)
	if gotScheme != "http" || gotHost != "orig.local" || gotRemote != "127.0.0.1:33333" {
		t.Fatalf("expected original headers preserved, got scheme=%q host=%q remote=%q", gotScheme, gotHost, gotRemote)
	}
}

func TestAuthMiddleware_BoundariesAndWhitelists(t *testing.T) {
	if err := InitSecret(); err != nil {
		t.Fatalf("InitSecret: %v", err)
	}
	db := setupAuthTestDB(t)
	user := database.User{Username: "tester", PasswordHash: "hash", TokenVersion: 2}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	var seenClaims *Claims
	protected := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, ok := r.Context().Value("claims").(*Claims); ok {
			seenClaims = c
		}
		w.WriteHeader(http.StatusOK)
	}))

	// Whitelist paths bypass auth
	whitelistPaths := []string{
		"/api/login",
		"/api/health",
		"/api/health/",
		"/api/v1/health",
		"/api/v1/health/",
		"/api/bangumi/auth/callback",
		"/api/proxy/image/cover.jpg",
		"/api/user/avatar",
		"/api/events/stream?token=sse-token",
		"/index.html",
	}
	for _, p := range whitelistPaths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		w := httptest.NewRecorder()
		protected.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected whitelist path %s to return 200, got %d", p, w.Code)
		}
	}

	// Missing Authorization header -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	w := httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing header, got %d", w.Code)
	}

	// Invalid prefix -> 401
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	w = httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid prefix, got %d", w.Code)
	}

	// Expired JWT -> 401
	expiredToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		Username:     "tester",
		TokenVersion: 2,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-1 * time.Hour)),
		},
	}).SignedString(GetSecretBytes())
	if err != nil {
		t.Fatalf("sign expired token: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	req.Header.Set("Authorization", "Bearer "+expiredToken)
	w = httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired JWT, got %d", w.Code)
	}

	// Mismatched token version -> 401
	staleToken, err := GenerateToken("tester", 1)
	if err != nil {
		t.Fatalf("GenerateToken stale: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	req.Header.Set("Authorization", "Bearer "+staleToken)
	w = httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for stale token version, got %d", w.Code)
	}

	// Valid token -> 200 + claims injected
	validToken, err := GenerateToken("tester", 2)
	if err != nil {
		t.Fatalf("GenerateToken valid: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	req.Header.Set("Authorization", "Bearer "+validToken)
	w = httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid token, got %d", w.Code)
	}
	if seenClaims == nil || seenClaims.Username != "tester" || seenClaims.TokenVersion != 2 {
		t.Fatalf("expected claims injected in context, got %+v", seenClaims)
	}
}

func TestValidateToken_AndInitSecretBoundaries(t *testing.T) {
	if err := InitSecret(); err != nil {
		t.Fatalf("InitSecret: %v", err)
	}
	secret1 := GetSecretBytes()
	if len(secret1) != 32 {
		t.Fatalf("expected 32-byte secret, got %d", len(secret1))
	}

	// Unexpected signing algorithm (RS256 instead of HMAC)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	rsaTok, err := jwt.NewWithClaims(jwt.SigningMethodRS256, Claims{
		Username: "tester",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}).SignedString(rsaKey)
	if err != nil {
		t.Fatalf("sign rsa token: %v", err)
	}
	if _, err := ValidateToken(rsaTok); err == nil {
		t.Fatal("expected ValidateToken to reject RS256 token")
	}

	// Malformed token
	if _, err := ValidateToken("not-a-jwt"); err == nil {
		t.Fatal("expected ValidateToken to reject malformed token")
	}

	// CORSMiddleware Referer fallback + OPTIONS preflight
	corsHandler := CORSMiddleware([]string{"https://allowed.example"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodOptions, "/api/health", nil)
	req.Header.Set("Referer", "https://allowed.example")
	w := httptest.NewRecorder()
	corsHandler.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "https://allowed.example" {
		t.Fatalf("unexpected CORS Referer preflight response: code=%d origin=%q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
}
