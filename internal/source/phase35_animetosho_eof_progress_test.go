package source

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFuncP35 func(*http.Request) (*http.Response, error)

func (f roundTripFuncP35) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhase35C_AnimeToshoEOFProgressAndNoDoubleCooldownWarn(t *testing.T) {
	at := NewAnimeToshoSource("animetosho.p35.test")
	at.eofThreshold = 3
	at.cooldownDuration = 2 * time.Minute
	at.httpClient = &http.Client{
		Transport: roundTripFuncP35(func(r *http.Request) (*http.Response, error) {
			return nil, io.EOF
		}),
	}

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	_, err1 := at.FetchRSS(context.Background(), "https://animetosho.p35.test/rss2?q=test")
	if err1 == nil || !strings.Contains(err1.Error(), "(1/3)") || errors.Is(err1, ErrSourceInCooldown) {
		t.Fatalf("expected (1/3) progress error without cooldown, got: %v", err1)
	}

	_, err2 := at.FetchRSS(context.Background(), "https://animetosho.p35.test/rss2?q=test")
	if err2 == nil || !strings.Contains(err2.Error(), "(2/3)") || errors.Is(err2, ErrSourceInCooldown) {
		t.Fatalf("expected (2/3) progress error without cooldown, got: %v", err2)
	}

	_, err3 := at.FetchRSS(context.Background(), "https://animetosho.p35.test/rss2?q=test")
	if !errors.Is(err3, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown on 3rd EOF, got: %v", err3)
	}

	// Already in cooldown: calling recordResult again must not log a duplicate cooldown warning
	entered, _, _ := at.recordResult(io.EOF)
	if !entered {
		t.Fatal("expected recordResult to report already in cooldown")
	}
	if count := strings.Count(buf.String(), "进入冷却"); count != 1 {
		t.Fatalf("expected exactly 1 cooldown warning log, got %d:\n%s", count, buf.String())
	}
}
