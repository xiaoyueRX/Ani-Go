package seedcleanup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

func TestPathGuard_BoundaryCases(t *testing.T) {
	tmp := t.TempDir()
	dlDir := filepath.Join(tmp, "downloads")
	tvDir := filepath.Join(tmp, "tv")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	guard := BuildPathGuard(nil, cfg, tvDir)

	// deleteFiles=false should pass even with unusual savePath
	if _, err := guard.ValidateTorrentForDelete(core.DownloadTask{Hash: "abc", SavePath: "/anywhere", Name: "show.mkv"}, nil, false); err != nil {
		t.Fatalf("expected deleteFiles=false to be allowed, got %v", err)
	}

	// deleteFiles=true rejects empty / relative / root / canonical TV dir
	for _, bad := range []string{"", "/", tvDir} {
		if _, err := guard.ValidateTorrentForDelete(core.DownloadTask{Hash: "abc", SavePath: bad, Name: "ep01.mkv"}, nil, true); err == nil {
			t.Fatalf("expected %q to be rejected for deleteFiles=true", bad)
		}
	}

	// Dangling symlink best-effort resolution must not panic
	dangling := filepath.Join(dlDir, "dangling_link")
	_ = os.Symlink(filepath.Join(tmp, "nonexistent"), dangling)
	if got := resolveSymlinksBestEffort(dangling); got == "" {
		t.Fatal("expected non-empty resolved path for dangling symlink")
	}

	// Legit download path inside dlDir should be allowed
	if _, err := guard.ValidateTorrentForDelete(core.DownloadTask{Hash: "abc", SavePath: dlDir, Name: "ep01.mkv"}, nil, true); err != nil {
		t.Fatalf("expected legit path inside dlDir to be allowed, got %v", err)
	}
}
