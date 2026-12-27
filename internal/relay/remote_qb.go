package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

// RemoteQB 定义远程 qBittorrent 节点的最小控制接口。
type RemoteQB interface {
	TestConnection(ctx context.Context) (string, error)
	AddTorrent(ctx context.Context, sourceURL, savePath, category string, tags []string) error
	GetTorrent(ctx context.Context, hash string) (core.DownloadTask, error)
	ListTorrents(ctx context.Context) ([]core.DownloadTask, error)
	ListFiles(ctx context.Context, hash string) ([]TransferFile, error)
	StopTorrent(ctx context.Context, hash string) error
	DeleteTorrent(ctx context.Context, hash string, deleteFiles bool) error
}

// RemoteQBClient 通过 qBittorrent Web API v2 控制远程下载节点。
// 不执行本地磁盘路径探测，适用于跨主机/跨网络的远程 qB 实例。
type RemoteQBClient struct {
	httpClient *http.Client
	baseURL    string
	username   string
	password   string

	loginMu    sync.Mutex
	loggedIn   bool
	lastLogin  time.Time
	sessionGen uint64
}

// NewRemoteQBClient 创建远程 qBittorrent API 客户端。
func NewRemoteQBClient(baseURL, username, password string) (*RemoteQBClient, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return nil, fmt.Errorf("%w: remote_qb_url 未配置", ErrNotConfigured)
	}
	if err := validateHTTPURL(trimmed, "remote_qb_url"); err != nil {
		return nil, err
	}
	jar, _ := cookiejar.New(nil)
	client := httpx.New(30 * time.Second)
	client.Jar = jar
	return &RemoteQBClient{
		httpClient: client,
		baseURL:    trimmed,
		username:   strings.TrimSpace(username),
		password:   password,
	}, nil
}

func (c *RemoteQBClient) hasCredentials() bool {
	return c.username != "" || c.password != ""
}

func (c *RemoteQBClient) ensureLogin(ctx context.Context) error {
	if !c.hasCredentials() {
		return nil
	}
	c.loginMu.Lock()
	logged := c.loggedIn && time.Since(c.lastLogin) < 25*time.Minute
	c.loginMu.Unlock()
	if logged {
		return nil
	}
	return c.login(ctx)
}

func (c *RemoteQBClient) login(ctx context.Context) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()

	if c.loggedIn && time.Since(c.lastLogin) < 25*time.Minute {
		return nil
	}

	data := url.Values{}
	data.Set("username", c.username)
	data.Set("password", c.password)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/api/v2/auth/login", strings.NewReader(data.Encode()))
	if err != nil {
		return fmt.Errorf("创建远程 qB 登录请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", c.baseURL)
	req.Header.Set("Origin", c.baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接远程 qB 登录接口失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return fmt.Errorf("读取远程 qB 登录响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("远程 qB 登录失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if strings.TrimSpace(string(body)) == "Fails." {
		return errors.New("远程 qB 拒绝了登录凭据")
	}

	c.loggedIn = true
	c.lastLogin = time.Now()
	c.sessionGen++
	return nil
}

func (c *RemoteQBClient) doWithSession(ctx context.Context, method, endpoint, body, contentType string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		if err := c.ensureLogin(ctx); err != nil {
			return nil, err
		}
		c.loginMu.Lock()
		gen := c.sessionGen
		c.loginMu.Unlock()

		var bodyReader io.Reader
		if body != "" {
			bodyReader = strings.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+endpoint, bodyReader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Referer", c.baseURL)
		if method == http.MethodPost {
			req.Header.Set("Origin", c.baseURL)
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && attempt == 0 && c.hasCredentials() {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			c.loginMu.Lock()
			if c.sessionGen == gen {
				c.loggedIn = false
			}
			c.loginMu.Unlock()
			continue
		}
		return resp, nil
	}
}

func (c *RemoteQBClient) getWithSession(ctx context.Context, endpoint string) (*http.Response, error) {
	return c.doWithSession(ctx, http.MethodGet, endpoint, "", "")
}

func (c *RemoteQBClient) postFormWithSession(ctx context.Context, endpoint string, data url.Values) (*http.Response, error) {
	return c.doWithSession(ctx, http.MethodPost, endpoint, data.Encode(), "application/x-www-form-urlencoded")
}

// TestConnection 检测远程 qBittorrent 连通性并返回版本号。
func (c *RemoteQBClient) TestConnection(ctx context.Context) (string, error) {
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	resp, err := c.getWithSession(checkCtx, "/api/v2/app/version")
	if err != nil {
		return "", fmt.Errorf("查询远程 qB 版本失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512))
	if err != nil {
		return "", fmt.Errorf("读取远程 qB 版本响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("远程 qB 返回异常状态码 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return strings.TrimSpace(string(body)), nil
}

// AddTorrent 推送磁力链接或种子 URL 到远程 qBittorrent。
func (c *RemoteQBClient) AddTorrent(ctx context.Context, sourceURL, savePath, category string, tags []string) error {
	cleanURL := strings.TrimSpace(sourceURL)
	if cleanURL == "" {
		return errors.New("远程投递缺少磁力链接或种子地址")
	}
	data := url.Values{}
	data.Set("urls", cleanURL)
	if sp := strings.TrimSpace(savePath); sp != "" {
		data.Set("savepath", sp)
		data.Set("autoTMM", "false")
	}
	if cat := strings.TrimSpace(category); cat != "" {
		data.Set("category", cat)
	}
	if len(tags) > 0 {
		cleanTags := make([]string, 0, len(tags))
		for _, tag := range tags {
			if t := strings.TrimSpace(tag); t != "" {
				cleanTags = append(cleanTags, t)
			}
		}
		if len(cleanTags) > 0 {
			data.Set("tags", strings.Join(cleanTags, ","))
		}
	}
	data.Set("paused", "false")
	data.Set("stopped", "false")

	resp, err := c.postFormWithSession(ctx, "/api/v2/torrents/add", data)
	if err != nil {
		return fmt.Errorf("向远程 qB 推送种子失败: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	trimmed := strings.TrimSpace(string(body))
	if strings.EqualFold(trimmed, "Fails.") {
		return errors.New("远程 qB 拒绝了种子添加请求")
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusAccepted, http.StatusNoContent, http.StatusConflict:
		return nil
	default:
		return fmt.Errorf("远程 qB 添加种子失败 (HTTP %d): %s", resp.StatusCode, trimmed)
	}
}

// GetTorrent 获取远程 qB 中指定 hash 的任务状态。
func (c *RemoteQBClient) GetTorrent(ctx context.Context, hash string) (core.DownloadTask, error) {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return core.DownloadTask{}, errors.New("远程种子 hash 不能为空")
	}
	resp, err := c.getWithSession(ctx, "/api/v2/torrents/info?hashes="+url.QueryEscape(cleanHash))
	if err != nil {
		return core.DownloadTask{}, fmt.Errorf("查询远程种子状态失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent {
		return core.DownloadTask{}, fmt.Errorf("远程种子未找到: %s", cleanHash)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return core.DownloadTask{}, fmt.Errorf("查询远程种子状态失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	tasks, err := parseRemoteQBTorrents(resp.Body)
	if err != nil {
		return core.DownloadTask{}, err
	}
	if len(tasks) == 0 {
		return core.DownloadTask{}, fmt.Errorf("远程种子未找到: %s", cleanHash)
	}
	return tasks[0], nil
}

// ListTorrents 列出远程 qB 的全部种子。
func (c *RemoteQBClient) ListTorrents(ctx context.Context) ([]core.DownloadTask, error) {
	resp, err := c.getWithSession(ctx, "/api/v2/torrents/info")
	if err != nil {
		return nil, fmt.Errorf("列出远程种子失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return []core.DownloadTask{}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("列出远程种子返回 HTTP %d", resp.StatusCode)
	}
	return parseRemoteQBTorrents(resp.Body)
}

// ListFiles 获取远程已完成种子的选中文件清单（用于回传与逐文件大小校验）。
func (c *RemoteQBClient) ListFiles(ctx context.Context, hash string) ([]TransferFile, error) {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return nil, errors.New("远程种子 hash 不能为空")
	}
	resp, err := c.getWithSession(ctx, "/api/v2/torrents/files?hash="+url.QueryEscape(cleanHash))
	if err != nil {
		return nil, fmt.Errorf("获取远程种子文件清单失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("远程文件清单返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var rawFiles []struct {
		Name     string   `json:"name"`
		Size     *int64   `json:"size"`
		Priority *int     `json:"priority"`
		Progress *float64 `json:"progress"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&rawFiles); err != nil {
		return nil, fmt.Errorf("解析远程种子文件清单失败: %w", err)
	}
	files := make([]TransferFile, 0, len(rawFiles))
	for _, f := range rawFiles {
		if f.Size == nil {
			return nil, fmt.Errorf("远程文件清单缺少文件大小: %s", f.Name)
		}
		if f.Priority != nil && *f.Priority == 0 {
			continue
		}
		if f.Progress != nil && *f.Progress < 1 {
			return nil, fmt.Errorf("远程文件尚未下载完成: %s (progress=%.2f)", f.Name, *f.Progress)
		}
		normalized := normalizeRelPath(f.Name)
		if normalized == "" || !filepath.IsLocal(filepath.FromSlash(normalized)) {
			return nil, fmt.Errorf("远程文件路径非法: %q", f.Name)
		}
		if *f.Size <= 0 {
			return nil, fmt.Errorf("远程文件大小异常 (%d): %s", *f.Size, f.Name)
		}
		files = append(files, TransferFile{
			RelPath: normalized,
			Size:    *f.Size,
		})
	}
	if len(files) == 0 {
		return nil, errors.New("远程种子没有可回传的选中文件")
	}
	return files, nil
}

// StopTorrent 停止远程种子（兼容 qB 5.x /stop 与 qB 4.x /pause）。
func (c *RemoteQBClient) StopTorrent(ctx context.Context, hash string) error {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return errors.New("远程种子 hash 不能为空")
	}
	data := url.Values{}
	data.Set("hashes", cleanHash)

	var lastErr error
	for _, ep := range []string{"/api/v2/torrents/stop", "/api/v2/torrents/pause"} {
		resp, err := c.postFormWithSession(ctx, ep, data)
		if err != nil {
			return fmt.Errorf("停止远程种子请求失败: %w", err)
		}
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
			resp.Body.Close()
			return nil
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			lastErr = fmt.Errorf("HTTP 404 (%s): %s", ep, strings.TrimSpace(string(body)))
			continue
		}
		return fmt.Errorf("停止远程种子失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return fmt.Errorf("停止远程种子失败: %w", lastErr)
}

// DeleteTorrent 删除远程 qB 中的任务（可选同时删除远程磁盘文件）。
func (c *RemoteQBClient) DeleteTorrent(ctx context.Context, hash string, deleteFiles bool) error {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return errors.New("远程种子 hash 不能为空")
	}
	data := url.Values{}
	data.Set("hashes", cleanHash)
	data.Set("deleteFiles", strconv.FormatBool(deleteFiles))

	resp, err := c.postFormWithSession(ctx, "/api/v2/torrents/delete", data)
	if err != nil {
		return fmt.Errorf("删除远程种子请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("删除远程种子失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

type remoteQBTorrentInfo struct {
	Hash         string  `json:"hash"`
	Name         string  `json:"name"`
	SavePath     string  `json:"save_path"`
	ContentPath  string  `json:"content_path"`
	Category     string  `json:"category"`
	Tags         string  `json:"tags"`
	State        string  `json:"state"`
	Progress     float64 `json:"progress"`
	DlSpeed      int64   `json:"dlspeed"`
	UpSpeed      int64   `json:"upspeed"`
	Size         int64   `json:"size"`
	Completed    *int64  `json:"completed"`
	AmountLeft   *int64  `json:"amount_left"`
	AddedOn      int64   `json:"added_on"`
	LastActivity int64   `json:"last_activity"`
}

func parseRemoteQBTorrents(r io.Reader) ([]core.DownloadTask, error) {
	var raw []remoteQBTorrentInfo
	if err := json.NewDecoder(io.LimitReader(r, 16*1024*1024)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("解析远程 qB 任务列表失败: %w", err)
	}
	tasks := make([]core.DownloadTask, 0, len(raw))
	for _, item := range raw {
		var addedAt *time.Time
		if item.AddedOn > 0 {
			t := time.Unix(item.AddedOn, 0).UTC()
			addedAt = &t
		}
		var lastAct *time.Time
		if item.LastActivity > 0 {
			t := time.Unix(item.LastActivity, 0).UTC()
			lastAct = &t
		}
		remaining := item.AmountLeft
		var done int64
		if item.Completed != nil {
			done = *item.Completed
			if remaining == nil && item.Size > 0 && done >= 0 && done <= item.Size {
				left := item.Size - done
				remaining = &left
			}
		}
		if remaining != nil && (item.Size <= 0 || *remaining < 0) {
			remaining = nil
		}
		progress := item.Progress
		if remaining != nil && *remaining > 0 && progress >= 1 {
			progress = 0.9999
		}
		tasks = append(tasks, core.DownloadTask{
			Hash:           strings.TrimSpace(item.Hash),
			Name:           item.Name,
			SavePath:       item.SavePath,
			ContentPath:    item.ContentPath,
			Category:       strings.TrimSpace(item.Category),
			Status:         item.State,
			Progress:       float32(progress),
			RemainingBytes: remaining,
			SpeedDown:      item.DlSpeed,
			SpeedUp:        item.UpSpeed,
			Size:           item.Size,
			Done:           done,
			AddedAt:        addedAt,
			LastActivityAt: lastAct,
		})
	}
	return tasks, nil
}
