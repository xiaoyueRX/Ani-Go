package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

type p41FakeNotifyController struct {
	enabled  bool
	reloaded int
}

func (f *p41FakeNotifyController) SetEnabled(enabled bool) { f.enabled = enabled }
func (f *p41FakeNotifyController) IsEnabled() bool         { return f.enabled }
func (f *p41FakeNotifyController) Reload()                 { f.reloaded++ }

func TestPhase41_ProvenancePayloadIntPanelResultAndController(t *testing.T) {
	// IsOfficialPluginID
	for _, id := range []string{"metadata-mapping", "standard-naming", "yuc_schedule", "data-migrate", "extended-notifiers", "nfo_scraper", Cloud115ID} {
		if !IsOfficialPluginID(id) {
			t.Fatalf("expected %q to be official plugin ID", id)
		}
	}
	if IsOfficialPluginID("custom-community-x") || IsOfficialPluginID("") {
		t.Fatal("non-official plugin ID should return false")
	}

	// extractPayloadInt
	if extractPayloadInt(7) != 7 || extractPayloadInt(int64(8)) != 8 || extractPayloadInt(float64(9.5)) != 9 || extractPayloadInt("10") != 0 || extractPayloadInt(nil) != 0 {
		t.Fatal("extractPayloadInt mismatch")
	}

	// PanelResult.MarshalJSON
	bMsg, err := (PanelResult{Message: "done"}).MarshalJSON()
	if err != nil || !strings.Contains(string(bMsg), `"message":"done"`) {
		t.Fatalf("unexpected message JSON: %s err=%v", string(bMsg), err)
	}
	bPage, err := (PanelResult{Page: 1, PageCount: 3}).MarshalJSON()
	if err != nil || !strings.Contains(string(bPage), `"tasks":[]`) {
		t.Fatalf("expected empty tasks array for Page>0: %s err=%v", string(bPage), err)
	}
	bTasks, err := (PanelResult{Page: 1, PageCount: 1, Tasks: []PanelTask{{InfoHash: "h1", Name: "ep1", Status: "ok", Progress: 100}}}).MarshalJSON()
	if err != nil || !strings.Contains(string(bTasks), `"info_hash":"h1"`) {
		t.Fatalf("unexpected tasks JSON: %s err=%v", string(bTasks), err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(bTasks, &decoded); err != nil {
		t.Fatal(err)
	}

	// ExtendedNotifiersPlugin.SetController
	ext := &ExtendedNotifiersPlugin{}
	ext.enabled.Store(true)
	ctrl := &p41FakeNotifyController{}
	ext.SetController(ctrl)
	if !ctrl.enabled {
		t.Fatal("expected controller to sync enabled=true")
	}
	ext.SetController(nil)
	ext.enabled.Store(false)
	ext.SetController(ctrl)
	if ctrl.enabled {
		t.Fatal("expected controller to sync enabled=false")
	}
}

func TestPhase41_ManagerGetPluginsSSRFSafeClientAndInitGeekNaming(t *testing.T) {
	bus := newTestBus()
	mgr := NewManager(bus)
	if mgr.GetBus() != bus {
		t.Fatal("expected GetBus to return bus")
	}
	list := mgr.GetPlugins()
	if plugins, ok := list.([]PluginInfo); !ok || plugins == nil {
		t.Fatalf("expected non-nil []PluginInfo from GetPlugins(), got %T", list)
	}

	// InitGeekNaming nil-safe & idempotent hook behavior
	InitGeekNaming(nil)
	hm := core.NewWaterfallHookManager()
	InitGeekNaming(hm)
	InitGeekNaming(hm) // idempotent re-register

	gotPath, cancelled, _ := hm.ExecuteNamingHooks(context.Background(), core.NamingHookInput{RenderedPath: "/tv/Show:1/ep?.mkv"})
	if cancelled || gotPath == "" {
		t.Fatalf("ExecuteNamingHooks unexpected: path=%q cancelled=%v", gotPath, cancelled)
	}

	// Disabled branch passes through unchanged
	DefaultGeekNamingPlugin.enabled.Store(false)
	t.Cleanup(func() { DefaultGeekNamingPlugin.enabled.Store(false) })
	gotOff, cancelledOff, _ := hm.ExecuteNamingHooks(context.Background(), core.NamingHookInput{RenderedPath: "/tv/Raw:Path/ep.mkv"})
	if cancelledOff || gotOff != "/tv/Raw:Path/ep.mkv" {
		t.Fatalf("expected unchanged path when disabled, got %q cancelled=%v", gotOff, cancelledOff)
	}

	// newSSRFSafeHTTPClient: allowPrivate true vs false + CheckRedirect bounds
	privClient := newSSRFSafeHTTPClient(2*time.Second, true)
	if privClient == nil || privClient.CheckRedirect == nil {
		t.Fatal("expected privClient with CheckRedirect")
	}
	pubClient := newSSRFSafeHTTPClient(2*time.Second, false)
	if pubClient == nil || pubClient.CheckRedirect == nil {
		t.Fatal("expected pubClient with CheckRedirect")
	}
	loopURL, _ := url.Parse("http://127.0.0.1:8080/x")
	req := &http.Request{URL: loopURL}
	tooMany := make([]*http.Request, 5)
	if err := privClient.CheckRedirect(req, tooMany); err == nil {
		t.Fatal("expected redirect limit error for privClient")
	}
	if err := pubClient.CheckRedirect(req, tooMany); err == nil {
		t.Fatal("expected redirect limit error for pubClient")
	}
	if err := privClient.CheckRedirect(req, nil); err != nil {
		t.Fatalf("expected privClient to allow loopback redirect, got %v", err)
	}
	if err := pubClient.CheckRedirect(req, nil); err == nil {
		t.Fatal("expected pubClient to block loopback redirect")
	}
}

func TestPhase41_MetadataMappingAndNFOScraperEdges(t *testing.T) {
	// parseSubID all type branches
	cases := []struct {
		payload map[string]interface{}
		want    uint
	}{
		{nil, 0},
		{map[string]interface{}{"subscription_id": uint(5)}, 5},
		{map[string]interface{}{"subscription_id": int(6)}, 6},
		{map[string]interface{}{"subscription_id": int(-1)}, 0},
		{map[string]interface{}{"subscription_id": int64(7)}, 7},
		{map[string]interface{}{"subscription_id": uint64(8)}, 8},
		{map[string]interface{}{"subscription_id": float64(9)}, 9},
		{map[string]interface{}{"subscription_id": "10"}, 0},
	}
	for _, tc := range cases {
		if got := parseSubID(core.Event{Payload: tc.payload}); got != tc.want {
			t.Fatalf("parseSubID(%v) = %d, want %d", tc.payload, got, tc.want)
		}
	}

	// MetadataMappingPlugin isActive, dispatchMapEvent, mapOne offline paths
	if err := database.Init(filepath.Join(t.TempDir(), "p41_plugin.db")); err != nil {
		t.Fatal(err)
	}
	subAlreadyMapped := database.Subscription{
		TitleCN:          "已映射番剧",
		MetadataProvider: "BGM.tv",
		MetadataID:       "10001",
		TMDBID:           "tv/20001",
		IMDBID:           "tt1234567",
		SeriesID:         "col-1",
	}
	if err := database.DB.Create(&subAlreadyMapped).Error; err != nil {
		t.Fatal(err)
	}

	mp := &MetadataMappingPlugin{}
	if mp.isActive(context.Background()) {
		t.Fatal("new MetadataMappingPlugin should be inactive")
	}
	mp.enabled.Store(true)
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if mp.isActive(cctx) {
		t.Fatal("canceled context must make isActive return false")
	}

	pctx := NewPluginContext("metadata-mapping", newTestBus(), nil)
	defer pctx.Dispose()

	// dispatchMapEvent guards: subID=0, nil pctx, valid mapped sub (use separate pctx & Dispose to wait for goroutine)
	pctxDispatch := NewPluginContext("metadata-mapping", newTestBus(), nil)
	mp.dispatchMapEvent(core.Event{}, pctxDispatch)
	mp.dispatchMapEvent(core.Event{Payload: map[string]interface{}{"subscription_id": subAlreadyMapped.ID}}, nil)
	mp.dispatchMapEvent(core.Event{Payload: map[string]interface{}{"subscription_id": subAlreadyMapped.ID}}, pctxDispatch)
	pctxDispatch.Dispose()

	// mapOne direct: already-mapped early return, nonexistent sub, inFlight dedupe
	mp.mapOne(context.Background(), subAlreadyMapped.ID, pctx)
	mp.mapOne(context.Background(), 999999, pctx)
	if !mp.acquireInFlight(888888) {
		t.Fatal("expected acquireInFlight true")
	}
	mp.mapOne(context.Background(), 888888, pctx) // skipped due to inFlight
	mp.releaseInFlight(888888)
	mp.mapOne(cctx, subAlreadyMapped.ID, pctx) // skipped due to canceled ctx

	// NFOScraperPlugin isActive & generateEpisodeNFO / generateTVShowNFO / generateMovieNFO
	nfo := NewNFOScraperPlugin()
	if nfo.isActive(context.Background()) {
		t.Fatal("new NFOScraperPlugin should be inactive")
	}
	dir := t.TempDir()
	epMedia := filepath.Join(dir, "Show", "Season 1", "S01E01.mkv")
	_ = os.MkdirAll(filepath.Dir(epMedia), 0755)
	_ = os.WriteFile(epMedia, []byte("mkv"), 0644)

	anime := core.Anime{ID: "42", TitleCN: "测试番剧", TitleJP: "テスト", Year: 2026, Season: 1, Description: "desc", TMDBID: "tv/77", IMDBID: "tt0077"}
	ep := core.Episode{Season: 1, Number: 2} // empty title exercises default `第 2 集`

	// Inactive -> no files created
	nfo.generateEpisodeNFO(context.Background(), epMedia, anime, ep, nil)
	nfo.generateTVShowNFO(context.Background(), filepath.Join(dir, "Show"), anime, nil)
	nfo.generateMovieNFO(context.Background(), dir, anime, nil)
	if _, err := os.Stat(filepath.Join(dir, "movie.nfo")); !os.IsNotExist(err) {
		t.Fatal("inactive NFO plugin must not write files")
	}

	// Active -> writes all 3 NFOs, second call skips existing files, bad openDir exercises write error paths
	nfo.enabled.Store(true)
	nfo.generateEpisodeNFO(context.Background(), epMedia, anime, ep, nil)
	nfo.generateEpisodeNFO(context.Background(), epMedia, anime, ep, nil) // existing skip
	nfo.generateTVShowNFO(context.Background(), filepath.Join(dir, "Show"), anime, nil)
	nfo.generateTVShowNFO(context.Background(), filepath.Join(dir, "Show"), anime, nil) // existing skip
	nfo.generateMovieNFO(context.Background(), dir, anime, nil)
	nfo.generateMovieNFO(context.Background(), dir, anime, nil) // existing skip

	epNFOBytes, err := os.ReadFile(strings.TrimSuffix(epMedia, ".mkv") + ".nfo")
	if err != nil || !strings.Contains(string(epNFOBytes), "第 2 集") {
		t.Fatalf("expected fallback episode title in episode nfo, got %q err=%v", string(epNFOBytes), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Show", "tvshow.nfo")); err != nil {
		t.Fatalf("expected tvshow.nfo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "movie.nfo")); err != nil {
		t.Fatalf("expected movie.nfo: %v", err)
	}

	failOpen := func(string) (*os.Root, error) { return nil, errors.New("volume unavailable") }
	errDir := filepath.Join(dir, "errcase")
	_ = os.MkdirAll(errDir, 0755)
	nfo.generateEpisodeNFO(context.Background(), filepath.Join(errDir, "E01.mkv"), anime, ep, failOpen)
	nfo.generateTVShowNFO(context.Background(), errDir, anime, failOpen)
	nfo.generateMovieNFO(context.Background(), errDir, anime, failOpen)
}
