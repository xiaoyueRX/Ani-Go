package core

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestServiceRegistry_BindReleaseAndConcurrency(t *testing.T) {
	base := NewContext(context.Background())
	reg := TrackServices(base)

	rev1, rel1 := reg.BindService(ServiceMetadata, "v1")
	if rev1 == 0 {
		t.Fatal("expected non-zero revision")
	}
	got, r := ReadService(reg, ServiceMetadata)
	if got != "v1" || r != rev1 {
		t.Fatalf("got (%v,%d), want (v1,%d)", got, r, rev1)
	}

	// Explicit SetService supersedes previous binding; releasing old binding must not wipe new service
	reg.SetService(ServiceMetadata, "v2")
	rel1()
	got, _ = ReadService(reg, ServiceMetadata)
	if got != "v2" {
		t.Fatalf("old release wiped newer service: got %v", got)
	}

	// Nil service clears registry entry
	reg.SetService(ServiceMetadata, (*int)(nil))
	if v, rev := ReadService(reg, ServiceMetadata); v != nil || rev != 0 {
		t.Fatalf("expected cleared service, got (%v,%d)", v, rev)
	}

	// Concurrent bind/read/release must be race-free
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_, rel := reg.BindService(ServiceMetadata, id)
			_, _ = ReadService(reg, ServiceMetadata)
			rel()
		}(i)
	}
	wg.Wait()
}

func TestIsVideoFile(t *testing.T) {
	for _, valid := range []string{"ep01.mkv", "EP02.MP4", "show.avi", "x.m4v", "a.webm", "b.ts", "c.m2ts", "d.mov", "e.rmvb"} {
		if !IsVideoFile(valid) {
			t.Errorf("expected %q to be video", valid)
		}
	}
	for _, invalid := range []string{"sub.ass", "sub.srt", "poster.jpg", "nfo.xml", "noext", ""} {
		if IsVideoFile(invalid) {
			t.Errorf("expected %q NOT to be video", invalid)
		}
	}
}

func TestSanitizePathForMediaServer(t *testing.T) {
	if got := SanitizePathForMediaServer("   "); got != "   " {
		t.Fatalf("whitespace path changed: %q", got)
	}
	if got := SanitizePathForMediaServer("."); got != "." {
		t.Fatalf("dot path changed: %q", got)
	}
	if got := SanitizePathForMediaServer(string(filepath.Separator)); got != string(filepath.Separator) {
		t.Fatalf("root path changed: %q", got)
	}
	in := `/media/anime/Re:Zero?/Season 1./Ep*01 <1080p> | test...`
	out := SanitizePathForMediaServer(in)
	if !strings.HasPrefix(out, string(filepath.Separator)) {
		t.Fatalf("lost root separator: %q", out)
	}
	for _, bad := range []string{":", "?", "*", "<", ">", "|"} {
		if strings.Contains(out, bad) {
			t.Fatalf("sanitized path %q still contains %q", out, bad)
		}
	}
	if strings.HasSuffix(out, ".") || strings.HasSuffix(out, " ") {
		t.Fatalf("sanitized path has trailing dot/space: %q", out)
	}
}
