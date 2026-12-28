package scheduler

import (
	"bytes"
	"context"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase35C_RSSSkipLogDistinguishesGlobalAndSubSource(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p35_rss.db")); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}

	items := []core.TorrentItem{
		{Title: "[TestSub] Unmatched Anime - 01 [1080p]", URL: "https://example.test/unmatched-1.torrent"},
	}

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	s := &Scheduler{}
	s.processRSSFeed(context.Background(), items, nil, core.RSSModePersonal, true)
	globalLogs := buf.String()
	if !strings.Contains(globalLogs, "个人RSS模式:") || !strings.Contains(globalLogs, "[全局个人RSS]") {
		t.Fatalf("expected global personal RSS tag in log, got: %s", globalLogs)
	}

	buf.Reset()
	sub := database.Subscription{TitleCN: "其他番剧", RSSURL: "https://example.test/sub.xml"}
	s.processRSSFeed(context.Background(), items, []database.Subscription{sub}, core.RSSModePersonal, false)
	subLogs := buf.String()
	if !strings.Contains(subLogs, "个人RSS模式:") || !strings.Contains(subLogs, "[单订阅RSS]") {
		t.Fatalf("expected single-subscription RSS tag in log, got: %s", subLogs)
	}
}
