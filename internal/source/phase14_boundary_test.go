package source

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestAnimeTosho_EOFCircuitBreakerAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 28, 4, 30, 0, 0, time.UTC)
	var hits int
	shouldEOF := true

	src := NewAnimeToshoSource("feed.animetosho.test")
	src.eofThreshold = 2
	src.retryDelays = nil
	src.cooldownDuration = 60 * time.Second
	src.now = func() time.Time { return now }
	src.httpClient = &http.Client{
		Transport: animeToshoRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			hits++
			if shouldEOF {
				return nil, io.EOF
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(io.LimitReader(newStringReader(`<?xml version="1.0"?><rss><channel><item><title>[Sub] Demo - 01</title><link>https://animetosho.test/1</link></item></channel></rss>`), 8192)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	// First EOF: not yet in cooldown
	if _, err := src.SearchAnime(context.Background(), "Demo"); err == nil {
		t.Fatal("expected EOF error on 1st call")
	}
	if src.IsInCooldown() {
		t.Fatal("should not enter cooldown after 1 EOF when threshold=2")
	}

	// Second EOF: enters cooldown
	if _, err := src.SearchAnime(context.Background(), "Demo"); err == nil {
		t.Fatal("expected EOF error on 2nd call")
	}
	if !src.IsInCooldown() {
		t.Fatal("expected cooldown after 2 consecutive EOFs")
	}

	// Third call during cooldown: skipped without hitting transport
	if _, err := src.SearchAnime(context.Background(), "Demo"); !errors.Is(err, ErrSourceInCooldown) {
		t.Fatalf("expected ErrSourceInCooldown, got %v", err)
	}
	if hits != 2 {
		t.Fatalf("expected hits=2 during cooldown, got %d", hits)
	}

	// Advance past cooldown and allow recovery
	now = now.Add(65 * time.Second)
	shouldEOF = false
	items, err := src.SearchAnime(context.Background(), "Demo")
	if err != nil {
		t.Fatalf("expected recovery after cooldown, got %v", err)
	}
	if len(items) != 1 || items[0].Title != "[Sub] Demo - 01" {
		t.Fatalf("unexpected items after recovery: %+v", items)
	}
	if src.IsInCooldown() {
		t.Fatal("expected cooldown cleared after recovery")
	}
}

func TestMultiSource_DedupeByURLAndTitleFallback(t *testing.T) {
	prevDB := database.DB
	database.DB = nil
	t.Cleanup(func() { database.DB = prevDB })

	srcA := &mockHealthySource{
		name: "SrcA",
		items: []core.TorrentItem{
			{Title: "Dup URL Item A", URL: "https://example.test/same.torrent", SourceName: "SrcA"},
			{Title: "Empty URL Same Title", URL: "", SourceName: "SrcA"},
			{Title: "Unique A", URL: "https://example.test/a.torrent", SourceName: "SrcA"},
		},
	}
	srcB := &mockHealthySource{
		name: "SrcB",
		items: []core.TorrentItem{
			{Title: "Dup URL Item B", URL: "https://example.test/same.torrent", SourceName: "SrcB"},
			{Title: "Empty URL Same Title", URL: "", SourceName: "SrcB"},
			{Title: "Unique B", URL: "https://example.test/b.torrent", SourceName: "SrcB"},
		},
	}

	ms := NewMultiSource(srcA, srcB)
	items, err := ms.SearchAnime(context.Background(), "test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Expect 4 unique items: same.torrent, Empty URL Same Title, a.torrent, b.torrent
	if len(items) != 4 {
		t.Fatalf("expected 4 deduplicated items, got %d: %+v", len(items), items)
	}
}

type stringReader struct {
	data string
	pos  int
}

func newStringReader(s string) io.Reader { return &stringReader{data: s} }

func (r *stringReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}
