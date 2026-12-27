package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func setupRelayTestDB(t *testing.T) {
	t.Helper()
	if err := database.Init(":memory:"); err != nil {
		t.Fatalf("init sqlite failed: %v", err)
	}
}

type mockLocalDownloader struct {
	mu           sync.Mutex
	tasks        []core.DownloadTask
	paused       []string
	resumed      []string
	deleted      []deletedCall
	pauseErr     error
	deleteErr    error
	resumeErr    error
	listErr      error
}

type deletedCall struct {
	hash        string
	deleteFiles bool
}

func (m *mockLocalDownloader) Name() string { return "qBittorrent" }

func (m *mockLocalDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }

func (m *mockLocalDownloader) List(context.Context) ([]core.DownloadTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	out := make([]core.DownloadTask, len(m.tasks))
	copy(out, m.tasks)
	return out, nil
}

func (m *mockLocalDownloader) GetStatus(_ context.Context, hash string) (core.DownloadTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tasks {
		if strings.EqualFold(t.Hash, hash) {
			return t, nil
		}
	}
	return core.DownloadTask{}, fmt.Errorf("not found: %s", hash)
}

func (m *mockLocalDownloader) Delete(_ context.Context, hash string, deleteFiles bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deleteErr != nil {
		return m.deleteErr
	}
	m.deleted = append(m.deleted, deletedCall{hash: hash, deleteFiles: deleteFiles})
	filtered := m.tasks[:0]
	for _, t := range m.tasks {
		if !strings.EqualFold(t.Hash, hash) {
			filtered = append(filtered, t)
		}
	}
	m.tasks = filtered
	return nil
}

func (m *mockLocalDownloader) Pause(_ context.Context, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pauseErr != nil {
		return m.pauseErr
	}
	m.paused = append(m.paused, hash)
	for i := range m.tasks {
		if strings.EqualFold(m.tasks[i].Hash, hash) {
			m.tasks[i].Status = "stoppedDL"
		}
	}
	return nil
}

func (m *mockLocalDownloader) Resume(_ context.Context, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.resumeErr != nil {
		return m.resumeErr
	}
	m.resumed = append(m.resumed, hash)
	for i := range m.tasks {
		if strings.EqualFold(m.tasks[i].Hash, hash) {
			m.tasks[i].Status = "downloading"
		}
	}
	return nil
}

func (m *mockLocalDownloader) IsAvailable(context.Context) bool { return true }

type mockRemoteQBTorrent struct {
	Hash     string
	Name     string
	SavePath string
	State    string
	Progress float64
	DlSpeed  int64
	Size     int64
	Files    []mockRemoteFile
}

type mockRemoteFile struct {
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	Priority int     `json:"priority"`
	Progress float64 `json:"progress"`
}

type mockRemoteQBServer struct {
	mu           sync.Mutex
	server       *httptest.Server
	expectedUser string
	expectedPass string
	version      string
	addErrStatus int
	torrents     map[string]*mockRemoteQBTorrent
	addedURLs    []string
	stopped      []string
	deleted      []deletedCall
}

func newMockRemoteQBServer(t *testing.T, user, pass string) *mockRemoteQBServer {
	t.Helper()
	m := &mockRemoteQBServer{
		expectedUser: user,
		expectedPass: pass,
		version:      "v5.0.4",
		torrents:     make(map[string]*mockRemoteQBTorrent),
	}
	mux := http.NewServeMux()
	checkAuth := func(w http.ResponseWriter, r *http.Request) bool {
		if m.expectedUser == "" && m.expectedPass == "" {
			return true
		}
		cookie, err := r.Cookie("SID")
		if err != nil || cookie.Value != "mock-session-ok" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return false
		}
		return true
	}

	mux.HandleFunc("/api/v2/auth/login", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("username") != m.expectedUser || r.FormValue("password") != m.expectedPass {
			_, _ = w.Write([]byte("Fails."))
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "mock-session-ok", Path: "/"})
		_, _ = w.Write([]byte("Ok."))
	})

	mux.HandleFunc("/api/v2/app/version", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		_, _ = w.Write([]byte(m.version))
	})

	mux.HandleFunc("/api/v2/torrents/add", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		_ = r.ParseForm()
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.addErrStatus != 0 {
			http.Error(w, "add failed", m.addErrStatus)
			return
		}
		rawURL := r.FormValue("urls")
		savePath := r.FormValue("savepath")
		m.addedURLs = append(m.addedURLs, rawURL)
		if hash := extractHashFromMagnet(rawURL); hash != "" {
			if _, exists := m.torrents[hash]; !exists {
				m.torrents[hash] = &mockRemoteQBTorrent{
					Hash:     hash,
					Name:     "Relayed Torrent " + hash[:8],
					SavePath: savePath,
					State:    "downloading",
					Progress: 0.25,
					DlSpeed:  2 * 1024 * 1024,
					Size:     1024,
				}
			}
		}
		_, _ = w.Write([]byte("Ok."))
	})

	mux.HandleFunc("/api/v2/torrents/info", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		hashesParam := strings.TrimSpace(r.URL.Query().Get("hashes"))
		list := make([]map[string]any, 0)
		for _, tor := range m.torrents {
			if hashesParam != "" && !strings.EqualFold(tor.Hash, hashesParam) {
				continue
			}
			left := int64(float64(tor.Size) * (1 - tor.Progress))
			if tor.Progress >= 1 {
				left = 0
			}
			completed := tor.Size - left
			list = append(list, map[string]any{
				"hash":        tor.Hash,
				"name":        tor.Name,
				"save_path":   tor.SavePath,
				"state":       tor.State,
				"progress":    tor.Progress,
				"dlspeed":     tor.DlSpeed,
				"size":        tor.Size,
				"completed":   completed,
				"amount_left": left,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(list)
	})

	mux.HandleFunc("/api/v2/torrents/files", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		h := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("hash")))
		tor, ok := m.torrents[h]
		if !ok {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tor.Files)
	})

	mux.HandleFunc("/api/v2/torrents/stop", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		_ = r.ParseForm()
		h := strings.ToLower(strings.TrimSpace(r.FormValue("hashes")))
		m.mu.Lock()
		defer m.mu.Unlock()
		m.stopped = append(m.stopped, h)
		if tor, ok := m.torrents[h]; ok {
			tor.State = "stoppedUP"
		}
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/v2/torrents/delete", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		_ = r.ParseForm()
		h := strings.ToLower(strings.TrimSpace(r.FormValue("hashes")))
		delFiles := r.FormValue("deleteFiles") == "true"
		m.mu.Lock()
		defer m.mu.Unlock()
		m.deleted = append(m.deleted, deletedCall{hash: h, deleteFiles: delFiles})
		delete(m.torrents, h)
		w.WriteHeader(http.StatusOK)
	})

	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func extractHashFromMagnet(raw string) string {
	idx := strings.Index(strings.ToLower(raw), "urn:btih:")
	if idx < 0 {
		return ""
	}
	rest := raw[idx+len("urn:btih:"):]
	if amp := strings.IndexByte(rest, '&'); amp >= 0 {
		rest = rest[:amp]
	}
	return strings.ToLower(strings.TrimSpace(rest))
}

type mockEventBus struct {
	mu     sync.Mutex
	events []core.Event
}

func (b *mockEventBus) Publish(ev core.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, ev)
}
func (b *mockEventBus) Subscribe(string, core.EventHandler) core.SubscriptionID { return 0 }
func (b *mockEventBus) Unsubscribe(string, core.SubscriptionID)                 {}

func boolPtr(v bool) *bool    { return &v }
func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func TestSlowTorrentDetection(t *testing.T) {
	setupRelayTestDB(t)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	recentAdd := now.Add(-5 * time.Minute)
	oldStall := now.Add(-30 * time.Minute)
	fastHash := strings.Repeat("1", 40)
	freshSlowHash := strings.Repeat("2", 40)
	stalledHash := strings.Repeat("3", 40)
	pausedHash := strings.Repeat("4", 40)
	doneHash := strings.Repeat("5", 40)

	localDL := &mockLocalDownloader{
		tasks: []core.DownloadTask{
			{Hash: fastHash, Name: "Fast Anime", Status: "downloading", SpeedDown: 200 * 1024, AddedAt: &oldStall, Progress: 0.4, Size: 1000},
			{Hash: freshSlowHash, Name: "Fresh Slow Anime", Status: "downloading", SpeedDown: 10 * 1024, AddedAt: &recentAdd, Progress: 0.1, Size: 1000},
			{Hash: stalledHash, Name: "Stalled Anime", Status: "stalledDL", SpeedDown: 0, AddedAt: &oldStall, LastActivityAt: &oldStall, Progress: 0.2, Size: 1000},
			{Hash: pausedHash, Name: "Paused Anime", Status: "stoppedDL", SpeedDown: 0, AddedAt: &oldStall, LastActivityAt: &oldStall, Progress: 0.2, Size: 1000},
			{Hash: doneHash, Name: "Completed Anime", Status: "seeding", SpeedDown: 0, AddedAt: &oldStall, Progress: 1.0, Size: 1000},
		},
	}

	mgr := NewManager(database.DB, localDL, nil, WithClock(clock))
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:      boolPtr(true),
		DryRun:       boolPtr(true),
		MinSpeedKBps: intPtr(50),
		StallMinutes: intPtr(25),
	}); err != nil {
		t.Fatalf("save config failed: %v", err)
	}

	// 第 1 次扫描：仅 stalledHash 超过 25 分钟；freshSlowHash 刚观测到，尚未满 25 分钟
	rep, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan 1 failed: %v", err)
	}
	if len(rep.Eligible) != 1 || rep.Eligible[0].Hash != stalledHash {
		t.Fatalf("期望仅命中 stalledHash，实际: %+v", rep.Eligible)
	}

	// 推进 15 分钟，freshSlowHash 速度恢复至 120 KB/s，应清除慢速计时器
	now = now.Add(15 * time.Minute)
	localDL.tasks[1].SpeedDown = 120 * 1024
	rep, err = mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan 2 failed: %v", err)
	}
	if len(rep.Eligible) != 1 || rep.Eligible[0].Hash != stalledHash {
		t.Fatalf("恢复速度后不应命中 freshSlowHash，实际: %+v", rep.Eligible)
	}

	// 再次降速至 10 KB/s，并仅过 10 分钟（此时距 AddedAt 已 30m，但之前高速拉高了均值且重新计时不到 25m）
	localDL.tasks[1].SpeedDown = 10 * 1024
	localDL.tasks[1].Done = 200 * 1024 * 1024 // 200MB in 30m > 50KB/s avg
	_, _ = mgr.ScanOnce(context.Background(), ScanOptions{})
	now = now.Add(10 * time.Minute)
	rep, err = mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan 3 failed: %v", err)
	}
	if len(rep.Eligible) != 1 {
		t.Fatalf("重新降速仅 10 分钟不应触发，实际: %+v", rep.Eligible)
	}

	// 再推进 16 分钟（累计低速 26 分钟 >= 25 分钟），此时应命中 freshSlowHash + stalledHash
	now = now.Add(16 * time.Minute)
	rep, err = mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan 4 failed: %v", err)
	}
	if len(rep.Eligible) != 2 {
		t.Fatalf("期望命中 2 个慢种，实际 %d: %+v", len(rep.Eligible), rep.Eligible)
	}
}

func TestDryRunDoesNotPauseOrDispatch(t *testing.T) {
	setupRelayTestDB(t)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	oldTime := now.Add(-40 * time.Minute)
	remoteQB := newMockRemoteQBServer(t, "admin", "secret")

	h := strings.Repeat("a", 40)
	localDL := &mockLocalDownloader{
		tasks: []core.DownloadTask{
			{Hash: h, Name: "Slow Episode 01", Status: "stalledDL", SpeedDown: 0, AddedAt: &oldTime, LastActivityAt: &oldTime, SavePath: t.TempDir(), Size: 2048},
		},
	}

	mgr := NewManager(database.DB, localDL, nil, WithClock(func() time.Time { return now }))
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:      boolPtr(true),
		DryRun:       boolPtr(true),
		RemoteQBURL:  strPtr(remoteQB.server.URL),
		RemoteQBUser: strPtr("admin"),
		RemoteQBPass: strPtr("secret"),
	}); err != nil {
		t.Fatal(err)
	}

	report, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("dry-run scan failed: %v", err)
	}
	if !report.DryRun || len(report.Eligible) != 1 || len(report.Dispatched) != 0 {
		t.Fatalf("dry-run 报告异常: %+v", report)
	}
	if len(localDL.paused) != 0 {
		t.Fatalf("dry-run 严禁暂停本地任务，实际 paused=%v", localDL.paused)
	}
	if len(remoteQB.addedURLs) != 0 {
		t.Fatalf("dry-run 严禁推送远程 qB，实际 added=%v", remoteQB.addedURLs)
	}
	var count int64
	database.DB.Model(&database.RelayTask{}).Count(&count)
	if count != 0 {
		t.Fatalf("dry-run 不应写入活动 RelayTask 记录，实际 count=%d", count)
	}
}

func TestMaxConcurrentLimitAndIdempotency(t *testing.T) {
	setupRelayTestDB(t)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	oldTime := now.Add(-40 * time.Minute)
	remoteQB := newMockRemoteQBServer(t, "admin", "secret")

	localDir := t.TempDir()
	hashes := []string{
		strings.Repeat("a", 40),
		strings.Repeat("b", 40),
		strings.Repeat("c", 40),
		strings.Repeat("d", 40),
	}
	tasks := make([]core.DownloadTask, 0, len(hashes))
	for i, h := range hashes {
		tasks = append(tasks, core.DownloadTask{
			Hash:           h,
			Name:           fmt.Sprintf("Slow Show EP%02d", i+1),
			Status:         "stalledDL",
			SpeedDown:      int64(i) * 1024,
			AddedAt:        &oldTime,
			LastActivityAt: &oldTime,
			SavePath:       localDir,
			Size:           4096,
		})
	}
	localDL := &mockLocalDownloader{tasks: tasks}
	mgr := NewManager(database.DB, localDL, nil, WithClock(func() time.Time { return now }))

	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:       boolPtr(true),
		DryRun:        boolPtr(false),
		RemoteQBURL:   strPtr(remoteQB.server.URL),
		RemoteQBUser:  strPtr("admin"),
		RemoteQBPass:  strPtr("secret"),
		MaxConcurrent: intPtr(2),
	}); err != nil {
		t.Fatal(err)
	}

	report1, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan 1 failed: %v", err)
	}
	if len(report1.Eligible) != 4 || len(report1.Dispatched) != 2 || report1.ActiveCount != 2 {
		t.Fatalf("并发上限 2 约束失败: eligible=%d dispatched=%d active=%d", len(report1.Eligible), len(report1.Dispatched), report1.ActiveCount)
	}
	if len(localDL.paused) != 2 || len(remoteQB.addedURLs) != 2 {
		t.Fatalf("应仅暂停并推送 2 个任务: paused=%d remoteAdded=%d", len(localDL.paused), len(remoteQB.addedURLs))
	}
	skippedConcurrency := 0
	for _, s := range report1.Skipped {
		if s.Reason == "max_concurrent_reached" {
			skippedConcurrency++
		}
	}
	if skippedConcurrency != 2 {
		t.Fatalf("期望 2 个因并发上限跳过，实际: %+v", report1.Skipped)
	}

	// 二次扫描：应幂等防重复转交，且槽位已满不再派发新任务
	report2, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan 2 failed: %v", err)
	}
	if len(report2.Dispatched) != 0 || len(remoteQB.addedURLs) != 2 {
		t.Fatalf("幂等与并发控制失败: dispatched=%d totalRemoteAdded=%d", len(report2.Dispatched), len(remoteQB.addedURLs))
	}
}

func TestFullRelayLifecycleHTTPPullAndWebDAVHotSwitch(t *testing.T) {
	setupRelayTestDB(t)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	oldTime := now.Add(-35 * time.Minute)
	localDir := t.TempDir()

	// 1. Mock 远程 qBittorrent
	remoteQB := newMockRemoteQBServer(t, "qbuser", "qbpass")

	// 2. Mock HTTP Pull + WebDAV 文件服务（含 Basic Auth 校验）
	payload := bytes.Repeat([]byte("ANIME-VIDEO-FRAME-DATA-"), 128) // 2944 bytes
	videoRel := "Season 01/[SubGroup] Sample Show - 01 [1080p].mkv"
	var servedMethod []string
	fileServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "txuser" || p != "txpass" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		servedMethod = append(servedMethod, r.Method)
		switch r.Method {
		case http.MethodHead:
			w.WriteHeader(http.StatusOK)
			return
		case "PROPFIND":
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"/>`))
			return
		case http.MethodGet:
			decodedPath, _ := url.PathUnescape(r.URL.Path)
			if strings.TrimPrefix(decodedPath, "/downloads/") == videoRel {
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(payload)
				return
			}
			http.NotFound(w, r)
		default:
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	}))
	defer fileServer.Close()

	// 3. 写入关联剧集与本地慢速任务（同时写入一个模拟的 .!qB 残留文件，验证落盘时清理）
	hash := strings.Repeat("e", 40)
	sub := database.Subscription{TitleCN: "测试番剧"}
	if err := database.DB.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Title:          "Episode 01",
		Status:         "downloading",
		TorrentHash:    hash,
		MagnetURL:      "magnet:?xt=urn:btih:" + hash + "&dn=Sample+Show+01",
	}
	if err := database.DB.Create(&ep).Error; err != nil {
		t.Fatal(err)
	}

	partialPath := filepath.Join(localDir, filepath.FromSlash(videoRel)+".!qB")
	if err := os.MkdirAll(filepath.Dir(partialPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partialPath, []byte("partial"), 0644); err != nil {
		t.Fatal(err)
	}

	localDL := &mockLocalDownloader{
		tasks: []core.DownloadTask{
			{
				Hash:           hash,
				Name:           "[SubGroup] Sample Show - 01 [1080p]",
				Status:         "stalledDL",
				SpeedDown:      5 * 1024,
				Progress:       0.1,
				Size:           int64(len(payload)),
				SavePath:       localDir,
				AddedAt:        &oldTime,
				LastActivityAt: &oldTime,
			},
		},
	}

	bus := &mockEventBus{}
	organizerTriggered := 0
	mgr := NewManager(
		database.DB,
		localDL,
		bus,
		WithClock(func() time.Time { return now }),
		WithOnCompleted(func(context.Context) { organizerTriggered++ }),
	)

	// 保存初始热配置（http_pull）
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:                  boolPtr(true),
		DryRun:                   boolPtr(false),
		RemoteQBURL:              strPtr(remoteQB.server.URL),
		RemoteQBUser:             strPtr("qbuser"),
		RemoteQBPass:             strPtr("qbpass"),
		TransferMode:             strPtr(TransferModeHTTPPull),
		TransferBaseURL:          strPtr(fileServer.URL + "/downloads"),
		TransferUser:             strPtr("txuser"),
		TransferPass:             strPtr("txpass"),
		RemoteDir:                strPtr("/remote/downloads"),
		CleanupRemoteAfterVerify: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}

	// 连通性测试：先测 http_pull，再热切换为 webdav 测 PROPFIND（无需重启）
	resHTTP := mgr.TestConnectivity(context.Background(), nil)
	if !resHTTP.Success || !resHTTP.RemoteQB.OK || !resHTTP.Transfer.OK || resHTTP.Transfer.Mode != TransferModeHTTPPull {
		t.Fatalf("http_pull 连通性测试失败: %+v", resHTTP)
	}
	resDAV := mgr.TestConnectivity(context.Background(), &ConfigUpdate{
		TransferMode: strPtr(TransferModeWebDAV),
	})
	if !resDAV.Success || resDAV.Transfer.Mode != TransferModeWebDAV {
		t.Fatalf("webdav 连通性测试失败: %+v", resDAV)
	}

	// 阶段 1：扫描并转交 -> dispatched_remote
	scanRep, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if len(scanRep.Dispatched) != 1 || scanRep.Dispatched[0].State != StateDispatchedRemote {
		t.Fatalf("期望进入 dispatched_remote，实际: %+v", scanRep.Dispatched)
	}
	if len(localDL.paused) != 1 || localDL.paused[0] != hash {
		t.Fatalf("应先暂停本地慢种，实际 paused=%v", localDL.paused)
	}

	// 阶段 2：远程下载中（未完成）-> remote_downloading
	if err := mgr.AdvanceTasks(context.Background()); err != nil {
		t.Fatalf("advance downloading failed: %v", err)
	}
	tasksResp, err := mgr.ListTasks(TaskListFilter{Status: "active"})
	if err != nil || len(tasksResp.Active) != 1 || tasksResp.Active[0].State != StateRemoteDownloading {
		t.Fatalf("期望处于 remote_downloading，实际: %+v err=%v", tasksResp.Active, err)
	}

	// 热切换回传模式为 webdav（不重启 Manager！）并让远程 qB 标记下载完成
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		TransferMode: strPtr(TransferModeWebDAV),
	}); err != nil {
		t.Fatal(err)
	}
	remoteQB.mu.Lock()
	tor := remoteQB.torrents[hash]
	tor.State = "uploading"
	tor.Progress = 1.0
	tor.Size = int64(len(payload))
	tor.SavePath = "/remote/downloads"
	tor.Files = []mockRemoteFile{
		{Name: videoRel, Size: int64(len(payload)), Priority: 1, Progress: 1.0},
		{Name: "unwanted-sample.mkv", Size: 100, Priority: 0, Progress: 0},
	}
	remoteQB.mu.Unlock()

	// 阶段 3：远程完成 -> 停种 -> WebDAV 回传 -> 校验 -> 清理本地僵死任务 -> 落盘入库 -> 清理远程副本 -> completed
	if err := mgr.AdvanceTasks(context.Background()); err != nil {
		t.Fatalf("advance completion failed: %v", err)
	}

	// 验证最终任务记录与完整时间线
	var row database.RelayTask
	if err := database.DB.First(&row, scanRep.Dispatched[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	view := ToTaskView(row)
	if view.State != StateCompleted || view.TransferMode != TransferModeWebDAV || !view.RemoteCleaned || !view.LocalCleaned || view.VerifiedFiles != 1 {
		t.Fatalf("完成态字段异常: %+v", view)
	}
	if view.TransferredBytes != int64(len(payload)) || view.TotalBytes != int64(len(payload)) {
		t.Fatalf("字节统计异常: transferred=%d total=%d", view.TransferredBytes, view.TotalBytes)
	}
	seenStates := map[string]bool{}
	for _, entry := range view.Timeline {
		seenStates[entry.State] = true
	}
	for _, want := range []string{StateDetectedSlow, StateDispatchedRemote, StateRemoteDownloading, StateTransferring, StateVerifying, StateCompleted} {
		if !seenStates[want] {
			t.Fatalf("审计时间线缺少状态 %q: %+v", want, view.Timeline)
		}
	}

	// 验证远程先停种再 deleteFiles=true，本地 deleteFiles=false
	if len(remoteQB.stopped) != 1 || remoteQB.stopped[0] != hash {
		t.Fatalf("远程下完应先停种: %v", remoteQB.stopped)
	}
	if len(remoteQB.deleted) != 1 || remoteQB.deleted[0].hash != hash || !remoteQB.deleted[0].deleteFiles {
		t.Fatalf("校验通过后应清理远程副本(deleteFiles=true): %+v", remoteQB.deleted)
	}
	if len(localDL.deleted) != 1 || localDL.deleted[0].hash != hash || localDL.deleted[0].deleteFiles {
		t.Fatalf("应仅删除本地僵死任务且绝不删本地文件(deleteFiles=false): %+v", localDL.deleted)
	}

	// 验证本地文件完整落盘且 .!qB 残留已清除
	finalPath := filepath.Join(localDir, filepath.FromSlash(videoRel))
	gotBytes, err := os.ReadFile(finalPath)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("本地落盘文件内容不匹配: err=%v len=%d", err, len(gotBytes))
	}
	if _, err := os.Stat(partialPath); !os.IsNotExist(err) {
		t.Fatalf("预期残留 .!qB 文件已被清理")
	}

	// 验证 Ani-Go 剧集记录已交接入库且整理回调与事件均已触发
	var updatedEp database.Episode
	if err := database.DB.First(&updatedEp, ep.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updatedEp.Status != "downloaded" || updatedEp.DownloadRoot != localDir || updatedEp.SourceFile != filepath.FromSlash(videoRel) || updatedEp.FileSize != int64(len(payload)) || updatedEp.SourceModTime == 0 {
		t.Fatalf("剧集入库绑定异常: %+v", updatedEp)
	}
	if organizerTriggered != 1 || len(bus.events) != 1 || bus.events[0].Type != core.EventDownloadCompleted {
		t.Fatalf("入库事件或整理回调未触发: organizer=%d events=%+v", organizerTriggered, bus.events)
	}
}

func TestVerifyFailureProtectsRemoteCopyAndSupportsSmartRetry(t *testing.T) {
	setupRelayTestDB(t)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	oldTime := now.Add(-30 * time.Minute)
	localDir := t.TempDir()

	remoteQB := newMockRemoteQBServer(t, "u", "p")
	fullPayload := bytes.Repeat([]byte("FULL-EPISODE-CONTENT-"), 100) // 2100 bytes
	truncated := fullPayload[:512]
	serveTruncated := true
	videoRel := "Show/EP02.mkv"

	fileServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveTruncated {
			_, _ = w.Write(truncated)
			return
		}
		_, _ = w.Write(fullPayload)
	}))
	defer fileServer.Close()

	hash := strings.Repeat("f", 40)
	localDL := &mockLocalDownloader{
		tasks: []core.DownloadTask{
			{
				Hash:           hash,
				Name:           "Show EP02",
				Status:         "stalledDL",
				SpeedDown:      0,
				Size:           int64(len(fullPayload)),
				SavePath:       localDir,
				AddedAt:        &oldTime,
				LastActivityAt: &oldTime,
			},
		},
	}

	mgr := NewManager(database.DB, localDL, nil, WithClock(func() time.Time { return now }))
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:                  boolPtr(true),
		DryRun:                   boolPtr(false),
		RemoteQBURL:              strPtr(remoteQB.server.URL),
		RemoteQBUser:             strPtr("u"),
		RemoteQBPass:             strPtr("p"),
		TransferMode:             strPtr(TransferModeHTTPPull),
		TransferBaseURL:          strPtr(fileServer.URL),
		CleanupRemoteAfterVerify: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}

	scanRep, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil || len(scanRep.Dispatched) != 1 {
		t.Fatalf("scan failed: err=%v rep=%+v", err, scanRep)
	}
	taskID := scanRep.Dispatched[0].ID

	// 远程 qB 标记下载完成（期望大小 2100 字节），但 HTTP 服务返回截断的 512 字节
	remoteQB.mu.Lock()
	tor := remoteQB.torrents[hash]
	tor.State = "uploading"
	tor.Progress = 1.0
	tor.Size = int64(len(fullPayload))
	tor.Files = []mockRemoteFile{
		{Name: videoRel, Size: int64(len(fullPayload)), Priority: 1, Progress: 1.0},
	}
	remoteQB.mu.Unlock()

	if err := mgr.AdvanceTasks(context.Background()); err == nil {
		t.Fatalf("期望大小校验失败返回错误")
	}

	var failedRow database.RelayTask
	if err := database.DB.First(&failedRow, taskID).Error; err != nil {
		t.Fatal(err)
	}
	if failedRow.State != StateFailed || failedRow.RemoteCleaned || failedRow.LocalCleaned {
		t.Fatalf("校验失败时必须标记 failed 且不得清理远程或本地任务: %+v", failedRow)
	}
	if len(remoteQB.deleted) != 0 {
		t.Fatalf("校验失败严禁删除远程副本！实际 deleted=%+v", remoteQB.deleted)
	}
	if len(localDL.deleted) != 0 || len(localDL.resumed) != 1 {
		t.Fatalf("校验失败应保留并恢复本地任务: deleted=%+v resumed=%v", localDL.deleted, localDL.resumed)
	}

	// 修复回传服务端并手动重试：应复用受保护的远程副本直接续传成功
	serveTruncated = false
	retried, err := mgr.RetryTask(context.Background(), taskID)
	if err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if retried.State != StateDispatchedRemote || retried.RetryCount != 1 {
		t.Fatalf("期望直接从远程副本续传(dispatched_remote)，实际: %+v", retried)
	}

	if err := mgr.AdvanceTasks(context.Background()); err != nil {
		t.Fatalf("retry advance failed: %v", err)
	}
	var doneRow database.RelayTask
	if err := database.DB.First(&doneRow, taskID).Error; err != nil {
		t.Fatal(err)
	}
	if doneRow.State != StateCompleted || !doneRow.RemoteCleaned || !doneRow.LocalCleaned {
		t.Fatalf("重试校验通过后应完成并清理远程副本: %+v", doneRow)
	}
	if len(remoteQB.deleted) != 1 || !remoteQB.deleted[0].deleteFiles {
		t.Fatalf("重试校验通过后应清理远程副本: %+v", remoteQB.deleted)
	}
}

func TestDispatchFailureResumesLocalAndCancelTask(t *testing.T) {
	setupRelayTestDB(t)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	oldTime := now.Add(-40 * time.Minute)
	remoteQB := newMockRemoteQBServer(t, "u", "p")
	remoteQB.addErrStatus = http.StatusInternalServerError

	h1 := strings.Repeat("7", 40)
	localDL := &mockLocalDownloader{
		tasks: []core.DownloadTask{
			{Hash: h1, Name: "Fail Dispatch", Status: "stalledDL", SpeedDown: 0, SavePath: t.TempDir(), AddedAt: &oldTime, LastActivityAt: &oldTime, Size: 1024},
		},
	}
	mgr := NewManager(database.DB, localDL, nil, WithClock(func() time.Time { return now }))
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:      boolPtr(true),
		RemoteQBURL:  strPtr(remoteQB.server.URL),
		RemoteQBUser: strPtr("u"),
		RemoteQBPass: strPtr("p"),
	}); err != nil {
		t.Fatal(err)
	}

	rep, err := mgr.ScanOnce(context.Background(), ScanOptions{})
	if err != nil {
		t.Fatalf("scan should return report with error entry, got fatal err: %v", err)
	}
	if len(rep.Errors) != 1 || len(localDL.paused) != 1 || len(localDL.resumed) != 1 {
		t.Fatalf("推送远程失败时应回退恢复本地任务: errors=%v paused=%v resumed=%v", rep.Errors, localDL.paused, localDL.resumed)
	}

	// 恢复远程 add，重试成功后手动取消 -> 应恢复本地并清理远程
	remoteQB.addErrStatus = 0
	var rows []database.RelayTask
	database.DB.Find(&rows)
	if len(rows) != 1 {
		t.Fatalf("expected 1 task row, got %d", len(rows))
	}
	if _, err := mgr.RetryTask(context.Background(), rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := mgr.AdvanceTasks(context.Background()); err != nil {
		t.Fatal(err)
	}
	cancelled, err := mgr.CancelTask(context.Background(), rows[0].ID)
	if err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	if cancelled.State != StateCancelled || !cancelled.RemoteCleaned {
		t.Fatalf("取消任务状态异常: %+v", cancelled)
	}
}

func TestConfigPersistenceAndPathTraversalDefense(t *testing.T) {
	setupRelayTestDB(t)
	mgr := NewManager(database.DB, nil, nil)

	// 初始密码未设置，保存后脱敏返回，留空保留原值
	view, err := mgr.UpdateConfig(ConfigUpdate{
		Enabled:      boolPtr(true),
		RemoteQBURL:  strPtr("https://remote-qb.example.com:8080/"),
		RemoteQBUser: strPtr("alice"),
		RemoteQBPass: strPtr("super-secret-qb"),
		TransferMode: strPtr(TransferModeSFTPRsync),
		SSHHost:      strPtr("relay.example.com"),
		SSHPort:      intPtr(2222),
		TransferUser: strPtr("relay"),
		TransferPass: strPtr("super-secret-tx"),
		SSHKeyPath:   strPtr("/root/.ssh/id_ed25519"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.RemoteQBPass != RedactedSecret || !view.RemoteQBPassConfigured || view.TransferPass != RedactedSecret || !view.TransferPassConfigured {
		t.Fatalf("敏感密码未正确脱敏: %+v", view)
	}
	if view.RemoteQBURL != "https://remote-qb.example.com:8080" {
		t.Fatalf("URL 未规范化去尾部斜杠: %q", view.RemoteQBURL)
	}

	// 留空和传脱敏掩码均应保留原密码
	if _, err := mgr.UpdateConfig(ConfigUpdate{
		MinSpeedKBps: intPtr(80),
		RemoteQBPass: strPtr(""),
		TransferPass: strPtr(RedactedSecret),
	}); err != nil {
		t.Fatal(err)
	}
	rawCfg, err := mgr.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if rawCfg.RemoteQBPass != "super-secret-qb" || rawCfg.TransferPass != "super-secret-tx" || rawCfg.MinSpeedKBps != 80 {
		t.Fatalf("留空或传掩码不应覆盖原密码: %+v", rawCfg)
	}

	// 路径穿越校验
	stage := t.TempDir()
	if _, err := safeStagePath(stage, "../outside.mkv"); err == nil {
		t.Fatalf("应拒绝路径穿越 ../outside.mkv")
	}
	if _, err := safeStagePath(stage, "/etc/passwd"); err == nil {
		t.Fatalf("应拒绝绝对路径 /etc/passwd")
	}
}
