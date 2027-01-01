package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPhase97B_ProxyHeadersMiddleware_TrustedVsUntrusted(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "203.0.113.10/32")
	var gotScheme, gotHost, gotRemote string
	handler := ProxyHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotScheme = r.URL.Scheme
		gotHost = r.Host
		gotRemote = r.RemoteAddr
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name       string
		remoteAddr string
		xff        string
		realIP     string
		wantScheme string
		wantHost   string
		wantRemote string
	}{
		{
			name:       "untrusted public IP cannot spoof headers",
			remoteAddr: "198.51.100.42:4321",
			xff:        "1.2.3.4, 5.6.7.8",
			realIP:     "9.9.9.9",
			wantScheme: "http",
			wantHost:   "internal.local",
			wantRemote: "198.51.100.42:4321",
		},
		{
			name:       "docker private network proxy trusted with multi-hop XFF",
			remoteAddr: "172.18.0.5:8080",
			xff:        "198.51.100.77, 172.18.0.1",
			wantScheme: "https",
			wantHost:   "anigo.example.test",
			wantRemote: "198.51.100.77",
		},
		{
			name:       "explicit TRUSTED_PROXIES CIDR trusted",
			remoteAddr: "203.0.113.10:9000",
			realIP:     "198.51.100.88",
			wantScheme: "https",
			wantHost:   "anigo.example.test",
			wantRemote: "198.51.100.88",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://internal.local/api/login", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Header.Set("X-Forwarded-Proto", "https")
			req.Header.Set("X-Forwarded-Host", "anigo.example.test")
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.realIP != "" {
				req.Header.Set("X-Real-IP", tc.realIP)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if gotScheme != tc.wantScheme || gotHost != tc.wantHost || gotRemote != tc.wantRemote {
				t.Fatalf("got scheme=%q host=%q remote=%q, want scheme=%q host=%q remote=%q",
					gotScheme, gotHost, gotRemote, tc.wantScheme, tc.wantHost, tc.wantRemote)
			}
		})
	}
}

func TestPhase97B_AuthLogFolderBoundedEntries(t *testing.T) {
	now := time.Unix(1700000000, 0)
	folder := newAuthLogFolder(30 * time.Second)
	folder.nowFunc = func() time.Time { return now }

	for i := 0; i < defaultAuthLogFoldMaxEntries+100; i++ {
		folder.shouldLog(fmt.Sprintf("198.51.100.%d:1234", i), "jwt_invalid")
		now = now.Add(10 * time.Millisecond)
	}
	folder.mu.Lock()
	got := len(folder.entries)
	folder.mu.Unlock()
	if got > defaultAuthLogFoldMaxEntries {
		t.Fatalf("expected authLogFolder entries <= %d, got %d", defaultAuthLogFoldMaxEntries, got)
	}

	// Advance past window and insert one new key: expired keys should be purged.
	now = now.Add(31 * time.Second)
	folder.shouldLog("203.0.113.1:5678", "jwt_invalid")
	folder.mu.Lock()
	gotAfterExpiry := len(folder.entries)
	folder.mu.Unlock()
	if gotAfterExpiry != 1 {
		t.Fatalf("expected expired entries purged leaving 1, got %d", gotAfterExpiry)
	}
}
