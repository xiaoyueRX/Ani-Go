package source

import (
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

func TestPhase86A_ParseMikanTitleCacheHitsAndInvalidation(t *testing.T) {
	parser.ClearCustomRegexSlots()
	parser.ResetCacheStats()
	t.Cleanup(func() {
		parser.ClearCustomRegexSlots()
		parser.ResetCacheStats()
	})

	raw := "[Lilith-Raws] Dungeon Meshi - 12 [Baha][WEB-DL][1080p][AVC AAC][CHT].mp4"

	first := ParseMikanTitle(raw)
	s1 := parser.GetCacheStats()
	if s1.Misses != 1 || s1.Hits != 0 {
		t.Fatalf("after 1st parse expected misses=1 hits=0, got %+v", s1)
	}

	second := ParseMikanTitle(raw)
	third := ParseMikanTitle(raw)
	s2 := parser.GetCacheStats()
	if s2.Hits != 2 || s2.Misses != 1 {
		t.Fatalf("after repeated parses expected hits=2 misses=1, got %+v", s2)
	}
	if second.Title != first.Title || second.Episode != first.Episode || second.Season != first.Season || third.Subgroup != first.Subgroup {
		t.Fatalf("cached parse mismatch: first=%+v second=%+v third=%+v", first, second, third)
	}

	// Updating custom regex slots must invalidate the in-memory parse cache.
	if err := SetCustomRegexPatterns([]string{`CUSTOM_EP_(\d+)`}); err != nil {
		t.Fatalf("SetCustomRegexPatterns failed: %v", err)
	}
	if parser.MemCacheLen() != 0 {
		t.Fatalf("expected mem cache invalidated after SetCustomRegexPatterns, len=%d", parser.MemCacheLen())
	}

	customTitle := "[TestSub] Special Show CUSTOM_EP_42 [1080p].mkv"
	parsedCustom := ParseMikanTitle(customTitle)
	if parsedCustom.Episode != 42 {
		t.Fatalf("expected custom regex episode 42, got %+v", parsedCustom)
	}
	_ = ParseMikanTitle(customTitle)
	s3 := parser.GetCacheStats()
	if s3.Hits < 3 {
		t.Fatalf("expected hits to continue rising (>=3), got %+v", s3)
	}
}

func TestPhase86A_GetCustomRegexPatternsNonNilWhenEmpty(t *testing.T) {
	parser.ClearCustomRegexSlots()
	t.Cleanup(parser.ClearCustomRegexSlots)

	got := GetCustomRegexPatterns()
	if got == nil {
		t.Fatal("expected non-nil empty slice from GetCustomRegexPatterns")
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 patterns, got %v", got)
	}
}
