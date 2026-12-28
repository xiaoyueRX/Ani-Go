package core

import (
	"context"
	"errors"
	"testing"
)

type fakeFilterInterceptor struct {
	name   string
	allow  bool
	reason string
	err    error
}

func (f fakeFilterInterceptor) Name() string { return f.name }
func (f fakeFilterInterceptor) InterceptFilter(_ context.Context, _ FilterInput) (FilterOutput, error) {
	return FilterOutput{Allow: f.allow, Reason: f.reason}, f.err
}

type fakeParseInterceptor struct {
	name   string
	output ParseResult
	err    error
	panic  bool
}

func (f fakeParseInterceptor) Name() string { return f.name }
func (f fakeParseInterceptor) InterceptParse(_ context.Context, _ string, in ParseResult) (ParseResult, error) {
	if f.panic {
		panic("boom")
	}
	if f.err != nil {
		return ParseResult{}, f.err
	}
	out := f.output
	if out.Title == "" {
		out.Title = in.Title
	}
	return out, nil
}

type plainRegistry struct {
	Context
	vals map[ServiceType]any
	rev  uint64
}

func (p *plainRegistry) GetService(t ServiceType) (any, bool) {
	v, ok := p.vals[t]
	return v, ok
}
func (p *plainRegistry) SetService(t ServiceType, svc any) {
	if p.vals == nil {
		p.vals = map[ServiceType]any{}
	}
	p.vals[t] = svc
	p.rev++
}
func (p *plainRegistry) ServiceRevision(ServiceType) uint64 { return p.rev }
func (p *plainRegistry) BindService(t ServiceType, svc any) (uint64, func()) {
	p.SetService(t, svc)
	return p.rev, func() {}
}

func TestPhase40_ReadServiceAndContextNilGetters(t *testing.T) {
	// Tracked registry path
	ctx := NewContext(context.Background())
	if ctx.GetEventBus() != nil || ctx.GetOrganizer() != nil || ctx.GetDownloader() != nil ||
		ctx.GetSource() != nil || ctx.GetMetadataProvider() != nil || ctx.GetAIClassifier() != nil ||
		ctx.GetTaskParser() != nil {
		t.Fatal("expected all typed getters to return nil when unset")
	}

	reg := ctx.(ServiceRegistry)
	if v, rev := ReadService(reg, ServiceConfig); v != nil || rev != 0 {
		t.Fatalf("expected nil/0 for unset service, got %v/%d", v, rev)
	}
	reg.SetService(ServiceConfig, "cfg-v1")
	if v, rev := ReadService(reg, ServiceConfig); v != "cfg-v1" || rev == 0 {
		t.Fatalf("expected cfg-v1 with nonzero rev, got %v/%d", v, rev)
	}

	// Plain registry fallback path (without ServiceSnapshot)
	plain := &plainRegistry{Context: &universalContext{Context: context.Background()}, vals: map[ServiceType]any{ServiceDB: "db-1"}, rev: 7}
	v, rev := ReadService(plain, ServiceDB)
	if v != "db-1" || rev != 7 {
		t.Fatalf("expected db-1/7 from plain registry, got %v/%d", v, rev)
	}
}

func TestPhase40_HookInterceptorsAndFilterEdgeCases(t *testing.T) {
	var nilMgr *WaterfallHookManager
	nilMgr.RegisterFilterInterceptor(PriorityNormal, fakeFilterInterceptor{name: "noop"})
	nilMgr.RegisterParseInterceptor(PriorityNormal, fakeParseInterceptor{name: "noop"})
	if allow, reason := nilMgr.ExecuteFilterHooks(context.Background(), FilterHookInput{}); !allow || reason != "" {
		t.Fatalf("nil manager should allow, got %v %q", allow, reason)
	}

	mgr := NewWaterfallHookManager()
	mgr.RegisterFilterInterceptor(PriorityNormal, nil)
	mgr.RegisterParseInterceptor(PriorityNormal, nil)

	// Empty filter hooks -> allow
	if allow, _ := mgr.ExecuteFilterHooks(context.Background(), FilterHookInput{}); !allow {
		t.Fatal("empty filter hooks should allow")
	}

	// Filter interceptor error + panic + deny
	mgr.RegisterFilterHook(PriorityHighest, "panic-hook", func(ctx context.Context, input interface{}) (interface{}, error) {
		panic("filter boom")
	})
	mgr.RegisterFilterHook(PriorityHigh, "err-hook", func(ctx context.Context, input interface{}) (interface{}, error) {
		return nil, errors.New("filter err")
	})
	mgr.RegisterFilterInterceptor(PriorityNormal, fakeFilterInterceptor{name: "err-interceptor", err: errors.New("intercept fail")})
	mgr.RegisterFilterInterceptor(PriorityLow, fakeFilterInterceptor{name: "allow-interceptor", allow: true})
	mgr.RegisterFilterInterceptor(PriorityLowest, fakeFilterInterceptor{name: "deny-interceptor", allow: false, reason: "blocked by policy"})

	allow, reason := mgr.ExecuteFilterHooks(context.Background(), FilterHookInput{Item: TorrentItem{Title: "Demo"}})
	if allow || reason != "blocked by policy" {
		t.Fatalf("expected deny 'blocked by policy', got %v %q", allow, reason)
	}

	// Parse interceptor sorting, error, panic recovery, and override
	mgr.RegisterParseInterceptor(PriorityLow, fakeParseInterceptor{name: "low-p", output: ParseResult{Title: "Low"}})
	mgr.RegisterParseInterceptor(PriorityHighest, fakeParseInterceptor{name: "panic-p", panic: true})
	mgr.RegisterParseInterceptor(PriorityHigh, fakeParseInterceptor{name: "err-p", err: errors.New("parse fail")})
	mgr.RegisterParseInterceptor(PriorityNormal, fakeParseInterceptor{name: "norm-p", output: ParseResult{Title: "Norm"}})

	out, _ := mgr.ExecuteParseInterceptors(context.Background(), "[Sub] Test - 01.mkv", ParseResult{Title: "Init"})
	if out.Title != "Low" {
		t.Fatalf("expected low-priority interceptor to run last and produce 'Low', got %q", out.Title)
	}
}
