package notifier

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPhase58_WeChatInvalidateTokenAndExpiredCodes(t *testing.T) {
	for _, tc := range []struct {
		code int
		want bool
	}{
		{40001, true},
		{42001, true},
		{40014, true},
		{0, false},
		{40003, false},
		{50001, false},
	} {
		if got := isWeChatTokenExpiredCode(tc.code); got != tc.want {
			t.Fatalf("isWeChatTokenExpiredCode(%d) = %v, want %v", tc.code, got, tc.want)
		}
	}

	n := NewWeChatNotifierWithParams("app", "secret", "user", "")
	n.accessToken = "tok-current"
	n.tokenExpiry = time.Now().Add(time.Hour)
	n.invalidateToken("tok-other")
	if n.accessToken != "tok-current" {
		t.Fatalf("expected non-matching invalidateToken to preserve current token, got %q", n.accessToken)
	}
	n.invalidateToken("tok-current")
	if n.accessToken != "" || !n.tokenExpiry.IsZero() {
		t.Fatalf("expected matching invalidateToken to clear token and expiry")
	}

	var tokenCalls, sendCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/token":
			c := tokenCalls.Add(1)
			tok := "tok-1"
			if c > 1 {
				tok = "tok-2"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": tok, "expires_in": 7200})
		case "/cgi-bin/message/custom/send":
			c := sendCalls.Add(1)
			if c == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 42001, "errmsg": "expired"})
				return
			}
			if r.URL.Query().Get("access_token") != "tok-2" {
				t.Errorf("expected refreshed token tok-2, got %q", r.URL.Query().Get("access_token"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "errmsg": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	n.BaseURL = srv.URL
	n.httpClient = srv.Client()
	if err := n.Send(context.Background(), "title", "body"); err != nil {
		t.Fatalf("expected Send to refresh and succeed, got %v", err)
	}
	if tokenCalls.Load() != 2 || sendCalls.Load() != 2 {
		t.Fatalf("expected 2 token calls and 2 send calls, got token=%d send=%d", tokenCalls.Load(), sendCalls.Load())
	}
}

func TestPhase58_OneBotSendPrivateAndGroup(t *testing.T) {
	var seenPaths []string
	var failMode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPaths = append(seenPaths, r.URL.Path)
		switch failMode.Load() {
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
		case 2:
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "failed", "retcode": 100, "wording": "blocked"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "retcode": 0})
		}
	}))
	defer srv.Close()

	ob := NewOneBotNotifier(srv.URL, "tok", 12345, 67890)
	if err := ob.Send(context.Background(), "T", "M"); err != nil {
		t.Fatalf("expected private+group success, got %v", err)
	}
	if len(seenPaths) != 2 || seenPaths[0] != "/send_private_msg" || seenPaths[1] != "/send_group_msg" {
		t.Fatalf("unexpected paths: %v", seenPaths)
	}

	failMode.Store(1)
	if err := ob.sendPrivateMsg(context.Background(), 12345, "hi"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}

	failMode.Store(2)
	if err := ob.sendGroupMsg(context.Background(), 67890, "hi"); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("expected OneBot retcode error with wording, got %v", err)
	}

	emptyOB := NewOneBotNotifier(srv.URL, "", 0, 0)
	if err := emptyOB.Send(context.Background(), "T", "M"); err == nil {
		t.Fatalf("expected error when both userID and groupID are 0")
	}
}

func TestPhase58_PushoverAndNtfy(t *testing.T) {
	var poBody map[string]string
	var ntfyTitle, ntfyPriority, ntfyBody string
	var status atomic.Int32
	status.Store(http.StatusOK)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := int(status.Load()); code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/pushover") {
			_ = json.Unmarshal(raw, &poBody)
		} else {
			ntfyTitle = r.Header.Get("Title")
			ntfyPriority = r.Header.Get("Priority")
			ntfyBody = string(raw)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	po := NewPushNotifier(PushPushover, srv.URL+"/pushover", "app-tok", "user-key")
	if err := po.sendPushover(context.Background(), "Hello", "World"); err != nil {
		t.Fatalf("sendPushover failed: %v", err)
	}
	if poBody["token"] != "app-tok" || poBody["user"] != "user-key" || poBody["title"] != "Hello" || poBody["message"] != "World" {
		t.Fatalf("unexpected pushover payload: %#v", poBody)
	}

	ntfy := NewPushNotifier(PushNtfy, srv.URL+"/ntfy", "", "")
	if err := ntfy.sendNtfy(context.Background(), "Alert", "BodyText"); err != nil {
		t.Fatalf("sendNtfy failed: %v", err)
	}
	if ntfyTitle != "Alert" || ntfyPriority != "default" || ntfyBody != "BodyText" {
		t.Fatalf("unexpected ntfy request: title=%q priority=%q body=%q", ntfyTitle, ntfyPriority, ntfyBody)
	}

	status.Store(http.StatusBadGateway)
	if err := po.sendPushover(context.Background(), "H", "W"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected 502 from pushover, got %v", err)
	}
	if err := ntfy.sendNtfy(context.Background(), "H", "W"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected 502 from ntfy, got %v", err)
	}
}
