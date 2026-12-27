package cloud115

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrmPathTraversalAndRootBoundary(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/mnt/115/anime", false},
		{"/mnt/115/../etc/passwd", true},
		{`..\windows\system32`, true},
		{"a/b/..hidden/file.mkv", false},
		{"a/b/../c/file.mkv", true},
		{"..", true},
	}
	for _, tc := range cases {
		if got := containsParentTraversal(tc.path); got != tc.want {
			t.Errorf("containsParentTraversal(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}

	root := t.TempDir()
	if err := verifyWithinRoot(root, filepath.Join(root, "Show", "ep01.strm")); err != nil {
		t.Fatalf("expected inside root path to pass, got %v", err)
	}
	outside := filepath.Join(filepath.Dir(root), "escape.strm")
	if err := verifyWithinRoot(root, outside); err == nil {
		t.Fatalf("expected outside root path %q to be rejected", outside)
	}
}

func TestEncodeCloudPath_UnicodeAndSpecialChars(t *testing.T) {
	got := encodeCloudPath(`/云下载/葬送的芙莉莲 [1080P]/第 01 话 & 特典?.mkv`)
	if !strings.HasPrefix(got, "/%E4%BA%91%E4%B8%8B%E8%BD%BD/") {
		t.Fatalf("expected UTF-8 chinese segment to be percent-encoded, got %q", got)
	}
	if strings.Contains(got, " ") || strings.Contains(got, "[") || strings.Contains(got, "]") || strings.Contains(got, "?") {
		t.Fatalf("expected space/brackets/query chars to be encoded, got %q", got)
	}
	if !strings.Contains(got, "%20") || !strings.Contains(got, "%5B1080P%5D") || !strings.Contains(got, "%3F") {
		t.Fatalf("expected RFC 3986 path escaping, got %q", got)
	}
	if strings.Contains(got, "%2F") {
		t.Fatalf("path separators must not be encoded, got %q", got)
	}
}

func TestWriteStrmAtomic_OverwriteAndNoTempLeak(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "Season 1", "Show S01E01.strm")
	if err := writeStrmAtomic(dst, "http://127.0.0.1:8095/v1\n"); err != nil {
		t.Fatalf("initial write failed: %v", err)
	}
	if err := writeStrmAtomic(dst, "http://127.0.0.1:8095/v2\n"); err != nil {
		t.Fatalf("overwrite failed: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read back failed: %v", err)
	}
	if strings.TrimSpace(string(raw)) != "http://127.0.0.1:8095/v2" {
		t.Fatalf("unexpected content: %q", string(raw))
	}
	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatalf("readdir failed: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".anigo-strm-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file: %s", e.Name())
		}
	}
}

func TestStrmTaskDedupKey_Stability(t *testing.T) {
	k1 := StrmTaskDedupKey(Task{InfoHash: "  AB12CD  ", FileID: "fid-1"})
	k2 := StrmTaskDedupKey(Task{InfoHash: "ab12cd", FileID: "fid-2"})
	if k1 != "ab12cd" || k1 != k2 {
		t.Fatalf("expected case/whitespace-insensitive info_hash key, got %q and %q", k1, k2)
	}
	if got := StrmTaskDedupKey(Task{FileID: "  dir-99  "}); got != "fid:dir-99" {
		t.Fatalf("expected fallback fid:dir-99, got %q", got)
	}
	if got := StrmTaskDedupKey(Task{}); got != "" {
		t.Fatalf("expected empty key when both hash and file_id missing, got %q", got)
	}
}
