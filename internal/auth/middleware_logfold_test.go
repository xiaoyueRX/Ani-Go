package auth

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthLogFolder_SameIPDifferentPortsConcurrentFold(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	folder := newAuthLogFolder(30 * time.Second)
	folder.nowFunc = func() time.Time { return now }

	var buf bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(orig)

	var emitted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		port := 50000 + i
		go func(p int) {
			defer wg.Done()
			addr := fmt.Sprintf("203.0.113.10:%d", p)
			ok, _ := folder.shouldLog(addr, "jwt_invalid")
			if ok {
				emitted.Add(1)
				log.Printf("emitted %s", addr)
			}
		}(port)
	}
	wg.Wait()

	if got := emitted.Load(); got != 1 {
		t.Fatalf("expected 5 concurrent same-IP requests to emit 1 log, got %d", got)
	}
}

func TestAuthLogFolder_DifferentIPsIndependent(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	folder := newAuthLogFolder(30 * time.Second)
	folder.nowFunc = func() time.Time { return now }

	ok1, s1 := folder.shouldLog("203.0.113.10:1234", "jwt_invalid")
	ok2, s2 := folder.shouldLog("203.0.113.11:5678", "jwt_invalid")
	ok3, s3 := folder.shouldLog("203.0.113.10:9999", "token_version_mismatch")
	if !ok1 || !ok2 || !ok3 || s1 != 0 || s2 != 0 || s3 != 0 {
		t.Fatalf("expected independent keys to all emit with 0 suppressed: (%v,%d) (%v,%d) (%v,%d)", ok1, s1, ok2, s2, ok3, s3)
	}
}

func TestAuthLogFolder_WindowExpiryResetsAndReportsCount(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	folder := newAuthLogFolder(30 * time.Second)
	folder.nowFunc = func() time.Time { return now }

	var buf bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(orig)

	folder.logFolded("198.51.100.7:1001", "jwt_invalid", "jwt fail %s", "198.51.100.7")
	folder.logFolded("198.51.100.7:1002", "jwt_invalid", "jwt fail %s", "198.51.100.7")
	folder.logFolded("198.51.100.7:1003", "jwt_invalid", "jwt fail %s", "198.51.100.7")
	if lines := strings.Count(buf.String(), "jwt fail"); lines != 1 {
		t.Fatalf("expected 1 emitted line within window, got %d: %s", lines, buf.String())
	}

	now = now.Add(31 * time.Second)
	folder.logFolded("198.51.100.7:1004", "jwt_invalid", "jwt fail %s", "198.51.100.7")
	out := buf.String()
	if lines := strings.Count(out, "jwt fail"); lines != 2 {
		t.Fatalf("expected 2 emitted lines after window expiry, got %d: %s", lines, out)
	}
	if !strings.Contains(out, "已折叠 2 次重复日志") {
		t.Fatalf("expected folded count 2 in recovery log, got: %s", out)
	}
}
