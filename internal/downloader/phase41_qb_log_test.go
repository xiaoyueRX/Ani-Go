package downloader

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"
)

func TestPhase41_QBStageListClassifiesConnectionRefusedVsTimeout(t *testing.T) {
	if got := classifyQBTransientFailureLabel(errors.New("dial tcp 127.0.0.1:8080: connect: connection refused"), "list"); got != "列表拉取连接被拒绝" {
		t.Fatalf("expected 列表拉取连接被拒绝, got %q", got)
	}
	if got := classifyQBTransientFailureLabel(context.DeadlineExceeded, "list"); got != "列表拉取超时" {
		t.Fatalf("expected 列表拉取超时, got %q", got)
	}
	if got := classifyQBTransientFailureLabel(errors.New("read tcp: connection reset by peer"), "list"); got != "列表拉取连接异常" {
		t.Fatalf("expected 列表拉取连接异常, got %q", got)
	}
	if got := classifyQBTransientFailureLabel(errors.New("dial tcp 127.0.0.1:8080: connect: connection refused"), "login"); got != "登录连接被拒绝" {
		t.Fatalf("expected 登录连接被拒绝, got %q", got)
	}
	if got := classifyQBTransientFailureLabel(errors.New("Client.Timeout exceeded"), "login"); got != "登录超时" {
		t.Fatalf("expected 登录超时, got %q", got)
	}
}

func TestPhase41_QBListConnectionRefusedLogAndCooldownErrorWrapping(t *testing.T) {
	now := time.Date(2026, 12, 28, 14, 0, 0, 0, time.UTC)
	rt := &errRoundTripper{err: errors.New("dial tcp 127.0.0.1:18080: connect: connection refused")}
	qb := NewQBittorrent("http://127.0.0.1:18080", "admin", "secret", "Ani-Go")
	qb.httpClient.Transport = rt
	qb.loggedIn = true
	qb.lastLogin = time.Now()
	qb.listRetryBackoff = time.Millisecond
	qb.listTimeoutThreshold = 2
	qb.listCooldownDuration = 30 * time.Second
	qb.listNowFunc = func() time.Time { return now }

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	// 第一次 List() 失败仅计 1 次，未触发 threshold=2 熔断
	_, err := qb.List(context.Background())
	if err == nil {
		t.Fatal("expected error from 1st List on connection refused")
	}
	if errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("1st List failure must not immediately trip threshold=2 cooldown, got %v", err)
	}
	// 第二次 List() 连续失败触发 threshold=2 冷却熔断
	_, err = qb.List(context.Background())
	if err == nil {
		t.Fatal("expected error from 2nd List on connection refused")
	}
	if !errors.Is(err, ErrQBListCooldown) {
		t.Fatalf("expected ErrQBListCooldown when cooldown trips, got %v", err)
	}
	if !strings.Contains(err.Error(), "stage=list") {
		t.Fatalf("expected stage=list in error, got %v", err)
	}

	logs := buf.String()
	if !strings.Contains(logs, "列表拉取连接被拒绝") {
		t.Fatalf("expected log to classify connection refused, got:\n%s", logs)
	}
	if strings.Contains(logs, "列表拉取超时") {
		t.Fatalf("connection refused must NOT be misreported as 列表拉取超时, got:\n%s", logs)
	}
}
