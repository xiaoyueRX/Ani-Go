package notifier

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPushNotifier_GotifyPriority(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	pn := NewPushNotifier(PushGotify, srv.URL, "", "")
	if err := pn.Send(context.Background(), "新集更新", "第01集"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["title"] != "新集更新" || got["message"] != "第01集" {
		t.Fatalf("unexpected payload: %+v", got)
	}
	if pri, ok := got["priority"].(float64); !ok || int(pri) != 5 {
		t.Fatalf("expected gotify priority=5, got: %+v", got["priority"])
	}
}

func TestPushNotifier_BarkDeviceKey(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	pn := NewPushNotifier(PushBark, srv.URL, "bark-dev-key", "")
	if err := pn.Send(context.Background(), "标题", "内容"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["device_key"] != "bark-dev-key" || got["title"] != "标题" || got["body"] != "内容" {
		t.Fatalf("unexpected bark payload: %+v", got)
	}
}

func TestPushNotifier_HTTPStatusErrors(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusInternalServerError, http.StatusBadGateway} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
		}))
		pn := NewPushNotifier(PushGotify, srv.URL, "", "")
		err := pn.Send(context.Background(), "t", "m")
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "返回状态码") {
			t.Fatalf("expected error for HTTP %d, got: %v", code, err)
		}
	}
}

func TestPushNotifier_NtfyHeaders(t *testing.T) {
	var gotTitle, gotPriority, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTitle = r.Header.Get("Title")
		gotPriority = r.Header.Get("Priority")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	pn := NewPushNotifier(PushNtfy, srv.URL, "", "")
	if err := pn.Send(context.Background(), "AniGo Alert", "Episode 03 ready"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotTitle != "AniGo Alert" || gotPriority != "default" || gotBody != "Episode 03 ready" {
		t.Fatalf("unexpected ntfy request: title=%q priority=%q body=%q", gotTitle, gotPriority, gotBody)
	}
}
