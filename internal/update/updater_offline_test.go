package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func httpRespBytes(status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func makeTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0755,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeDuplicateTarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, entry := range []string{"a/" + name, "b/" + name} {
		hdr := &tar.Header{
			Name:     entry,
			Mode:     0755,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func waitFailed(t *testing.T, m *Manager) UpdateProgress {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p := m.GetProgress()
		if p.Status == "failed" {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for failed status, last=%+v", m.GetProgress())
	return UpdateProgress{}
}

func TestPhase33_SetListenAddressAndInitManager(t *testing.T) {
	m := InitManager("v0.8.0")
	if m == nil || DefaultManager != m {
		t.Fatal("expected InitManager to set DefaultManager")
	}
	m.SetListenAddress("", 20001)
	if m.healthURL != "http://127.0.0.1:20001/api/health" {
		t.Fatalf("unexpected healthURL: %s", m.healthURL)
	}
	m.SetListenAddress("0.0.0.0", 8080)
	if m.healthURL != "http://127.0.0.1:8080/api/health" {
		t.Fatalf("unexpected healthURL: %s", m.healthURL)
	}
	m.SetListenAddress("::", 9090)
	if m.healthURL != "http://[::1]:9090/api/health" {
		t.Fatalf("unexpected healthURL: %s", m.healthURL)
	}
}

func TestPhase33_ExecuteUpdate_ConcurrencyAndErrorPaths(t *testing.T) {
	if env, _ := DetectEnvironment(); env == EnvDocker {
		t.Skip("running inside docker")
	}

	// 1. Concurrent re-entry blocked
	m := &Manager{
		currentVersion: "v0.8.0",
		client:         &http.Client{},
		progress:       UpdateProgress{Status: "downloading"},
	}
	if err := m.ExecuteUpdate(context.Background()); err == nil || !strings.Contains(err.Error(), "更新任务正在进行中") {
		t.Fatalf("expected concurrent guard error, got %v", err)
	}

	// 2. CheckUpdate fails (HTTP 500 across all mirrors)
	mErr := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return httpResp(http.StatusInternalServerError, "boom"), nil
			}),
		},
	}
	if err := mErr.ExecuteUpdate(context.Background()); err != nil {
		t.Fatalf("unexpected sync error: %v", err)
	}
	p := waitFailed(t, mErr)
	if !strings.Contains(p.Error, "检查云端更新失败") {
		t.Fatalf("expected check failure error, got %+v", p)
	}

	// 3. No newer version available
	mSame := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return httpResp(http.StatusOK, `{"tag_name":"v0.8.0","body":"same"}`), nil
			}),
		},
	}
	if err := mSame.ExecuteUpdate(context.Background()); err != nil {
		t.Fatalf("unexpected sync error: %v", err)
	}
	p = waitFailed(t, mSame)
	if !strings.Contains(p.Error, "没有高于当前版本的可用更新") {
		t.Fatalf("expected no-update error, got %+v", p)
	}

	// 4. Newer version exists, but checksums.txt returns 404
	mNoSum := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.Contains(r.URL.String(), "releases/latest") {
					return httpResp(http.StatusOK, `{"tag_name":"v0.9.0","body":"new"}`), nil
				}
				return httpResp(http.StatusNotFound, "not found"), nil
			}),
		},
	}
	if err := mNoSum.ExecuteUpdate(context.Background()); err != nil {
		t.Fatalf("unexpected sync error: %v", err)
	}
	p = waitFailed(t, mNoSum)
	if !strings.Contains(p.Error, "获取官方校验清单失败") {
		t.Fatalf("expected manifest error, got %+v", p)
	}
}

func TestPhase33_UpdateBinary_FallbackMirrorsAndVerify(t *testing.T) {
	archName := runtime.GOARCH
	if archName == "arm" {
		archName = "armv7"
	}
	ext := "tar.gz"
	if runtime.GOOS == "windows" {
		ext = "zip"
	}
	pkgName := fmt.Sprintf("ani-go-v0.9.9-%s-%s.%s", runtime.GOOS, archName, ext)

	corruptedArchive := []byte("not-a-valid-archive-payload")
	sum := sha256.Sum256(corruptedArchive)
	manifest := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), pkgName)

	var seenPrimary, seenGhproxy, seenGhfast bool
	m := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				u := r.URL.String()
				switch {
				case strings.HasSuffix(u, "checksums.txt"):
					return httpResp(http.StatusOK, manifest), nil
				case strings.Contains(u, "ghproxy.net"):
					seenGhproxy = true
					return httpRespBytes(http.StatusOK, []byte("tampered-bytes")), nil
				case strings.Contains(u, "ghfast.top"):
					seenGhfast = true
					return httpRespBytes(http.StatusOK, corruptedArchive), nil
				default:
					seenPrimary = true
					return httpResp(http.StatusBadGateway, "bad gateway"), nil
				}
			}),
		},
	}

	err := m.updateBinary(context.Background(), "v0.9.9")
	if err == nil {
		t.Fatal("expected extractProgram error on corrupted archive")
	}
	if !seenPrimary || !seenGhproxy || !seenGhfast {
		t.Fatalf("expected all 3 download mirrors tried: primary=%v ghproxy=%v ghfast=%v", seenPrimary, seenGhproxy, seenGhfast)
	}

	// Checksums 404 directly
	m404 := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return httpResp(http.StatusNotFound, "missing"), nil
			}),
		},
	}
	if err := m404.updateBinary(context.Background(), "v0.9.9"); err == nil || !strings.Contains(err.Error(), "获取官方校验清单失败") {
		t.Fatalf("expected checksums 404 error, got %v", err)
	}
}

func TestPhase33_ExtractProgram_TarGzAndZip(t *testing.T) {
	// Valid tar.gz
	validTar := makeTarGz(t, map[string][]byte{
		"readme.txt": []byte("hello"),
		"bin/anigo":  []byte("ELF-BINARY"),
	})
	got, err := extractProgram(validTar, "tar.gz", "anigo")
	if err != nil || string(got) != "ELF-BINARY" {
		t.Fatalf("expected valid tar.gz extraction, got %q err=%v", string(got), err)
	}

	// Missing binary in tar.gz
	missingTar := makeTarGz(t, map[string][]byte{"readme.txt": []byte("hello")})
	if _, err := extractProgram(missingTar, "tar.gz", "anigo"); err == nil || !strings.Contains(err.Error(), "缺少可执行文件") {
		t.Fatalf("expected missing executable error, got %v", err)
	}

	// Duplicate binary in tar.gz
	dupTar := makeDuplicateTarGz(t, "anigo", []byte("dup"))
	if _, err := extractProgram(dupTar, "tar.gz", "anigo"); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("expected duplicate executable error, got %v", err)
	}

	// Invalid tar.gz
	if _, err := extractProgram([]byte("not gzip"), "tar.gz", "anigo"); err == nil {
		t.Fatal("expected invalid gzip error")
	}

	// Valid zip
	validZip := makeZip(t, map[string][]byte{
		"dir/anigo.exe": []byte("PE-BINARY"),
	})
	gotZip, err := extractProgram(validZip, "zip", "anigo.exe")
	if err != nil || string(gotZip) != "PE-BINARY" {
		t.Fatalf("expected valid zip extraction, got %q err=%v", string(gotZip), err)
	}

	// Missing binary in zip
	missingZip := makeZip(t, map[string][]byte{"other.txt": []byte("x")})
	if _, err := extractProgram(missingZip, "zip", "anigo.exe"); err == nil || !strings.Contains(err.Error(), "缺少可执行文件") {
		t.Fatalf("expected missing zip executable error, got %v", err)
	}

	// Invalid zip
	if _, err := extractProgram([]byte("not zip"), "zip", "anigo.exe"); err == nil {
		t.Fatal("expected invalid zip error")
	}

	// readLimited overflow
	if _, err := readLimited(strings.NewReader("123456"), 4); err == nil {
		t.Fatal("expected readLimited overflow error")
	}
}

func TestPhase33_RunHandoffAndCopyExecutableErrors(t *testing.T) {
	if RunHandoff(nil) {
		t.Fatal("expected false for nil args")
	}
	if RunHandoff([]string{"--other"}) {
		t.Fatal("expected false for non-handoff args")
	}
	if !RunHandoff([]string{handoffFlag, "only-two"}) {
		t.Fatal("expected true for short handoff args")
	}
	if !RunHandoff([]string{handoffFlag, filepath.Join(t.TempDir(), "anigo"), "v1.0.0", "http://127.0.0.1:1/api/health"}) {
		t.Fatal("expected true for mismatched executable path")
	}

	// startHandoff on non-existent parent dir
	nonExistent := filepath.Join(t.TempDir(), "no-such-dir", "anigo")
	if _, err := startHandoff(nonExistent, []byte("bin"), "v1.0.0", "http://127.0.0.1:1/api/health"); err == nil {
		t.Fatal("expected startHandoff error on non-existent dir")
	}

	// copyExecutable error and success
	tmp := t.TempDir()
	if err := copyExecutable(filepath.Join(tmp, "missing"), filepath.Join(tmp, "dst")); err == nil {
		t.Fatal("expected copyExecutable error on missing src")
	}
	src := filepath.Join(tmp, "src")
	dst := filepath.Join(tmp, "dst")
	if err := os.WriteFile(src, []byte("payload"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := copyExecutable(src, dst); err != nil {
		t.Fatalf("expected copyExecutable success, got %v", err)
	}
	if err := copyExecutable(src, dst); err == nil {
		t.Fatal("expected copyExecutable O_EXCL error when dst already exists")
	}
}

func TestPhase33_StartHandoffRollbackAndBindMonitor(t *testing.T) {
	// 1. Missing executable triggers Link + copyExecutable error + stage cleanup
	tmp := t.TempDir()
	missingBin := filepath.Join(tmp, "anigo")
	if _, err := startHandoff(missingBin, []byte("new-bin"), "v1.0.0", "http://127.0.0.1:1/api/health"); err == nil {
		t.Fatal("expected startHandoff error when executable does not exist")
	}

	// 2. Valid executable + active monitorControl pointing to a directory -> WriteFile fails -> rollback restores old binary
	execPath := filepath.Join(tmp, "anigo")
	if err := os.WriteFile(execPath, []byte("old-bin"), 0755); err != nil {
		t.Fatal(err)
	}
	monDir := filepath.Join(tmp, ".anigo-monitor-test")
	controlAsDir := filepath.Join(monDir, "next.json")
	if err := os.MkdirAll(controlAsDir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(monitorControl, controlAsDir)
	origAlive := monitorAlive
	monitorAlive = func() bool { return true }
	defer func() { monitorAlive = origAlive }()

	if _, err := startHandoff(execPath, []byte("new-bin"), "v1.0.1", "http://127.0.0.1:1/api/health"); err == nil {
		t.Fatal("expected startHandoff error when control path is a directory")
	}
	restored, err := os.ReadFile(execPath)
	if err != nil {
		t.Fatalf("read restored binary: %v", err)
	}
	if string(restored) != "old-bin" {
		t.Fatalf("expected rollback to restore old-bin, got %q", string(restored))
	}

	// 3. bindUpdateMonitor branches
	t.Setenv(monitorControl, "")
	if fn := bindUpdateMonitor(); fn != nil {
		t.Fatal("expected nil when monitorControl is empty")
	}
	t.Setenv(monitorControl, controlAsDir)
	t.Setenv(monitorOwner, "999999999")
	if fn := bindUpdateMonitor(); fn != nil {
		t.Fatal("expected nil when monitorOwner mismatches ppid")
	}
	t.Setenv(monitorOwner, fmt.Sprintf("%d", os.Getppid()))
	if fn := bindUpdateMonitor(); fn == nil {
		t.Fatal("expected non-nil monitor func when monitorOwner matches ppid")
	}
}

func TestPhase33_FetchReleaseAndCheckUpdateEdgeCases(t *testing.T) {
	m := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, fmt.Errorf("dial tcp: offline")
			}),
		},
	}
	if _, err := m.fetchRelease(context.Background(), "://bad-url", 1024); err == nil {
		t.Fatal("expected invalid URL error")
	}
	if _, err := m.fetchRelease(context.Background(), "https://example.invalid/file", 1024); err == nil {
		t.Fatal("expected transport error")
	}
	if _, err := m.CheckUpdate(context.Background()); err == nil {
		t.Fatal("expected CheckUpdate transport error")
	}

	// Valid gzip wrapping invalid tar bytes
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write([]byte("not-a-tar-header-at-all-corrupted"))
	_ = gw.Close()
	if _, err := extractProgram(gzBuf.Bytes(), "tar.gz", "anigo"); err == nil {
		t.Fatal("expected invalid tar inside gzip error")
	}
}

func TestPhase33_ExecuteUpdate_PanicRecoveryAndCheckUpdateMalformedJSON(t *testing.T) {
	if env, _ := DetectEnvironment(); env == EnvDocker {
		t.Skip("running inside docker")
	}

	mPanic := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				panic("simulated transport panic")
			}),
		},
	}
	if err := mPanic.ExecuteUpdate(context.Background()); err != nil {
		t.Fatalf("unexpected sync error: %v", err)
	}
	p := waitFailed(t, mPanic)
	if !strings.Contains(p.Error, "simulated transport panic") {
		t.Fatalf("expected panic recovery error, got %+v", p)
	}

	// Malformed JSON and empty tag_name in CheckUpdate
	mBadJSON := &Manager{
		currentVersion: "v0.8.0",
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.Contains(r.URL.String(), "ghproxy") {
					return httpResp(http.StatusOK, `{"tag_name":""}`), nil
				}
				return httpResp(http.StatusOK, `{not-json`), nil
			}),
		},
	}
	if _, err := mBadJSON.CheckUpdate(context.Background()); err == nil {
		t.Fatal("expected CheckUpdate error on malformed/empty JSON")
	}
}
