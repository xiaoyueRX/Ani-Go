package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
)

func TestNormalizeOpenAIModelsEndpoint(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://api.openai.com", "https://api.openai.com/v1/models"},
		{"https://api.openai.com/", "https://api.openai.com/v1/models"},
		{"https://api.openai.com/v1", "https://api.openai.com/v1/models"},
		{"https://api.openai.com/v1/", "https://api.openai.com/v1/models"},
		{"https://api.openai.com/v1/chat/completions", "https://api.openai.com/v1/models"},
		{"https://api.openai.com/v1/completions", "https://api.openai.com/v1/models"},
		{"https://api.openai.com/v1/responses", "https://api.openai.com/v1/models"},
		{"https://example.com/proxy/v1/chat/completions/", "https://example.com/proxy/v1/models"},
		{"https://example.com/v1/models", "https://example.com/v1/models"},
		{"https://example.com/chat/completions", "https://example.com/v1/models"},
	}
	for _, tc := range cases {
		if got := normalizeOpenAIModelsEndpoint(tc.in); got != tc.want {
			t.Errorf("normalizeOpenAIModelsEndpoint(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsSeedCleanupDownloaderError(t *testing.T) {
	if !isSeedCleanupDownloaderError(downloader.ErrQBListCooldown) {
		t.Fatalf("expected ErrQBListCooldown to be classified as downloader error")
	}
	if !isSeedCleanupDownloaderError(context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded to be classified as downloader error")
	}
	if isSeedCleanupDownloaderError(errors.New("非法参数")) {
		t.Fatalf("expected invalid param error not to be classified as downloader error")
	}
}

type failingListDL struct {
	err error
}

func (f *failingListDL) Name() string                                      { return "qBittorrent" }
func (f *failingListDL) Add(context.Context, core.TorrentItem, string) error { return nil }
func (f *failingListDL) List(context.Context) ([]core.DownloadTask, error)   { return nil, f.err }
func (f *failingListDL) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (f *failingListDL) Delete(context.Context, string, bool) error { return nil }
func (f *failingListDL) Pause(context.Context, string) error        { return nil }
func (f *failingListDL) Resume(context.Context, string) error       { return nil }
func (f *failingListDL) IsAvailable(context.Context) bool           { return true }

func TestPreviewSeedCleanupDownloaderErrorReturns502(t *testing.T) {
	setupTestDB(t)
	s := &Server{
		downloader: &failingListDL{err: downloader.ErrQBListCooldown},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/seedcleanup/preview", nil)
	rec := httptest.NewRecorder()
	s.handlePreviewSeedCleanup(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 Bad Gateway, got %d body=%s", rec.Code, rec.Body.String())
	}
}
