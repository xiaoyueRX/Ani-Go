package source

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestLRUCache_ConcurrentHitsMissesAndEviction(t *testing.T) {
	c := newLRUCache(8)
	c.Set("hot", cacheEntry{
		items:     []core.TorrentItem{{Title: "Hot Anime"}},
		expiresAt: time.Now().Add(time.Minute),
	})
	c.Set("expired", cacheEntry{
		items:     []core.TorrentItem{{Title: "Expired"}},
		expiresAt: time.Now().Add(-time.Second),
	})

	// 1 expired miss
	if _, ok := c.Get("expired"); ok {
		t.Fatal("expected expired entry to miss")
	}

	const goroutines = 8
	const iters = 50
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				if _, ok := c.Get("hot"); !ok {
					t.Errorf("expected hot key hit")
				}
				_, _ = c.Get(fmt.Sprintf("missing-%d-%d", id, i))
			}
		}(g)
	}
	wg.Wait()

	hits, misses, entries := c.stats()
	wantHits := uint64(goroutines * iters)
	wantMisses := uint64(1 + goroutines*iters)
	if hits != wantHits {
		t.Fatalf("expected %d hits, got %d", wantHits, hits)
	}
	if misses != wantMisses {
		t.Fatalf("expected %d misses, got %d", wantMisses, misses)
	}
	if entries != 1 {
		t.Fatalf("expected 1 live entry, got %d", entries)
	}

	// Eviction beyond maxSize
	for i := 0; i < 12; i++ {
		c.Set(fmt.Sprintf("k-%d", i), cacheEntry{expiresAt: time.Now().Add(time.Minute)})
	}
	_, _, entries = c.stats()
	if entries != 8 {
		t.Fatalf("expected maxSize=8 entries after eviction, got %d", entries)
	}
}

func TestBoundedTTLCache_ConcurrentHitsMisses(t *testing.T) {
	c := newBoundedTTLCache[[]SubgroupInfo](4, time.Minute)
	c.set("sub-1", []SubgroupInfo{{Name: "LoliHouse"}})

	const goroutines = 6
	const iters = 40
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				if _, ok := c.get("sub-1"); !ok {
					t.Errorf("expected sub-1 hit")
				}
				_, _ = c.get(fmt.Sprintf("absent-%d-%d", id, i))
			}
		}(g)
	}
	wg.Wait()

	hits, misses, entries := c.stats()
	want := uint64(goroutines * iters)
	if hits != want || misses != want || entries != 1 {
		t.Fatalf("unexpected boundedTTLCache stats: hits=%d misses=%d entries=%d (want %d/%d/1)", hits, misses, entries, want, want)
	}
}

func TestGetMikanCacheStats_AggregatesAllLayers(t *testing.T) {
	m := NewMikanSource("mikanani.me", "", nil)
	ResetMikanCacheStats()

	searchCache.Set("q:frieren", cacheEntry{
		items:     []core.TorrentItem{{Title: "Frieren"}},
		expiresAt: time.Now().Add(time.Minute),
	})
	_, _ = searchCache.Get("q:frieren")   // +1 hit
	_, _ = searchCache.Get("q:not-found") // +1 miss

	m.scheduleCache.set("2026:4", []WeekDayItem{{DayOfWeek: 1, Label: "Mon"}})
	_, _ = m.scheduleCache.get("2026:4")  // +1 hit
	_, _ = m.scheduleCache.get("2025:1")  // +1 miss

	m.subgroupCache.set("1234", []SubgroupInfo{{Name: "ANi"}})
	_, _ = m.subgroupCache.get("1234") // +1 hit

	stats := GetMikanCacheStats()
	if stats.Hits != 3 {
		t.Fatalf("expected 3 aggregated hits, got %d", stats.Hits)
	}
	if stats.Misses != 2 {
		t.Fatalf("expected 2 aggregated misses, got %d", stats.Misses)
	}
	if stats.EntryCount < 3 {
		t.Fatalf("expected at least 3 aggregated entries, got %d", stats.EntryCount)
	}
}
