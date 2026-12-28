package parser

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type panicInterceptor struct{}

func (panicInterceptor) Name() string { return "panic-test" }
func (panicInterceptor) InterceptParse(_ context.Context, _ string, _ core.ParseResult) (core.ParseResult, error) {
	panic("boom")
}

type boostInterceptor struct{}

func (boostInterceptor) Name() string { return "boost-test" }
func (boostInterceptor) InterceptParse(_ context.Context, _ string, res core.ParseResult) (core.ParseResult, error) {
	res.Title = "Boosted Show"
	res.Confidence = 0.99
	return res, nil
}

func TestPhase44_CompositeParser_EdgeCases(t *testing.T) {
	var nilParser *CompositeParser
	if _, err := nilParser.Parse(context.Background(), "x"); err == nil {
		t.Fatal("expected error for nil CompositeParser")
	}

	cp := NewCompositeParser(nil)
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := cp.Parse(cctx, "[Group] Show - 01 [1080p].mkv"); err == nil {
		t.Fatal("expected context canceled error")
	}

	cp.AddInterceptor(panicInterceptor{})
	cp.AddInterceptor(boostInterceptor{})
	res, err := cp.Parse(nil, "[Group] Show - 01 [1080p].mkv")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Title != "Boosted Show" || res.Confidence != 0.99 {
		t.Fatalf("expected boosted result after panic recovery, got %+v", res)
	}
}

func TestPhase44_MatchEpisodeByAirDateWithWindow_EdgeCases(t *testing.T) {
	now := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
	if r := MatchEpisodeByAirDateWithWindow(time.Time{}, "show 01", []core.Episode{{Number: 1, AiredAt: now}}, 12, 72); r.Matched {
		t.Fatal("expected no match for zero pubDate")
	}
	if r := MatchEpisodeByAirDateWithWindow(now, "show 01", nil, 12, 72); r.Matched {
		t.Fatal("expected no match for empty eps")
	}

	eps := []core.Episode{
		{Season: 1, Number: 1, AiredAt: time.Time{}},
		{Season: -1, Number: 2, AiredAt: now},
		{Season: 1, Number: 0, AiredAt: now},
		{Season: 1, Number: 3, AiredAt: now.Add(-6 * time.Hour)},
	}
	res := MatchEpisodeByAirDateWithWindow(now, "[Group] Test - 03 [1080p].mkv", eps, math.NaN(), math.Inf(1))
	if !res.Matched || res.Episode != 3 || res.Season != 1 || res.Confidence != 0.98 {
		t.Fatalf("expected exact match ep 3 with sanitized windows, got %+v", res)
	}
}
