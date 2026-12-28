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

func TestPhase42C_QBColdStartConnectionRefusedGraceAndExpiry(t *testing.T) {
	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	now := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	rt := &errRoundTripper{err: errors.New("dial tcp 127.0.0.1:18080: connect: connection refused")}
	qb := NewQBittorrent("http://127.0.0.1:18080", "user", "pass", "anime")
	qb.httpClient.Transport = rt
	qb.loginFailThreshold = 2
	qb.loginBaseCooldown = 20 * time.Second
	qb.loginMaxCooldown = 2 * time.Minute
	qb.loginNowFunc = func() time.Time { return now }
	qb.SetColdStartGrace(30 * time.Second)

	// Inside cold-start grace: repeated connection refused must NOT trip cooldown.
	for i := 0; i < 3; i++ {
		if err := qb.login(context.Background()); err == nil {
			t.Fatalf("attempt %d: expected connection refused error", i+1)
		}
		if errors.Is(qb.checkLoginCooldown(), ErrQBLoginCooldown) {
			t.Fatalf("attempt %d: must not enter cooldown during cold-start grace", i+1)
		}
		now = now.Add(5 * time.Second)
	}

	logs := buf.String()
	if strings.Count(logs, "冷启动缓冲期连接被拒绝") != 1 {
		t.Fatalf("expected exactly 1 calm cold-start grace log, got:\n%s", logs)
	}

	// After grace expires: sustained connection refused trips cooldown normally.
	now = now.Add(20 * time.Second) // elapsed = 35s > 30s
	if err := qb.login(context.Background()); err == nil {
		t.Fatal("expected error on 1st post-grace refused")
	}
	if err := qb.login(context.Background()); err == nil {
		t.Fatal("expected error on 2nd post-grace refused")
	}
	if err := qb.login(context.Background()); !errors.Is(err, ErrQBLoginCooldown) {
		t.Fatalf("expected ErrQBLoginCooldown after grace expiry, got %v", err)
	}
}

func (q *QBittorrent) checkLoginCooldown() error {
	q.loginMu.Lock()
	defer q.loginMu.Unlock()
	return q.checkLoginCooldownLocked(q.loginNow())
}
