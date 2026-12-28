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

type p42RoundTripFunc func(*http.Request) (*http.Response, error)

func (f p42RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhase42C_AnimeToshoFoldRoundSummaryOnCooldown(t *testing.T) {
	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	now := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	at := NewAnimeToshoSource("animetosho.phase42.test")
	at.eofThreshold = 2
	at.cooldownDuration = 2 * time.Minute
	at.retryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	at.sleepFn = func(context.Context, time.Duration) error { return nil }
	at.now = func() time.Time { return now }
	at.httpClient.Transport = p42RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, io.EOF
	})

	_, err := at.FetchRSS(context.Background(), "https://animetosho.phase42.test/rss2?q=a")
	if err == nil {
		t.Fatal("expected error on 1st FetchRSS EOF")
	}
	if at.IsInCooldown() {
		t.Fatal("should not enter cooldown after 1st EOF")
	}

	_, err = at.FetchRSS(context.Background(), "https://animetosho.phase42.test/rss2?q=b")
	if !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown on 2nd EOF, got %v", err)
	}

	logs := buf.String()
	if !strings.Contains(logs, "已折叠 4 次瞬态 EOF 重试") {
		t.Fatalf("expected cooldown summary with folded EOF retry count, got:\n%s", logs)
	}
	if strings.Count(logs, "RSS EOF 退避重试") != 1 {
		t.Fatalf("expected retry logs to fold to 1 line within window, got:\n%s", logs)
	}

	// Queries during cooldown are also folded.
	for i := 0; i < 3; i++ {
		_, _ = at.FetchRSS(context.Background(), "https://animetosho.phase42.test/rss2?q=c")
	}
	if strings.Count(buf.String(), "处于 EOF 冷却熔断中") != 1 {
		t.Fatalf("expected cooldown skip logs to fold to 1 line, got:\n%s", buf.String())
	}
}

func TestPhase42C_MultiSourceFoldsEOFWarnings(t *testing.T) {
	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	ms := NewMultiSource()
	ms.logSearchFailure("AnimeTosho", io.EOF)
	ms.logSearchFailure("AnimeTosho", io.EOF)
	ms.logSearchFailure("AnimeTosho", errors.New("unexpected EOF"))

	logs := buf.String()
	if strings.Count(logs, "资源站 [AnimeTosho] 搜索失败") != 1 {
		t.Fatalf("expected MultiSource to fold repeated EOF warnings to 1 line, got:\n%s", logs)
	}

	// Non-EOF errors are still logged immediately.
	ms.logSearchFailure("AnimeTosho", errors.New("HTTP 502"))
	if !strings.Contains(buf.String(), "HTTP 502") {
		t.Fatalf("expected non-EOF error to be logged immediately, got:\n%s", buf.String())
	}
}
