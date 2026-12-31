package source

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type p74StubSource struct {
	name  string
	items []core.TorrentItem
	err   error
}

func (s *p74StubSource) Name() string { return s.name }
func (s *p74StubSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p74StubSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	return s.items, s.err
}
func (s *p74StubSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p74StubSource) IsAvailable(context.Context) bool { return true }

func TestPhase74A_LoadCustomPatternsFromSettingsReturnsSlotError(t *testing.T) {
	defer func() { _ = SetCustomRegexPatterns(nil) }()

	err := LoadCustomPatternsFromSettings(func(key string) (string, bool) {
		if key == "custom_regex_3" {
			return "[unclosed", true
		}
		return "", false
	})
	if err == nil {
		t.Fatal("expected compile error for invalid regex")
	}
	if !strings.Contains(err.Error(), "槽位 3") {
		t.Fatalf("expected error to include slot 3, got %q", err.Error())
	}

	err = LoadCustomPatternsFromSettings(func(key string) (string, bool) {
		if key == "custom_regex_5" {
			return `EP\d+`, true
		}
		return "", false
	})
	if err == nil {
		t.Fatal("expected error for regex missing capture group")
	}
	if !strings.Contains(err.Error(), "槽位 5") {
		t.Fatalf("expected error to include slot 5, got %q", err.Error())
	}
}

func TestPhase74A_SearchAnimeWithWarnings(t *testing.T) {
	okSrc := &p74StubSource{
		name: "Healthy",
		items: []core.TorrentItem{
			{Title: "Show EP01", URL: "magnet:?xt=urn:btih:1"},
		},
	}
	coolSrc := &p74StubSource{name: "CooldownSrc", err: ErrSourceInCooldown}
	timeoutSrc := &p74StubSource{name: "TimeoutSrc", err: context.DeadlineExceeded}
	errSrc := &p74StubSource{name: "BrokenSrc", err: errors.New("upstream 502")}

	ms := NewMultiSource(okSrc, coolSrc, timeoutSrc, errSrc)
	items, warnings, err := ms.SearchAnimeWithWarnings(context.Background(), "Show")
	if err != nil {
		t.Fatalf("expected partial success without error, got %v", err)
	}
	if len(items) != 1 || items[0].Title != "Show EP01" {
		t.Fatalf("unexpected items: %+v", items)
	}
	if len(warnings) != 3 {
		t.Fatalf("expected 3 warnings, got %d: %+v", len(warnings), warnings)
	}
	bySource := make(map[string]SourceWarning, len(warnings))
	for _, w := range warnings {
		bySource[w.Source] = w
	}
	if bySource["CooldownSrc"].Status != "cooldown" {
		t.Fatalf("expected cooldown status for CooldownSrc, got %+v", bySource["CooldownSrc"])
	}
	if bySource["TimeoutSrc"].Status != "timeout" {
		t.Fatalf("expected timeout status for TimeoutSrc, got %+v", bySource["TimeoutSrc"])
	}
	if bySource["BrokenSrc"].Status != "error" || !strings.Contains(bySource["BrokenSrc"].Error, "502") {
		t.Fatalf("expected error status for BrokenSrc, got %+v", bySource["BrokenSrc"])
	}
}
