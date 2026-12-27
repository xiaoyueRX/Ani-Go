package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// TransferFile 待回传的单个远程文件描述。
type TransferFile struct {
	RelPath string `json:"rel_path"`
	Size    int64  `json:"size"`
}

// TransferRequest 回传任务入参。
type TransferRequest struct {
	TaskID             uint
	TorrentName        string
	RemoteSavePath     string
	LocalStageDir      string
	Files              []TransferFile
	BandwidthLimitKBps int
	OnProgress         func(transferredBytes int64, speedBps int64)
}

// LocalTransferFile 单个已落盘至暂存目录的文件信息。
type LocalTransferFile struct {
	RelPath      string
	StagePath    string
	ExpectedSize int64
	ActualSize   int64
}

// TransferResult 回传结果汇总。
type TransferResult struct {
	Files            []LocalTransferFile
	TotalBytes       int64
	TransferredBytes int64
	AverageSpeedBps  int64
}

// TransferAdapter 可插拔回传适配器接口（支持热切换 http_pull / webdav / sftp_rsync）。
type TransferAdapter interface {
	Mode() string
	TestConnection(ctx context.Context) error
	Transfer(ctx context.Context, req TransferRequest) (*TransferResult, error)
}

// NewTransferAdapter 根据当前热配置构造对应的回传适配器。
func NewTransferAdapter(cfg Config) (TransferAdapter, error) {
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	switch cfg.TransferMode {
	case TransferModeHTTPPull:
		return NewHTTPPullAdapter(cfg)
	case TransferModeWebDAV:
		return NewWebDAVAdapter(cfg)
	case TransferModeSFTPRsync:
		return NewSFTPRsyncAdapter(cfg)
	default:
		return nil, fmt.Errorf("%w: 不支持的传输模式 %q", ErrInvalidConfig, cfg.TransferMode)
	}
}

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

func normalizeRelPath(raw string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if clean == "" || strings.HasPrefix(clean, "/") || strings.ContainsRune(clean, 0) {
		return ""
	}
	clean = path.Clean(clean)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return ""
	}
	return clean
}

func safeStagePath(stageRoot, relPath string) (string, error) {
	norm := normalizeRelPath(relPath)
	if norm == "" {
		return "", fmt.Errorf("非法相对路径: %q", relPath)
	}
	nativeRel := filepath.FromSlash(norm)
	if !filepath.IsLocal(nativeRel) {
		return "", fmt.Errorf("路径越界被拒绝: %q", relPath)
	}
	full := filepath.Join(stageRoot, nativeRel)
	relCheck, err := filepath.Rel(stageRoot, full)
	if err != nil || !filepath.IsLocal(relCheck) {
		return "", fmt.Errorf("目标路径超出暂存目录: %q", relPath)
	}
	return full, nil
}

// resolveRemoteRelativePath 结合 remote_dir 与 remoteSavePath 计算暴露目录内的相对路径。
func resolveRemoteRelativePath(remoteDir, remoteSavePath, relPath string) string {
	normRel := normalizeRelPath(relPath)
	cleanBase := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(remoteDir), "\\", "/"), "/")
	cleanSave := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(remoteSavePath), "\\", "/"), "/")
	if cleanBase != "" && cleanSave != "" && cleanSave != cleanBase {
		prefix := cleanBase + "/"
		if strings.HasPrefix(cleanSave, prefix) {
			sub := normalizeRelPath(strings.TrimPrefix(cleanSave, prefix))
			if sub != "" {
				return path.Join(sub, normRel)
			}
		}
	}
	return normRel
}

func buildEscapedRemoteURL(baseURL, remoteRelPath string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil {
		return "", err
	}
	segments := strings.Split(normalizeRelPath(remoteRelPath), "/")
	escaped := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	basePath := strings.TrimRight(parsed.EscapedPath(), "/")
	fullEscaped := basePath
	if len(escaped) > 0 {
		fullEscaped = basePath + "/" + strings.Join(escaped, "/")
	}
	if !strings.HasPrefix(fullEscaped, "/") {
		fullEscaped = "/" + fullEscaped
	}
	u := *parsed
	u.RawPath = fullEscaped
	decoded, err := url.PathUnescape(fullEscaped)
	if err == nil {
		u.Path = decoded
	} else {
		u.Path = fullEscaped
	}
	return u.String(), nil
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

func writeStreamAtomically(ctx context.Context, src io.Reader, destPath string, limitKBps int, onChunk func(int64)) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return 0, fmt.Errorf("创建本地暂存目录失败: %w", err)
	}
	partPath := destPath + ".anigo-relay.part"
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return 0, fmt.Errorf("创建暂存文件失败: %w", err)
	}
	reader := newRateLimitedReader(ctx, src, limitKBps, onChunk)
	buf := make([]byte, 64*1024)
	written, copyErr := io.CopyBuffer(f, reader, buf)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(partPath)
		return written, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(partPath)
		return written, closeErr
	}
	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(partPath)
		return written, fmt.Errorf("暂存文件落盘重命名失败: %w", err)
	}
	return written, nil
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

// ============================================================
// SFTP / Rsync over SSH Adapter
// ============================================================

// SFTPRsyncAdapter 通过 rsync over SSH（若本机存在 rsync 且使用密钥认证）或纯 Go SSH 通道回传远程文件。
type SFTPRsyncAdapter struct {
	sshHost    string
	sshPort    int
	username   string
	password   string
	sshKeyPath string
	remoteDir  string
}

func NewSFTPRsyncAdapter(cfg Config) (*SFTPRsyncAdapter, error) {
	if strings.TrimSpace(cfg.SSHHost) == "" {
		return nil, fmt.Errorf("%w: sftp_rsync 模式需要配置 ssh_host", ErrNotConfigured)
	}
	if strings.TrimSpace(cfg.TransferUser) == "" {
		return nil, fmt.Errorf("%w: sftp_rsync 模式需要配置 transfer_user（SSH 用户名）", ErrNotConfigured)
	}
	if strings.TrimSpace(cfg.SSHKeyPath) == "" && cfg.TransferPass == "" {
		return nil, fmt.Errorf("%w: sftp_rsync 模式至少需要配置 ssh_key_path 或 transfer_pass", ErrNotConfigured)
	}
	port := cfg.SSHPort
	if port == 0 {
		port = DefaultSSHPort
	}
	return &SFTPRsyncAdapter{
		sshHost:    strings.TrimSpace(cfg.SSHHost),
		sshPort:    port,
		username:   strings.TrimSpace(cfg.TransferUser),
		password:   cfg.TransferPass,
		sshKeyPath: strings.TrimSpace(cfg.SSHKeyPath),
		remoteDir:  strings.TrimSpace(cfg.RemoteDir),
	}, nil
}

func (a *SFTPRsyncAdapter) Mode() string { return TransferModeSFTPRsync }

func (a *SFTPRsyncAdapter) dialSSH(ctx context.Context) (*ssh.Client, error) {
	var authMethods []ssh.AuthMethod
	if a.sshKeyPath != "" {
		keyBytes, err := os.ReadFile(a.sshKeyPath)
		if err != nil {
			return nil, fmt.Errorf("读取 SSH 私钥文件失败 (%s): %w", a.sshKeyPath, err)
		}
		var signer ssh.Signer
		if a.password != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(a.password))
			if err != nil {
				signer, err = ssh.ParsePrivateKey(keyBytes)
			}
		} else {
			signer, err = ssh.ParsePrivateKey(keyBytes)
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if a.password != "" {
		authMethods = append(authMethods, ssh.Password(a.password))
	}
	if len(authMethods) == 0 {
		return nil, fmt.Errorf("%w: 未提供可用的 SSH 认证方式", ErrNotConfigured)
	}

	sshCfg := &ssh.ClientConfig{
		User:            a.username,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}
	addr := net.JoinHostPort(a.sshHost, strconv.Itoa(a.sshPort))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("SSH 连接失败 (%s): %w", addr, err)
	}
	clientConn, chans, reqs, err := ssh.NewClientConn(conn, addr, sshCfg)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("SSH 握手认证失败 (%s): %w", addr, err)
	}
	return ssh.NewClient(clientConn, chans, reqs), nil
}

func (a *SFTPRsyncAdapter) TestConnection(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	client, err := a.dialSSH(checkCtx)
	if err != nil {
		return err
	}
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer sess.Close()

	cmd := "true"
	if a.remoteDir != "" {
		cmd = "test -d " + posixShellQuote(a.remoteDir)
	}
	if output, err := sess.CombinedOutput(cmd); err != nil {
		if a.remoteDir != "" {
			return fmt.Errorf("远程目录校验失败 (%s): %v %s", a.remoteDir, err, strings.TrimSpace(string(output)))
		}
		return fmt.Errorf("远程 SSH 自检失败: %w", err)
	}
	return nil
}

func (a *SFTPRsyncAdapter) resolveRemoteFilePath(remoteSavePath, relPath string) string {
	normRel := normalizeRelPath(relPath)
	base := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(remoteSavePath), "\\", "/"), "/")
	if base == "" {
		base = strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(a.remoteDir), "\\", "/"), "/")
	}
	if base == "" {
		return normRel
	}
	return base + "/" + normRel
}

func (a *SFTPRsyncAdapter) Transfer(ctx context.Context, req TransferRequest) (*TransferResult, error) {
	if len(req.Files) == 0 {
		return nil, errors.New("回传文件清单为空")
	}
	if strings.TrimSpace(req.LocalStageDir) == "" {
		return nil, errors.New("本地暂存目录不能为空")
	}
	// 当本机安装了 rsync + ssh 且配置了私钥文件时优先走 rsync 增量/限速通道；否则平滑降级为纯 Go SSH 通道。
	if a.sshKeyPath != "" && a.password == "" {
		if rsyncPath, err := exec.LookPath("rsync"); err == nil && rsyncPath != "" {
			if _, sshErr := exec.LookPath("ssh"); sshErr == nil {
				return a.transferViaRsync(ctx, rsyncPath, req)
			}
		}
	}
	return a.transferViaSSHStream(ctx, req)
}

func (a *SFTPRsyncAdapter) transferViaRsync(ctx context.Context, rsyncPath string, req TransferRequest) (*TransferResult, error) {
	started := time.Now()
	var totalExpected int64
	for _, f := range req.Files {
		totalExpected += f.Size
	}
	sshCmdParts := []string{
		"ssh",
		"-p", strconv.Itoa(a.sshPort),
		"-i", a.sshKeyPath,
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=15",
		"-o", "StrictHostKeyChecking=accept-new",
	}
	var sshCmd strings.Builder
	for i, part := range sshCmdParts {
		if i > 0 {
			sshCmd.WriteByte(' ')
		}
		sshCmd.WriteString(posixShellQuote(part))
	}

	result := &TransferResult{
		Files:      make([]LocalTransferFile, 0, len(req.Files)),
		TotalBytes: totalExpected,
	}
	var transferred int64
	for _, file := range req.Files {
		stagePath, err := safeStagePath(req.LocalStageDir, file.RelPath)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(stagePath), 0755); err != nil {
			return nil, fmt.Errorf("创建暂存目录失败: %w", err)
		}
		partPath := stagePath + ".anigo-relay.part"
		remoteFull := a.resolveRemoteFilePath(req.RemoteSavePath, file.RelPath)

		args := []string{"-az", "--partial", "-e", sshCmd.String()}
		if req.BandwidthLimitKBps > 0 {
			args = append(args, fmt.Sprintf("--bwlimit=%d", req.BandwidthLimitKBps))
		}
		remoteSpec := fmt.Sprintf("%s@%s:%s", a.username, a.sshHost, remoteFull)
		args = append(args, remoteSpec, partPath)

		cmd := exec.CommandContext(ctx, rsyncPath, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			_ = os.Remove(partPath)
			return nil, fmt.Errorf("rsync 回传失败 (%s): %v: %s", file.RelPath, err, strings.TrimSpace(string(out)))
		}
		if err := os.Rename(partPath, stagePath); err != nil {
			_ = os.Remove(partPath)
			return nil, fmt.Errorf("rsync 落盘重命名失败: %w", err)
		}
		info, err := os.Lstat(stagePath)
		if err != nil {
			return nil, err
		}
		transferred += info.Size()
		if req.OnProgress != nil {
			elapsed := time.Since(started).Seconds()
			var speed int64
			if elapsed > 0 {
				speed = int64(float64(transferred) / elapsed)
			}
			req.OnProgress(transferred, speed)
		}
		result.Files = append(result.Files, LocalTransferFile{
			RelPath:      normalizeRelPath(file.RelPath),
			StagePath:    stagePath,
			ExpectedSize: file.Size,
			ActualSize:   info.Size(),
		})
	}
	result.TransferredBytes = transferred
	if elapsed := time.Since(started).Seconds(); elapsed > 0 {
		result.AverageSpeedBps = int64(float64(transferred) / elapsed)
	}
	return result, nil
}

func (a *SFTPRsyncAdapter) transferViaSSHStream(ctx context.Context, req TransferRequest) (*TransferResult, error) {
	client, err := a.dialSSH(ctx)
	if err != nil {
		return nil, err
	}
	defer client.Close()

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
		remoteFull := a.resolveRemoteFilePath(req.RemoteSavePath, file.RelPath)

		sess, err := client.NewSession()
		if err != nil {
			return nil, fmt.Errorf("创建 SSH 传输会话失败: %w", err)
		}
		stdout, err := sess.StdoutPipe()
		if err != nil {
			sess.Close()
			return nil, err
		}
		stderr, err := sess.StderrPipe()
		if err != nil {
			sess.Close()
			return nil, err
		}
		if err := sess.Start("cat -- " + posixShellQuote(remoteFull)); err != nil {
			sess.Close()
			return nil, fmt.Errorf("启动远程文件读取失败 (%s): %w", file.RelPath, err)
		}

		written, writeErr := writeStreamAtomically(ctx, stdout, stagePath, req.BandwidthLimitKBps, func(n int64) {
			reportProgress(n, false)
		})
		errMsg, _ := io.ReadAll(io.LimitReader(stderr, 1024))
		waitErr := sess.Wait()
		sess.Close()
		if writeErr != nil {
			return nil, fmt.Errorf("SSH 流式写入失败 (%s): %w", file.RelPath, writeErr)
		}
		if waitErr != nil {
			_ = os.Remove(stagePath)
			return nil, fmt.Errorf("远程文件读取失败 (%s): %v %s", file.RelPath, waitErr, strings.TrimSpace(string(errMsg)))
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

func posixShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
