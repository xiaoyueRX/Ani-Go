package parser

import (
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestDailyQuotaGuardAndAIParserMethods(t *testing.T) {
	// Nil receiver guards
	var nilGuard *DailyQuotaGuard
	nilGuard.SetDailyLimit(5)
	nilGuard.Reset()
	if nilGuard.GetDailyLimit() != 0 || nilGuard.GetCurrentCount() != 0 {
		t.Fatal("expected zero values on nil DailyQuotaGuard")
	}

	var nilParser *AIParser
	nilParser.SetDailyLimit(5)
	if nilParser.GetDailyLimit() != 0 || nilParser.GetCurrentCount() != 0 || nilParser.QuotaGuard() != nil {
		t.Fatal("expected zero/nil values on nil AIParser")
	}

	// Non-nil DailyQuotaGuard + AIParser
	guard := NewDailyQuotaGuard(0) // falls back to default
	if guard.GetDailyLimit() != defaultAIDailyLimit {
		t.Fatalf("expected default limit %d, got %d", defaultAIDailyLimit, guard.GetDailyLimit())
	}

	p := NewAIParserWithQuota(nil, guard)
	if p.Name() != "ai" {
		t.Fatalf("expected parser name 'ai', got %q", p.Name())
	}
	if p.QuotaGuard() != guard {
		t.Fatal("expected QuotaGuard() to return injected guard")
	}

	p.SetDailyLimit(3)
	if p.GetDailyLimit() != 3 {
		t.Fatalf("expected limit 3, got %d", p.GetDailyLimit())
	}
	// Non-positive limit is ignored
	guard.SetDailyLimit(0)
	if guard.GetDailyLimit() != 3 {
		t.Fatalf("expected limit to stay 3 after non-positive SetDailyLimit, got %d", guard.GetDailyLimit())
	}

	count, ok := guard.CheckAndIncrement()
	if !ok || count != 1 || p.GetCurrentCount() != 1 {
		t.Fatalf("unexpected increment result: count=%d ok=%v parserCount=%d", count, ok, p.GetCurrentCount())
	}
	guard.Reset()
	if p.GetCurrentCount() != 0 {
		t.Fatalf("expected count 0 after Reset, got %d", p.GetCurrentCount())
	}
}

func TestValidEpisodeIdentity(t *testing.T) {
	cases := []struct {
		name   string
		season int
		number float32
		want   bool
	}{
		{"special season 0 valid", 0, 1, true},
		{"normal valid", 2, 12.5, true},
		{"negative season", -1, 1, false},
		{"season above max", maxSeasonNumber + 1, 1, false},
		{"zero episode", 1, 0, false},
		{"negative episode", 1, -1, false},
		{"episode above max", 1, maxEpisodeNumber + 1, false},
		{"boundary max valid", maxSeasonNumber, maxEpisodeNumber, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidEpisodeIdentity(tc.season, tc.number); got != tc.want {
				t.Fatalf("ValidEpisodeIdentity(%d, %g) = %v, want %v", tc.season, tc.number, got, tc.want)
			}
		})
	}
}

func TestIsBetterAirDateCandidate(t *testing.T) {
	// 1. numMatched wins
	if !isBetterAirDateCandidate(
		&airDateScoredCandidate{numMatched: true, idealDelta: 100},
		&airDateScoredCandidate{numMatched: false, idealDelta: 0},
	) {
		t.Fatal("expected numMatched candidate to win")
	}

	// 2. smaller idealDelta wins
	if !isBetterAirDateCandidate(
		&airDateScoredCandidate{numMatched: true, idealDelta: 1},
		&airDateScoredCandidate{numMatched: true, idealDelta: 5},
	) {
		t.Fatal("expected smaller idealDelta to win")
	}

	// 3. nonNegative wins tie on idealDelta
	if !isBetterAirDateCandidate(
		&airDateScoredCandidate{numMatched: true, idealDelta: 2, nonNegative: true, absDiff: 50},
		&airDateScoredCandidate{numMatched: true, idealDelta: 2, nonNegative: false, absDiff: 1},
	) {
		t.Fatal("expected nonNegative candidate to win")
	}

	// 4. smaller absDiff wins tie on nonNegative
	if !isBetterAirDateCandidate(
		&airDateScoredCandidate{numMatched: true, idealDelta: 2, nonNegative: true, absDiff: 1},
		&airDateScoredCandidate{numMatched: true, idealDelta: 2, nonNegative: true, absDiff: 3},
	) {
		t.Fatal("expected smaller absDiff to win")
	}

	// 5. smaller Season wins tie on absDiff
	if !isBetterAirDateCandidate(
		&airDateScoredCandidate{ep: core.Episode{Season: 1, Number: 10}, numMatched: true, idealDelta: 2, nonNegative: true, absDiff: 1},
		&airDateScoredCandidate{ep: core.Episode{Season: 2, Number: 1}, numMatched: true, idealDelta: 2, nonNegative: true, absDiff: 1},
	) {
		t.Fatal("expected smaller Season to win")
	}

	// 6. smaller Number wins final tie
	if !isBetterAirDateCandidate(
		&airDateScoredCandidate{ep: core.Episode{Season: 1, Number: 2}, numMatched: true, idealDelta: 2, nonNegative: true, absDiff: 1},
		&airDateScoredCandidate{ep: core.Episode{Season: 1, Number: 5}, numMatched: true, idealDelta: 2, nonNegative: true, absDiff: 1},
	) {
		t.Fatal("expected smaller Number to win")
	}
}
