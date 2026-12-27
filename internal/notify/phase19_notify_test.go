package notify

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type stubFailingPlugin struct {
	typeName string
	err      error
	calls    atomic.Int32
}

func (p *stubFailingPlugin) Type() string                  { return p.typeName }
func (p *stubFailingPlugin) Validate(map[string]any) error { return nil }
func (p *stubFailingPlugin) Send(context.Context, *http.Client, map[string]any, Event) error {
	p.calls.Add(1)
	return p.err
}

func TestPhase19_ChannelCRUDValidationAndTypeChangeDropsSecrets(t *testing.T) {
	db := openTestNotifyDB(t)
	bus := NewBus(db)
	ctx := context.Background()

	// CreateChannel validations
	if _, err := bus.CreateChannel(ctx, ChannelCreateInput{Name: "   ", Type: ChannelWebhook}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for empty name, got %v", err)
	}
	if _, err := bus.CreateChannel(ctx, ChannelCreateInput{Name: "X", Type: "unknown_type"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for unknown type, got %v", err)
	}
	if _, err := bus.CreateChannel(ctx, ChannelCreateInput{
		Name:   "BadEvent",
		Type:   ChannelWebhook,
		Config: map[string]any{"url": "https://example.com/hook"},
		Events: []string{"invalid.event"},
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid event, got %v", err)
	}

	// Event dedup & whitespace filtering + secret save
	ch, err := bus.CreateChannel(ctx, ChannelCreateInput{
		Name:   "SecretWebhook",
		Type:   ChannelWebhook,
		Config: map[string]any{"url": "https://example.com/hook", "secret": "super-secret-123"},
		Events: []string{"  ", EventMediaImported, EventMediaImported},
	})
	if err != nil {
		t.Fatalf("create webhook: %v", err)
	}
	if len(ch.Events) != 1 || ch.Events[0] != EventMediaImported {
		t.Fatalf("expected deduplicated events, got %v", ch.Events)
	}
	if len(ch.ConfiguredSecrets) == 0 {
		t.Fatalf("expected ConfiguredSecrets to include secret")
	}

	// Security boundary: switching Type must drop old channel secrets
	newType := ChannelWeCom
	updated, err := bus.UpdateChannel(ctx, ch.ID, ChannelUpdateInput{
		Type:   &newType,
		Config: map[string]any{"webhook_url": "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=new"},
	})
	if err != nil {
		t.Fatalf("update type switch: %v", err)
	}
	if updated.Type != ChannelWeCom {
		t.Fatalf("expected type wecom, got %q", updated.Type)
	}
	for _, s := range updated.ConfiguredSecrets {
		if s == "secret" {
			t.Fatalf("old webhook secret must NOT carry over after type change, got %v", updated.ConfiguredSecrets)
		}
	}

	// NotFound checks
	name := "Nope"
	if _, err := bus.UpdateChannel(ctx, 999999, ChannelUpdateInput{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on update, got %v", err)
	}
	if err := bus.DeleteChannel(ctx, 999999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on delete, got %v", err)
	}
}

func TestPhase19_DispatchChannelsIsolationAndEventFromCore(t *testing.T) {
	db := openTestNotifyDB(t)
	okPlugin := &stubFailingPlugin{typeName: "ok_stub"}
	failPlugin := &stubFailingPlugin{typeName: "fail_stub", err: errors.New("network timeout")}
	bus := NewBus(db, WithPlugin(okPlugin), WithPlugin(failPlugin))

	// Use real dispatchChannels with loadedChannel built from DB-style structs
	var lc []loadedChannel
	chOK := loadedChannel{
		cfg:    map[string]any{},
		events: []string{EventMediaImported},
	}
	chOK.model.ID = 1
	chOK.model.Name = "OK"
	chOK.model.Type = "ok_stub"

	chFail := loadedChannel{
		cfg:    map[string]any{},
		events: []string{EventMediaImported},
	}
	chFail.model.ID = 2
	chFail.model.Name = "Fail"
	chFail.model.Type = "fail_stub"

	chUnknown := loadedChannel{
		cfg:    map[string]any{},
		events: []string{EventMediaImported},
	}
	chUnknown.model.ID = 3
	chUnknown.model.Name = "Unknown"
	chUnknown.model.Type = "no_such_plugin"

	lc = append(lc, chOK, chFail, chUnknown)
	results := bus.dispatchChannels(context.Background(), lc, Event{Type: EventMediaImported, Title: "Test"})
	if len(results) != 3 {
		t.Fatalf("expected 3 delivery results, got %d", len(results))
	}
	if !results[0].Success {
		t.Fatalf("expected ok_stub to succeed despite sibling failure: %+v", results[0])
	}
	if results[1].Success || !strings.Contains(results[1].Error, "network timeout") {
		t.Fatalf("expected fail_stub failure, got %+v", results[1])
	}
	if results[2].Success {
		t.Fatalf("expected unknown plugin to fail cleanly, got %+v", results[2])
	}

	// eventFromCore tolerates varied field types
	ev := eventFromCore(EventMediaImported, core.Event{
		Type: EventMediaImported,
		Payload: map[string]any{
			"title":   12345,
			"message": true,
			"meta":    map[string]any{"count": 2},
		},
	})
	if ev.Type != EventMediaImported || ev.Title == "" {
		t.Fatalf("unexpected eventFromCore result: %+v", ev)
	}
}

func TestPhase19_ValidateHTTPURLSSRFAndSanitizeErrorAndDoJSONPost(t *testing.T) {
	blocked := []string{
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[fe80::1]/secret",
		"ftp://example.com/file",
		"file:///etc/passwd",
		"javascript:alert(1)",
	}
	for _, u := range blocked {
		if err := validateHTTPURL(u, "url"); err == nil {
			t.Fatalf("expected SSRF/scheme block for %q", u)
		}
	}
	if err := validateHTTPURL("https://example.com/webhook", "url"); err != nil {
		t.Fatalf("expected valid https url to pass, got %v", err)
	}

	// sanitizeError redacts multiple secrets
	sanitized := sanitizeError(errors.New("failed with tok-aaa and key-bbb"), "tok-aaa", "key-bbb")
	if strings.Contains(sanitized.Error(), "tok-aaa") || strings.Contains(sanitized.Error(), "key-bbb") {
		t.Fatalf("expected secrets redacted, got %q", sanitized.Error())
	}

	// doJSONPost redacts secret from non-2xx response body
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`upstream rejected bearer SECRET_TOKEN_XYZ`))
	}))
	defer srv.Close()

	status, respBody, err := doJSONPost(context.Background(), srv.Client(), srv.URL, []byte(`{}`), nil, "SECRET_TOKEN_XYZ")
	if err != nil || status != http.StatusBadGateway || strings.Contains(string(respBody), "SECRET_TOKEN_XYZ") || !strings.Contains(string(respBody), "[REDACTED]") {
		t.Fatalf("expected 502 redacted body from doJSONPost, got status=%d err=%v body=%q", status, err, string(respBody))
	}
	wh := &webhookPlugin{}
	sendErr := wh.Send(context.Background(), srv.Client(), map[string]any{"url": srv.URL, "secret": "SECRET_TOKEN_XYZ"}, Event{Type: EventMediaImported, Title: "Test"})
	if sendErr == nil {
		t.Fatal("expected non-nil error")
	}
	if strings.Contains(sendErr.Error(), "SECRET_TOKEN_XYZ") {
		t.Fatalf("expected webhookPlugin.Send non-2xx error with secret redacted, got %v", sendErr)
	}
}
