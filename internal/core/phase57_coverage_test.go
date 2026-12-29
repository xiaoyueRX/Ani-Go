package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestPhase57SortHooksPriorityAndStability(t *testing.T) {
	tests := []struct {
		name string
		in   []HookRegistration
		want []string
	}{
		{
			name: "empty slice",
			in:   []HookRegistration{},
			want: []string{},
		},
		{
			name: "single hook",
			in: []HookRegistration{
				{Name: "only", Priority: PriorityNormal},
			},
			want: []string{"only"},
		},
		{
			name: "already sorted",
			in: []HookRegistration{
				{Name: "h0", Priority: PriorityHighest},
				{Name: "h1", Priority: PriorityHigh},
				{Name: "h2", Priority: PriorityNormal},
				{Name: "h3", Priority: PriorityLow},
				{Name: "h4", Priority: PriorityLowest},
			},
			want: []string{"h0", "h1", "h2", "h3", "h4"},
		},
		{
			name: "reverse order",
			in: []HookRegistration{
				{Name: "lowest", Priority: PriorityLowest},
				{Name: "low", Priority: PriorityLow},
				{Name: "normal", Priority: PriorityNormal},
				{Name: "high", Priority: PriorityHigh},
				{Name: "highest", Priority: PriorityHighest},
			},
			want: []string{"highest", "high", "normal", "low", "lowest"},
		},
		{
			name: "equal priorities remain stable",
			in: []HookRegistration{
				{Name: "first-normal", Priority: PriorityNormal},
				{Name: "first-high", Priority: PriorityHigh},
				{Name: "second-normal", Priority: PriorityNormal},
				{Name: "second-high", Priority: PriorityHigh},
				{Name: "third-normal", Priority: PriorityNormal},
			},
			want: []string{"first-high", "second-high", "first-normal", "second-normal", "third-normal"},
		},
		{
			name: "negative custom priority comes first",
			in: []HookRegistration{
				{Name: "normal", Priority: PriorityNormal},
				{Name: "zero", Priority: 0},
				{Name: "neg10", Priority: -10},
				{Name: "neg5", Priority: -5},
			},
			want: []string{"neg10", "neg5", "zero", "normal"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sortHooks(tc.in)
			got := make([]string, len(tc.in))
			for i, h := range tc.in {
				got[i] = h.Name
			}
			if len(got) != len(tc.want) {
				t.Fatalf("len=%d want %d (%v)", len(got), len(tc.want), got)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("idx %d: got %q want %q (all=%v)", i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

func TestPhase57WaterfallHookManagerEdges(t *testing.T) {
	var nilMgr *WaterfallHookManager
	nilMgr.RegisterNamingHook(PriorityNormal, "noop", func(context.Context, any) (any, error) { return nil, nil })
	nilMgr.RegisterFilterHook(PriorityNormal, "noop", func(context.Context, any) (any, error) { return nil, nil })
	nilMgr.RegisterOrganizeInterceptor(PriorityNormal, nil)
	nilMgr.RegisterFilterInterceptor(PriorityNormal, nil)
	nilMgr.RegisterParseInterceptor(PriorityNormal, nil)
	nilMgr.UnregisterHooksByName("noop")

	path, cancel, reason := nilMgr.ExecuteNamingHooks(context.Background(), NamingHookInput{RenderedPath: "/a/b.mkv"})
	if path != "/a/b.mkv" || cancel || reason != "" {
		t.Fatalf("unexpected nil ExecuteNamingHooks result: path=%q cancel=%v reason=%q", path, cancel, reason)
	}
	allow, freason := nilMgr.ExecuteFilterHooks(context.Background(), FilterHookInput{})
	if !allow || freason != "" {
		t.Fatalf("unexpected nil ExecuteFilterHooks result: allow=%v reason=%q", allow, freason)
	}
	parsed, err := nilMgr.ExecuteParseInterceptors(context.Background(), "raw", ParseResult{Title: "orig"})
	if err != nil || parsed.Title != "orig" {
		t.Fatalf("unexpected nil ExecuteParseInterceptors result: %+v err=%v", parsed, err)
	}

	m := NewWaterfallHookManager()
	m.RegisterNamingHook(PriorityNormal, "nil-handler", nil)
	m.RegisterFilterHook(PriorityNormal, "nil-handler", nil)
	m.RegisterNamingHook(PriorityHigh, "err-hook", func(context.Context, any) (any, error) {
		return nil, errors.New("boom")
	})
	m.RegisterNamingHook(PriorityNormal, "panic-hook", func(context.Context, any) (any, error) {
		panic("naming panic")
	})
	m.RegisterNamingHook(PriorityLow, "rename-hook", func(_ context.Context, input any) (any, error) {
		in := input.(NamingHookInput)
		return NamingHookOutput{RenderedPath: in.RenderedPath + ".renamed"}, nil
	})
	m.RegisterNamingHook(PriorityLowest, "cancel-hook", func(context.Context, any) (any, error) {
		return NamingHookOutput{Cancel: true, Reason: "blocked"}, nil
	})

	finalPath, canceled, cancelReason := m.ExecuteNamingHooks(context.Background(), NamingHookInput{RenderedPath: "/lib/ep1.mkv"})
	if !canceled || cancelReason != "blocked" || finalPath != "" {
		t.Fatalf("unexpected naming chain outcome: path=%q canceled=%v reason=%q", finalPath, canceled, cancelReason)
	}

	m.RegisterFilterHook(PriorityHighest, "filter-panic", func(context.Context, any) (any, error) {
		panic("filter panic")
	})
	m.RegisterFilterHook(PriorityHigh, "filter-err", func(context.Context, any) (any, error) {
		return nil, errors.New("filter error")
	})
	m.RegisterFilterHook(PriorityNormal, "filter-deny", func(context.Context, any) (any, error) {
		return FilterHookOutput{Allow: false, Reason: "low quality"}, nil
	})

	allowed, denyReason := m.ExecuteFilterHooks(context.Background(), FilterHookInput{})
	if allowed || denyReason != "low quality" {
		t.Fatalf("expected deny/low quality, got allowed=%v reason=%q", allowed, denyReason)
	}

	m.UnregisterHooksByName("cancel-hook")
	m.UnregisterHooksByName("filter-deny")
	finalPath2, canceled2, _ := m.ExecuteNamingHooks(context.Background(), NamingHookInput{RenderedPath: "/lib/ep2.mkv"})
	if canceled2 || finalPath2 != "/lib/ep2.mkv.renamed" {
		t.Fatalf("expected rename without cancel after unregister, got path=%q canceled=%v", finalPath2, canceled2)
	}
	allowed2, _ := m.ExecuteFilterHooks(context.Background(), FilterHookInput{})
	if !allowed2 {
		t.Fatalf("expected allow after unregistering deny hook")
	}
}

type phase57ParseInterceptor struct {
	name string
	fn   func(context.Context, string, ParseResult) (ParseResult, error)
}

func (p phase57ParseInterceptor) Name() string { return p.name }
func (p phase57ParseInterceptor) InterceptParse(ctx context.Context, raw string, cur ParseResult) (ParseResult, error) {
	return p.fn(ctx, raw, cur)
}

func TestPhase57ParseInterceptorsPriorityAndUnregister(t *testing.T) {
	m := NewWaterfallHookManager()
	var order []string

	m.RegisterParseInterceptor(PriorityLowest, phase57ParseInterceptor{
		name: "p-low",
		fn: func(_ context.Context, _ string, cur ParseResult) (ParseResult, error) {
			order = append(order, "p-low")
			cur.Title = "final"
			cur.Confidence = 0.9
			return cur, nil
		},
	})
	m.RegisterParseInterceptor(PriorityHighest, phase57ParseInterceptor{
		name: "p-panic",
		fn: func(context.Context, string, ParseResult) (ParseResult, error) {
			order = append(order, "p-panic")
			panic("parse panic")
		},
	})
	m.RegisterParseInterceptor(PriorityHigh, phase57ParseInterceptor{
		name: "p-err",
		fn: func(context.Context, string, ParseResult) (ParseResult, error) {
			order = append(order, "p-err")
			return ParseResult{Title: "ignored"}, errors.New("parse fail")
		},
	})
	m.RegisterParseInterceptor(PriorityNormal, phase57ParseInterceptor{
		name: "p-keep",
		fn: func(_ context.Context, _ string, cur ParseResult) (ParseResult, error) {
			order = append(order, "p-keep")
			return ParseResult{Title: "mid", Confidence: 0.5}, nil
		},
	})

	res, err := m.ExecuteParseInterceptors(context.Background(), "[Sub] Show - 01.mkv", ParseResult{Title: "init", Confidence: 0.1})
	if err != nil {
		t.Fatalf("ExecuteParseInterceptors returned unexpected err: %v", err)
	}
	if res.Title != "final" || res.Confidence != 0.9 {
		t.Fatalf("unexpected parse result: %+v", res)
	}
	wantOrder := []string{"p-panic", "p-err", "p-keep", "p-low"}
	if fmt.Sprint(order) != fmt.Sprint(wantOrder) {
		t.Fatalf("order=%v want %v", order, wantOrder)
	}

	m.UnregisterHooksByName("p-low")
	res2, err := m.ExecuteParseInterceptors(context.Background(), "[Sub] Show - 02.mkv", ParseResult{Title: "init", Confidence: 0.1})
	if err != nil || res2.Title != "mid" {
		t.Fatalf("after unregister expected title=mid, got %+v err=%v", res2, err)
	}
}

func TestPhase57QBHealthTypesJSONAndBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	free := int64(250 * 1024 * 1024 * 1024)
	grace := 30
	protect := 0.85
	dryRun := false

	snap := QBTransferSnapshot{
		ConnectionStatus: "connected",
		DHTNodes:         128,
		DownloadSpeed:    1024000,
		UploadSpeed:      204800,
		FreeSpaceBytes:   &free,
	}
	rawSnap, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal QBTransferSnapshot: %v", err)
	}
	var gotSnap QBTransferSnapshot
	if err := json.Unmarshal(rawSnap, &gotSnap); err != nil {
		t.Fatalf("unmarshal QBTransferSnapshot: %v", err)
	}
	if gotSnap.ConnectionStatus != "connected" || gotSnap.DHTNodes != 128 || gotSnap.FreeSpaceBytes == nil || *gotSnap.FreeSpaceBytes != free {
		t.Fatalf("snapshot round-trip mismatch: %+v", gotSnap)
	}

	report := QBHealthReport{
		Downloader:       "qbittorrent",
		Connected:        true,
		ConnectionStatus: "firewalled",
		Version:          "v5.0.0",
		CheckedAt:        now,
		Stats: TorrentStats{
			Total:   10,
			Active:  4,
			Seeding: 3,
			ByState: map[string]int{"downloading": 1, "stalledUP": 2},
		},
		Disk: DiskHealthStatus{
			Source:      "qbittorrent",
			FreeBytes:   uint64(free),
			FreeGB:      250.0,
			ThresholdGB: 50.0,
			Warning:     false,
			Level:       "ok",
		},
		Warnings: []string{"port firewalled"},
	}
	rawReport, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal QBHealthReport: %v", err)
	}
	var gotReport QBHealthReport
	if err := json.Unmarshal(rawReport, &gotReport); err != nil {
		t.Fatalf("unmarshal QBHealthReport: %v", err)
	}
	if gotReport.ConnectionStatus != "firewalled" || gotReport.Stats.ByState["downloading"] != 1 || len(gotReport.Warnings) != 1 {
		t.Fatalf("report round-trip mismatch: %+v", gotReport)
	}

	req := OrphanCleanupRequest{
		DryRun:          &dryRun,
		Hashes:          []string{"abc123"},
		DeleteFiles:     true,
		GraceMinutes:    &grace,
		ProtectProgress: &protect,
	}
	rawReq, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal OrphanCleanupRequest: %v", err)
	}
	var gotReq OrphanCleanupRequest
	if err := json.Unmarshal(rawReq, &gotReq); err != nil {
		t.Fatalf("unmarshal OrphanCleanupRequest: %v", err)
	}
	if gotReq.DryRun == nil || *gotReq.DryRun || gotReq.GraceMinutes == nil || *gotReq.GraceMinutes != 30 {
		t.Fatalf("cleanup request round-trip mismatch: %+v", gotReq)
	}

	result := OrphanCleanupResult{
		DryRun:           true,
		ConnectionStatus: "connected",
		ScannedAt:        now,
		TotalTorrents:    12,
		OrphanCount:      2,
		Deleted:          []OrphanActionItem{{Hash: "h1", Name: "ep1", Status: "deleted"}},
		Skipped:          []OrphanActionItem{{Hash: "h2", Reason: "protected"}},
		Failed:           []OrphanActionItem{},
		Message:          "ok",
	}
	if _, err := json.Marshal(result); err != nil {
		t.Fatalf("marshal OrphanCleanupResult: %v", err)
	}
}

func TestPhase57ServiceRegistryLayersUnregisteredAndConcurrency(t *testing.T) {
	ctx := &universalContext{Context: context.Background(), services: make(map[ServiceType]interface{})}
	reg := TrackServices(ctx)
	if TrackServices(reg) != reg {
		t.Fatalf("TrackServices should return existing ServiceRegistry unchanged")
	}

	const key ServiceType = "phase57-svc"

	// Unregistered service returns nil, 0
	if svc, rev := ReadService(reg, key); svc != nil || rev != 0 {
		t.Fatalf("expected nil,0 for unregistered service, got %v,%d", svc, rev)
	}
	if rev := reg.ServiceRevision(key); rev != 0 {
		t.Fatalf("expected revision 0, got %d", rev)
	}

	// Typed nil pointer must be treated as unavailable
	var typedNil *struct{ X int }
	reg.SetService(key, typedNil)
	if svc, rev := ReadService(reg, key); svc != nil || rev != 0 {
		t.Fatalf("expected nil,0 for typed nil, got %v,%d", svc, rev)
	}

	// Layering: host base -> bind A -> bind B -> release A (non-top) -> release B (top)
	ctx.SetService(key, "base")
	if svc, rev := ReadService(reg, key); svc != "base" || rev != 1 {
		t.Fatalf("expected base,1 got %v,%d", svc, rev)
	}
	revA, relA := reg.BindService(key, "layerA")
	revB, relB := reg.BindService(key, "layerB")
	if revB <= revA {
		t.Fatalf("expected monotonic revisions: revA=%d revB=%d", revA, revB)
	}
	if svc, rev := ReadService(reg, key); svc != "layerB" || rev != revB {
		t.Fatalf("expected layerB,%d got %v,%d", revB, svc, rev)
	}
	// Releasing non-top layer should keep layerB active
	relA()
	if svc, rev := ReadService(reg, key); svc != "layerB" || rev != revB {
		t.Fatalf("releasing non-top layer changed current: got %v,%d", svc, rev)
	}
	// Double release is a safe no-op
	relA()
	// Releasing top layer restores base
	relB()
	if svc, _ := ReadService(reg, key); svc != "base" {
		t.Fatalf("expected base after releasing top layer, got %v", svc)
	}

	// Explicit SetService clears old ownership
	_, relOld := reg.BindService(key, "old")
	reg.SetService(key, "replacement")
	relOld()
	if svc, _ := ReadService(reg, key); svc != "replacement" {
		t.Fatalf("old release must not override explicit SetService, got %v", svc)
	}
	reg.SetService(key, nil)
	if svc, rev := ReadService(reg, key); svc != nil || rev != 0 {
		t.Fatalf("expected nil,0 after SetService(nil), got %v,%d", svc, rev)
	}

	// Concurrent Bind/Read/Release stress check (for -race)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, rel := reg.BindService(key, fmt.Sprintf("g-%d-%d", id, j))
				_, _ = ReadService(reg, key)
				_ = reg.ServiceRevision(key)
				rel()
			}
		}(i)
	}
	wg.Wait()
}
