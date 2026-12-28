package main

import "testing"

func TestResolveEffectivePersonalRSS(t *testing.T) {
	tests := []struct {
		name     string
		envURL   string
		dbURL    string
		wantOK   bool
		wantSrc  string
	}{
		{name: "both empty", envURL: "", dbURL: "", wantOK: false, wantSrc: ""},
		{name: "whitespace only", envURL: "  ", dbURL: "\t", wantOK: false, wantSrc: ""},
		{name: "env only", envURL: "https://example.com/rss", dbURL: "", wantOK: true, wantSrc: "环境变量"},
		{name: "db only", envURL: "", dbURL: "https://example.com/db-rss", wantOK: true, wantSrc: "数据库"},
		{name: "both set prefers db", envURL: "https://example.com/env", dbURL: "https://example.com/db", wantOK: true, wantSrc: "数据库"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotOK, gotSrc := resolveEffectivePersonalRSS(tc.envURL, tc.dbURL)
			if gotOK != tc.wantOK || gotSrc != tc.wantSrc {
				t.Fatalf("resolveEffectivePersonalRSS(%q, %q) = (%v, %q), want (%v, %q)",
					tc.envURL, tc.dbURL, gotOK, gotSrc, tc.wantOK, tc.wantSrc)
			}
		})
	}
}
