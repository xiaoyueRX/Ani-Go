package core

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestContext_MustGetServicePanicAndNilDelete(t *testing.T) {
	ctx := NewContext(context.Background())

	// Missing service panics with service name.
	func() {
		defer func() {
			r := recover()
			if r == nil {
				t.Fatal("expected MustGetService to panic when service is absent")
			}
			msg, ok := r.(string)
			if !ok || !strings.Contains(msg, string(ServiceDB)) {
				t.Fatalf("unexpected panic value: %#v", r)
			}
		}()
		_ = ctx.MustGetService(ServiceDB)
	}()

	// Setting a service and then clearing with nil removes it cleanly.
	ctx.SetService(ServiceDB, "fake-db")
	if got := ctx.MustGetService(ServiceDB); got != "fake-db" {
		t.Fatalf("expected fake-db, got %#v", got)
	}
	if ctx.GetDB() != "fake-db" {
		t.Fatalf("expected GetDB() == fake-db, got %#v", ctx.GetDB())
	}

	ctx.SetService(ServiceDB, nil)
	if _, ok := ctx.GetService(ServiceDB); ok {
		t.Fatal("expected service to be removed after SetService(nil)")
	}
	if ctx.GetDB() != nil {
		t.Fatalf("expected GetDB() == nil, got %#v", ctx.GetDB())
	}
}

func TestContext_TypedGettersNilSafe(t *testing.T) {
	ctx := NewContext(context.Background())
	if ctx.GetConfig() != nil || ctx.GetEventBus() != nil || ctx.GetPluginManager() != nil ||
		ctx.GetOrganizer() != nil || ctx.GetDownloader() != nil || ctx.GetSource() != nil ||
		ctx.GetMetadataProvider() != nil || ctx.GetAIClassifier() != nil || ctx.GetScheduler() != nil ||
		ctx.GetNotifier() != nil || ctx.GetBackupManager() != nil || ctx.GetTaskParser() != nil ||
		ctx.GetSearch() != nil {
		t.Fatal("expected all typed getters to return nil on empty context")
	}
}

func TestContext_ConcurrentReadWrite(t *testing.T) {
	ctx := NewContext(context.Background())
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				ctx.SetService(ServiceConfig, id*1000+j)
				_, _ = ctx.GetService(ServiceConfig)
				_ = ctx.GetConfig()
				if j%10 == 0 {
					ctx.SetService(ServiceConfig, nil)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestServiceRegistry_BindOverrideAndStaleReleaseDoesNotEvictNewer(t *testing.T) {
	reg := TrackServices(NewContext(context.Background()))
	reg.SetService(ServiceConfig, "base")

	v1, rel1 := reg.BindService(ServiceConfig, "override-1")
	v2, rel2 := reg.BindService(ServiceConfig, "override-2")
	if v1 == 0 || v2 <= v1 {
		t.Fatalf("expected strictly increasing revisions, got v1=%d v2=%d", v1, v2)
	}
	if svc, rev := ReadService(reg, ServiceConfig); svc != "override-2" || rev != v2 {
		t.Fatalf("expected override-2@%d, got %#v@%d", v2, svc, rev)
	}

	// Releasing older override-1 must NOT evict current override-2.
	rel1()
	if svc, rev := ReadService(reg, ServiceConfig); svc != "override-2" || rev != v2 {
		t.Fatalf("stale release evicted current service: got %#v@%d", svc, rev)
	}
	// Duplicate release is a no-op.
	rel1()
	if svc, _ := ReadService(reg, ServiceConfig); svc != "override-2" {
		t.Fatalf("duplicate stale release changed current service: got %#v", svc)
	}

	// Releasing override-2 restores base.
	rel2()
	if svc, _ := ReadService(reg, ServiceConfig); svc != "base" {
		t.Fatalf("expected restore to base, got %#v", svc)
	}

	// Host SetService clears ownership of prior bindings.
	_, rel3 := reg.BindService(ServiceConfig, "override-3")
	reg.SetService(ServiceConfig, "host-new")
	rel3()
	if svc, _ := ReadService(reg, ServiceConfig); svc != "host-new" {
		t.Fatalf("stale binding release after SetService evicted host-new: got %#v", svc)
	}

	// Typed-nil pointer is treated as unavailable.
	var nilPtr *struct{}
	reg.SetService(ServiceConfig, nilPtr)
	if svc, rev := ReadService(reg, ServiceConfig); svc != nil || rev != 0 {
		t.Fatalf("expected typed nil to be unavailable, got %#v@%d", svc, rev)
	}
}

func TestMediaPath_ExtensionsAndTraversalBoundaries(t *testing.T) {
	videoCases := map[string]bool{
		"ep01.mkv":       true,
		"EP02.MP4":       true,
		"movie.m2ts":     true,
		"sample.webm":    true,
		"clip.mov":       true,
		"legacy.rmvb":    true,
		"subtitles.ass":  false,
		"archive.tar.gz": false,
		"noext":          false,
		".mkv":           true,
	}
	for name, want := range videoCases {
		if got := IsVideoFile(name); got != want {
			t.Errorf("IsVideoFile(%q) = %v, want %v", name, got, want)
		}
	}

	if got := SanitizePathForMediaServer("   "); got != "   " {
		t.Fatalf("whitespace-only path should be preserved, got %q", got)
	}
	if got := SanitizePathForMediaServer("/"); got != "/" {
		t.Fatalf("root path should stay /, got %q", got)
	}
	// Traversal segments preserved cleanly as normalized "..", illegal chars replaced.
	got := SanitizePathForMediaServer("/media/../Show: Name?/Ep *01 .mkv")
	if !strings.HasPrefix(got, "/") {
		t.Fatalf("expected leading slash preserved, got %q", got)
	}
	if strings.ContainsAny(got, ":?*\"<>|") {
		t.Fatalf("expected illegal chars sanitized, got %q", got)
	}
	if strings.Contains(got, "..") {
		// filepath.Clean("/media/../Show...") resolves .. away
		t.Fatalf("expected filepath.Clean to collapse /media/../, got %q", got)
	}
	rel := SanitizePathForMediaServer("../../Evil: Title../ep. .mkv")
	if !strings.HasPrefix(rel, "../../") {
		t.Fatalf("expected leading relative traversal preserved, got %q", rel)
	}
	if strings.ContainsAny(rel, ":") {
		t.Fatalf("expected colon sanitized in relative path, got %q", rel)
	}
	// Segment consisting only of spaces/dots becomes "_".
	if gotOnlyDots := SanitizePathForMediaServer("a/.../b"); !strings.Contains(gotOnlyDots, "_") {
		t.Fatalf("expected dot-only segment replaced with '_', got %q", gotOnlyDots)
	}
}
