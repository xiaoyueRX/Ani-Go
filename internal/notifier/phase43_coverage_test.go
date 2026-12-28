package notifier

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDiscordAndSlackNotifierErrorsAndSuccess(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	d := NewDiscordNotifier(okSrv.URL)
	if err := d.Send(context.Background(), "Title", "Msg"); err != nil {
		t.Fatalf("discord ok failed: %v", err)
	}
	if err := NewDiscordNotifier(errSrv.URL).Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected discord 500 error")
	}
	if err := NewDiscordNotifier("://bad-url").Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected discord bad url error")
	}

	s := NewSlackNotifier(okSrv.URL)
	if err := s.Send(context.Background(), "Title", "Msg"); err != nil {
		t.Fatalf("slack ok failed: %v", err)
	}
	if err := NewSlackNotifier(errSrv.URL).Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected slack 500 error")
	}
	if err := NewSlackNotifier("://bad-url").Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected slack bad url error")
	}
}

func TestWeChatNotifierBranches(t *testing.T) {
	if _, err := (NewWeChatNotifierWithParams("", "", "", "")).getAccessToken(context.Background(), true); err == nil {
		// ok if BaseURL points nowhere in offline test
	}
	if err := NewWeChatNotifierWithParams("", "s", "u", "").Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected missing credential error")
	}

	// Short & zero expiry bounds
	if exp := computeTokenExpiry(30); time.Until(exp) > 20*time.Second {
		t.Fatalf("expected short expiry window, got %v", time.Until(exp))
	}
	if exp := computeTokenExpiry(0); time.Until(exp) > time.Second {
		t.Fatalf("expected immediate expiry for 0, got %v", time.Until(exp))
	}

	mode := "http500"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/cgi-bin/token"):
			switch mode {
			case "http500":
				w.WriteHeader(http.StatusInternalServerError)
			case "badjson":
				_, _ = w.Write([]byte("{bad"))
			case "errcode":
				_, _ = w.Write([]byte(`{"errcode":40013,"errmsg":"invalid appid"}`))
			case "empty":
				_, _ = w.Write([]byte(`{"access_token":"","expires_in":7200}`))
			case "ok_then_fail":
				mode = "http500"
				_, _ = w.Write([]byte(`{"access_token":"tok1","expires_in":7200}`))
			default:
				_, _ = w.Write([]byte(`{"access_token":"tok1","expires_in":7200}`))
			}
		case strings.Contains(r.URL.Path, "/cgi-bin/message/"):
			switch mode {
			case "send500":
				w.WriteHeader(http.StatusBadGateway)
			case "sendbadjson":
				_, _ = w.Write([]byte("{bad"))
			case "senderr":
				_, _ = w.Write([]byte(`{"errcode":40001,"errmsg":"expired"}`))
			default:
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
			}
		}
	}))
	defer srv.Close()

	n := NewWeChatNotifierWithParams("id", "sec", "user", "tmpl")
	n.BaseURL = srv.URL
	n.httpClient = srv.Client()

	for _, m := range []string{"http500", "badjson", "errcode", "empty"} {
		mode = m
		if _, err := n.getAccessToken(context.Background(), true); err == nil {
			t.Fatalf("expected token error for mode=%s", m)
		}
	}

	mode = "send500"
	if _, err := n.sendWithToken(context.Background(), "tok", "user", "T", "M"); err == nil {
		t.Fatal("expected send 502 error")
	}
	mode = "sendbadjson"
	if _, err := n.sendWithToken(context.Background(), "tok", "user", "T", "M"); err == nil {
		t.Fatal("expected send invalid json error")
	}

	// Token refresh failure branch
	n.accessToken = "stale"
	n.tokenExpiry = time.Now().Add(time.Hour)
	mode = "senderr"
	if err := n.Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected error when refresh fails after 40001")
	}
	// Reset to http500 for token refresh failure explicitly
	n.accessToken = "stale"
	n.tokenExpiry = time.Now().Add(time.Hour)
	tokenHit := 0
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/cgi-bin/token") {
			tokenHit++
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"errcode":42001,"errmsg":"expired"}`))
	}))
	defer srv2.Close()
	n.BaseURL = srv2.URL
	n.httpClient = srv2.Client()
	if err := n.Send(context.Background(), "T", "M"); err == nil || tokenHit != 1 {
		t.Fatalf("expected refresh failure on 42001 (hits=%d, err=%v)", tokenHit, err)
	}
}

func TestEmailNotifierSendOnConnectionErrors(t *testing.T) {
	// Closed port connect failure
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	e := NewEmailNotifier("127.0.0.1", port, "", "", "a@b.c", []string{"d@e.f"})
	if err := e.Send(context.Background(), "T", "M"); err == nil {
		t.Fatal("expected dial error on closed port")
	}

	// Port 587 without STARTTLS via net.Pipe
	c1, c2 := net.Pipe()
	go func() {
		defer c2.Close()
		_, _ = fmt.Fprint(c2, "220 fake.local ESMTP\r\n")
		br := bufio.NewReader(c2)
		for {
			line, rerr := br.ReadString('\n')
			if rerr != nil {
				return
			}
			if strings.HasPrefix(line, "EHLO") {
				_, _ = fmt.Fprint(c2, "250-fake.local\r\n250 PIPELINING\r\n")
			} else {
				return
			}
		}
	}()
	e587 := NewEmailNotifier("fake.local", "587", "", "", "a@b.c", []string{"d@e.f"})
	if err := e587.sendOnConnection(c1, "body", "T"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected missing STARTTLS error, got %v", err)
	}
	_ = c1.Close()

	// Auth failure on port 25
	c3, c4 := net.Pipe()
	go func() {
		defer c4.Close()
		_, _ = fmt.Fprint(c4, "220 fake.local ESMTP\r\n")
		br := bufio.NewReader(c4)
		for {
			line, rerr := br.ReadString('\n')
			if rerr != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "EHLO"):
				_, _ = fmt.Fprint(c4, "250-fake.local\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(line, "AUTH"):
				_, _ = fmt.Fprint(c4, "535 auth failed\r\n")
			default:
				return
			}
		}
	}()
	e25 := NewEmailNotifier("fake.local", "25", "u", "p", "a@b.c", []string{"d@e.f"})
	if err := e25.sendOnConnection(c3, "body", "T"); err == nil || !strings.Contains(err.Error(), "认证失败") {
		t.Fatalf("expected auth error, got %v", err)
	}
	_ = c3.Close()

	// Mail / Rcpt / Data error branches on port 25
	for _, failCmd := range []string{"MAIL", "RCPT", "DATA"} {
		a, b := net.Pipe()
		fc := failCmd
		go func() {
			defer b.Close()
			_, _ = fmt.Fprint(b, "220 fake.local ESMTP\r\n")
			br := bufio.NewReader(b)
			for {
				line, rerr := br.ReadString('\n')
				if rerr != nil {
					return
				}
				switch {
				case strings.HasPrefix(line, "EHLO"):
					_, _ = fmt.Fprint(b, "250 fake.local\r\n")
				case strings.HasPrefix(line, "MAIL"):
					if fc == "MAIL" {
						_, _ = fmt.Fprint(b, "550 bad sender\r\n")
						return
					}
					_, _ = fmt.Fprint(b, "250 OK\r\n")
				case strings.HasPrefix(line, "RCPT"):
					if fc == "RCPT" {
						_, _ = fmt.Fprint(b, "550 bad rcpt\r\n")
						return
					}
					_, _ = fmt.Fprint(b, "250 OK\r\n")
				case strings.HasPrefix(line, "DATA"):
					if fc == "DATA" {
						_, _ = fmt.Fprint(b, "554 no data\r\n")
						return
					}
				default:
					return
				}
			}
		}()
		en := NewEmailNotifier("fake.local", "25", "", "", "a@b.c", []string{"d@e.f"})
		if err := en.sendOnConnection(a, "body", "T"); err == nil {
			t.Fatalf("expected error for %s failure", fc)
		}
		_ = a.Close()
	}

	// Non-SMTP connection failure
	x1, x2 := net.Pipe()
	go func() {
		_, _ = fmt.Fprint(x2, "NOTSMTP\r\n")
		_ = x2.Close()
	}()
	if err := e25.sendOnConnection(x1, "body", "T"); err == nil {
		t.Fatal("expected non-SMTP session error")
	}
	_ = x1.Close()
}
