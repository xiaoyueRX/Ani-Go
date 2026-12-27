package httpx

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNew_DefaultAndSharedTransport(t *testing.T) {
	if Default == nil {
		t.Fatal("Default client must not be nil")
	}
	if Default.Timeout != 30*time.Second {
		t.Fatalf("Default.Timeout = %v, want 30s", Default.Timeout)
	}
	c1 := New(5 * time.Second)
	c2 := New(10 * time.Second)
	if c1.Transport != sharedTransport || c2.Transport != sharedTransport {
		t.Fatal("New() clients must share sharedTransport")
	}
	if c1.Timeout != 5*time.Second || c2.Timeout != 10*time.Second {
		t.Fatalf("unexpected timeouts: c1=%v c2=%v", c1.Timeout, c2.Timeout)
	}
	ci := NewInsecure(3 * time.Second)
	if ci.Transport != insecureTransport || ci.Timeout != 3*time.Second {
		t.Fatalf("NewInsecure() must use insecureTransport with timeout 3s")
	}
}

func TestNew_TimeoutEnforced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(300 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	client := New(60 * time.Millisecond)
	_, err := client.Get(srv.URL)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected net.Error timeout, got: %v", err)
	}
}

func TestNew_CustomHeadersPreserved(t *testing.T) {
	var gotUA, gotAuth, gotCustom string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotAuth = r.Header.Get("Authorization")
		gotCustom = r.Header.Get("X-AniGo-Test")
		w.Header().Set("X-Server-Ack", "ok")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	}))
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/ping", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("User-Agent", "Ani-Go-Test/1.0")
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("X-AniGo-Test", "phase18")

	resp, err := New(2 * time.Second).Do(req)
	if err != nil {
		t.Fatalf("Do failed: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if string(body) != "pong" || resp.Header.Get("X-Server-Ack") != "ok" {
		t.Fatalf("unexpected response body=%q ack=%q", string(body), resp.Header.Get("X-Server-Ack"))
	}
	if gotUA != "Ani-Go-Test/1.0" || gotAuth != "Bearer test-token" || gotCustom != "phase18" {
		t.Fatalf("headers not preserved: ua=%q auth=%q custom=%q", gotUA, gotAuth, gotCustom)
	}
}

func TestNew_ErrorAndProxyBoundaries(t *testing.T) {
	// 1. 已关闭的本地服务应返回连接错误
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	if _, err := New(2 * time.Second).Get(closedURL); err == nil {
		t.Fatal("expected connection error against closed server")
	}

	// 2. 非法协议/空主机错误边界
	if _, err := New(2 * time.Second).Get("ftp://127.0.0.1/invalid"); err == nil {
		t.Fatal("expected unsupported protocol scheme error")
	}

	// 3. 代理错误边界：通过克隆 sharedTransport 注入失效代理函数
	proxyErr := errors.New("proxy dial denied")
	tr := sharedTransport.Clone()
	tr.Proxy = func(*http.Request) (*url.URL, error) {
		return nil, proxyErr
	}
	proxyClient := &http.Client{Timeout: 2 * time.Second, Transport: tr}
	_, err := proxyClient.Get("http://127.0.0.1:1/test")
	if err == nil || !strings.Contains(err.Error(), "proxy dial denied") {
		t.Fatalf("expected proxy error, got: %v", err)
	}
}

func TestNewInsecure_AcceptsSelfSignedTLS(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("tls-ok"))
	}))
	defer tlsSrv.Close()

	// 默认严格校验客户端应拒绝自签名证书
	if _, err := New(2 * time.Second).Get(tlsSrv.URL); err == nil {
		t.Fatal("expected strict New() client to reject self-signed TLS cert")
	}

	// NewInsecure 应允许自签名证书
	resp, err := NewInsecure(2 * time.Second).Get(tlsSrv.URL)
	if err != nil {
		t.Fatalf("NewInsecure() failed against self-signed TLS server: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "tls-ok" {
		t.Fatalf("body = %q, want tls-ok", string(body))
	}
}
