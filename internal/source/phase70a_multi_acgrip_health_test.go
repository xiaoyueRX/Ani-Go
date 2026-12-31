package source

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestPhase70A_MultiSourceHealthDetectsDynamicCachedACGRIP(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	dynamicACG := NewACGRIPSource("dynamic-acgrip.invalid")
	dynamicACG.failureThreshold = 1
	dynamicACG.cooldownDuration = 3 * time.Minute
	dynamicACG.maxCooldownDuration = 10 * time.Minute
	dynamicACG.now = func() time.Time { return now }
	dynamicACG.httpClient = &http.Client{
		Transport: p39RoundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return nil, errors.New("net/http: TLS handshake timeout")
		}),
	}

	// 第一次失败触发熔断，第二次调用累加跳过计数
	if _, err := dynamicACG.SearchAnime(context.Background(), "frieren"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown on 1st failure, got %v", err)
	}
	if _, err := dynamicACG.SearchAnime(context.Background(), "frieren"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected fast-fail ErrSourceInCooldown, got %v", err)
	}

	// MultiSource 启动列表 ms.sources 中不包含 ACGRIP，仅动态挂载于 cachedACGRIP
	ms := NewMultiSource()
	ms.cacheMu.Lock()
	ms.cachedACGRIP = dynamicACG
	ms.cachedACGRIPKey = "dynamic-acgrip.invalid"
	ms.cacheMu.Unlock()

	snap := ms.AnimeToshoHealth()
	if !snap.ACGRIPCooldownActive {
		t.Fatalf("expected ACGRIPCooldownActive=true from cachedACGRIP, got %+v", snap)
	}
	if snap.ACGRIPCooldownRemainingSec <= 0 {
		t.Fatalf("expected ACGRIPCooldownRemainingSec > 0, got %+v", snap)
	}
	if snap.ACGRIPCooldownSkipped != 1 {
		t.Fatalf("expected ACGRIPCooldownSkipped=1, got %+v", snap)
	}
}
