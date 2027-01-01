package source

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type phase83aRoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase83aRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPhase83A_FetchSubgroups_Distinguishes404From500(t *testing.T) {
	mkSrc := func(status int, mirrors []string) *MikanSource {
		src := NewMikanSource("mikan-primary.example", "", mirrors)
		client := &http.Client{
			Transport: phase83aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: status,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("not found")),
					Request:    r,
				}, nil
			}),
		}
		src.httpClient = client
		src.mirrorClient = client
		return src
	}

	// All mirrors return 404 -> ErrNotFound
	_, err := mkSrc(http.StatusNotFound, []string{"mikan-backup.example"}).FetchSubgroups(context.Background(), "3141")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for 404, got: %v", err)
	}

	// All mirrors return 500 -> NOT ErrNotFound
	_, err = mkSrc(http.StatusInternalServerError, nil).FetchSubgroups(context.Background(), "3141")
	if err == nil {
		t.Fatal("expected error for 500, got nil")
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatalf("did not expect ErrNotFound for 500, got: %v", err)
	}

	// Mixed 404 and 502 -> NOT ErrNotFound (avoid masking upstream outage as 404)
	mixed := NewMikanSource("mikan-primary.example", "", []string{"mikan-backup.example"})
	mixedClient := &http.Client{
		Transport: phase83aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			code := http.StatusNotFound
			if strings.Contains(r.URL.Host, "backup") {
				code = http.StatusBadGateway
			}
			return &http.Response{
				StatusCode: code,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("err")),
				Request:    r,
			}, nil
		}),
	}
	mixed.httpClient = mixedClient
	mixed.mirrorClient = mixedClient
	_, err = mixed.FetchSubgroups(context.Background(), "3141")
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("expected non-ErrNotFound error for mixed 404+502, got: %v", err)
	}

	// Reverse mixed order: 502 then 404 -> also NOT ErrNotFound
	mixedRev := NewMikanSource("mikan-primary.example", "", []string{"mikan-backup.example"})
	mixedRevClient := &http.Client{
		Transport: phase83aRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			code := http.StatusBadGateway
			if strings.Contains(r.URL.Host, "backup") {
				code = http.StatusNotFound
			}
			return &http.Response{
				StatusCode: code,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("err")),
				Request:    r,
			}, nil
		}),
	}
	mixedRev.SetHTTPClient(mixedRevClient)
	_, err = mixedRev.FetchSubgroups(context.Background(), "3141")
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("expected non-ErrNotFound error for mixed 502+404, got: %v", err)
	}
}
