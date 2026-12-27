package source

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type stubCoreSource struct {
	name  string
	items []core.TorrentItem
	err   error
	calls int
}

func (s *stubCoreSource) Name() string                  { return s.name }
func (s *stubCoreSource) IsAvailable(context.Context) bool { return true }
func (s *stubCoreSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return s.items, s.err
}
func (s *stubCoreSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	s.calls++
	return s.items, s.err
}
func (s *stubCoreSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	s.calls++
	return s.items, s.err
}

func TestMultiSource_PartialFailureEOFAndDedup(t *testing.T) {
	sErr := &stubCoreSource{name: "BrokenEOF", err: io.EOF}
	sCD := &stubCoreSource{name: "Cooldown", err: ErrSourceInCooldown}
	sOK1 := &stubCoreSource{
		name: "OK1",
		items: []core.TorrentItem{
			{Title: "Show A - 01", URL: "https://example.com/1"},
			{Title: "Show A - 02", URL: ""},
		},
	}
	sOK2 := &stubCoreSource{
		name: "OK2",
		items: []core.TorrentItem{
			{Title: "Show A - 01 (dup url)", URL: "https://example.com/1"},
			{Title: "Show A - 02", URL: ""},
			{Title: "Show A - 03", URL: "https://example.com/3"},
		},
	}

	ms := NewMultiSource(sErr, sCD, sOK1, sOK2)
	got, err := ms.SearchAnime(context.Background(), "Show A")
	if err != nil {
		t.Fatalf("expected partial failure degradation to succeed, got %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 deduplicated items, got %d: %+v", len(got), got)
	}

	// All failing returns last error.
	msFail := NewMultiSource(&stubCoreSource{name: "F1", err: errors.New("boom")})
	if _, err := msFail.SearchAnime(context.Background(), "Show A"); err == nil {
		t.Fatal("expected error when all sources fail")
	}
}

func TestMultiSource_SearchHistoryTitlesDedupAndFallback(t *testing.T) {
	var seen []string
	items, err := searchHistoryTitles(context.Background(), []string{
		"  ",
		"Frieren",
		"frieren",
		"Sousou no Frieren",
	}, func(_ context.Context, title string) ([]core.TorrentItem, error) {
		seen = append(seen, title)
		if title == "Frieren" {
			return nil, io.EOF
		}
		return []core.TorrentItem{{Title: "Sousou no Frieren - 01", URL: "https://example.com/f1"}}, nil
	})
	if err != nil {
		t.Fatalf("expected fallback title to succeed, got %v", err)
	}
	if len(seen) != 2 || seen[0] != "Frieren" || seen[1] != "Sousou no Frieren" {
		t.Fatalf("expected normalized title dedup, got seen=%v", seen)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
}

func TestMultiSource_AnimeToshoHealthSnapshot(t *testing.T) {
	var nilMS *MultiSource
	if h := nilMS.AnimeToshoHealth(); h.AnimeToshoCooldownActive || h.AnimeToshoCooldownRemainingSec != 0 {
		t.Fatalf("expected zero health snapshot on nil MultiSource, got %+v", h)
	}

	at := NewAnimeToshoSource("")
	ms := NewMultiSource(at)
	if h := ms.AnimeToshoHealth(); h.AnimeToshoCooldownActive || h.AnimeToshoCooldownSkipped != 0 {
		t.Fatalf("expected inactive health snapshot initially, got %+v", h)
	}

	at.mu.Lock()
	at.cooldownUntil = time.Now().Add(45 * time.Second)
	at.mu.Unlock()
	at.cooldownSkipped.Store(3)

	h := ms.AnimeToshoHealth()
	if !h.AnimeToshoCooldownActive || h.AnimeToshoCooldownRemainingSec <= 0 || h.AnimeToshoCooldownSkipped != 3 {
		t.Fatalf("expected active cooldown snapshot with skipped=3, got %+v", h)
	}
}
