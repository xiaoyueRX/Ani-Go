package source

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestSearchHistoryTitlesShortCircuitsOnCooldown(t *testing.T) {
	t.Run("first title cooldown returns err immediately", func(t *testing.T) {
		calls := 0
		items, err := searchHistoryTitles(context.Background(), []string{"Title A", "Title B", "Title C"}, func(_ context.Context, _ string) ([]core.TorrentItem, error) {
			calls++
			return nil, fmt.Errorf("wrapped: %w", ErrSourceInCooldown)
		})
		if calls != 1 {
			t.Fatalf("search calls = %d, want 1", calls)
		}
		if items != nil {
			t.Fatalf("items = %v, want nil", items)
		}
		if !errors.Is(err, ErrSourceInCooldown) {
			t.Fatalf("err = %v, want ErrSourceInCooldown", err)
		}
	})

	t.Run("cooldown after prior empty success returns nil nil", func(t *testing.T) {
		calls := 0
		items, err := searchHistoryTitles(context.Background(), []string{"Title A", "Title B", "Title C"}, func(_ context.Context, title string) ([]core.TorrentItem, error) {
			calls++
			if title == "Title A" {
				return nil, nil
			}
			return nil, ErrSourceInCooldown
		})
		if calls != 2 {
			t.Fatalf("search calls = %d, want 2", calls)
		}
		if items != nil || err != nil {
			t.Fatalf("got (%v, %v), want (nil, nil)", items, err)
		}
	})
}
