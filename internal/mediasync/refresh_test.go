package mediasync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTriggerLibraryRefresh(t *testing.T) {
	// Disabled adapter is a no-op
	triggered, err := TriggerLibraryRefresh(context.Background(), Config{Adapter: AdapterDisabled}, nil)
	if err != nil || triggered {
		t.Fatalf("disabled adapter got triggered=%v err=%v", triggered, err)
	}

	for _, kind := range []AdapterType{AdapterEmby, AdapterJellyfin} {
		var gotMethod, gotPath, gotToken string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			if kind == AdapterEmby {
				gotToken = r.Header.Get("X-Emby-Token")
			} else {
				gotToken = r.Header.Get("X-MediaBrowser-Token")
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		cfg := Config{Adapter: kind, URL: srv.URL, Token: "test-token"}
		ok, err := TriggerLibraryRefresh(context.Background(), cfg, srv.Client())
		srv.Close()
		if err != nil || !ok {
			t.Fatalf("%s refresh failed: ok=%v err=%v", kind, ok, err)
		}
		if gotMethod != http.MethodPost || gotPath != "/Library/Refresh" || gotToken != "test-token" {
			t.Fatalf("%s unexpected request: %s %s token=%q", kind, gotMethod, gotPath, gotToken)
		}
	}
}
