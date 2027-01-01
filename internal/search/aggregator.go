package search

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
	"golang.org/x/sync/semaphore"
)

const (
	MaxResults    = maxResults
	searchWorkers = 4
	totalTimeout  = 30 * time.Second
	maxResults    = 60
)

// Aggregator performs every final search through real configured sources.
type Aggregator struct {
	source core.Source
	sem    *semaphore.Weighted
}

func NewAggregator(source core.Source) *Aggregator {
	return &Aggregator{source: source, sem: semaphore.NewWeighted(searchWorkers)}
}

type aggregateResult struct {
	items    []core.TorrentItem
	warnings []source.SourceWarning
	err      error
}

// AggregateSearch searches candidate terms concurrently through the source,
// normalizes titles for cross-source dedupe, filters sources, and caps at 60.
func (a *Aggregator) AggregateSearch(ctx context.Context, queries []string, allowedSources []string) ([]core.TorrentItem, error) {
	items, _, err := a.AggregateSearchWithWarnings(ctx, queries, allowedSources)
	return items, err
}

func canonicalSourceFilterKey(raw string) string {
	if canon, ok := source.CanonicalSourceKey(raw); ok {
		return canon
	}
	return strings.ToLower(strings.TrimSpace(raw))
}

// AggregateSearchWithWarnings behaves like AggregateSearch and also returns
// deduplicated per-source warnings when the underlying source reports partial failures.
func (a *Aggregator) AggregateSearchWithWarnings(ctx context.Context, queries []string, allowedSources []string) ([]core.TorrentItem, []source.SourceWarning, error) {
	type searchFilteredWithWarningsSource interface {
		SearchAnimeFilteredWithWarnings(ctx context.Context, title string, onlySources []string) ([]core.TorrentItem, []source.SourceWarning, error)
	}
	type searchWithWarningsSource interface {
		SearchAnimeWithWarnings(ctx context.Context, title string) ([]core.TorrentItem, []source.SourceWarning, error)
	}

	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()

	normalizedAllowed := make([]string, 0, len(allowedSources))
	sourceFilter := make(map[string]struct{}, len(allowedSources))
	for _, name := range allowedSources {
		key := canonicalSourceFilterKey(name)
		if key == "" {
			continue
		}
		if _, exists := sourceFilter[key]; exists {
			continue
		}
		sourceFilter[key] = struct{}{}
		normalizedAllowed = append(normalizedAllowed, key)
	}

	unique := dedupeStrings(queries)
	results := make(chan aggregateResult, len(unique))
	wg := sync.WaitGroup{}
	sfw, hasFilteredWarnings := a.source.(searchFilteredWithWarningsSource)
	sw, hasWarnings := a.source.(searchWithWarningsSource)

	go func() {
		for _, query := range unique {
			select {
			case <-ctx.Done():
			default:
			}
			if ctx.Err() != nil {
				break
			}
			if err := a.sem.Acquire(ctx, 1); err != nil {
				break
			}
			wg.Add(1)
			go func(query string) {
				defer wg.Done()
				defer a.sem.Release(1)
				if hasFilteredWarnings {
					items, warnings, err := sfw.SearchAnimeFilteredWithWarnings(ctx, query, normalizedAllowed)
					results <- aggregateResult{items: items, warnings: warnings, err: err}
					return
				}
				if hasWarnings {
					items, warnings, err := sw.SearchAnimeWithWarnings(ctx, query)
					results <- aggregateResult{items: items, warnings: warnings, err: err}
					return
				}
				items, err := a.source.SearchAnime(ctx, query)
				results <- aggregateResult{items: items, err: err}
			}(query)
		}
		wg.Wait()
		close(results)
	}()

	seen := make(map[string]struct{})
	seenWarnings := make(map[string]struct{})
	warnings := make([]source.SourceWarning, 0)
	items := make([]core.TorrentItem, 0, maxResults)
	var lastErr error
	for result := range results {
		for _, w := range result.warnings {
			wSrcKey := canonicalSourceFilterKey(w.Source)
			if len(sourceFilter) > 0 {
				if _, ok := sourceFilter[wSrcKey]; !ok {
					continue
				}
			}
			wKey := wSrcKey + "|" + strings.ToLower(strings.TrimSpace(w.Status))
			if _, ok := seenWarnings[wKey]; ok {
				continue
			}
			seenWarnings[wKey] = struct{}{}
			warnings = append(warnings, w)
		}
		if result.err != nil {
			lastErr = result.err
			continue
		}
		for _, item := range result.items {
			key := core.NormalizeTitle(item.Title)
			if _, ok := seen[key]; ok {
				continue
			}
			if len(sourceFilter) > 0 {
				if _, ok := sourceFilter[canonicalSourceFilterKey(item.SourceName)]; !ok {
					continue
				}
			}
			seen[key] = struct{}{}
			items = append(items, item)
			if len(items) == maxResults {
				return items, warnings, nil
			}
		}
	}
	if len(items) == 0 {
		return items, warnings, lastErr
	}
	return items, warnings, nil
}
