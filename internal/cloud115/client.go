// Package cloud115 向 115 开放平台提交磁力链接、查询云任务列表并读取云端文件以生成 .strm。
package cloud115

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	magnetlink "github.com/xiaoyueRX/Ani-Go/internal/magnet"
)

const (
	openBaseURL = "https://proapi.115.com/open/"
	baseURL     = openBaseURL + "offline/"
)

var (
	ErrInvalidMagnet = magnetlink.ErrInvalid
	ErrUnauthorized  = errors.New("115 访问令牌无效或授权已过期")
	ErrRateLimited   = errors.New("115 请求过于频繁，请稍后再试")
	errInvalidReply  = errors.New("115 返回了无效的响应")
)

type Client struct {
	http *http.Client
}

func NewClient() *Client {
	return &Client{http: &http.Client{
		Timeout:       15 * time.Second,
		Transport:     http.DefaultTransport.(*http.Transport).Clone(),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) CloseIdleConnections() { c.http.CloseIdleConnections() }

type TaskPage struct {
	Page      int    `json:"page"`
	PageCount int    `json:"page_count"`
	Tasks     []Task `json:"tasks"`
}

type Task struct {
	InfoHash  string `json:"info_hash"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Progress  int    `json:"progress"`
	FileID    string `json:"file_id,omitempty"`
	SaveDirID string `json:"wp_path_id,omitempty"`
}

// CloudFile 表示 115 云盘中的文件或目录条目。
type CloudFile struct {
	FileID    string `json:"file_id"`
	ParentID  string `json:"parent_id,omitempty"`
	Name      string `json:"name"`
	PickCode  string `json:"pick_code,omitempty"`
	SHA1      string `json:"sha1,omitempty"`
	Size      int64  `json:"size,omitempty"`
	IsDir     bool   `json:"is_dir"`
	CloudPath string `json:"cloud_path"`
}

// ValidateMagnet 校验磁力链接的 xt 参数，支持 BitTorrent v1 的十六进制或 Base32 哈希以及 v2 的 SHA-256 哈希。
func ValidateMagnet(link string) error {
	_, err := magnetlink.Parse(link)
	return err
}

// 115 使用 SHA-1 作为任务 ID。对于仅含 v2 哈希的请求，
// 需核对回执中磁力链接的 SHA-256，以确认提交成功的是同一任务。
func matchesReceipt(want magnetlink.Hashes, infoHash, echoedURL string) bool {
	received := magnetlink.NormalizeBTIH(infoHash)
	if received == "" || (want.V1 != "" && want.V1 != received) {
		return false
	}
	if echoedURL == "" {
		return want.V1 != ""
	}
	echoed, err := magnetlink.Parse(echoedURL)
	if err != nil || (echoed.V1 != "" && echoed.V1 != received) ||
		(want.V2 != "" && echoed.V2 != "" && echoed.V2 != want.V2) {
		return false
	}
	return (want.V1 != "" && want.V1 == echoed.V1) || (want.V2 != "" && want.V2 == echoed.V2)
}

// Add 通过 115 表单的 urls 字段提交一条链接，收到与该链接匹配的回执才算成功。
func (c *Client) Add(ctx context.Context, accessToken, link string) error {
	expected, err := magnetlink.Parse(link)
	if err != nil {
		return err
	}
	body := url.Values{"urls": {link}}.Encode()
	raw, err := c.request(ctx, accessToken, http.MethodPost, "add_task_urls", strings.NewReader(body))
	if err != nil {
		return err
	}
	var items []struct {
		result
		InfoHash string `json:"info_hash"`
		URL      string `json:"url"`
	}
	if err := json.Unmarshal(raw, &items); err != nil || len(items) != 1 {
		return errInvalidReply
	}
	if err := items[0].check(); err != nil {
		return err
	}
	if !matchesReceipt(expected, items[0].InfoHash, items[0].URL) {
		return errInvalidReply
	}
	return nil
}

// List 读取一页任务，只向调用方返回插件使用的字段。
func (c *Client) List(ctx context.Context, accessToken string, page int) (TaskPage, error) {
	if page < 1 {
		return TaskPage{}, errors.New("115 任务页码必须为正数")
	}
	accessToken = strings.TrimSpace(accessToken)
	raw, err := c.request(ctx, accessToken, http.MethodGet, "get_task_list?page="+strconv.Itoa(page), nil)
	if err != nil {
		return TaskPage{}, err
	}
	var data struct {
		Page      int               `json:"page"`
		PageCount *int              `json:"page_count"`
		Count     *int              `json:"count"`
		Tasks     []json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &data); err != nil || data.Page < 1 || data.PageCount == nil || *data.PageCount < 0 {
		return TaskPage{}, errInvalidReply
	}
	if data.Tasks == nil && (*data.PageCount > 0 || (data.Count != nil && *data.Count > 0)) {
		return TaskPage{}, errInvalidReply
	}
	p := TaskPage{Page: data.Page, PageCount: *data.PageCount, Tasks: make([]Task, 0, len(data.Tasks))}
	for _, row := range data.Tasks {
		var item struct {
			InfoHash  string          `json:"info_hash"`
			Name      json.RawMessage `json:"name"`
			Status    json.RawMessage `json:"status"`
			Percent   json.RawMessage `json:"percentDone"`
			FileID    json.RawMessage `json:"file_id"`
			SaveDirID json.RawMessage `json:"wp_path_id"`
		}
		if err := json.Unmarshal(row, &item); err != nil || item.InfoHash == "" {
			continue
		}
		task := Task{
			InfoHash:  item.InfoHash,
			Status:    "unknown",
			FileID:    taskString(item.FileID),
			SaveDirID: taskString(item.SaveDirID),
		}
		_ = json.Unmarshal(item.Name, &task.Name)
		if strings.Contains(task.InfoHash, accessToken) || strings.Contains(task.Name, accessToken) {
			return TaskPage{}, errInvalidReply
		}
		if status, ok := taskNumber(item.Status); ok {
			switch status {
			case -1:
				task.Status = "failed"
			case 0:
				task.Status = "pending"
			case 1:
				task.Status = "downloading"
			case 2:
				task.Status = "completed"
			}
		}
		if progress, ok := taskNumber(item.Percent); ok {
			task.Progress = int(max(0, min(progress, 100)))
		}
		p.Tasks = append(p.Tasks, task)
	}
	if len(data.Tasks) > 0 && len(p.Tasks) == 0 {
		return TaskPage{}, errInvalidReply
	}
	return p, nil
}

// GetFileInfo 获取 115 云盘文件或文件夹详情（含完整父目录路径树）。
func (c *Client) GetFileInfo(ctx context.Context, accessToken, fileID string) (CloudFile, error) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return CloudFile{}, errors.New("缺少 115 文件 ID")
	}
	q := url.Values{"file_id": {fileID}}.Encode()
	raw, err := c.requestOpen(ctx, accessToken, http.MethodGet, "folder/get_info?"+q, nil)
	if err != nil {
		return CloudFile{}, err
	}
	var info struct {
		FileID       json.RawMessage `json:"file_id"`
		FileName     string          `json:"file_name"`
		PickCode     string          `json:"pick_code"`
		SHA1         string          `json:"sha1"`
		SizeByte     json.RawMessage `json:"size_byte"`
		FileCategory json.RawMessage `json:"file_category"`
		Paths        []struct {
			FileID   json.RawMessage `json:"file_id"`
			FileName string          `json:"file_name"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return CloudFile{}, errInvalidReply
	}
	fid := taskString(info.FileID)
	if fid == "" {
		fid = fileID
	}
	name := strings.TrimSpace(info.FileName)
	if name == "" {
		return CloudFile{}, errInvalidReply
	}
	parts := make([]string, 0, len(info.Paths)+1)
	parentID := ""
	for _, seg := range info.Paths {
		segID := taskString(seg.FileID)
		segName := strings.TrimSpace(seg.FileName)
		if segID == "0" || segName == "" || segName == "根目录" {
			continue
		}
		parts = append(parts, segName)
		parentID = segID
	}
	parts = append(parts, name)
	cloudPath := "/" + path.Clean(strings.Join(parts, "/"))
	cat := taskString(info.FileCategory)
	sizeVal, _ := taskNumber(info.SizeByte)
	return CloudFile{
		FileID:    fid,
		ParentID:  parentID,
		Name:      name,
		PickCode:  strings.TrimSpace(info.PickCode),
		SHA1:      strings.TrimSpace(info.SHA1),
		Size:      int64(sizeVal),
		IsDir:     cat == "0",
		CloudPath: cloudPath,
	}, nil
}

// ListFolderFiles 列出 115 指定目录下的文件与子目录。
func (c *Client) ListFolderFiles(ctx context.Context, accessToken, cid string, offset, limit int) ([]CloudFile, int, error) {
	cid = strings.TrimSpace(cid)
	if cid == "" {
		cid = "0"
	}
	if limit <= 0 || limit > 1150 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	q := url.Values{
		"cid":      {cid},
		"offset":   {strconv.Itoa(offset)},
		"limit":    {strconv.Itoa(limit)},
		"show_dir": {"1"},
		"cur":      {"1"},
	}.Encode()
	raw, err := c.requestOpenEnvelope(ctx, accessToken, http.MethodGet, "ufile/files?"+q, nil)
	if err != nil {
		return nil, 0, err
	}
	var resp struct {
		Count json.RawMessage `json:"count"`
		Path  []struct {
			CID  json.RawMessage `json:"cid"`
			Name string          `json:"name"`
		} `json:"path"`
		Data []struct {
			FID  json.RawMessage `json:"fid"`
			PID  json.RawMessage `json:"pid"`
			FC   json.RawMessage `json:"fc"`
			FN   string          `json:"fn"`
			PC   string          `json:"pc"`
			SHA1 string          `json:"sha1"`
			FS   json.RawMessage `json:"fs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, 0, errInvalidReply
	}
	dirParts := make([]string, 0, len(resp.Path))
	for _, seg := range resp.Path {
		segCID := taskString(seg.CID)
		segName := strings.TrimSpace(seg.Name)
		if segCID == "0" || segName == "" || segName == "根目录" {
			continue
		}
		dirParts = append(dirParts, segName)
	}
	dirPrefix := "/"
	if len(dirParts) > 0 {
		dirPrefix = "/" + strings.Join(dirParts, "/")
	}
	items := make([]CloudFile, 0, len(resp.Data))
	for _, row := range resp.Data {
		name := strings.TrimSpace(row.FN)
		if name == "" {
			continue
		}
		sizeVal, _ := taskNumber(row.FS)
		full := path.Join(dirPrefix, name)
		if !strings.HasPrefix(full, "/") {
			full = "/" + full
		}
		items = append(items, CloudFile{
			FileID:    taskString(row.FID),
			ParentID:  taskString(row.PID),
			Name:      name,
			PickCode:  strings.TrimSpace(row.PC),
			SHA1:      strings.TrimSpace(row.SHA1),
			Size:      int64(sizeVal),
			IsDir:     taskString(row.FC) == "0",
			CloudPath: full,
		})
	}
	totalVal, _ := taskNumber(resp.Count)
	return items, int(totalVal), nil
}

var videoExtensions = map[string]struct{}{
	".mkv": {}, ".mp4": {}, ".avi": {}, ".mov": {}, ".wmv": {},
	".flv": {}, ".m2ts": {}, ".ts": {}, ".webm": {}, ".rmvb": {},
	".mpg": {}, ".mpeg": {}, ".m4v": {},
}

// IsVideoFileName 判断文件名是否为常见视频格式。
func IsVideoFileName(name string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	_, ok := videoExtensions[ext]
	return ok
}

// CollectTaskVideos 递归收集 115 离线任务对应文件或目录下的所有视频文件（限制最大深度 6 与最多 500 条）。
func (c *Client) CollectTaskVideos(ctx context.Context, accessToken, fileID string) ([]CloudFile, error) {
	root, err := c.GetFileInfo(ctx, accessToken, fileID)
	if err != nil {
		return nil, err
	}
	if !root.IsDir {
		if IsVideoFileName(root.Name) {
			return []CloudFile{root}, nil
		}
		return []CloudFile{}, nil
	}
	type dirNode struct {
		cid   string
		path  string
		depth int
	}
	const (
		maxDepth = 6
		maxFiles = 500
	)
	queue := []dirNode{{cid: root.FileID, path: root.CloudPath, depth: 0}}
	visited := map[string]struct{}{root.FileID: {}}
	videos := make([]CloudFile, 0)

	for len(queue) > 0 && len(videos) < maxFiles {
		cur := queue[0]
		queue = queue[1:]
		offset := 0
		for {
			entries, total, err := c.ListFolderFiles(ctx, accessToken, cur.cid, offset, 200)
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				entryPath := entry.CloudPath
				if cur.path != "" && (entryPath == "" || entryPath == "/"+entry.Name) {
					entryPath = path.Join(cur.path, entry.Name)
					if !strings.HasPrefix(entryPath, "/") {
						entryPath = "/" + entryPath
					}
					entry.CloudPath = entryPath
				}
				if entry.IsDir {
					if cur.depth < maxDepth && entry.FileID != "" {
						if _, seen := visited[entry.FileID]; !seen {
							visited[entry.FileID] = struct{}{}
							queue = append(queue, dirNode{cid: entry.FileID, path: entry.CloudPath, depth: cur.depth + 1})
						}
					}
					continue
				}
				if IsVideoFileName(entry.Name) {
					videos = append(videos, entry)
					if len(videos) >= maxFiles {
						break
					}
				}
			}
			offset += len(entries)
			if len(entries) == 0 || (total > 0 && offset >= total) || len(videos) >= maxFiles {
				break
			}
		}
	}
	return videos, nil
}

func taskNumber(raw json.RawMessage) (float64, bool) {
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, false
	}
	value, err := n.Float64()
	return value, err == nil
}

func taskString(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		return strings.TrimSpace(n.String())
	}
	return ""
}

type result struct {
	State json.RawMessage `json:"state"`
	Code  *int            `json:"code"`
	Errno int             `json:"errno"`
}

func (r result) check() error {
	if r.Errno != 0 {
		return businessError(r.Errno)
	}
	if r.Code == nil {
		return errInvalidReply
	}
	if *r.Code != 0 {
		return businessError(*r.Code)
	}
	if string(r.State) != "true" && string(r.State) != "1" {
		return errInvalidReply
	}
	return nil
}

func businessError(code int) error {
	switch code {
	case 401, 403, 40140116, 40140123, 40140124, 40140125, 40140126:
		return ErrUnauthorized
	case 429, 590075, 40140117:
		return ErrRateLimited
	default:
		return fmt.Errorf("115 拒绝了请求（错误码 %d）", code)
	}
}

func (c *Client) request(ctx context.Context, token, method, endpoint string, body io.Reader) (json.RawMessage, error) {
	return c.requestOpen(ctx, token, method, "offline/"+endpoint, body)
}

func (c *Client) requestOpen(ctx context.Context, token, method, endpoint string, body io.Reader) (json.RawMessage, error) {
	raw, err := c.requestOpenEnvelope(ctx, token, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, errInvalidReply
	}
	return envelope.Data, nil
}

func (c *Client) requestOpenEnvelope(ctx context.Context, token, method, endpoint string, body io.Reader) (json.RawMessage, error) {
	token = strings.TrimSpace(token)
	if token == "" || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, ErrUnauthorized
	}
	req, err := http.NewRequestWithContext(ctx, method, openBaseURL+endpoint, body)
	if err != nil {
		return nil, errors.New("无法创建 115 请求")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("无法连接 115 开放平台")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrUnauthorized
	case http.StatusTooManyRequests:
		return nil, ErrRateLimited
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("115 返回 HTTP %d", resp.StatusCode)
	}
	const maxResponseSize = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil || len(raw) > maxResponseSize {
		return nil, errInvalidReply
	}
	var envelope result
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, errInvalidReply
	}
	if err := envelope.check(); err != nil {
		return nil, err
	}
	return raw, nil
}
