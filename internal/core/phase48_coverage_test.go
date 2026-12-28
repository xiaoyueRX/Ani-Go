package core

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestPhase48_QBHealthTypesJSONRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	free := int64(1024 * 1024 * 500)
	dryRun := true
	grace := 15
	protect := 0.9

	report := QBHealthReport{
		Downloader:       "qbittorrent",
		Connected:        true,
		ConnectionStatus: "connected",
		Version:          "v4.6.5",
		CheckedAt:        now,
		DownloadSpeed:    1234,
		UploadSpeed:      5678,
		DHTNodes:         42,
		Stats:            TorrentStats{Total: 3, Active: 1, ByState: map[string]int{"downloading": 1}},
		Disk:             DiskHealthStatus{Source: "qbittorrent", FreeBytes: uint64(free), FreeGB: 0.5, Level: "ok"},
		Warnings:         []string{},
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	var got QBHealthReport
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if !got.Connected || got.DHTNodes != 42 || got.Stats.ByState["downloading"] != 1 {
		t.Fatalf("unexpected report round-trip: %+v", got)
	}

	req := OrphanCleanupRequest{
		DryRun:          &dryRun,
		Hashes:          []string{"abc123"},
		GraceMinutes:    &grace,
		ProtectProgress: &protect,
	}
	if _, err := json.Marshal(req); err != nil {
		t.Fatalf("marshal req: %v", err)
	}
	res := OrphanCleanupResult{
		DryRun:  true,
		Deleted: []OrphanActionItem{},
		Skipped: []OrphanActionItem{{Hash: "abc123", Reason: "protected"}},
		Failed:  []OrphanActionItem{},
		Candidates: []OrphanTorrent{{
			Hash: "def456", Name: "sample", AddedAt: &now, Reasons: []string{"unmanaged"},
		}},
	}
	if _, err := json.Marshal(res); err != nil {
		t.Fatalf("marshal res: %v", err)
	}
}

func TestPhase48_ContextAndGetters(t *testing.T) {
	ctx := NewContext(context.Background())

	// Missing optional getters return nil
	if ctx.GetDB() != nil || ctx.GetConfig() != nil || ctx.GetEventBus() != nil ||
		ctx.GetPluginManager() != nil || ctx.GetOrganizer() != nil || ctx.GetDownloader() != nil ||
		ctx.GetSource() != nil || ctx.GetMetadataProvider() != nil || ctx.GetAIClassifier() != nil ||
		ctx.GetScheduler() != nil || ctx.GetNotifier() != nil || ctx.GetBackupManager() != nil ||
		ctx.GetTaskParser() != nil || ctx.GetSearch() != nil {
		t.Fatal("expected all unset getters to return nil")
	}

	// MustGetService panics on missing
	didPanic := false
	func() {
		defer func() {
			if recover() != nil {
				didPanic = true
			}
		}()
		ctx.MustGetService(ServiceDB)
	}()
	if !didPanic {
		t.Fatal("expected MustGetService to panic for missing service")
	}

	// Set & retrieve plain services
	ctx.SetService(ServiceDB, "db-val")
	ctx.SetService(ServiceConfig, "cfg-val")
	ctx.SetService(ServicePluginManager, "pm-val")
	ctx.SetService(ServiceScheduler, "sched-val")
	ctx.SetService(ServiceNotifier, "notify-val")
	ctx.SetService(ServiceBackupManager, "bak-val")
	ctx.SetService(ServiceSearch, "search-val")

	if ctx.MustGetService(ServiceDB) != "db-val" ||
		ctx.GetDB() != "db-val" ||
		ctx.GetConfig() != "cfg-val" ||
		ctx.GetPluginManager() != "pm-val" ||
		ctx.GetScheduler() != "sched-val" ||
		ctx.GetNotifier() != "notify-val" ||
		ctx.GetBackupManager() != "bak-val" ||
		ctx.GetSearch() != "search-val" {
		t.Fatal("unexpected service getter values")
	}

	// Set nil deletes service
	ctx.SetService(ServiceDB, nil)
	if _, ok := ctx.GetService(ServiceDB); ok {
		t.Fatal("expected ServiceDB to be deleted after SetService(nil)")
	}
}

type legacyOnlyRegistry struct {
	Context
	rev uint64
}

func (l *legacyOnlyRegistry) BindService(ServiceType, any) (uint64, func()) { return 0, func() {} }
func (l *legacyOnlyRegistry) ServiceRevision(ServiceType) uint64             { return l.rev }

func TestPhase48_ServiceRegistryEdgeCases(t *testing.T) {
	base := &universalContext{Context: context.Background(), services: make(map[ServiceType]interface{})}
	base.SetService(ServiceConfig, "preexisting")

	reg := TrackServices(base)
	// Idempotent TrackServices
	if TrackServices(reg) != reg {
		t.Fatal("TrackServices should return existing ServiceRegistry unchanged")
	}

	// Typed nil values are treated as unavailable
	var nilPtr *int
	var nilSlice []string
	var nilMap map[string]int
	if availableService(nil) || availableService(nilPtr) || availableService(nilSlice) || availableService(nilMap) {
		t.Fatal("expected nil/typed-nil values to be unavailable")
	}
	if !availableService("ok") || !availableService(42) {
		t.Fatal("expected non-nil values to be available")
	}

	// Existing service without layer reports revision 1
	val, rev := ReadService(reg, ServiceConfig)
	if val != "preexisting" || rev != 1 {
		t.Fatalf("expected preexisting/1, got %v/%d", val, rev)
	}

	// BindService preserves preexisting as bottom layer
	v1, rel1 := reg.BindService(ServiceConfig, "layer-1")
	v2, rel2 := reg.BindService(ServiceConfig, "layer-2")
	if v1 == 0 || v2 == 0 || v1 == v2 {
		t.Fatalf("expected distinct revisions, got %d and %d", v1, v2)
	}

	// Releasing middle layer keeps top layer active
	rel1()
	if cur, r := ReadService(reg, ServiceConfig); cur != "layer-2" || r != v2 {
		t.Fatalf("expected layer-2/%d after releasing middle layer, got %v/%d", v2, cur, r)
	}
	// Releasing already-released version is a no-op
	rel1()

	// Releasing top layer restores preexisting
	rel2()
	if cur, r := ReadService(reg, ServiceConfig); cur != "preexisting" || r != 1 {
		t.Fatalf("expected preexisting/1 after releasing top layer, got %v/%d", cur, r)
	}

	// BindService with typed-nil clears current service
	var typedNil *struct{}
	_, relNil := reg.BindService(ServiceConfig, typedNil)
	if reg.ServiceRevision(ServiceConfig) != 0 {
		t.Fatalf("expected revision 0 for bound nil service, got %d", reg.ServiceRevision(ServiceConfig))
	}
	relNil()
	if cur, _ := reg.GetService(ServiceConfig); cur != "preexisting" {
		t.Fatalf("expected preexisting restored, got %v", cur)
	}

	// SetService(nil) clears all layers
	reg.SetService(ServiceConfig, nil)
	if reg.ServiceRevision(ServiceConfig) != 0 {
		t.Fatal("expected revision 0 after SetService(nil)")
	}

	// ReadService fallback path on registry without ServiceSnapshot
	legacy := &legacyOnlyRegistry{Context: base, rev: 7}
	base.SetService(ServiceConfig, "legacy-val")
	if v, r := ReadService(legacy, ServiceConfig); v != "legacy-val" || r != 7 {
		t.Fatalf("expected legacy-val/7, got %v/%d", v, r)
	}
}

type p48EventBus struct{ EventBus }
type p48Organizer struct{ Organizer }
type p48Downloader struct{ Downloader }
type p48Source struct{ Source }
type p48Metadata struct{ MetadataProvider }
type p48AI struct{ AIClassifier }
type p48TaskParser struct{ TaskParser }

func TestPhase48_TypedGettersAndSmallHelpers(t *testing.T) {
	ctx := NewContext(context.Background())
	ctx.SetService(ServiceEventBus, p48EventBus{})
	ctx.SetService(ServiceOrganizer, p48Organizer{})
	ctx.SetService(ServiceDownloader, p48Downloader{})
	ctx.SetService(ServiceSource, p48Source{})
	ctx.SetService(ServiceMetadata, p48Metadata{})
	ctx.SetService(ServiceAI, p48AI{})
	ctx.SetService(ServiceTaskParser, p48TaskParser{})

	if ctx.GetEventBus() == nil || ctx.GetOrganizer() == nil || ctx.GetDownloader() == nil ||
		ctx.GetSource() == nil || ctx.GetMetadataProvider() == nil || ctx.GetAIClassifier() == nil ||
		ctx.GetTaskParser() == nil {
		t.Fatal("expected all typed getters to return registered instances")
	}

	// SanitizePathForMediaServer & ParseTMDBID edge cases
	if got := SanitizePathForMediaServer(""); got != "" {
		t.Fatalf("expected empty sanitized path, got %q", got)
	}
	if got := SanitizePathForMediaServer("a:b*c?d<e>f|g"); got == "" {
		t.Fatal("expected non-empty sanitized path")
	}
	if mt, id := ParseTMDBID("  "); mt != "" || id != "" {
		t.Fatalf("expected empty TMDB ID for blank, got %q/%q", mt, id)
	}
	if mt, id := ParseTMDBID("movie/"); mt != "tv" || id != "movie" {
		t.Fatalf("expected tv/movie for trimmed movie/, got %q/%q", mt, id)
	}
	if mt, id := ParseTMDBID("tv/"); mt != "tv" || id != "tv" {
		t.Fatalf("expected tv/tv for trimmed tv/, got %q/%q", mt, id)
	}
	if mt, id := ParseTMDBID("movie/12345"); mt != "movie" || id != "12345" {
		t.Fatalf("expected movie/12345, got %q/%q", mt, id)
	}
	if mt, id := ParseTMDBID("tv/67890"); mt != "tv" || id != "67890" {
		t.Fatalf("expected tv/67890, got %q/%q", mt, id)
	}
	if mt, id := ParseTMDBID("12345"); mt != "tv" || id != "12345" {
		t.Fatalf("expected tv/12345, got %q/%q", mt, id)
	}
}
