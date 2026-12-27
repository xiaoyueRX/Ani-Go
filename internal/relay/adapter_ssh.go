package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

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

func (a *SFTPRsyncAdapter) buildRsyncSSHCommand() string {
	sshCmdParts := []string{
		"ssh",
		"-p", strconv.Itoa(a.sshPort),
	}
	if strings.TrimSpace(a.sshKeyPath) != "" {
		sshCmdParts = append(sshCmdParts, "-i", a.sshKeyPath)
	}
	sshCmdParts = append(sshCmdParts,
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=15",
		"-o", "StrictHostKeyChecking=accept-new",
	)
	var sshCmd strings.Builder
	for i, part := range sshCmdParts {
		if i > 0 {
			sshCmd.WriteByte(' ')
		}
		sshCmd.WriteString(posixShellQuote(part))
	}
	return sshCmd.String()
}

func (a *SFTPRsyncAdapter) buildRsyncRemoteSpec(remoteSavePath, relPath string) (string, error) {
	if strings.HasPrefix(a.username, "-") || strings.HasPrefix(a.sshHost, "-") {
		return "", fmt.Errorf("非法 SSH 用户名或主机名（禁止以 '-' 开头）")
	}
	remoteFull := a.resolveRemoteFilePath(remoteSavePath, relPath)
	remoteSpec := fmt.Sprintf("%s@%s:%s", a.username, a.sshHost, remoteFull)
	if strings.HasPrefix(remoteSpec, "-") {
		return "", fmt.Errorf("非法 rsync 远程路径参数: %q", remoteSpec)
	}
	return remoteSpec, nil
}

func (a *SFTPRsyncAdapter) transferViaRsync(ctx context.Context, rsyncPath string, req TransferRequest) (*TransferResult, error) {
	started := time.Now()
	var totalExpected int64
	for _, f := range req.Files {
		totalExpected += f.Size
	}
	sshCmd := a.buildRsyncSSHCommand()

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
		remoteSpec, err := a.buildRsyncRemoteSpec(req.RemoteSavePath, file.RelPath)
		if err != nil {
			return nil, err
		}

		args := []string{"-az", "--partial", "-e", sshCmd}
		if req.BandwidthLimitKBps > 0 {
			args = append(args, fmt.Sprintf("--bwlimit=%d", req.BandwidthLimitKBps))
		}
		args = append(args, "--", remoteSpec, partPath)

		cmd := exec.CommandContext(ctx, rsyncPath, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			removeTempFileWithLog(partPath, "rsync 暂存 .part 文件")
			return nil, fmt.Errorf("rsync 回传失败 (%s): %v: %s", file.RelPath, err, strings.TrimSpace(string(out)))
		}
		if err := os.Rename(partPath, stagePath); err != nil {
			removeTempFileWithLog(partPath, "rsync 暂存 .part 文件")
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
			removeTempFileWithLog(stagePath, "SSH 流式异常暂存文件")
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
