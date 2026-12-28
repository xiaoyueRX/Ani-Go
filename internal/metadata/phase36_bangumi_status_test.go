package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase36_BGMCollectionStatusLabelAndErrorFormatting(t *testing.T) {
	if got := bgmCollectionStatusLabel(1); got != "想看(1)" {
		t.Fatalf("status 1 label = %q, want 想看(1)", got)
	}
	if got := bgmCollectionStatusLabel(3); got != "在看(3)" {
		t.Fatalf("status 3 label = %q, want 在看(3)", got)
	}
	if got := bgmCollectionStatusLabel(2); !strings.Contains(got, "2") {
		t.Fatalf("unexpected fallback label for status 2: %q", got)
	}

	t.Run("401_preserves_ErrBGMUnauthorized_and_includes_status_label", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		p := NewBGMTVProvider("invalid-token", []string{srv.URL})

		_, err := p.GetCollections(context.Background(), "tester")
		if err == nil {
			t.Fatal("expected error on 401")
		}
		if !errors.Is(err, ErrBGMUnauthorized) {
			t.Fatalf("expected errors.Is(err, ErrBGMUnauthorized), got %v", err)
		}
		if !strings.Contains(err.Error(), "想看(1)") {
			t.Fatalf("expected readable status label 想看(1) in error, got %q", err.Error())
		}
	})

	t.Run("500_on_status_3_includes_watching_label", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.RawQuery, "type=1") {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"total":0,"limit":30,"offset":0,"data":[]}`))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		p := NewBGMTVProvider("valid-token", []string{srv.URL})

		_, err := p.GetCollections(context.Background(), "tester")
		if err == nil {
			t.Fatal("expected error on HTTP 500 for status 3")
		}
		if !strings.Contains(err.Error(), "在看(3)") {
			t.Fatalf("expected readable status label 在看(3) in error, got %q", err.Error())
		}
	})
}
