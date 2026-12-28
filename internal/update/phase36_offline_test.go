package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func makeTarGzBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header: %v", err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("tar write: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func TestPhase36_LaunchHandoff_NonExistentReturnsError(t *testing.T) {
	err := launchHandoff(filepath.Join(t.TempDir(), "does-not-exist"), []string{"--check"})
	if err == nil {
		t.Fatal("expected error when exec target does not exist")
	}
}

func TestPhase36_DetectEnvironment_AllBranches(t *testing.T) {
	origStat := detectStatFn
	origRead := detectReadFileFn
	defer func() {
		detectStatFn = origStat
		detectReadFileFn = origRead
	}()

	tmpFile := filepath.Join(t.TempDir(), "dummy")
	_ = os.WriteFile(tmpFile, []byte("ok"), 0644)
	dummyInfo, _ := os.Stat(tmpFile)

	// 1. /.dockerenv exists + docker.sock exists
	detectStatFn = func(name string) (os.FileInfo, error) {
		return dummyInfo, nil
	}
	detectReadFileFn = func(name string) ([]byte, error) {
		return nil, os.ErrNotExist
	}
	if env, sock := DetectEnvironment(); env != EnvDocker || !sock {
		t.Fatalf("got (%v, %v), want (docker, true)", env, sock)
	}

	// 2. /.dockerenv missing, /proc/1/cgroup has containerd, docker.sock missing
	detectStatFn = func(name string) (os.FileInfo, error) {
		return nil, os.ErrNotExist
	}
	detectReadFileFn = func(name string) ([]byte, error) {
		return []byte("0::/system.slice/containerd.service"), nil
	}
	if env, sock := DetectEnvironment(); env != EnvDocker || sock {
		t.Fatalf("got (%v, %v), want (docker, false)", env, sock)
	}

	// 3. Plain binary host
	detectReadFileFn = func(name string) ([]byte, error) {
		return []byte("0::/init.scope"), nil
	}
	if env, sock := DetectEnvironment(); env != EnvBinary || sock {
		t.Fatalf("got (%v, %v), want (binary, false)", env, sock)
	}
}

func TestPhase36_RunHandoff_AllBranches(t *testing.T) {
	origExec := handoffExecutableFn
	origRun := runReplacementFn
	origExit := handoffExitFn
	defer func() {
		handoffExecutableFn = origExec
		runReplacementFn = origRun
		handoffExitFn = origExit
	}()

	if RunHandoff(nil) {
		t.Fatal("expected false for empty args")
	}
	if RunHandoff([]string{"--other"}) {
		t.Fatal("expected false for non-handoff flag")
	}
	if !RunHandoff([]string{handoffFlag, "only-two"}) {
		t.Fatal("expected true for short handoff args")
	}

	// Executable error
	handoffExecutableFn = func() (string, error) { return "", errors.New("exec boom") }
	if !RunHandoff([]string{handoffFlag, "/tmp/anigo", "v2.0.0", "http://127.0.0.1:1/health"}) {
		t.Fatal("expected true on executable error")
	}

	// Mismatched executable path
	handoffExecutableFn = func() (string, error) { return "/other/place/bin", nil }
	if !RunHandoff([]string{handoffFlag, "/tmp/anigo", "v2.0.0", "http://127.0.0.1:1/health"}) {
		t.Fatal("expected true for invalid executable path")
	}

	// Valid executable path + runReplacement success
	dir := t.TempDir()
	target := filepath.Join(dir, "anigo")
	oldExe := filepath.Join(dir, ".anigo-update-1", "previous-anigo")
	handoffExecutableFn = func() (string, error) { return oldExe, nil }
	runReplacementFn = func(old, executable, version, healthURL string, args []string) error {
		return nil
	}
	exitCode := -1
	handoffExitFn = func(code int) { exitCode = code }
	if !RunHandoff([]string{handoffFlag, target, "v2.0.0", "http://127.0.0.1:1/health"}) {
		t.Fatal("expected true on success")
	}
	if exitCode != -1 {
		t.Fatalf("did not expect exit on success, got %d", exitCode)
	}

	// Generic error -> exit(1)
	runReplacementFn = func(old, executable, version, healthURL string, args []string) error {
		return errors.New("replace failed")
	}
	if !RunHandoff([]string{handoffFlag, target, "v2.0.0", "http://127.0.0.1:1/health"}) {
		t.Fatal("expected true on generic error")
	}
	if exitCode != 1 {
		t.Fatalf("expected exit code 1, got %d", exitCode)
	}

	// ExitError with non-zero exit code -> exit(code)
	cmdErr := exec.Command("sh", "-c", "exit 7").Run()
	runReplacementFn = func(old, executable, version, healthURL string, args []string) error {
		return cmdErr
	}
	if !RunHandoff([]string{handoffFlag, target, "v2.0.0", "http://127.0.0.1:1/health"}) {
		t.Fatal("expected true on ExitError")
	}
	if exitCode != 7 {
		t.Fatalf("expected exit code 7, got %d", exitCode)
	}
}

func TestPhase36_StartHandoff_ErrorAndRollbackBranches(t *testing.T) {
	if _, err := startHandoff(filepath.Join(t.TempDir(), "no-such-dir", "anigo"), []byte("new"), "v2.0.0", "http://127.0.0.1:1/health"); err == nil {
		t.Fatal("expected error for missing parent dir")
	}

	dir := t.TempDir()
	if _, err := startHandoff(filepath.Join(dir, "missing-anigo"), []byte("new"), "v2.0.0", "http://127.0.0.1:1/health"); err == nil {
		t.Fatal("expected error for missing executable")
	}

	exe := filepath.Join(dir, "anigo")
	origContent := []byte("not-a-valid-elf-binary-original")
	if err := os.WriteFile(exe, origContent, 0755); err != nil {
		t.Fatalf("write exe: %v", err)
	}
	_, err := startHandoff(exe, []byte("not-a-valid-elf-binary-new"), "v2.0.0", "http://127.0.0.1:1/health")
	if err == nil {
		t.Fatal("expected launchHandoff to fail on non-ELF binary and rollback")
	}
	restored, readErr := os.ReadFile(exe)
	if readErr != nil || string(restored) != string(origContent) {
		t.Fatalf("expected original binary to be restored on rollback, got %q (err=%v)", string(restored), readErr)
	}

	monDir := filepath.Join(dir, ".anigo-monitor-test")
	_ = os.MkdirAll(monDir, 0755)
	ctrlDir := filepath.Join(monDir, "control.json")
	_ = os.MkdirAll(ctrlDir, 0755)
	t.Setenv(monitorControl, ctrlDir)
	origMonitorAlive := monitorAlive
	monitorAlive = func() bool { return true }
	defer func() { monitorAlive = origMonitorAlive }()

	if _, err := startHandoff(exe, []byte("new-bytes"), "v2.0.1", "http://127.0.0.1:1/health"); err == nil {
		t.Fatal("expected error when writing monitor control fails")
	}

	calls := 0
	monitorAlive = func() bool {
		calls++
		return calls == 1
	}
	if _, err := startHandoff(exe, []byte("new-bytes-2"), "v2.0.2", "http://127.0.0.1:1/health"); err == nil {
		t.Fatal("expected freshHandoff error after monitor dies")
	}
}

func TestPhase36_UpdateBinary_OfflineBranches(t *testing.T) {
	origExec := executablePathFn
	origHandoff := startHandoffFn
	defer func() {
		executablePathFn = origExec
		startHandoffFn = origHandoff
	}()

	archName := runtime.GOARCH
	if archName == "arm" {
		archName = "armv7"
	}
	ext := "tar.gz"
	if runtime.GOOS == "windows" {
		ext = "zip"
	}
	pkgName := fmt.Sprintf("ani-go-v9.9.9-%s-%s.%s", runtime.GOOS, archName, ext)

	t.Run("manifest_fetch_error", func(t *testing.T) {
		m := &Manager{currentVersion: "v1.0.0", healthURL: "http://127.0.0.1:1/health"}
		m.client = &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("not found")),
					Header:     make(http.Header),
				}, nil
			}),
		}
		if err := m.updateBinary(context.Background(), "v9.9.9"); err == nil || !strings.Contains(err.Error(), "校验清单") {
			t.Fatalf("expected manifest error, got %v", err)
		}
	})

	t.Run("checksum_mismatch_falls_through", func(t *testing.T) {
		m := &Manager{currentVersion: "v1.0.0", healthURL: "http://127.0.0.1:1/health"}
		m.client = &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "checksums.txt") {
					manifest := "0000000000000000000000000000000000000000000000000000000000000000  " + pkgName + "\n"
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(manifest)), Header: make(http.Header)}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("wrong")), Header: make(http.Header)}, nil
			}),
		}
		if err := m.updateBinary(context.Background(), "v9.9.9"); err == nil {
			t.Fatal("expected checksum mismatch error")
		}
	})

	t.Run("valid_archive_full_handoff_and_error_paths", func(t *testing.T) {
		binName := "anigo"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		archive := makeTarGzBytes(t, map[string][]byte{binName: []byte("#!/bin/sh\necho ok\n")})
		sum := sha256.Sum256(archive)
		manifest := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), pkgName)

		makeMgr := func() *Manager {
			return &Manager{
				currentVersion: "v1.0.0",
				healthURL:      "http://127.0.0.1:1/health",
				client: &http.Client{
					Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						if strings.HasSuffix(r.URL.Path, "checksums.txt") {
							return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(manifest)), Header: make(http.Header)}, nil
						}
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(archive)), Header: make(http.Header)}, nil
					}),
				},
			}
		}

		// os.Executable error
		executablePathFn = func() (string, error) { return "", errors.New("no exe") }
		if err := makeMgr().updateBinary(context.Background(), "v9.9.9"); err == nil {
			t.Fatal("expected executable error")
		}

		// EvalSymlinks error (non-existent path)
		executablePathFn = func() (string, error) { return filepath.Join(t.TempDir(), "missing"), nil }
		if err := makeMgr().updateBinary(context.Background(), "v9.9.9"); err == nil {
			t.Fatal("expected EvalSymlinks error")
		}

		// Valid executable + startHandoff error
		exe := filepath.Join(t.TempDir(), "anigo")
		_ = os.WriteFile(exe, []byte("old"), 0755)
		executablePathFn = func() (string, error) { return exe, nil }
		startHandoffFn = func(executable string, program []byte, version, healthURL string) (<-chan error, error) {
			return nil, errors.New("handoff boom")
		}
		if err := makeMgr().updateBinary(context.Background(), "v9.9.9"); err == nil || !strings.Contains(err.Error(), "handoff boom") {
			t.Fatalf("expected handoff boom, got %v", err)
		}

		// Valid executable + startHandoff returns pending channel
		startHandoffFn = func(executable string, program []byte, version, healthURL string) (<-chan error, error) {
			ch := make(chan error, 1)
			ch <- nil
			return ch, nil
		}
		m := makeMgr()
		if err := m.updateBinary(context.Background(), "v9.9.9"); err != nil {
			t.Fatalf("expected nil from pending handoff, got %v", err)
		}
		if m.GetProgress().Status != "restarting" {
			t.Fatalf("expected restarting status, got %+v", m.GetProgress())
		}

		// Valid executable + startHandoff returns nil channel
		startHandoffFn = func(executable string, program []byte, version, healthURL string) (<-chan error, error) {
			return nil, nil
		}
		if err := makeMgr().updateBinary(context.Background(), "v9.9.9"); err != nil {
			t.Fatalf("expected nil from nil-chan handoff, got %v", err)
		}
	})
}
