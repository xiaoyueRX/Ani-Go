package notifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPhase13WeChatTokenCacheAndRefreshRetry(t *testing.T) {
	var tokenCalls atomic.Int32
	var sendCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/token":
			n := tokenCalls.Add(1)
			tok := "tok-1"
			if n >= 2 {
				tok = "tok-2"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": tok,
				"expires_in":   7200,
			})
		case "/cgi-bin/message/custom/send":
			n := sendCalls.Add(1)
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 40014, "errmsg": "invalid token"})
				return
			}
			if n == 3 {
				_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 42001, "errmsg": "expired token"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "errmsg": "ok"})
		}
	}))
	defer srv.Close()

	n := NewWeChatNotifierWithParams("app", "secret", "user-1", "")
	n.BaseURL = srv.URL + "///"
	if got := n.apiBaseURL(); got != srv.URL {
		t.Fatalf("expected trimmed base URL %q, got %q", srv.URL, got)
	}

	// First send hits 40014 -> invalidates and refreshes once -> succeeds
	if err := n.Send(context.Background(), "Title", "Body"); err != nil {
		t.Fatalf("Send 40014 retry failed: %v", err)
	}
	if tokenCalls.Load() != 2 || sendCalls.Load() != 2 {
		t.Fatalf("expected token=2 send=2, got token=%d send=%d", tokenCalls.Load(), sendCalls.Load())
	}

	// Second send hits cached tok-2, encounters 42001 -> refreshes again and succeeds
	if err := n.Send(context.Background(), "Title2", "Body2"); err != nil {
		t.Fatalf("Send 42001 retry failed: %v", err)
	}
	if tokenCalls.Load() != 3 || sendCalls.Load() != 4 {
		t.Fatalf("expected token=3 send=4, got token=%d send=%d", tokenCalls.Load(), sendCalls.Load())
	}
}

func TestPhase13WebhookPayloadAndEscaping(t *testing.T) {
	title := `Ep "1" <New>`
	msg := "line1\nline2\\end"
	types := []WebhookType{WebhookDiscord, WebhookWecom, WebhookFeishu, WebhookDingTalk, WebhookGeneric}
	for _, wt := range types {
		w := NewWebhookNotifier("https://example.invalid/hook", wt)
		raw, err := w.buildPayload(title, msg)
		if err != nil {
			t.Fatalf("buildPayload %s failed: %v", wt, err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("buildPayload %s invalid JSON: %v (%s)", wt, err, string(raw))
		}
		if !strings.Contains(string(raw), `line1\nline2\\end`) {
			t.Fatalf("expected escaped message in %s payload: %s", wt, string(raw))
		}
	}
}

func TestPhase13PushoverNtfyAndSendJSONErrors(t *testing.T) {
	var lastTitle, lastPriority, lastBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ntfy":
			lastTitle = r.Header.Get("Title")
			lastPriority = r.Header.Get("Priority")
			w.WriteHeader(http.StatusOK)
		case "/pushover":
			var m map[string]string
			_ = json.NewDecoder(r.Body).Decode(&m)
			lastBody = m["token"] + ":" + m["user"]
			w.WriteHeader(http.StatusOK)
		case "/err400":
			w.WriteHeader(http.StatusBadRequest)
		case "/err500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}
	}))
	defer srv.Close()

	ntfy := NewPushNotifier(PushNtfy, srv.URL+"/ntfy", "", "")
	if err := ntfy.Send(context.Background(), "Alert", "Hello"); err != nil {
		t.Fatalf("ntfy send failed: %v", err)
	}
	if lastTitle != "Alert" || lastPriority != "default" {
		t.Fatalf("unexpected ntfy headers: title=%q priority=%q", lastTitle, lastPriority)
	}

	po := NewPushNotifier(PushPushover, srv.URL+"/pushover", "tok", "usr")
	if err := po.Send(context.Background(), "Alert", "Hello"); err != nil {
		t.Fatalf("pushover send failed: %v", err)
	}
	if lastBody != "tok:usr" {
		t.Fatalf("unexpected pushover creds payload: %q", lastBody)
	}

	err400 := NewPushNotifier(PushPushover, srv.URL+"/err400", "tok", "usr")
	if err := err400.Send(context.Background(), "A", "B"); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected 400 error, got %v", err)
	}
	err500 := NewPushNotifier(PushNtfy, srv.URL+"/err500", "", "")
	if err := err500.Send(context.Background(), "A", "B"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected 500 error, got %v", err)
	}

	slow := NewPushNotifier(PushGotify, srv.URL+"/slow", "tok", "")
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := slow.Send(ctx, "A", "B"); err == nil {
		t.Fatal("expected timeout error from sendJSON")
	}
}

func TestPhase13SignalRecipientsNormalizeAndEmptyReject(t *testing.T) {
	got := splitAndTrimRecipients(" +81001, , +81002 , +81001 ,  ")
	if len(got) != 2 || got[0] != "+81001" || got[1] != "+81002" {
		t.Fatalf("unexpected normalized recipients: %#v", got)
	}
	if empty := normalizeSignalRecipients([]string{"", "   "}); len(empty) != 0 {
		t.Fatalf("expected empty recipients, got %#v", empty)
	}

	s := NewSignalNotifierWithParams("http://127.0.0.1:8080", "+81000", []string{"  ", ""})
	if err := s.Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected error when recipients empty")
	}
}
