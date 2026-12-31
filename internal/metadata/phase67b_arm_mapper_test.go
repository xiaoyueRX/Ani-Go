package metadata

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMapperQueryARMHaglundPrimaryAndFallback(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer primary.Close()

	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"themoviedb": 12345, "imdb": "tt1234567"}`))
	}))
	defer fallback.Close()

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	m := NewMapper(nil)
	m.armEndpoints = []string{
		primary.URL + "/api/v2/ids?source=bangumi&id=%s",
		fallback.URL + "/api/v1/relations/bgm/%s",
	}

	tmdbID, imdbID := m.queryARM(context.Background(), "424883")
	if tmdbID != "tv/12345" || imdbID != "tt1234567" {
		t.Fatalf("expected (tv/12345, tt1234567), got (%q, %q)", tmdbID, imdbID)
	}
	if !strings.Contains(logBuf.String(), "HTTP 502") {
		t.Fatalf("expected warning log for primary 502, got %q", logBuf.String())
	}
}
