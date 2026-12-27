package core

import (
	"testing"
)

func TestParseTMDBID(t *testing.T) {
	cases := []struct {
		raw      string
		wantType string
		wantID   string
	}{
		{"", "", ""},
		{"   ", "", ""},
		{"/", "", ""},
		{"movie/123", "movie", "123"},
		{"MOVIE/456/", "movie", "456"},
		{"/movie/789/", "movie", "789"},
		// Trim("/") strips trailing slash before prefix check, so "movie/" and "tv/" fall back to bare IDs.
		{"movie/", "tv", "movie"},
		{"tv/101", "tv", "101"},
		{"TV/202/", "tv", "202"},
		{"tv/", "tv", "tv"},
		{"12345", "tv", "12345"},
		{" /42/ ", "tv", "42"},
	}

	for _, tc := range cases {
		gotType, gotID := ParseTMDBID(tc.raw)
		if gotType != tc.wantType || gotID != tc.wantID {
			t.Fatalf("ParseTMDBID(%q) = (%q, %q), want (%q, %q)", tc.raw, gotType, gotID, tc.wantType, tc.wantID)
		}
	}
}

func TestTMDBMediaType(t *testing.T) {
	cases := []struct {
		animeType string
		want      string
	}{
		{"movie", "movie"},
		{" FILM ", "movie"},
		{"劇場版", "movie"},
		{"剧场版", "movie"},
		{"tv", "tv"},
		{"Series", "tv"},
		{"animation", "tv"},
		{"scripted", "tv"},
		{"miniseries", "tv"},
		{"ova", ""},
		{"", ""},
	}

	for _, tc := range cases {
		if got := TMDBMediaType(tc.animeType); got != tc.want {
			t.Fatalf("TMDBMediaType(%q) = %q, want %q", tc.animeType, got, tc.want)
		}
	}
}

func TestNormalizeTitle(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Frieren Beyond Journey's End", "frierenbeyondjourney'send"},
		{"  全角　空格：测试・坊  ", "全角空格:测试房"},
		{"Re：ゼロから始める異世界生活", "re:ゼロから始める異世界生活"},
		{"", ""},
	}

	for _, tc := range cases {
		if got := NormalizeTitle(tc.in); got != tc.want {
			t.Fatalf("NormalizeTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDownloadTaskIsComplete(t *testing.T) {
	int64Ptr := func(v int64) *int64 { return &v }

	cases := []struct {
		name string
		task DownloadTask
		want bool
	}{
		{"followed by metadata", DownloadTask{Progress: 1, Status: "completed", FollowedBy: []string{"next"}}, false},
		{"remaining bytes non-zero overrides progress", DownloadTask{Progress: 1, RemainingBytes: int64Ptr(12), Status: "completed"}, false},
		{"remaining bytes zero completes even if progress < 1", DownloadTask{Progress: 0.99, RemainingBytes: int64Ptr(0), Status: "seeding"}, true},
		{"progress below 1 without remaining bytes", DownloadTask{Progress: 0.5, Status: "completed"}, false},
		{"empty status complete", DownloadTask{Progress: 1, Status: ""}, true},
		{"uppercase status with spaces", DownloadTask{Progress: 1, Status: "  PAUSEDUP "}, true},
		{"stalledup complete", DownloadTask{Progress: 1, Status: "stalledup"}, true},
		{"stoppedup complete", DownloadTask{Progress: 1, Status: "stoppedup"}, true},
		{"queuedup complete", DownloadTask{Progress: 1, Status: "queuedup"}, true},
		{"forcedup complete", DownloadTask{Progress: 1, Status: "forcedup"}, true},
		{"checking not complete", DownloadTask{Progress: 1, Status: "checking"}, false},
		{"downloading not complete", DownloadTask{Progress: 1, Status: "downloading"}, false},
		{"error not complete", DownloadTask{Progress: 1, Status: "error"}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.task.IsComplete(); got != tc.want {
				t.Fatalf("IsComplete() = %v, want %v (task=%+v)", got, tc.want, tc.task)
			}
		})
	}
}

type fakeBaseContext struct {
	Context
	services map[ServiceType]any
}

func newFakeBaseContext() *fakeBaseContext {
	return &fakeBaseContext{services: make(map[ServiceType]any)}
}

func (f *fakeBaseContext) GetService(name ServiceType) (any, bool) {
	v, ok := f.services[name]
	return v, ok
}

func (f *fakeBaseContext) SetService(name ServiceType, svc any) {
	f.services[name] = svc
}

func TestServiceRegistry(t *testing.T) {
	const key ServiceType = "test_svc"
	base := newFakeBaseContext()
	reg := TrackServices(base)

	// Calling TrackServices again returns the same ServiceRegistry.
	if TrackServices(reg) != reg {
		t.Fatal("expected TrackServices to be idempotent")
	}

	// Unregistered service returns nil, revision 0.
	if v, rev := ReadService(reg, key); v != nil || rev != 0 {
		t.Fatalf("empty ReadService = (%v, %d), want (nil, 0)", v, rev)
	}

	// Pre-existing service registered directly on base context gets fallback revision 1.
	base.SetService(key, "legacy")
	if v, rev := ReadService(reg, key); v != "legacy" || rev != 1 {
		t.Fatalf("legacy ReadService = (%v, %d), want (legacy, 1)", v, rev)
	}

	// BindService layers over legacy and returns increasing revisions.
	revA, relA := reg.BindService(key, "layerA")
	revB, relB := reg.BindService(key, "layerB")
	if revA <= 1 || revB <= revA {
		t.Fatalf("expected increasing revisions, got revA=%d revB=%d", revA, revB)
	}
	if reg.ServiceRevision(key) != revB {
		t.Fatalf("ServiceRevision = %d, want %d", reg.ServiceRevision(key), revB)
	}

	// Out-of-order release of layerA keeps layerB active.
	relA()
	if v, rev := ReadService(reg, key); v != "layerB" || rev != revB {
		t.Fatalf("after relA ReadService = (%v, %d), want (layerB, %d)", v, rev, revB)
	}

	// Releasing layerB restores legacy.
	relB()
	if v, rev := ReadService(reg, key); v != "legacy" || rev != 1 {
		t.Fatalf("after relB ReadService = (%v, %d), want (legacy, 1)", v, rev)
	}

	// Typed nil pointer treated as unavailable.
	var nilPtr *int
	reg.SetService(key, nilPtr)
	if v, rev := ReadService(reg, key); v != nil || rev != 0 {
		t.Fatalf("typed nil ReadService = (%v, %d), want (nil, 0)", v, rev)
	}

	// SetService clears prior bound layers ownership.
	_, relOld := reg.BindService(key, "boundOld")
	reg.SetService(key, "hostOverride")
	relOld()
	if v, rev := ReadService(reg, key); v != "hostOverride" || rev == 0 {
		t.Fatalf("after hostOverride and stale release ReadService = (%v, %d)", v, rev)
	}

	// Release remaining service cleanly.
	reg.SetService(key, nil)
	if v, rev := ReadService(reg, key); v != nil || rev != 0 {
		t.Fatalf("after clearing ReadService = (%v, %d), want (nil, 0)", v, rev)
	}
}
