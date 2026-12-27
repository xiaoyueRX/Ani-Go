package mediasync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbyJellyfinAdapter_StatusCodes(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantOK     bool
		wantErrSub string
	}{
		{"401 unauthorized", http.StatusUnauthorized, "unauthorized", false, "HTTP 401"},
		{"404 not found", http.StatusNotFound, "not found", false, "HTTP 404"},
		{"500 internal error", http.StatusInternalServerError, "boom", false, "HTTP 500"},
	}

	for _, tc := range cases {
		t.Run("emby/"+tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			adapter := NewEmbyAdapter(Config{URL: srv.URL, Token: "test-token"}, srv.Client())
			res := adapter.TestConnection(context.Background())
			if res.OK != tc.wantOK {
				t.Fatalf("TestConnection OK = %v, want %v (%+v)", res.OK, tc.wantOK, res)
			}
			if !strings.Contains(res.Error, tc.wantErrSub) {
				t.Fatalf("TestConnection Error = %q, want substring %q", res.Error, tc.wantErrSub)
			}
			if err := adapter.(*embyLikeAdapter).RefreshLibrary(context.Background()); err == nil || !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("RefreshLibrary err = %v, want substring %q", err, tc.wantErrSub)
			}
		})

		t.Run("jellyfin/"+tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			adapter := NewJellyfinAdapter(Config{URL: srv.URL, Token: "test-token"}, srv.Client())
			res := adapter.TestConnection(context.Background())
			if res.OK != tc.wantOK {
				t.Fatalf("TestConnection OK = %v, want %v (%+v)", res.OK, tc.wantOK, res)
			}
			if !strings.Contains(res.Error, tc.wantErrSub) {
				t.Fatalf("TestConnection Error = %q, want substring %q", res.Error, tc.wantErrSub)
			}
			if err := adapter.(*embyLikeAdapter).RefreshLibrary(context.Background()); err == nil || !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("RefreshLibrary err = %v, want substring %q", err, tc.wantErrSub)
			}
		})
	}
}
