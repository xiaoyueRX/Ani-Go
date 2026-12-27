package notifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOneBotSend_HTTP200RetcodeNonZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","retcode":100,"msg":"bad request","wording":"param invalid"}`))
	}))
	defer srv.Close()

	ob := NewOneBotNotifier(srv.URL, "test-token", 123456, 0)
	err := ob.Send(context.Background(), "标题", "正文")
	if err == nil {
		t.Fatal("expected error for HTTP 200 with retcode != 0")
	}
	if !strings.Contains(err.Error(), "retcode=100") || !strings.Contains(err.Error(), "param invalid") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOneBotSend_HTTP200StatusFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"failed","retcode":0,"msg":"send blocked"}`))
	}))
	defer srv.Close()

	ob := NewOneBotNotifier(srv.URL, "", 0, 987654)
	err := ob.Send(context.Background(), "标题", "正文")
	if err == nil {
		t.Fatal("expected error for HTTP 200 with status=failed")
	}
	if !strings.Contains(err.Error(), "status=failed") || !strings.Contains(err.Error(), "send blocked") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOneBotSend_DualTargetPartialFailure(t *testing.T) {
	var privateHit, groupHit int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/send_private_msg":
			privateHit++
			_, _ = w.Write([]byte(`{"status":"ok","retcode":0,"data":{"message_id":1}}`))
		case "/send_group_msg":
			groupHit++
			_, _ = w.Write([]byte(`{"status":"failed","retcode":1400,"wording":"group muted"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ob := NewOneBotNotifier(srv.URL, "tok", 111, 222)
	err := ob.Send(context.Background(), "双投标题", "双投内容")
	if privateHit != 1 || groupHit != 1 {
		t.Fatalf("expected both endpoints called once, got private=%d group=%d", privateHit, groupHit)
	}
	if err == nil {
		t.Fatal("expected error when group target fails")
	}
	if !strings.Contains(err.Error(), "群聊失败") || !strings.Contains(err.Error(), "group muted") {
		t.Fatalf("expected group failure details, got: %v", err)
	}
	if strings.Contains(err.Error(), "私聊失败") {
		t.Fatalf("did not expect private failure, got: %v", err)
	}
}

func TestOneBotSend_NoTarget(t *testing.T) {
	ob := NewOneBotNotifier("http://127.0.0.1:1", "", 0, 0)
	err := ob.Send(context.Background(), "t", "m")
	if err == nil || !strings.Contains(err.Error(), "user_id") {
		t.Fatalf("expected missing target error, got: %v", err)
	}
}

func TestOneBotSend_Success(t *testing.T) {
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","retcode":0,"data":{"message_id":42}}`))
	}))
	defer srv.Close()

	ob := NewOneBotNotifier(srv.URL, "secret-token", 123, 0)
	if err := ob.Send(context.Background(), "ok", "msg"); err != nil {
		t.Fatalf("expected nil error on success, got: %v", err)
	}
	if authHeader != "Bearer secret-token" {
		t.Fatalf("expected bearer header, got: %q", authHeader)
	}
}
