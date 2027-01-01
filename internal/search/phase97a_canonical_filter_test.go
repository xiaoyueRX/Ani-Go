package search

import (
	"context"
	"reflect"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

type phase97aFilteredSourceStub struct {
	calledFiltered bool
	calledLegacy   bool
	gotOnlySources []string
	items          []core.TorrentItem
	warnings       []source.SourceWarning
}

func (s *phase97aFilteredSourceStub) Name() string                      { return "MultiSource" }
func (s *phase97aFilteredSourceStub) IsAvailable(context.Context) bool  { return true }
func (s *phase97aFilteredSourceStub) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *phase97aFilteredSourceStub) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *phase97aFilteredSourceStub) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	s.calledLegacy = true
	return s.items, nil
}
func (s *phase97aFilteredSourceStub) SearchAnimeFilteredWithWarnings(_ context.Context, _ string, onlySources []string) ([]core.TorrentItem, []source.SourceWarning, error) {
	s.calledFiltered = true
	s.gotOnlySources = append([]string(nil), onlySources...)
	return s.items, s.warnings, nil
}

func TestPhase97A_AggregateSearchWithWarnings_CanonicalSourceKeyAndPrefilter(t *testing.T) {
	stub := &phase97aFilteredSourceStub{
		items: []core.TorrentItem{
			{Title: "[Group] Show - 01 [1080p]", SourceName: "ACG.RIP"},
			{Title: "[Group] Other - 01 [1080p]", SourceName: "Mikan"},
		},
		warnings: []source.SourceWarning{
			{Source: "ACG.RIP", Status: "timeout", Error: "slow"},
			{Source: "Mikan", Status: "timeout", Error: "should be filtered"},
		},
	}

	agg := NewAggregator(stub)
	items, warnings, err := agg.AggregateSearchWithWarnings(context.Background(), []string{"Show"}, []string{"acgrip"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !stub.calledFiltered {
		t.Fatal("expected SearchAnimeFilteredWithWarnings to be called")
	}
	if stub.calledLegacy {
		t.Fatal("expected legacy SearchAnime not to be called")
	}
	if !reflect.DeepEqual(stub.gotOnlySources, []string{"acgrip"}) {
		t.Fatalf("expected prefiltered sources [acgrip], got %v", stub.gotOnlySources)
	}
	if len(items) != 1 || items[0].SourceName != "ACG.RIP" {
		t.Fatalf("expected only ACG.RIP item to survive canonical filtering, got %+v", items)
	}
	if len(warnings) != 1 || warnings[0].Source != "ACG.RIP" {
		t.Fatalf("expected only ACG.RIP warning to survive canonical filtering, got %+v", warnings)
	}
}
