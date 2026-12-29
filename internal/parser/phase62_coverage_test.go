package parser

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type fakeAIClient struct {
	available bool
	reply     string
	err       error
	calls     int
}

func (f *fakeAIClient) IsAvailable(context.Context) bool { return f.available }
func (f *fakeAIClient) Chat(context.Context, string, string) (string, error) {
	f.calls++
	return f.reply, f.err
}

type fakeInterceptor struct {
	name      string
	fn        func(context.Context, string, core.ParseResult) (core.ParseResult, error)
	willPanic bool
}

func (f fakeInterceptor) Name() string { return f.name }
func (f fakeInterceptor) InterceptParse(ctx context.Context, input string, current core.ParseResult) (core.ParseResult, error) {
	if f.willPanic {
		panic("boom interceptor")
	}
	return f.fn(ctx, input, current)
}

func TestPhase62TargetFunctions(t *testing.T) {
	t.Run("checkDateReset_and_CheckAndIncrement", func(t *testing.T) {
		var nilGuard *DailyQuotaGuard
		if cnt, ok := nilGuard.CheckAndIncrement(); cnt != 0 || !ok {
			t.Fatalf("nil guard should allow: cnt=%d ok=%v", cnt, ok)
		}
		nilGuard.Reset()

		g := NewDailyQuotaGuard(2)
		g.currentDate = "2000-01-01"
		g.currentCount = 99
		g.checkDateReset()
		if g.currentCount != 0 || g.currentDate != time.Now().Format("2006-01-02") {
			t.Fatalf("checkDateReset failed: date=%s count=%d", g.currentDate, g.currentCount)
		}

		if cnt, ok := g.CheckAndIncrement(); !ok || cnt != 1 {
			t.Fatalf("first increment: cnt=%d ok=%v", cnt, ok)
		}
		if cnt, ok := g.CheckAndIncrement(); !ok || cnt != 2 {
			t.Fatalf("second increment: cnt=%d ok=%v", cnt, ok)
		}
		if cnt, ok := g.CheckAndIncrement(); ok || cnt != 2 {
			t.Fatalf("third increment should hit limit: cnt=%d ok=%v", cnt, ok)
		}
		g.Reset()
		if g.GetCurrentCount() != 0 {
			t.Fatalf("Reset did not zero count")
		}
	})

	t.Run("extractAirDateCandidates", func(t *testing.T) {
		ints, halves := extractAirDateCandidates("[SubGroup] Test Anime (2024) - 05 [1080p][720p][2024-05-12].mkv")
		if ints[2024] || ints[1080] || ints[720] {
			t.Fatalf("year/resolution numbers should be excluded: %v", ints)
		}
		if !ints[5] {
			t.Fatalf("expected episode 5 in %v", ints)
		}
		if len(halves) != 0 {
			t.Fatalf("expected no decimal episodes, got %v", halves)
		}

		ints2, halves2 := extractAirDateCandidates("[Group] Special 2025 S02E12.5 360 480 1440")
		if ints2[2025] || ints2[360] || ints2[480] || ints2[1440] {
			t.Fatalf("noise numbers should be excluded: %v", ints2)
		}
		if !halves2[12.5] {
			t.Fatalf("expected decimal episode 12.5 in %v", halves2)
		}

		ints3, halves3 := extractAirDateCandidates("plain title without numbers")
		if len(ints3) != 0 || len(halves3) != 0 {
			t.Fatalf("expected empty maps, got ints=%v halves=%v", ints3, halves3)
		}
	})

	t.Run("silentDB", func(t *testing.T) {
		oldDB := database.DB
		t.Cleanup(func() { database.DB = oldDB })

		database.DB = nil
		if got := silentDB(); got != nil {
			t.Fatalf("expected nil when database.DB is nil")
		}

		if err := database.Init(":memory:"); err != nil {
			t.Fatalf("database.Init: %v", err)
		}
		if got := silentDB(); got == nil {
			t.Fatalf("expected non-nil silentDB session")
		}
	})

	t.Run("unambiguousSeason", func(t *testing.T) {
		cases := []struct {
			text      string
			minSeason int
			season    int
			explicit  bool
			ambiguous bool
		}{
			{"My Anime Season 2", 1, 2, true, false},
			{"My Anime 第3季", 1, 3, true, false},
			{"My Anime S02 vs S03", 1, 0, false, true},
			{"My Anime", 1, 0, false, false},
			{"My Anime Season 1", 2, 0, false, true},
		}
		for _, tc := range cases {
			s, exp, amb := unambiguousSeason(tc.text, tc.minSeason)
			if s != tc.season || exp != tc.explicit || amb != tc.ambiguous {
				t.Errorf("unambiguousSeason(%q, %d) = (%d,%v,%v), want (%d,%v,%v)",
					tc.text, tc.minSeason, s, exp, amb, tc.season, tc.explicit, tc.ambiguous)
			}
		}
	})
}

func TestPhase62AIAndCompositeParserBranches(t *testing.T) {
	ctx := context.Background()

	// Nil AIParser and unavailable client
	var nilAI *AIParser
	if nilAI.GetDailyLimit() != 0 || nilAI.GetCurrentCount() != 0 || nilAI.QuotaGuard() != nil {
		t.Fatal("nil AIParser accessors should return zero values")
	}
	nilAI.SetDailyLimit(5)
	if _, err := nilAI.Parse(ctx, "test"); err == nil {
		t.Fatal("nil AIParser.Parse should fail")
	}

	unavail := NewAIParserWithQuota(&fakeAIClient{available: false}, nil)
	if unavail.Name() != "ai" || unavail.GetDailyLimit() <= 0 || unavail.QuotaGuard() == nil {
		t.Fatal("unexpected NewAIParserWithQuota defaults")
	}
	unavail.SetDailyLimit(10)
	if unavail.GetDailyLimit() != 10 {
		t.Fatalf("SetDailyLimit failed: %d", unavail.GetDailyLimit())
	}

	// Canceled context
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := unavail.Parse(canceledCtx, "hello"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Empty sanitized input
	emptyClient := &fakeAIClient{available: true}
	emptyAI := NewAIParser(emptyClient)
	res, err := emptyAI.Parse(nil, " \x00\x07 ")
	if err != nil || res.Action != "subscribe" || emptyClient.calls != 0 {
		t.Fatalf("empty input should not invoke LLM: res=%+v err=%v calls=%d", res, err, emptyClient.calls)
	}

	// Quota exceeded
	tightGuard := NewDailyQuotaGuard(1)
	tightGuard.CheckAndIncrement()
	quotaAI := NewAIParserWithQuota(&fakeAIClient{available: true, reply: `{}`}, tightGuard)
	if _, err := quotaAI.Parse(ctx, "追番 芙莉莲"); !errors.Is(err, ErrAIQuotaExceeded) {
		t.Fatalf("expected ErrAIQuotaExceeded, got %v", err)
	}

	// Chat error
	errAI := NewAIParser(&fakeAIClient{available: true, err: errors.New("offline")})
	if _, err := errAI.Parse(ctx, "追番 芙莉莲"); err == nil {
		t.Fatal("expected chat error")
	}

	// Invalid JSON fallback
	badJSON := NewAIParser(&fakeAIClient{available: true, reply: "not json at all"})
	res, err = badJSON.Parse(ctx, "芙莉莲")
	if err != nil || res.Confidence != 0.2 || res.Action != "subscribe" {
		t.Fatalf("unexpected invalid JSON fallback: %+v err=%v", res, err)
	}

	// Action normalization, markdown fenced JSON, season clamping, confidence clamping, empty title guard
	actionCases := []struct {
		reply      string
		wantAction string
		wantSeason int
		wantConf   float64
	}{
		{"```json\n{\"action\":\"退订\",\"title\":\"芙莉莲\",\"season\":-5,\"confidence\":1.8}\n```", "unsubscribe", 1, 1.0},
		{"```JSON\n{\"action\":\"查看\",\"title\":\"\",\"season\":0,\"confidence\":0.9}\n```", "list", 0, 0.9},
		{"```\n{\"action\":\"搜索\",\"title\":\"鬼灭之刃\",\"season\":999,\"confidence\":-0.5}\n```", "search", 1, 0.0},
		{"{\"action\":\"unknown\",\"title\":\"\",\"season\":0,\"confidence\":0.8}", "subscribe", 1, 0.1},
	}
	for i, tc := range actionCases {
		ai := NewAIParser(&fakeAIClient{available: true, reply: tc.reply})
		got, err := ai.Parse(ctx, "测试输入")
		if err != nil {
			t.Fatalf("case %d error: %v", i, err)
		}
		if got.Action != tc.wantAction || got.Season != tc.wantSeason || math.Abs(got.Confidence-tc.wantConf) > 1e-6 {
			t.Errorf("case %d got (%s, S%d, %.2f), want (%s, S%d, %.2f)",
				i, got.Action, got.Season, got.Confidence, tc.wantAction, tc.wantSeason, tc.wantConf)
		}
	}

	// CompositeParser branches: nil receiver, canceled ctx, interceptor panic + AI fallback
	var nilCP *CompositeParser
	if _, err := nilCP.Parse(ctx, "abc"); err == nil {
		t.Fatal("nil CompositeParser should fail")
	}
	nilCP.AddInterceptor(nil)

	client := &fakeAIClient{
		available: true,
		reply:     `{"action":"list","title":"","season":0,"confidence":0.95}`,
	}
	cp := NewCompositeParser(client)
	if cp.Name() != "composite" {
		t.Fatalf("unexpected CompositeParser name: %s", cp.Name())
	}
	if _, err := cp.Parse(canceledCtx, "abc"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled error, got %v", err)
	}
	cp.AddInterceptor(fakeInterceptor{name: "panicker", willPanic: true})
	cp.AddInterceptor(fakeInterceptor{
		name: "lower",
		fn: func(_ context.Context, _ string, cur core.ParseResult) (core.ParseResult, error) {
			return cur, nil
		},
	})
	// Input "1080p" yields empty title from regex parser, triggering AI fallback
	cpRes, err := cp.Parse(nil, "1080p")
	if err != nil {
		t.Fatalf("CompositeParser.Parse error: %v", err)
	}
	if cpRes.Action != "list" || cpRes.Confidence < 0.9 {
		t.Fatalf("expected AI fallback list result, got %+v", cpRes)
	}

	// AI fallback error path
	cpErr := NewCompositeParser(&fakeAIClient{available: true, err: errors.New("ai down")})
	if _, err := cpErr.Parse(ctx, "1080p"); err != nil {
		t.Fatalf("CompositeParser should gracefully return regex result on AI error, got %v", err)
	}

	// Interceptor boosting confidence prevents AI fallback
	client2 := &fakeAIClient{available: true, err: errors.New("should not call")}
	cp2 := NewCompositeParser(client2)
	cp2.AddInterceptor(fakeInterceptor{
		name: "booster",
		fn: func(_ context.Context, _ string, cur core.ParseResult) (core.ParseResult, error) {
			cur.Title = "Boosted Anime"
			cur.Confidence = 0.95
			return cur, nil
		},
	})
	cpRes2, err := cp2.Parse(ctx, "1080p")
	if err != nil || cpRes2.Title != "Boosted Anime" || client2.calls != 0 {
		t.Fatalf("expected boosted result without AI call: %+v err=%v calls=%d", cpRes2, err, client2.calls)
	}

	// Regex & utility edge cases
	if got := truncateRunes("你好世界测试", 3); got != "你好世" {
		t.Fatalf("truncateRunes unexpected: %q", got)
	}
	if got := truncateRunes("abc", 0); got != "abc" {
		t.Fatalf("truncateRunes(0) unexpected: %q", got)
	}
}
