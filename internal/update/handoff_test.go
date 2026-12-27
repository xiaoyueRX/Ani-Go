package update

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyExecutableAndOverwriteGuard(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src-bin")
	dst := filepath.Join(tmp, "dst-bin")
	payload := []byte("#!/bin/sh\necho ok\n")
	if err := os.WriteFile(src, payload, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := copyExecutable(src, dst); err != nil {
		t.Fatalf("copyExecutable failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("copied executable mismatch, err=%v", err)
	}

	// O_EXCL guard must refuse overwriting an existing destination.
	if err := copyExecutable(src, dst); err == nil {
		t.Fatal("expected copyExecutable to fail when destination already exists")
	}
}

func TestVersionHealthyChecksStatusAndVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "1.2.3"})
		case "/wrong-ver":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "1.2.2"})
		case "/degraded":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "error", "version": "1.2.3"})
		default:
			http.Error(w, "nope", http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	client := srv.Client()
	if !versionHealthy(client, srv.URL+"/ok", "1.2.3") {
		t.Fatal("expected /ok with matching version to be healthy")
	}
	if versionHealthy(client, srv.URL+"/wrong-ver", "1.2.3") {
		t.Fatal("expected mismatched version to be unhealthy")
	}
	if versionHealthy(client, srv.URL+"/degraded", "1.2.3") {
		t.Fatal("expected non-ok status to be unhealthy")
	}
	if versionHealthy(client, srv.URL+"/down", "1.2.3") {
		t.Fatal("expected HTTP 503 to be unhealthy")
	}
}

func TestMonitorProgramConfirmsHealthyAndRejectsEarlyExit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "2.0.0"})
	}))
	defer srv.Close()

	// Case 1: healthy confirmation fires onHealthy before process exits.
	cmd := exec.Command("sh", "-c", "sleep 0.6")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	healthyCalled := false
	confirmed, err := monitorProgram(cmd, done, make(chan os.Signal), srv.Client(), srv.URL, "2.0.0", false, func() {
		healthyCalled = true
	})
	if err != nil {
		t.Fatalf("expected clean exit after health confirmation, got: %v", err)
	}
	if !confirmed || !healthyCalled {
		t.Fatalf("expected confirmed=true healthyCalled=true, got confirmed=%v healthyCalled=%v", confirmed, healthyCalled)
	}

	// Case 2: exits immediately before health check passes.
	cmd2 := exec.Command("sh", "-c", "exit 0")
	if err := cmd2.Start(); err != nil {
		t.Fatal(err)
	}
	done2 := make(chan error, 1)
	go func() { done2 <- cmd2.Wait() }()
	confirmed2, err2 := monitorProgram(cmd2, done2, make(chan os.Signal), srv.Client(), srv.URL+"/missing", "2.0.0", false, func() {})
	if confirmed2 || err2 == nil || !strings.Contains(err2.Error(), "健康检查前退出") {
		t.Fatalf("expected unconfirmed early-exit error, got confirmed=%v err=%v", confirmed2, err2)
	}
}

func TestRunHandoffIgnoresNonHandoffAndRejectsInvalidArgs(t *testing.T) {
	if RunHandoff(nil) {
		t.Fatal("expected nil args not to be handled as handoff")
	}
	if RunHandoff([]string{"--version"}) {
		t.Fatal("expected unrelated flag not to be handled as handoff")
	}
	if !RunHandoff([]string{handoffFlag, "only-one"}) {
		t.Fatal("expected handoff flag with missing args to be consumed and rejected")
	}
	if !RunHandoff([]string{handoffFlag, "/tmp/not-a-real-anigo", "1.0.0", "http://127.0.0.1:0/health"}) {
		t.Fatal("expected handoff flag with invalid executable path to be consumed and rejected")
	}
}
