package downloader

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPhase36_CooldownErrorMessagesCompactAndPreserveErrorsIs(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	qb := &QBittorrent{
		loginCooldownUntil: now.Add(30 * time.Second),
		loginNowFunc:       func() time.Time { return now },
		listCooldownUntil:  now.Add(45 * time.Second),
		listNowFunc:        func() time.Time { return now },
	}

	qb.loginMu.Lock()
	loginErr := qb.checkLoginCooldownLocked(now)
	qb.loginMu.Unlock()
	if loginErr == nil {
		t.Fatal("expected login cooldown error")
	}
	if !errors.Is(loginErr, ErrQBLoginCooldown) {
		t.Fatalf("expected errors.Is(loginErr, ErrQBLoginCooldown), got %v", loginErr)
	}
	msg := loginErr.Error()
	if strings.Contains(msg, "冷却熔断窗口") {
		t.Fatalf("login cooldown error should not contain redundant 冷却熔断窗口 phrase: %q", msg)
	}
	if !strings.Contains(msg, "stage=login") || !strings.Contains(msg, "已跳过 1 次") {
		t.Fatalf("unexpected login cooldown message format: %q", msg)
	}

	listErr := qb.checkListCooldown()
	if listErr == nil {
		t.Fatal("expected list cooldown error")
	}
	if !errors.Is(listErr, ErrQBListCooldown) {
		t.Fatalf("expected errors.Is(listErr, ErrQBListCooldown), got %v", listErr)
	}
	listMsg := listErr.Error()
	if strings.Contains(listMsg, "冷却熔断窗口") {
		t.Fatalf("list cooldown error should not contain redundant 冷却熔断窗口 phrase: %q", listMsg)
	}
	if !strings.Contains(listMsg, "stage=list") || !strings.Contains(listMsg, "已跳过 1 次") {
		t.Fatalf("unexpected list cooldown message format: %q", listMsg)
	}
}
