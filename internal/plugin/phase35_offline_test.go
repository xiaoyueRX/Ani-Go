package plugin

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase35_ValidateExternalHTTPURLAndDisallowedIP(t *testing.T) {
	badURLs := []string{
		"",
		"   ",
		"://bad-url",
		"ftp://example.com/poster.jpg",
		"https://user:pass@example.com/poster.jpg",
		"https:///no-host",
		"http://localhost/poster.jpg",
		"http://localhost.localdomain/poster.jpg",
		"http://ip6-localhost/poster.jpg",
		"http://sub.localhost/poster.jpg",
		"http://nas.local/poster.jpg",
		"http://meta.internal/poster.jpg",
		"http://127.0.0.1/poster.jpg",
		"http://10.0.0.1/poster.jpg",
		"http://169.254.169.254/latest/meta-data/",
		"http://0.0.0.0/poster.jpg",
		"http://224.0.0.1/poster.jpg",
	}
	for _, raw := range badURLs {
		if _, err := validateExternalHTTPURL(raw, false); err == nil {
			t.Errorf("expected validateExternalHTTPURL(%q, false) to fail", raw)
		}
	}

	if u, err := validateExternalHTTPURL("http://127.0.0.1:8080/poster.jpg", true); err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatalf("expected allowPrivate=true to accept loopback, got u=%v err=%v", u, err)
	}
	if u, err := validateExternalHTTPURL("https://example.com/poster.jpg", false); err != nil || u.Hostname() != "example.com" {
		t.Fatalf("expected public https URL to pass, got u=%v err=%v", u, err)
	}

	if !isDisallowedIP(nil) {
		t.Error("expected nil IP to be disallowed")
	}
	if !isDisallowedIP(net.ParseIP("0.1.2.3")) {
		t.Error("expected 0.0.0.0/8 IP to be disallowed")
	}
	if !isDisallowedIP(net.ParseIP("::1")) {
		t.Error("expected ::1 to be disallowed")
	}
	if isDisallowedIP(net.ParseIP("8.8.8.8")) {
		t.Error("expected 8.8.8.8 to be allowed")
	}
}

func TestPhase35_PayloadExtractorsAndDisplayTitle(t *testing.T) {
	aVal := core.Anime{TitleCN: " 葬送的芙莉莲 ", TitleJP: "葬送のフリーレン", TitleEN: "Frieren", Type: "TV"}
	if got := extractAnimeFromPayload(map[string]interface{}{"anime": aVal}); got.TitleCN != aVal.TitleCN {
		t.Fatalf("extractAnimeFromPayload value mismatch: %+v", got)
	}
	if got := extractAnimeFromPayload(map[string]interface{}{"anime": &aVal}); got.TitleEN != "Frieren" {
		t.Fatalf("extractAnimeFromPayload ptr mismatch: %+v", got)
	}
	if got := extractAnimeFromPayload(map[string]interface{}{"anime": (*core.Anime)(nil)}); got.TitleCN != "" {
		t.Fatalf("expected zero anime for nil ptr, got %+v", got)
	}

	epVal := core.Episode{Season: 1, Number: 8, Title: "EP08"}
	if got := extractEpisodeFromPayload(map[string]interface{}{"episode": epVal}); got.Number != 8 {
		t.Fatalf("extractEpisodeFromPayload value mismatch: %+v", got)
	}
	if got := extractEpisodeFromPayload(map[string]interface{}{"episode": &epVal}); got.Title != "EP08" {
		t.Fatalf("extractEpisodeFromPayload ptr mismatch: %+v", got)
	}
	if got := extractEpisodeFromPayload(map[string]interface{}{"episode": (*core.Episode)(nil)}); got.Number != 0 {
		t.Fatalf("expected zero episode for nil ptr, got %+v", got)
	}

	if got := resolveDisplayTitle(core.Anime{TitleCN: " 中文名 ", TitleJP: "日文", TitleEN: "EN"}); got != "中文名" {
		t.Fatalf("expected TitleCN, got %q", got)
	}
	if got := resolveDisplayTitle(core.Anime{TitleJP: " 日文名 ", TitleEN: "EN"}); got != "日文名" {
		t.Fatalf("expected TitleJP, got %q", got)
	}
	if got := resolveDisplayTitle(core.Anime{TitleEN: " English Name "}); got != "English Name" {
		t.Fatalf("expected TitleEN, got %q", got)
	}
	if !isMovieAnime(core.Anime{}, map[string]interface{}{"anime_type": "剧场版"}) {
		t.Error("expected movie anime from payload anime_type")
	}
	if normalizeTMDBID(" tv/12345 ") != "12345" || normalizeTMDBID("movie/678") != "678" {
		t.Error("normalizeTMDBID failed")
	}
}

func TestPhase35_DownloadPosterBranches(t *testing.T) {
	dir := t.TempDir()
	openDir := func(path string) (*os.Root, error) {
		return os.OpenRoot(filepath.Dir(path))
	}

	p := &NFOScraperPlugin{allowPrivateForTest: true}
	p.enabled.Store(false)
	// Inactive plugin returns immediately
	p.downloadPoster(context.Background(), dir, "http://127.0.0.1/none.jpg", openDir)
	p.enabled.Store(true)

	// Invalid URL (SSRF when allowPrivateForTest=false)
	p.allowPrivateForTest = false
	p.downloadPoster(context.Background(), dir, "http://127.0.0.1/blocked.jpg", openDir)
	p.allowPrivateForTest = true

	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
		case "bad-ct":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html>no image</html>"))
		case "empty":
			w.Header().Set("Content-Type", "image/jpeg")
			w.WriteHeader(http.StatusOK)
		case "too-large-header":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", "99999999")
			w.WriteHeader(http.StatusOK)
		case "ok":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10})
		}
	}))
	defer srv.Close()

	for _, m := range []string{"500", "bad-ct", "empty", "too-large-header"} {
		mode = m
		p.downloadPoster(context.Background(), dir, srv.URL+"/"+m, openDir)
		if _, err := os.Stat(filepath.Join(dir, "poster.jpg")); err == nil {
			t.Fatalf("poster.jpg should not exist for mode %s", m)
		}
	}

	mode = "ok"
	p.downloadPoster(context.Background(), dir, srv.URL+"/ok.jpg", openDir)
	data, err := os.ReadFile(filepath.Join(dir, "poster.jpg"))
	if err != nil || len(data) != 6 {
		t.Fatalf("expected poster.jpg to be written, len=%d err=%v", len(data), err)
	}
	// Already exists -> fast skip
	p.downloadPoster(context.Background(), dir, srv.URL+"/ok.jpg", openDir)
}

func TestPhase35_PanelCredentialsAndContextHelpers(t *testing.T) {
	if err := database.Init(filepath.Join(t.TempDir(), "p35_cred.db")); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}

	m := NewManager(nil, nil, nil)
	ctx := context.Background()

	// Inactive / nil scope
	if _, err := m.AccessPanelCredential(ctx, nil, nil); !errors.Is(err, ErrPanelInactive) {
		t.Fatalf("expected ErrPanelInactive for nil scope, got %v", err)
	}

	pluginID := "cred-webhook"
	info := PluginInfo{
		ID:   pluginID,
		Name: "Cred Webhook",
		URL:  "https://example.com/hook",
		Panel: &Panel{
			Credential: &PanelCredential{Label: "Token"},
		},
	}
	pctx := NewPluginContext(pluginID, m.bus, m.coreCtx)
	m.mu.Lock()
	m.pluginContexts[pluginID] = pctx
	m.pluginStates[pluginID] = StateActive
	m.runningWebhooks[pluginID] = info
	m.mu.Unlock()

	// Stored DB read -> none
	val, err := m.AccessPanelCredential(ctx, pctx, nil)
	if err != nil || val.Configured || val.Source != "none" {
		t.Fatalf("expected unconfigured none, got %+v err=%v", val, err)
	}

	// Stored DB save
	tok := "secret-token-p35"
	savedTok, err := m.StoredPanelCredential(ctx, pctx, &tok)
	if err != nil || savedTok != tok {
		t.Fatalf("expected saved token, got %q err=%v", savedTok, err)
	}

	// Stored DB read back
	val, err = m.AccessPanelCredential(ctx, pctx, nil)
	if err != nil || !val.Configured || val.Source != "stored" || val.Token != tok {
		t.Fatalf("expected stored token, got %+v err=%v", val, err)
	}

	// Stored DB delete (empty string)
	empty := ""
	val, err = m.AccessPanelCredential(ctx, pctx, &empty)
	if err != nil || val.Configured || val.Source != "none" {
		t.Fatalf("expected deleted token -> none, got %+v err=%v", val, err)
	}

	// Environment override + read-only write guard
	envKey := "P35_TEST_PANEL_CRED_TOKEN"
	t.Setenv(envKey, "env-secret-123")
	pctx.RegisterService(PanelCredentialService, PanelCredentialStorage{EnvironmentKey: envKey})

	val, err = m.AccessPanelCredential(ctx, pctx, nil)
	if err != nil || !val.Configured || val.Source != "environment" || val.Token != "env-secret-123" {
		t.Fatalf("expected env credential, got %+v err=%v", val, err)
	}
	if _, err := m.AccessPanelCredential(ctx, pctx, &tok); !errors.Is(err, ErrPanelCredentialReadOnly) {
		t.Fatalf("expected ErrPanelCredentialReadOnly, got %v", err)
	}

	// Exercise PluginContext getters & MustGetService
	_, _ = pctx.Deadline()
	_ = pctx.Value("missing")
	_ = pctx.GetConfig()
	_ = pctx.GetEventBus()
	_ = pctx.GetPluginManager()
	_ = pctx.GetOrganizer()
	_ = pctx.GetDownloader()
	_ = pctx.GetSource()
	_ = pctx.GetMetadataProvider()
	_ = pctx.GetAIClassifier()
	_ = pctx.GetScheduler()
	_ = pctx.GetNotifier()
	_ = pctx.GetBackupManager()
	_ = pctx.GetTaskParser()
	_ = pctx.GetSearch()
	if got := pctx.MustGetService(PanelCredentialService); got == nil {
		t.Fatal("expected MustGetService to return registered service")
	}

	// IsPanelCredentialSetting helper
	if !IsPanelCredentialSetting("PLUGIN_PANEL_CREDENTIAL_abc") || IsPanelCredentialSetting("OTHER_KEY") {
		t.Fatal("IsPanelCredentialSetting mismatch")
	}
	keys := PanelCredentialSettingKeys([]PluginInfo{info})
	if len(keys) != 1 || !strings.HasPrefix(panelCredentialKey(info), panelCredentialPrefix) {
		t.Fatalf("unexpected panel credential keys: %+v", keys)
	}
}
