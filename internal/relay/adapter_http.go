package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

func newStreamingHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   20 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}

// rateLimitedReader 基于上下文可取消的平滑字节流限速包装器。
type rateLimitedReader struct {
	ctx        context.Context
	src        io.Reader
	bytesPerS  float64
	startedAt  time.Time
	totalRead  int64
	onReadByte func(n int64)
}

func newRateLimitedReader(ctx context.Context, src io.Reader, limitKBps int, onRead func(n int64)) *rateLimitedReader {
	var bps float64
	if limitKBps > 0 {
		bps = float64(limitKBps) * 1024
	}
	return &rateLimitedReader{
		ctx:        ctx,
		src:        src,
		bytesPerS:  bps,
		startedAt:  time.Now(),
		onReadByte: onRead,
	}
}

func (r *rateLimitedReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.bytesPerS > 0 {
		maxChunk := int(r.bytesPerS / 10)
		if maxChunk < 4096 {
			maxChunk = 4096
		}
		if maxChunk < len(p) {
			p = p[:maxChunk]
		}
	}
	n, err := r.src.Read(p)
	if n > 0 {
		r.totalRead += int64(n)
		if r.onReadByte != nil {
			r.onReadByte(int64(n))
		}
		if r.bytesPerS > 0 {
			expected := time.Duration(float64(r.totalRead) / r.bytesPerS * float64(time.Second))
			elapsed := time.Since(r.startedAt)
			if wait := expected - elapsed; wait > 2*time.Millisecond {
				timer := time.NewTimer(wait)
				select {
				case <-r.ctx.Done():
					timer.Stop()
					return n, r.ctx.Err()
				case <-timer.C:
				}
			}
		}
	}
	return n, err
}

// ============================================================
// HTTP Pull Adapter
// ============================================================

// HTTPPullAdapter 通过 HTTP/HTTPS 直接拉取远程文件（支持 Basic Auth 与限速）。
type HTTPPullAdapter struct {
	baseURL   string
	username  string
	password  string
	remoteDir string
	client    *http.Client
}

func NewHTTPPullAdapter(cfg Config) (*HTTPPullAdapter, error) {
	if strings.TrimSpace(cfg.TransferBaseURL) == "" {
		return nil, fmt.Errorf("%w: http_pull 模式需要配置 transfer_base_url", ErrNotConfigured)
	}
	if err := validateHTTPURL(cfg.TransferBaseURL, "transfer_base_url"); err != nil {
		return nil, err
	}
	return &HTTPPullAdapter{
		baseURL:   strings.TrimRight(strings.TrimSpace(cfg.TransferBaseURL), "/"),
		username:  strings.TrimSpace(cfg.TransferUser),
		password:  cfg.TransferPass,
		remoteDir: strings.TrimSpace(cfg.RemoteDir),
		client:    newStreamingHTTPClient(),
	}, nil
}

func (a *HTTPPullAdapter) Mode() string { return TransferModeHTTPPull }

func (a *HTTPPullAdapter) applyAuth(req *http.Request) {
	if a.username != "" || a.password != "" {
		req.SetBasicAuth(a.username, a.password)
	}
}

func (a *HTTPPullAdapter) TestConnection(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(checkCtx, http.MethodHead, a.baseURL+"/", nil)
	if err != nil {
		return err
	}
	a.applyAuth(req)
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 HTTP 回传地址失败: %w", err)
	}
	resp.Body.Close()

	if resp.StatusCode == http.StatusMethodNotAllowed {
		getReq, err := http.NewRequestWithContext(checkCtx, http.MethodGet, a.baseURL+"/", nil)
		if err != nil {
			return err
		}
		getReq.Header.Set("Range", "bytes=0-0")
		a.applyAuth(getReq)
		getResp, err := a.client.Do(getReq)
		if err != nil {
			return fmt.Errorf("检测 HTTP 回传地址失败: %w", err)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(getResp.Body, 1024))
		getResp.Body.Close()
		if getResp.StatusCode >= 200 && getResp.StatusCode < 400 {
			return nil
		}
		return fmt.Errorf("HTTP 回传地址返回异常状态码: HTTP %d", getResp.StatusCode)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return nil
	}
	return fmt.Errorf("HTTP 回传地址返回异常状态码: HTTP %d", resp.StatusCode)
}

func (a *HTTPPullAdapter) Transfer(ctx context.Context, req TransferRequest) (*TransferResult, error) {
	return transferOverHTTP(ctx, a.client, a.baseURL, a.remoteDir, a.applyAuth, req)
}

// ============================================================
// WebDAV Adapter
// ============================================================

// WebDAVAdapter 通过标准 WebDAV 协议探测并回传远程文件。
type WebDAVAdapter struct {
	baseURL   string
	username  string
	password  string
	remoteDir string
	client    *http.Client
}

func NewWebDAVAdapter(cfg Config) (*WebDAVAdapter, error) {
	if strings.TrimSpace(cfg.TransferBaseURL) == "" {
		return nil, fmt.Errorf("%w: webdav 模式需要配置 transfer_base_url", ErrNotConfigured)
	}
	if err := validateHTTPURL(cfg.TransferBaseURL, "transfer_base_url"); err != nil {
		return nil, err
	}
	return &WebDAVAdapter{
		baseURL:   strings.TrimRight(strings.TrimSpace(cfg.TransferBaseURL), "/"),
		username:  strings.TrimSpace(cfg.TransferUser),
		password:  cfg.TransferPass,
		remoteDir: strings.TrimSpace(cfg.RemoteDir),
		client:    newStreamingHTTPClient(),
	}, nil
}

func (a *WebDAVAdapter) Mode() string { return TransferModeWebDAV }

func (a *WebDAVAdapter) applyAuth(req *http.Request) {
	if a.username != "" || a.password != "" {
		req.SetBasicAuth(a.username, a.password)
	}
}

func (a *WebDAVAdapter) TestConnection(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(checkCtx, "PROPFIND", a.baseURL+"/", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	a.applyAuth(req)
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 WebDAV 服务失败: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()

	if resp.StatusCode == http.StatusMultiStatus || (resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	if resp.StatusCode == http.StatusMethodNotAllowed {
		optReq, err := http.NewRequestWithContext(checkCtx, http.MethodOptions, a.baseURL+"/", nil)
		if err != nil {
			return err
		}
		a.applyAuth(optReq)
		optResp, err := a.client.Do(optReq)
		if err != nil {
			return fmt.Errorf("检测 WebDAV OPTIONS 失败: %w", err)
		}
		optResp.Body.Close()
		if optResp.StatusCode >= 200 && optResp.StatusCode < 300 {
			return nil
		}
		return fmt.Errorf("WebDAV 服务返回异常状态码: HTTP %d", optResp.StatusCode)
	}
	return fmt.Errorf("WebDAV PROPFIND 返回异常状态码: HTTP %d", resp.StatusCode)
}

func (a *WebDAVAdapter) Transfer(ctx context.Context, req TransferRequest) (*TransferResult, error) {
	return transferOverHTTP(ctx, a.client, a.baseURL, a.remoteDir, a.applyAuth, req)
}

func transferOverHTTP(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	remoteDir string,
	applyAuth func(*http.Request),
	req TransferRequest,
) (*TransferResult, error) {
	if len(req.Files) == 0 {
		return nil, errors.New("回传文件清单为空")
	}
	if strings.TrimSpace(req.LocalStageDir) == "" {
		return nil, errors.New("本地暂存目录不能为空")
	}

	started := time.Now()
	var totalExpected int64
	for _, f := range req.Files {
		totalExpected += f.Size
	}

	var transferred int64
	lastReport := time.Now()
	reportProgress := func(delta int64, force bool) {
		transferred += delta
		if req.OnProgress == nil {
			return
		}
		now := time.Now()
		if !force && now.Sub(lastReport) < 250*time.Millisecond {
			return
		}
		lastReport = now
		elapsed := now.Sub(started).Seconds()
		var speed int64
		if elapsed > 0 {
			speed = int64(float64(transferred) / elapsed)
		}
		req.OnProgress(transferred, speed)
	}

	result := &TransferResult{
		Files:      make([]LocalTransferFile, 0, len(req.Files)),
		TotalBytes: totalExpected,
	}

	for _, file := range req.Files {
		stagePath, err := safeStagePath(req.LocalStageDir, file.RelPath)
		if err != nil {
			return nil, err
		}
		remoteRel := resolveRemoteRelativePath(remoteDir, req.RemoteSavePath, file.RelPath)
		targetURL, err := buildEscapedRemoteURL(baseURL, remoteRel)
		if err != nil {
			return nil, fmt.Errorf("构造远程文件地址失败: %w", err)
		}

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		if applyAuth != nil {
			applyAuth(httpReq)
		}

		resp, err := client.Do(httpReq)
		if err != nil {
			return nil, fmt.Errorf("拉取远程文件失败 (%s): %w", file.RelPath, err)
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			return nil, fmt.Errorf("拉取远程文件返回 HTTP %d (%s): %s", resp.StatusCode, file.RelPath, strings.TrimSpace(string(body)))
		}

		written, writeErr := writeStreamAtomically(ctx, resp.Body, stagePath, req.BandwidthLimitKBps, func(n int64) {
			reportProgress(n, false)
		})
		resp.Body.Close()
		if writeErr != nil {
			return nil, fmt.Errorf("写入本地文件失败 (%s): %w", file.RelPath, writeErr)
		}
		reportProgress(0, true)

		result.Files = append(result.Files, LocalTransferFile{
			RelPath:      normalizeRelPath(file.RelPath),
			StagePath:    stagePath,
			ExpectedSize: file.Size,
			ActualSize:   written,
		})
	}

	result.TransferredBytes = transferred
	if elapsed := time.Since(started).Seconds(); elapsed > 0 {
		result.AverageSpeedBps = int64(float64(transferred) / elapsed)
	}
	return result, nil
}
