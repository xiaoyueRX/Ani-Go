package relay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase34StageCopyAndSymlinkEscape(t *testing.T) {
	tmp := t.TempDir()
	stageDir := filepath.Join(tmp, "stage")
	localSave := filepath.Join(tmp, "local")
	outsideFile := filepath.Join(tmp, "outside.mkv")
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Empty list
	if _, err := verifyStagedFiles(stageDir, nil); err == nil {
		t.Fatal("expected error for empty expected list")
	}

	// Invalid size
	if _, err := verifyStagedFiles(stageDir, []TransferFile{{RelPath: "a.mkv", Size: 0}}); err == nil {
		t.Fatal("expected error for zero expected size")
	}

	// Missing file
	if _, err := verifyStagedFiles(stageDir, []TransferFile{{RelPath: "missing.mkv", Size: 5}}); err == nil {
		t.Fatal("expected error for missing file")
	}

	// Symlink escape
	linkPath := filepath.Join(stageDir, "escape.mkv")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := ensureNoSymlinkEscape(stageDir, "escape.mkv"); err == nil {
		t.Fatal("expected symlink escape error")
	}

	// Dangling symlink
	dangling := filepath.Join(stageDir, "dangling.mkv")
	_ = os.Symlink(filepath.Join(tmp, "nonexistent.mkv"), dangling)
	if err := ensureNoSymlinkEscape(stageDir, "dangling.mkv"); err == nil {
		t.Fatal("expected dangling symlink error")
	}

	// Non-regular file (directory)
	if err := os.MkdirAll(filepath.Join(stageDir, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyStagedFiles(stageDir, []TransferFile{{RelPath: "dir", Size: 4}}); err == nil {
		t.Fatal("expected error for non-regular file")
	}

	// Size mismatch
	epFile := filepath.Join(stageDir, "ep1.mkv")
	if err := os.WriteFile(epFile, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyStagedFiles(stageDir, []TransferFile{{RelPath: "ep1.mkv", Size: 10}}); err == nil {
		t.Fatal("expected error for size mismatch")
	}

	// Happy path verify + copyAndSwap + installVerifiedFiles
	verified, err := verifyStagedFiles(stageDir, []TransferFile{{RelPath: "ep1.mkv", Size: 5}})
	if err != nil || len(verified) != 1 {
		t.Fatalf("verifyStagedFiles failed: %v", err)
	}
	dstSwap := filepath.Join(tmp, "swapped.mkv")
	if err := copyAndSwapFile(epFile, dstSwap); err != nil {
		t.Fatalf("copyAndSwapFile failed: %v", err)
	}
	if err := copyAndSwapFile(filepath.Join(tmp, "missing-src"), dstSwap); err == nil {
		t.Fatal("expected error for missing src in copyAndSwapFile")
	}

	// Re-create staged file for installVerifiedFiles (copyAndSwapFile removes src)
	if err := os.WriteFile(epFile, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create stale .!qB and ensure installVerifiedFiles cleans and moves
	_ = os.MkdirAll(localSave, 0o755)
	staleQB := filepath.Join(localSave, "ep1.mkv.!qB")
	_ = os.WriteFile(staleQB, []byte("partial"), 0o644)
	installed, err := installVerifiedFiles(localSave, verified)
	if err != nil || len(installed) != 1 {
		t.Fatalf("installVerifiedFiles failed: %v", err)
	}
	if _, err := os.Stat(staleQB); !os.IsNotExist(err) {
		t.Fatal("expected stale .!qB file to be removed")
	}
}

func TestPhase34SSHResolveAndFakeRsyncFailure(t *testing.T) {
	adapter := &SFTPRsyncAdapter{
		sshHost:    "example.invalid",
		sshPort:    22,
		username:   "relay",
		remoteDir:  "/downloads/anime",
		sshKeyPath: "/nonexistent/key",
	}

	// resolveRemoteFilePath cases
	if got := adapter.resolveRemoteFilePath("/custom/save", `sub\ep1.mkv`); got != "/custom/save/sub/ep1.mkv" {
		t.Fatalf("resolveRemoteFilePath custom = %q", got)
	}
	if got := adapter.resolveRemoteFilePath("", "ep2.mkv"); got != "/downloads/anime/ep2.mkv" {
		t.Fatalf("resolveRemoteFilePath default = %q", got)
	}
	adapterEmpty := &SFTPRsyncAdapter{}
	if got := adapterEmpty.resolveRemoteFilePath("", "ep3.mkv"); got != "ep3.mkv" {
		t.Fatalf("resolveRemoteFilePath empty = %q", got)
	}

	// Empty files / empty stage dir
	if _, err := adapter.Transfer(context.Background(), TransferRequest{}); err == nil {
		t.Fatal("expected error for empty files")
	}
	if _, err := adapter.Transfer(context.Background(), TransferRequest{Files: []TransferFile{{RelPath: "a.mkv", Size: 1}}}); err == nil {
		t.Fatal("expected error for empty stage dir")
	}

	// Fake failing rsync + dummy ssh in local PATH
	binDir := t.TempDir()
	fakeRsync := filepath.Join(binDir, "rsync")
	fakeSSH := filepath.Join(binDir, "ssh")
	if err := os.WriteFile(fakeRsync, []byte("#!/bin/sh\necho 'simulated rsync failure' >&2\nexit 12\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fakeSSH, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	stageDir := t.TempDir()
	_, err := adapter.Transfer(context.Background(), TransferRequest{
		RemoteSavePath: "/downloads/anime",
		LocalStageDir:  stageDir,
		Files:          []TransferFile{{RelPath: "ep1.mkv", Size: 5}},
	})
	if err == nil || !strings.Contains(err.Error(), "rsync") {
		t.Fatalf("expected fake rsync failure, got: %v", err)
	}
}

func TestPhase34RemoteQBParseAndDeleteOffline(t *testing.T) {
	// parseRemoteQBTorrents error & edge cases
	if _, err := parseRemoteQBTorrents(strings.NewReader("{bad")); err == nil {
		t.Fatal("expected error for malformed JSON")
	}
	done := int64(50)
	raw, _ := json.Marshal([]map[string]any{
		{
			"hash":          "abc123",
			"name":          "Test Show",
			"size":          100,
			"completed":     done,
			"progress":      1.0,
			"added_on":      1700000000,
			"last_activity": 1700000100,
		},
		{
			"hash":        "def456",
			"name":        "Bad Remaining",
			"size":        0,
			"amount_left": -5,
		},
	})
	tasks, err := parseRemoteQBTorrents(strings.NewReader(string(raw)))
	if err != nil || len(tasks) != 2 {
		t.Fatalf("parseRemoteQBTorrents failed: %v len=%d", err, len(tasks))
	}
	if tasks[0].Progress >= 1.0 {
		t.Fatalf("expected progress clamped below 1 when remaining > 0, got %v", tasks[0].Progress)
	}

	// DeleteTorrent with httptest server (403 -> relogin -> 200, and 500 error)
	var failDelete bool
	var deleteAttempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/delete":
			deleteAttempts++
			if failDelete {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("db busy"))
				return
			}
			if deleteAttempts == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, err := NewRemoteQBClient(srv.URL, "u", "p")
	if err != nil {
		t.Fatalf("NewRemoteQBClient failed: %v", err)
	}
	if err := client.DeleteTorrent(context.Background(), " ", false); err == nil {
		t.Fatal("expected error for empty hash")
	}
	if err := client.DeleteTorrent(context.Background(), "abc123", true); err != nil {
		t.Fatalf("expected DeleteTorrent to succeed after relogin, got: %v", err)
	}
	failDelete = true
	if err := client.DeleteTorrent(context.Background(), "abc123", false); err == nil {
		t.Fatal("expected error on 500 delete response")
	}
}

func TestPhase34RelayListFilesAndAdapterErrors(t *testing.T) {
	// NewTransferAdapter unsupported mode / missing fields
	if _, err := NewTransferAdapter(Config{TransferMode: "ftp-invalid"}); err == nil {
		t.Fatal("expected error for invalid transfer mode")
	}

	// ListFiles via httptest
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/files":
			if mode == "err500" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if mode == "badjson" {
				_, _ = w.Write([]byte("{bad"))
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "show/ep01.mkv", "size": 1024, "progress": 1.0},
			})
		}
	}))
	defer srv.Close()

	client, err := NewRemoteQBClient(srv.URL, "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListFiles(context.Background(), " "); err == nil {
		t.Fatal("expected error for empty hash in ListFiles")
	}
	files, err := client.ListFiles(context.Background(), "abc")
	if err != nil || len(files) != 1 || files[0].RelPath != "show/ep01.mkv" {
		t.Fatalf("ListFiles failed: files=%+v err=%v", files, err)
	}
	mode = "err500"
	if _, err := client.ListFiles(context.Background(), "abc"); err == nil {
		t.Fatal("expected error on 500 ListFiles")
	}
	mode = "badjson"
	if _, err := client.ListFiles(context.Background(), "abc"); err == nil {
		t.Fatal("expected error on bad JSON ListFiles")
	}

	// Tick on disabled manager is safe no-op
	mgr := NewManager(nil, nil, nil)
	mgr.Tick(context.Background())
}
