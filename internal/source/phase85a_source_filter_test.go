package source

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

type p85StubSource struct {
	name  string
	items []core.TorrentItem
	err   error
	calls int
}

func (s *p85StubSource) Name() string                  { return s.name }
func (s *p85StubSource) IsAvailable(context.Context) bool { return true }
func (s *p85StubSource) FetchRSS(context.Context, string) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p85StubSource) FetchHistory(context.Context, string, core.Filter) ([]core.TorrentItem, error) {
	return nil, nil
}
func (s *p85StubSource) SearchAnime(context.Context, string) ([]core.TorrentItem, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.items, nil
}

func TestPhase85A_ParseSourceFilter(t *testing.T) {
	tests := []struct {
		name    string
		inputs  []string
		want    []string
		wantErr bool
	}{
		{name: "empty", inputs: nil, want: nil},
		{name: "all", inputs: []string{"all"}, want: nil},
		{name: "single", inputs: []string{"mikan"}, want: []string{"mikan"}},
		{name: "aliases and dedupe", inputs: []string{"ACG.RIP, tosho, nyaa, acgrip"}, want: []string{"acgrip", "animetosho", "nyaa"}},
		{name: "repeated query values", inputs: []string{"mikan", "NYAA"}, want: []string{"mikan", "nyaa"}},
		{name: "invalid single", inputs: []string{"unknown_site"}, wantErr: true},
		{name: "mixed valid and invalid", inputs: []string{"mikan,bad_src"}, wantErr: true},
		{name: "only commas", inputs: []string{" , , "}, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSourceFilter(tc.inputs...)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %v, got nil", tc.inputs)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %v: %v", tc.inputs, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPhase85A_SearchAnimeFilteredWithWarnings(t *testing.T) {
	mikan := &p85StubSource{
		name:  "Mikan",
		items: []core.TorrentItem{{Title: "Mikan Ep1", URL: "https://example.com/m1", SourceName: "Mikan"}},
	}
	nyaa := &p85StubSource{
		name: "Nyaa",
		err:  errors.New("upstream 503"),
	}
	acgrip := &p85StubSource{
		name:  "ACG.RIP",
		items: []core.TorrentItem{{Title: "ACGRIP Ep1", URL: "https://example.com/a1", SourceName: "ACG.RIP"}},
	}

	ms := NewMultiSource(mikan, nyaa, acgrip)

	// 仅查询 Mikan 与 Nyaa，ACG.RIP 不应被调用，且 Nyaa 的错误告警必须保留
	items, warnings, err := ms.SearchAnimeFilteredWithWarnings(context.Background(), "Frieren", []string{"mikan", "nyaa"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(items) != 1 || items[0].SourceName != "Mikan" {
		t.Fatalf("unexpected items: %+v", items)
	}
	if mikan.calls != 1 || nyaa.calls != 1 || acgrip.calls != 0 {
		t.Fatalf("unexpected calls: mikan=%d nyaa=%d acgrip=%d", mikan.calls, nyaa.calls, acgrip.calls)
	}
	if len(warnings) != 1 || warnings[0].Source != "Nyaa" || warnings[0].Status != "error" {
		t.Fatalf("expected Nyaa warning, got %+v", warnings)
	}

	// 查询未配置源应返回 disabled 告警，不静默吞错
	items2, warnings2, err2 := ms.SearchAnimeFilteredWithWarnings(context.Background(), "Frieren", []string{"animetosho"})
	if err2 != nil {
		t.Fatalf("unexpected err2: %v", err2)
	}
	if len(items2) != 0 {
		t.Fatalf("expected empty items2, got %+v", items2)
	}
	if len(warnings2) != 1 || warnings2[0].Source != "animetosho" || warnings2[0].Status != "disabled" {
		t.Fatalf("expected disabled warning, got %+v", warnings2)
	}
}
