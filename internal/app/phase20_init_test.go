package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/config"
)

func TestInitSourcesDefaultAndExtras(t *testing.T) {
	cfg := &config.Config{}
	cfg.Mikan.Domain = "mikanani.me"

	mikan, yuc, multi := InitSources(cfg)
	if mikan == nil || yuc == nil || multi == nil {
		t.Fatal("expected non-nil default sources")
	}
	if mikan.Name() == "" || yuc.Name() == "" || multi.Name() == "" {
		t.Fatal("expected non-empty source names")
	}

	cfg.Sources.Nyaa.Enabled = true
	cfg.Sources.Nyaa.Domain = "nyaa.si"
	cfg.Sources.ACGRIP.Enabled = true
	cfg.Sources.ACGRIP.Domain = "acg.rip"
	cfg.Sources.AnimeTosho.Enabled = true
	cfg.Sources.AnimeTosho.Domain = "animetosho.org"

	mikan2, yuc2, multi2 := InitSources(cfg)
	if mikan2 == nil || yuc2 == nil || multi2 == nil {
		t.Fatal("expected non-nil sources when extras enabled")
	}
}

func TestInitMetadataSelectionMatrix(t *testing.T) {
	t.Run("none enabled", func(t *testing.T) {
		cfg := &config.Config{}
		if got := InitMetadata(cfg); got != nil {
			t.Fatalf("expected nil provider, got %s", got.Name())
		}
	})

	t.Run("enabled without credentials", func(t *testing.T) {
		cfg := &config.Config{}
		cfg.Metadata.TMDB.Enabled = true
		cfg.Metadata.BGMTV.Enabled = true
		if got := InitMetadata(cfg); got != nil {
			t.Fatalf("expected nil provider without creds, got %s", got.Name())
		}
	})

	t.Run("tmdb only", func(t *testing.T) {
		cfg := &config.Config{}
		cfg.Metadata.TMDB.Enabled = true
		cfg.Metadata.TMDB.APIKey = "mock-tmdb-key"
		got := InitMetadata(cfg)
		if got == nil || got.Name() != "TMDB" {
			t.Fatalf("expected TMDB provider, got %v", got)
		}
	})

	t.Run("bgmtv only with username", func(t *testing.T) {
		cfg := &config.Config{}
		cfg.Metadata.BGMTV.Enabled = true
		cfg.Metadata.BGMTV.Username = "mock-user"
		got := InitMetadata(cfg)
		if got == nil || got.Name() != "BGM.tv" {
			t.Fatalf("expected BGM.tv provider, got %v", got)
		}
	})

	t.Run("both enabled default prefers tmdb", func(t *testing.T) {
		cfg := &config.Config{}
		cfg.Metadata.TMDB.Enabled = true
		cfg.Metadata.TMDB.APIKey = "mock-tmdb-key"
		cfg.Metadata.BGMTV.Enabled = true
		cfg.Metadata.BGMTV.UserToken = "mock-bgm-token"
		got := InitMetadata(cfg)
		if got == nil || got.Name() != "TMDB" {
			t.Fatalf("expected TMDB as default primary, got %v", got)
		}
	})

	t.Run("both enabled with primary bgmtv", func(t *testing.T) {
		cfg := &config.Config{}
		cfg.Metadata.Primary = "bgmtv"
		cfg.Metadata.TMDB.Enabled = true
		cfg.Metadata.TMDB.APIKey = "mock-tmdb-key"
		cfg.Metadata.BGMTV.Enabled = true
		cfg.Metadata.BGMTV.UserToken = "mock-bgm-token"
		got := InitMetadata(cfg)
		if got == nil || got.Name() != "BGM.tv" {
			t.Fatalf("expected BGM.tv when primary=bgmtv, got %v", got)
		}
	})
}

func TestInitAI(t *testing.T) {
	t.Run("disabled returns nil", func(t *testing.T) {
		cfg := &config.Config{}
		called := false
		got := InitAI(cfg, func(*config.Config) (string, string, string) {
			called = true
			return "", "", ""
		})
		if got != nil || called {
			t.Fatalf("expected nil without calling resolver, got=%v called=%v", got, called)
		}
	})

	t.Run("available mock openai endpoint", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[{"id":"mock-model"}]}`))
		}))
		defer srv.Close()

		cfg := &config.Config{}
		cfg.AI.Enabled = true
		cfg.AI.Protocol = "openai"
		got := InitAI(cfg, func(*config.Config) (string, string, string) {
			return srv.URL, "mock-key", "mock-model"
		})
		if got == nil {
			t.Fatal("expected non-nil AI client for reachable endpoint")
		}
	})

	t.Run("missing apiKey for anthropic returns nil", func(t *testing.T) {
		cfg := &config.Config{}
		cfg.AI.Enabled = true
		cfg.AI.Protocol = "anthropic"
		got := InitAI(cfg, func(*config.Config) (string, string, string) {
			return "", "", "mock-model"
		})
		if got != nil {
			t.Fatalf("expected nil for missing anthropic apiKey, got %v", got)
		}
	})
}
