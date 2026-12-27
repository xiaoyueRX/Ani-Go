package parser

import (
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPhase13RegexSlotConcurrencyAndHelpers(t *testing.T) {
	defer ClearCustomRegexSlots()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = SetCustomRegexSlots([]string{`\[CustomEp-(\d+)\]`, ""})
				if idx%2 == 0 {
					ClearCustomRegexSlots()
				}
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				snap := snapshotCustomRegexSlots()
				for _, re := range snap {
					_ = re.FindStringSubmatch("[CustomEp-07]")
				}
			}
		}()
	}
	wg.Wait()

	// cleanTitle & stripEpisodeNoise
	if got := stripEpisodeNoise("[2024] [1080] [ABCD1234] S02 - 05"); strings.Contains(got, "1080") || strings.Contains(got, "ABCD1234") {
		t.Fatalf("expected noise stripped, got %q", got)
	}
	if got := cleanTitle("  【字幕组】 测试番剧 - 05  "); got == "" {
		t.Fatalf("expected non-empty cleaned title")
	}

	// parseValidEpisode boundaries
	validCases := []struct {
		raw  string
		want float32
		ok   bool
	}{
		{"0", 0, false},
		{"-3", 0, false},
		{"12.5", 12.5, true},
		{"2024", 0, false},
		{"1080", 0, false},
		{"99999", 0, false},
		{"07", 7, true},
	}
	for _, tc := range validCases {
		got, ok := parseValidEpisode(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseValidEpisode(%q) = (%v, %v), want (%v, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}

	// sanitizeControlRunes & truncateRunes with multi-byte UTF-8
	raw := "番剧\x00\u200B\x07标题日本語テスト"
	sanitized := sanitizeControlRunes(raw)
	if strings.ContainsRune(sanitized, 0) || strings.ContainsRune(sanitized, '\u200B') {
		t.Fatalf("control/zero-width runes not stripped: %q", sanitized)
	}
	truncated := truncateRunes("日本語タイトル测试番剧", 5)
	if !utf8.ValidString(truncated) || utf8.RuneCountInString(truncated) != 5 {
		t.Fatalf("unexpected UTF-8 truncation: %q (runes=%d)", truncated, utf8.RuneCountInString(truncated))
	}
}

func TestPhase13AirDateTimezoneWindowAndTieBreak(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	parsed, err := ParseAirDateInLocation("2026-12-28 09:00:00", jst)
	if err != nil {
		t.Fatalf("ParseAirDateInLocation failed: %v", err)
	}
	if parsed.Hour() != 0 || parsed.Location() != time.UTC {
		t.Fatalf("expected UTC 00:00, got %v", parsed)
	}

	baseAir := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	eps := []core.Episode{
		{Season: 1, Number: 1, AiredAt: baseAir},
		{Season: 1, Number: 2, AiredAt: baseAir.Add(1 * time.Hour)},
	}
	// Exactly at -beforeHours edge matches
	resEdge := MatchEpisodeByAirDateWithWindow(baseAir.Add(-6*time.Hour), "Show 01", eps, 6, 72)
	if !resEdge.Matched || resEdge.Episode != 1 {
		t.Fatalf("expected edge match on ep 1, got %+v", resEdge)
	}
	// Just outside -beforeHours edge does not match
	resOut := MatchEpisodeByAirDateWithWindow(baseAir.Add(-6*time.Hour-time.Minute), "Show 01", eps, 6, 72)
	if resOut.Matched {
		t.Fatalf("expected no match outside window, got %+v", resOut)
	}
	// Tie-break favors number match
	if !isCandidateNumberMatch(2, map[int]bool{2: true}, map[float32]bool{}) {
		t.Fatal("expected integer candidate match")
	}
	a := &airDateScoredCandidate{ep: core.Episode{Season: 1, Number: 2}, numMatched: true, idealDelta: 10}
	b := &airDateScoredCandidate{ep: core.Episode{Season: 1, Number: 1}, numMatched: false, idealDelta: 1}
	if !isBetterAirDateCandidate(a, b) {
		t.Fatal("expected numMatched candidate to win tie-break")
	}
}

func TestPhase13AIQuotaDateResetConcurrencyAndPrompt(t *testing.T) {
	guard := NewDailyQuotaGuard(5)
	guard.mu.Lock()
	guard.currentDate = "2000-01-01"
	guard.currentCount = 5
	guard.mu.Unlock()

	if count := guard.GetCurrentCount(); count != 0 {
		t.Fatalf("expected cross-day reset to 0, got %d", count)
	}

	var allowed int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := guard.CheckAndIncrement(); ok {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != 5 {
		t.Fatalf("expected exactly 5 requests allowed under concurrency, got %d", allowed)
	}

	longInput := sanitizeControlRunes(strings.Repeat("番剧\x00", 200))
	prompt := buildParsePrompt(truncateRunes(longInput, maxAIInputRunes))
	if strings.ContainsRune(prompt, 0) || !strings.Contains(prompt, "解析以下番剧管理指令") {
		t.Fatalf("unexpected prompt output")
	}
}
