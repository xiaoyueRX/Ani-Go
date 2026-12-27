package api

import (
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func TestUpgradePosterURLMultiPlatform(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "mikan strip thumbnail query",
			in:   "https://mikanani.kas.pub/images/Bangumi/202610/141f941f.jpg?width=400&height=400&format=webp",
			want: "https://mikanani.kas.pub/images/Bangumi/202610/141f941f.jpg",
		},
		{
			name: "bilibili strip @resize suffix",
			in:   "http://i0.hdslb.com/bfs/bangumi/image/abc123.png@220w_300h.webp",
			want: "https://i0.hdslb.com/bfs/bangumi/image/abc123.png",
		},
		{
			name: "bangumi upgrade http and medium to large",
			in:   "http://lain.bgm.tv/pic/cover/c/ab/cd/12345.jpg",
			want: "https://lain.bgm.tv/pic/cover/l/ab/cd/12345.jpg",
		},
		{
			name: "tmdb upgrade w500 to w780",
			in:   "https://image.tmdb.org/t/p/w500/poster123.jpg",
			want: "https://image.tmdb.org/t/p/w780/poster123.jpg",
		},
		{
			name: "anilist upgrade medium to large",
			in:   "https://s4.anilist.co/file/anilistcdn/media/anime/cover/medium/bx123.jpg",
			want: "https://s4.anilist.co/file/anilistcdn/media/anime/cover/large/bx123.jpg",
		},
		{
			name: "mal upgrade thumbnail to large",
			in:   "https://cdn.myanimelist.net/images/anime/1234/56789t.jpg",
			want: "https://cdn.myanimelist.net/images/anime/1234/56789l.jpg",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := UpgradePosterURL(tc.in)
			if got != tc.want {
				t.Fatalf("UpgradePosterURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestEnrichSchedulePostersPrefersSubscriptionTMDBAndUpgradesMikan(t *testing.T) {
	s := &Server{}
	schedule := []source.WeekDayItem{
		{
			DayOfWeek: 1,
			Label:     "星期一",
			Items: []core.TorrentItem{
				{
					Title:      "葬送的芙莉莲",
					SourceName: "Mikan",
					BangumiID:  "3141",
					CoverURL:   "https://mikanani.kas.pub/images/Bangumi/202310/frieren.jpg?width=400&height=400&format=webp",
				},
				{
					Title:      "未订阅新番",
					SourceName: "Mikan",
					BangumiID:  "9999",
					CoverURL:   "https://mikanani.me/images/Bangumi/202610/new.jpg?width=400&height=400&format=webp",
				},
			},
		},
	}
	subs := []database.Subscription{
		{
			TitleCN:  "葬送的芙莉莲",
			MikanID:  "3141",
			CoverURL: "https://image.tmdb.org/t/p/w500/frieren-hd.jpg",
		},
	}

	got := s.enrichSchedulePosters(schedule, subs)
	if got[0].Items[0].CoverURL != "https://image.tmdb.org/t/p/w780/frieren-hd.jpg" {
		t.Fatalf("expected TMDB w780 poster for subscribed anime, got %q", got[0].Items[0].CoverURL)
	}
	if got[0].Items[1].CoverURL != "https://mikanani.me/images/Bangumi/202610/new.jpg" {
		t.Fatalf("expected stripped Mikan HD poster, got %q", got[0].Items[1].CoverURL)
	}
}
