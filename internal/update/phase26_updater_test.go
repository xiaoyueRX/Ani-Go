package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase26InitManagerListenAddressAndProgress(t *testing.T) {
	origDefault := DefaultManager
	t.Cleanup(func() { DefaultManager = origDefault })

	m := InitManager("v0.8.0")
	if m == nil || DefaultManager != m {
		t.Fatal("InitManager should set DefaultManager")
	}
	if m.healthURL != "http://127.0.0.1:20001/api/health" {
		t.Fatalf("unexpected default healthURL: %s", m.healthURL)
	}

	prog := m.GetProgress()
	if prog.Status != "idle" || prog.Progress != 0 {
		t.Fatalf("unexpected initial progress: %+v", prog)
	}

	m.SetListenAddress("", 20002)
	if m.healthURL != "http://127.0.0.1:20002/api/health" {
		t.Fatalf("empty host healthURL mismatch: %s", m.healthURL)
	}
	m.SetListenAddress("0.0.0.0", 20003)
	if m.healthURL != "http://127.0.0.1:20003/api/health" {
		t.Fatalf("0.0.0.0 host healthURL mismatch: %s", m.healthURL)
	}
	m.SetListenAddress("::", 20004)
	if m.healthURL != "http://[::1]:20004/api/health" {
		t.Fatalf(":: host healthURL mismatch: %s", m.healthURL)
	}
	m.SetListenAddress("127.0.0.1", 20005)
	if m.healthURL != "http://127.0.0.1:20005/api/health" {
		t.Fatalf("explicit host healthURL mismatch: %s", m.healthURL)
	}

	env, _ := DetectEnvironment()
	if env != EnvBinary && env != EnvDocker {
		t.Fatalf("unexpected environment: %q", env)
	}
}

func TestPhase26FetchReleaseAndVerifyExtract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			if r.Header.Get("User-Agent") != "Ani-Go-Updater" {
				t.Errorf("unexpected UA: %s", r.Header.Get("User-Agent"))
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("release-bytes"))
		case "/large":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("0123456789ABCDEF"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	m := &Manager{
		currentVersion: "v0.8.0",
		client:         srv.Client(),
	}

	data, err := m.fetchRelease(context.Background(), srv.URL+"/ok", 64)
	if err != nil || string(data) != "release-bytes" {
		t.Fatalf("fetchRelease /ok failed: %q err=%v", string(data), err)
	}
	if _, err := m.fetchRelease(context.Background(), srv.URL+"/large", 8); err == nil {
		t.Fatal("expected size limit error for /large")
	}
	if _, err := m.fetchRelease(context.Background(), srv.URL+"/missing", 64); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}

	// verifyPackage 校验
	payload := []byte("fake-binary-content")
	sum := sha256.Sum256(payload)
	manifest := []byte(hex.EncodeToString(sum[:]) + "  *ani-go-v0.9.0-linux-arm64.tar.gz\n")
	if err := verifyPackage(payload, manifest, "ani-go-v0.9.0-linux-arm64.tar.gz"); err != nil {
		t.Fatalf("verifyPackage valid failed: %v", err)
	}
	if err := verifyPackage([]byte("tampered"), manifest, "ani-go-v0.9.0-linux-arm64.tar.gz"); err == nil {
		t.Fatal("expected verifyPackage mismatch error")
	}

	// extractProgram: tar.gz
	var tarBuf bytes.Buffer
	gzw := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gzw)
	binContent := []byte("#!/bin/sh\necho ok\n")
	_ = tw.WriteHeader(&tar.Header{Name: "release/anigo", Mode: 0o755, Size: int64(len(binContent)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(binContent)
	_ = tw.Close()
	_ = gzw.Close()

	gotBin, err := extractProgram(tarBuf.Bytes(), "tar.gz", "anigo")
	if err != nil || !bytes.Equal(gotBin, binContent) {
		t.Fatalf("extractProgram tar.gz failed: %q err=%v", string(gotBin), err)
	}
	if _, err := extractProgram(tarBuf.Bytes(), "tar.gz", "nonexistent"); err == nil {
		t.Fatal("expected missing binary error for tar.gz")
	}

	// extractProgram: zip
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, _ := zw.Create("anigo.exe")
	_, _ = fw.Write(binContent)
	_ = zw.Close()

	gotZipBin, err := extractProgram(zipBuf.Bytes(), "zip", "anigo.exe")
	if err != nil || !bytes.Equal(gotZipBin, binContent) {
		t.Fatalf("extractProgram zip failed: %q err=%v", string(gotZipBin), err)
	}
}

type localOnlyRoundTripper struct {
	allowHost string
	base      http.RoundTripper
}

func (rt *localOnlyRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != rt.allowHost {
		return nil, errors.New("blocked external request in unit test")
	}
	return rt.base.RoundTrip(req)
}

func TestPhase26CheckUpdateMockedOffline(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "newer":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v0.9.1","body":"Bug fixes","published_at":"2026-12-28T00:00:00Z"}`))
		case "same":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v0.8.0","body":"Same","published_at":"2026-12-28T00:00:00Z"}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()

	origMeta := releaseMetadataURL
	releaseMetadataURL = srv.URL + "/releases/latest"
	t.Cleanup(func() { releaseMetadataURL = origMeta })

	m := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: &localOnlyRoundTripper{
				allowHost: strings.TrimPrefix(srv.URL, "http://"),
				base:      srv.Client().Transport,
			},
		},
	}

	mode = "newer"
	info, err := m.CheckUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckUpdate newer failed: %v", err)
	}
	if !info.HasUpdate || info.LatestVersion != "v0.9.1" || info.ReleaseNotes != "Bug fixes" {
		t.Fatalf("unexpected update info: %+v", info)
	}

	mode = "same"
	info, err = m.CheckUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckUpdate same failed: %v", err)
	}
	if info.HasUpdate {
		t.Fatalf("expected HasUpdate=false for same version, got %+v", info)
	}

	mode = "fail"
	if _, err := m.CheckUpdate(context.Background()); err == nil {
		t.Fatal("expected error when release endpoint returns 502 and mirrors blocked")
	}
}
