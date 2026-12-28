package notifier

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase44_SignalSend_EdgeCases(t *testing.T) {
	s := &SignalNotifier{}
	if err := s.Send(context.Background(), "t", "m"); err == nil {
		t.Fatal("expected error for incomplete signal config")
	}
	s = &SignalNotifier{APIURL: "ftp://bad.invalid", Sender: "+1000", Recipients: []string{"+2000"}}
	if err := s.Send(context.Background(), "t", "m"); err == nil {
		t.Fatal("expected error for invalid scheme")
	}
	mode := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case 0:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("bad recipient"))
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusCreated)
		}
	}))
	defer srv.Close()

	s = &SignalNotifier{APIURL: srv.URL, Sender: "+1000", Recipients: []string{"+2000"}, httpClient: srv.Client()}
	if s.Name() != "Signal" {
		t.Fatalf("unexpected name: %s", s.Name())
	}
	if err := s.Send(context.Background(), "", "hello"); err == nil || !strings.Contains(err.Error(), "bad recipient") {
		t.Fatalf("expected snippet error, got %v", err)
	}
	mode = 1
	if err := s.Send(context.Background(), "title", "hello"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected 500 error, got %v", err)
	}
	mode = 2
	if err := s.Send(context.Background(), "title", "hello"); err != nil {
		t.Fatalf("expected success on 201, got %v", err)
	}
}

func TestPhase44_OneBotCallAPI_EdgeCases(t *testing.T) {
	mode := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case 0:
			w.WriteHeader(http.StatusInternalServerError)
		case 1:
			_, _ = w.Write([]byte(`{"status":"failed","retcode":100,"wording":"denied"}`))
		case 2:
			_, _ = w.Write([]byte(`{"status":"ok","retcode":101,"msg":"bad param"}`))
		case 3:
			_, _ = w.Write([]byte(`{"status":"failed","retcode":102}`))
		case 4:
			_, _ = w.Write([]byte(`not-json`))
		default:
			_, _ = w.Write([]byte(`{"status":"ok","retcode":0}`))
		}
	}))
	defer srv.Close()

	ob := &OneBotNotifier{host: srv.URL, token: "tok", httpClient: srv.Client()}
	if err := ob.callAPI(context.Background(), "/send_private_msg", map[string]interface{}{"x": 1}); err == nil {
		t.Fatal("expected HTTP 500 error")
	}
	mode = 1
	if err := ob.callAPI(context.Background(), "/send_private_msg", nil); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("expected wording error, got %v", err)
	}
	mode = 2
	if err := ob.callAPI(context.Background(), "/send_private_msg", nil); err == nil || !strings.Contains(err.Error(), "bad param") {
		t.Fatalf("expected msg error, got %v", err)
	}
	mode = 3
	if err := ob.callAPI(context.Background(), "/send_private_msg", nil); err == nil || !strings.Contains(err.Error(), "102") {
		t.Fatalf("expected retcode error, got %v", err)
	}
	mode = 4
	if err := ob.callAPI(context.Background(), "/send_private_msg", nil); err != nil {
		t.Fatalf("expected non-json 200 to pass, got %v", err)
	}
	mode = 5
	if err := ob.callAPI(context.Background(), "/send_private_msg", nil); err != nil {
		t.Fatalf("expected ok 200 to pass, got %v", err)
	}
}
