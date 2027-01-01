package source

import (
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

func TestPhase89A_ParseMikanTitleStripsEpisodeAndTrailingExtResidue(t *testing.T) {
	parser.ResetCacheStats()
	t.Cleanup(parser.ResetCacheStats)

	cases := []struct {
		name     string
		raw      string
		want     string
		wantEp   float32
		wantSub  string
		wantRes  string
	}{
		{
			name:    "ANi Frieren S2 reproduction",
			raw:     "[ANi] 葬送的芙莉莲 第二季 - 01 [1080P][Baha][WEB-DL][AAC AVC][CHT].mp4",
			want:    "葬送的芙莉莲 第二季",
			wantEp:  1,
			wantSub: "ANi",
			wantRes: "1080p",
		},
		{
			name:    "direct episode with mkv extension",
			raw:     "[Lilith-Raws] Dungeon Meshi - 12.mkv",
			want:    "Dungeon Meshi",
			wantEp:  12,
			wantSub: "Lilith-Raws",
		},
		{
			name:    "numeric title preserved",
			raw:     "[ANi] 86 - 05 [1080P][CHT].mp4",
			want:    "86",
			wantEp:  5,
			wantSub: "ANi",
			wantRes: "1080p",
		},
		{
			name:    "dot in title preserved",
			raw:     "[SubsPlease] Dr. Stone - 03 (1080p) [ABCDEF12].mkv",
			want:    "Dr. Stone",
			wantEp:  3,
			wantSub: "SubsPlease",
			wantRes: "1080p",
		},
		{
			name:    "subtitle with colon preserved",
			raw:     "[ANi] Re:Zero - 02 [1080P][Baha][WEB-DL][AAC AVC][CHT].mp4",
			want:    "Re:Zero",
			wantEp:  2,
			wantSub: "ANi",
			wantRes: "1080p",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseMikanTitle(tc.raw)
			if got.Title != tc.want {
				t.Fatalf("Title = %q, want %q (raw=%q)", got.Title, tc.want, tc.raw)
			}
			if tc.wantEp > 0 && got.Episode != tc.wantEp {
				t.Fatalf("Episode = %v, want %v", got.Episode, tc.wantEp)
			}
			if tc.wantSub != "" && got.Subgroup != tc.wantSub {
				t.Fatalf("Subgroup = %q, want %q", got.Subgroup, tc.wantSub)
			}
			if tc.wantRes != "" && got.Resolution != tc.wantRes {
				t.Fatalf("Resolution = %q, want %q", got.Resolution, tc.wantRes)
			}
		})
	}
}
