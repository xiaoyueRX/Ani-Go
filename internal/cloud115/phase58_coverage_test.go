package cloud115

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	magnetlink "github.com/xiaoyueRX/Ani-Go/internal/magnet"
)

type roundTripFunc58 func(*http.Request) (*http.Response, error)

func (f roundTripFunc58) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhase58_CleanCloudPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"media/anime", "/media/anime"},
		{`media\anime\ep1.mkv`, "/media/anime/ep1.mkv"},
		{"/a/b/../c/./d/", "/a/c/d"},
		{"///", "/"},
	}
	for _, tc := range cases {
		if got := cleanCloudPath(tc.in); got != tc.want {
			t.Fatalf("cleanCloudPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPhase58_IsVideoFileName(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"ep01.mkv", true},
		{"EP02.MP4 ", true},
		{"movie.ts", true},
		{"subtitle.ass", false},
		{"noext", false},
		{"", false},
	} {
		if got := IsVideoFileName(tc.name); got != tc.want {
			t.Fatalf("IsVideoFileName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPhase58_MatchesReceipt(t *testing.T) {
	v1 := strings.Repeat("a", 40)
	v1Other := strings.Repeat("b", 40)
	want := magnetlink.Hashes{V1: v1}

	if matchesReceipt(want, "", "") {
		t.Fatal("empty received hash must fail")
	}
	if matchesReceipt(want, v1Other, "") {
		t.Fatal("mismatched v1 hash must fail")
	}
	if !matchesReceipt(want, v1, "") {
		t.Fatal("matching v1 with empty echoedURL must succeed")
	}
	if matchesReceipt(want, v1, "not-a-magnet") {
		t.Fatal("invalid echoedURL must fail")
	}
	if matchesReceipt(want, v1, "magnet:?xt=urn:btih:"+v1Other) {
		t.Fatal("echoedURL with mismatched v1 must fail")
	}
	if !matchesReceipt(want, v1, "magnet:?xt=urn:btih:"+v1) {
		t.Fatal("matching v1 and echoedURL must succeed")
	}
}

func TestPhase58_RequestOpenAndEnvelope(t *testing.T) {
	c := NewClient()
	if _, err := c.requestOpenEnvelope(context.Background(), "   ", http.MethodGet, "/open/test", nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for blank token, got %v", err)
	}
	if _, err := c.requestOpenEnvelope(context.Background(), "bad token", http.MethodGet, "/open/test", nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for token with space, got %v", err)
	}

	makeClient := func(code int, body string) *Client {
		cl := NewClient()
		cl.http = &http.Client{Transport: roundTripFunc58(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: code,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		})}
		return cl
	}

	if _, err := makeClient(http.StatusUnauthorized, `{}`).requestOpenEnvelope(context.Background(), "validtok", http.MethodGet, "/open/test", nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for 401, got %v", err)
	}
	if _, err := makeClient(http.StatusTooManyRequests, `{}`).requestOpenEnvelope(context.Background(), "validtok", http.MethodGet, "/open/test", nil); err == nil {
		t.Fatalf("expected error for 429")
	}
	if _, err := makeClient(http.StatusOK, `not-json`).requestOpen(context.Background(), "validtok", http.MethodGet, "/open/test", nil); err == nil {
		t.Fatalf("expected error for malformed JSON envelope")
	}
	data, err := makeClient(http.StatusOK, `{"state":true,"code":0,"message":"","data":{"ok":1}}`).requestOpen(context.Background(), "validtok", http.MethodGet, "/open/test", nil)
	if err != nil || !strings.Contains(string(data), `"ok":1`) {
		t.Fatalf("expected valid data envelope, got data=%s err=%v", string(data), err)
	}
}
