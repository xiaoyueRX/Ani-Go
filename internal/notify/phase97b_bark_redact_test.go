package notify

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type phase97BRoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase97BRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPhase97B_BarkSendRedactsDeviceKeyOnError(t *testing.T) {
	const secretKey = "bark-super-secret-device-key-97b"
	const pushURL = "https://bark.example.test/push"
	client := &http.Client{
		Transport: phase97BRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("dial failed for device_key=" + secretKey)
		}),
	}
	plugin := &barkPlugin{}
	err := plugin.Send(context.Background(), client, map[string]any{
		"push_url":   pushURL,
		"device_key": secretKey,
	}, Event{Type: "test", Title: "Hello", Message: "World"})
	if err == nil {
		t.Fatal("expected error from failing bark transport")
	}
	if strings.Contains(err.Error(), secretKey) {
		t.Fatalf("expected device_key redacted from error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "***") && !strings.Contains(err.Error(), "REDACTED") {
		t.Fatalf("expected redaction marker in error, got: %v", err)
	}
}
