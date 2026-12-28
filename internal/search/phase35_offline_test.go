package search

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type stubSearchSourceP35 struct {
	core.Source
	fn func(ctx context.Context, query string) ([]core.TorrentItem, error)
}

func (s *stubSearchSourceP35) SearchAnime(ctx context.Context, query string) ([]core.TorrentItem, error) {
	return s.fn(ctx, query)
}

func TestPhase35_ParseQueriesCleanAndUnquote(t *testing.T) {
	// Standard JSON
	if got := parseQueries(`{"queries":["Frieren","葬送のフリーレン","frieren"," "]}`); len(got) != 2 {
		t.Fatalf("expected 2 cleaned queries, got %v", got)
	}

	// Embedded valid array inside markdown/prose
	if got := parseQueries("Here you go:\n{\"queries\": [\"A\", \"B\", \"a\"]}\nthanks"); len(got) != 2 {
		t.Fatalf("expected embedded array parse, got %v", got)
	}

	// Malformed array (trailing comma) -> regex fallback + jsonUnquote
	malformed := `prefix "queries": ["Steins;Gate", "命运\"石之门\"", ] suffix`
	got := parseQueries(malformed)
	if len(got) != 2 || got[1] != `命运"石之门"` {
		t.Fatalf("expected regex fallback + jsonUnquote, got %v", got)
	}

	// No match
	if got := parseQueries("no json at all"); got != nil {
		t.Fatalf("expected nil for unparseable text, got %v", got)
	}

	// cleanQueries cap at maxQueries (6)
	many := []string{"q1", " q2 ", "", "q3", "q4", "q5", "q6", "q7", "q8"}
	cleaned := cleanQueries(many)
	if len(cleaned) != maxQueries {
		t.Fatalf("expected %d queries, got %d (%v)", maxQueries, len(cleaned), cleaned)
	}

	// jsonUnquote direct tests
	if s, err := jsonUnquote(`hello\nworld`); err != nil || s != "hello\nworld" {
		t.Fatalf("jsonUnquote valid failed: %q err=%v", s, err)
	}
	if _, err := jsonUnquote(`\xinvalid`); err == nil {
		t.Fatal("expected jsonUnquote error on invalid escape")
	}
}

func TestPhase35_AggregateSearchFilterCapAndErrors(t *testing.T) {
	// 1. Source filter + dedupe + partial error ignored when items exist
	agg := NewAggregator(&stubSearchSourceP35{
		fn: func(_ context.Context, query string) ([]core.TorrentItem, error) {
			if query == "bad" {
				return nil, errors.New("boom")
			}
			return []core.TorrentItem{
				{Title: "[Sub] Anime - 01", SourceName: "Mikan"},
				{Title: "[Sub] Anime - 01", SourceName: "Mikan"},
				{Title: "[Sub] Anime - 02", SourceName: "Nyaa"},
			}, nil
		},
	})

	items, err := agg.AggregateSearch(context.Background(), []string{"good", "bad", "GOOD"}, []string{"mikan"})
	if err != nil || len(items) != 1 || items[0].SourceName != "Mikan" {
		t.Fatalf("expected 1 filtered Mikan item, got %+v err=%v", items, err)
	}

	// 2. All queries fail -> returns lastErr
	failAgg := NewAggregator(&stubSearchSourceP35{
		fn: func(_ context.Context, _ string) ([]core.TorrentItem, error) {
			return nil, errors.New("all failed")
		},
	})
	items, err = failAgg.AggregateSearch(context.Background(), []string{"q1"}, nil)
	if err == nil || len(items) != 0 {
		t.Fatalf("expected error with 0 items, got %d err=%v", len(items), err)
	}

	// 3. Cap at maxResults (60)
	manyAgg := NewAggregator(&stubSearchSourceP35{
		fn: func(_ context.Context, query string) ([]core.TorrentItem, error) {
			out := make([]core.TorrentItem, 0, 70)
			for i := 0; i < 70; i++ {
				out = append(out, core.TorrentItem{
					Title:      fmt.Sprintf("[Sub] %s Episode %03d", query, i),
					SourceName: "Mikan",
				})
			}
			return out, nil
		},
	})
	items, err = manyAgg.AggregateSearch(context.Background(), []string{"cap"}, nil)
	if err != nil || len(items) != MaxResults {
		t.Fatalf("expected %d capped items, got %d err=%v", MaxResults, len(items), err)
	}

	// 4. Cancelled context exits cleanly
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = manyAgg.AggregateSearch(cctx, []string{"q1", "q2"}, nil)
}
