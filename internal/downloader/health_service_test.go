package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

func openHealthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存 SQLite 失败: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}, &database.DownloadRecord{}); err != nil {
		t.Fatalf("迁移测试表失败: %v", err)
	}
	origDB := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = origDB })
	return db
}

type fakeHealthDownloader struct {
	name     string
	category string
	version  string
	snap     core.QBTransferSnapshot
	snapErr  error
	verErr   error
	tasks    []core.DownloadTask
	listErr  error
	delErr   error
	deleted  []deletedCall
}

type deletedCall struct {
	hash        string
	deleteFiles bool
}

func (f *fakeHealthDownloader) Name() string {
	if f.name != "" {
		return f.name
	}
	return "qBittorrent"
}
func (f *fakeHealthDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }
func (f *fakeHealthDownloader) List(context.Context) ([]core.DownloadTask, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.tasks, nil
}
func (f *fakeHealthDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (f *fakeHealthDownloader) Delete(_ context.Context, hash string, deleteFiles bool) error {
	if f.delErr != nil {
		return f.delErr
	}
	f.deleted = append(f.deleted, deletedCall{hash: hash, deleteFiles: deleteFiles})
	return nil
}
func (f *fakeHealthDownloader) Pause(context.Context, string) error  { return nil }
func (f *fakeHealthDownloader) Resume(context.Context, string) error { return nil }
func (f *fakeHealthDownloader) IsAvailable(context.Context) bool     { return f.listErr == nil }
func (f *fakeHealthDownloader) Category() string                     { return f.category }
func (f *fakeHealthDownloader) GetAppVersion(context.Context) (string, error) {
	return f.version, f.verErr
}
func (f *fakeHealthDownloader) GetTransferSnapshot(context.Context) (core.QBTransferSnapshot, error) {
	if f.snapErr != nil {
		return core.QBTransferSnapshot{}, f.snapErr
	}
	return f.snap, nil
}

func TestQBittorrentHealthEndpoints(t *testing.T) {
	openHealthTestDB(t)
	freeBytes := int64(3 * 1024 * 1024 * 1024) // 3 GiB，低于默认 5 GiB 阈值触发 critical

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/auth/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "super-secret-cookie-value"})
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/v2/app/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v5.3.1\n"))
	})
	mux.HandleFunc("/api/v2/transfer/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"connection_status": "connected",
			"dht_nodes":         6, // 低于默认 10，应产生低 DHT 告警
			"dl_info_speed":     102400,
			"up_info_speed":     20480,
		})
	})
	mux.HandleFunc("/api/v2/sync/maindata", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"server_state": map[string]any{
				"free_space_on_disk": freeBytes,
			},
		})
	})
	mux.HandleFunc("/api/v2/torrents/info", func(w http.ResponseWriter, r *http.Request) {
		nowUnix := time.Now().Add(-2 * time.Hour).Unix()
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"hash": strings.Repeat("a", 40), "name": "ep1", "state": "downloading", "progress": 0.2, "dlspeed": 51200, "category": "ani-go", "tags": "ani-go, anigo-id-1", "added_on": nowUnix, "num_seeds": 4, "force_start": false},
			{"hash": strings.Repeat("b", 40), "name": "ep2", "state": "stalledDL", "progress": 0.1, "category": "ani-go", "added_on": nowUnix},
			{"hash": strings.Repeat("c", 40), "name": "ep3", "state": "metaDL", "progress": 0, "category": "ani-go", "added_on": nowUnix},
			{"hash": strings.Repeat("d", 40), "name": "ep4", "state": "queuedUP", "progress": 1, "category": "ani-go", "added_on": nowUnix},
			{"hash": strings.Repeat("e", 40), "name": "ep5", "state": "uploading", "progress": 1, "upspeed": 20480, "category": "ani-go", "added_on": nowUnix},
			{"hash": strings.Repeat("f", 40), "name": "ep6", "state": "stoppedDL", "progress": 0.3, "category": "ani-go", "added_on": nowUnix},
			{"hash": strings.Repeat("1", 40), "name": "ep7", "state": "pausedUP", "progress": 1, "category": "ani-go", "added_on": nowUnix},
			{"hash": strings.Repeat("2", 40), "name": "ep8", "state": "missingFiles", "progress": 1, "category": "ani-go", "added_on": nowUnix},
			{"hash": strings.Repeat("9", 40), "name": "GTA6.Xbox", "state": "missingFiles", "progress": 0, "category": "", "added_on": nowUnix},
			{"hash": strings.Repeat("3", 40), "name": "ep9", "state": "error", "progress": 0.4, "category": "ani-go", "added_on": nowUnix},
		})
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	qb := NewQBittorrent(ts.URL, "admin", "secret-pass-value", "ani-go")
	report := InspectQBHealth(context.Background(), NewDynamicDownloader(qb), "")

	if !report.Connected || report.ConnectionStatus != "connected" {
		t.Fatalf("期望 connected，实际 connected=%v status=%s", report.Connected, report.ConnectionStatus)
	}
	if report.Version != "v5.3.1" {
		t.Fatalf("期望版本 v5.3.1，实际 %q", report.Version)
	}
	if report.DownloadSpeed != 102400 || report.UploadSpeed != 20480 || report.DHTNodes != 6 {
		t.Fatalf("速率/DHT 不匹配: %+v", report)
	}
	if report.Stats.Total != 9 || report.Stats.Active != 3 || report.Stats.Downloading != 3 ||
		report.Stats.Seeding != 2 || report.Stats.Paused != 2 || report.Stats.Stalled != 2 ||
		report.Stats.MissingFiles != 1 || report.Stats.Error != 2 {
		t.Fatalf("种子统计不匹配: %+v", report.Stats)
	}
	if report.Disk.Source != "qbittorrent" || !report.Disk.Warning || report.Disk.Level != "critical" {
		t.Fatalf("磁盘预警不匹配: %+v", report.Disk)
	}
	raw, _ := json.Marshal(report)
	text := string(raw)
	if strings.Contains(text, "secret-pass-value") || strings.Contains(text, "super-secret-cookie-value") {
		t.Fatalf("诊断结果泄露了敏感凭据: %s", text)
	}
}

func TestInspectQBHealthUnreachableAndRedaction(t *testing.T) {
	openHealthTestDB(t)

	// 未配置下载器
	rNil := InspectQBHealth(context.Background(), nil, "")
	if rNil.Connected || rNil.ConnectionStatus != "unconfigured" {
		t.Fatalf("nil 下载器报告异常: %+v", rNil)
	}

	// 不可达且错误含敏感信息
	fd := &fakeHealthDownloader{
		verErr:  errors.New("timeout"),
		snapErr: errors.New("connect failed"),
		listErr: errors.New("http://admin:my-secret-pw@127.0.0.1:8080/api failed SID=abc123def"),
	}
	rErr := InspectQBHealth(context.Background(), fd, t.TempDir())
	if rErr.Connected || rErr.ConnectionStatus != "unreachable" {
		t.Fatalf("不可达下载器报告异常: %+v", rErr)
	}
	if strings.Contains(rErr.Error, "my-secret-pw") || strings.Contains(rErr.Error, "abc123def") {
		t.Fatalf("错误文本未脱敏: %q", rErr.Error)
	}
	if rErr.Disk.Source != "local_fs" || rErr.Disk.TotalBytes == 0 {
		t.Fatalf("期望使用本地文件系统空间统计，实际: %+v", rErr.Disk)
	}
}

func TestValidateTorrentHash(t *testing.T) {
	sha1 := strings.Repeat("A", 40)
	if got, err := ValidateTorrentHash(" " + sha1 + " "); err != nil || got != strings.Repeat("a", 40) {
		t.Fatalf("SHA1 归一化失败: got=%q err=%v", got, err)
	}
	sha256 := strings.Repeat("f", 64)
	if got, err := ValidateTorrentHash(sha256); err != nil || got != sha256 {
		t.Fatalf("SHA256 校验失败: got=%q err=%v", got, err)
	}
	for _, bad := range []string{"", "abc", strings.Repeat("z", 40), strings.Repeat("a", 41), strings.Repeat("a", 39) + ";"} {
		if _, err := ValidateTorrentHash(bad); !errors.Is(err, ErrInvalidCleanupRequest) {
			t.Fatalf("期望非法 hash %q 被拒绝，实际 err=%v", bad, err)
		}
	}
}

func TestScanAndCleanupOrphanTorrents(t *testing.T) {
	db := openHealthTestDB(t)
	oldTime := time.Now().Add(-3 * time.Hour).UTC()
	recentTime := time.Now().Add(-5 * time.Minute).UTC()

	localRoot := t.TempDir()
	existingFile := filepath.Join(localRoot, "present.mkv")
	if err := os.WriteFile(existingFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	hTracked := strings.Repeat("1", 40)
	hDLRecord := strings.Repeat("2", 40)
	hTrackedMissing := strings.Repeat("3", 40)
	hSharedOrg := strings.Repeat("4", 40)
	hRemovable := strings.Repeat("5", 40)
	hUnmanaged := strings.Repeat("6", 40)
	hActiveDL := strings.Repeat("7", 40)
	hSeeding := strings.Repeat("8", 40)
	hHighProg := strings.Repeat("9", 40)
	hRecent := strings.Repeat("a", 40)
	hLocalMissing := strings.Repeat("b", 40)

	now := time.Now()
	if err := db.Create(&[]database.Episode{
		{SubscriptionID: 1, Number: 1, Status: "downloading", TorrentHash: strings.ToUpper(hTracked)},
		{SubscriptionID: 1, Number: 2, Status: "downloading", TorrentHash: hTrackedMissing},
		{SubscriptionID: 1, Number: 3, Status: "organized", TorrentHash: hSharedOrg, DownloadFinishedAt: &now},
		{SubscriptionID: 1, Number: 4, Status: "downloading", TorrentHash: hSharedOrg},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.DownloadRecord{TorrentHash: hDLRecord, AddedAt: oldTime}).Error; err != nil {
		t.Fatal(err)
	}

	fd := &fakeHealthDownloader{
		category: "ani-go",
		snap:     core.QBTransferSnapshot{ConnectionStatus: "connected", DHTNodes: 100},
		tasks: []core.DownloadTask{
			{Hash: hTracked, Name: "tracked-ok", Status: "stoppedDL", Category: "ani-go", SavePath: localRoot, ContentPath: existingFile, Progress: 0.2, AddedAt: &oldTime},
			{Hash: hDLRecord, Name: "rss-ok", Status: "stoppedDL", Category: "ani-go", SavePath: "/remote/not-mounted", ContentPath: "/remote/not-mounted/foo.mkv", Progress: 0.2, AddedAt: &oldTime},
			{Hash: hTrackedMissing, Name: "tracked-missing", Status: "missingFiles", Category: "ani-go", Progress: 0.5, AddedAt: &oldTime},
			{Hash: hSharedOrg, Name: "shared-org-missing", Status: "missingFiles", Category: "ani-go", Progress: 1.0, AddedAt: &oldTime},
			{Hash: hRemovable, Name: "orphan-removable", Status: "stoppedDL", Category: "ani-go", Progress: 0.1, AddedAt: &oldTime},
			{Hash: hUnmanaged, Name: "private-torrent", Status: "missingFiles", Category: "", Progress: 1.0, AddedAt: &oldTime},
			{Hash: hActiveDL, Name: "active-dl", Status: "downloading", Category: "ani-go", SpeedDown: 1024, Progress: 0.1, AddedAt: &oldTime},
			{Hash: hSeeding, Name: "orphan-seeding", Status: "queuedUP", Category: "ani-go", Progress: 0.5, AddedAt: &oldTime},
			{Hash: hHighProg, Name: "orphan-high-prog", Status: "stoppedDL", Category: "ani-go", Progress: 0.9, AddedAt: &oldTime},
			{Hash: hRecent, Name: "orphan-recent", Status: "stoppedDL", Category: "ani-go", Progress: 0.1, AddedAt: &recentTime},
			{Hash: hLocalMissing, Name: "local-missing", Status: "stoppedDL", Category: "ani-go", SavePath: localRoot, ContentPath: filepath.Join(localRoot, "gone.mkv"), Progress: 0.1, AddedAt: &oldTime},
		},
	}

	// 1. 扫描预览（含本地文件缺失核验；远端未挂载路径不应误报 missing_files）
	scan, err := ScanOrphanTorrents(context.Background(), fd, db, core.OrphanScanOptions{CheckLocalFiles: true})
	if err != nil {
		t.Fatalf("ScanOrphanTorrents 失败: %v", err)
	}
	if scan.TotalTorrents != 10 || scan.OrphanCount != 8 {
		t.Fatalf("期望 total=10 orphan=8（排除非 Ani-Go 种子），实际 total=%d orphan=%d", scan.TotalTorrents, scan.OrphanCount)
	}
	foundLocalMissing := false
	for _, o := range scan.Orphans {
		if o.Hash == hLocalMissing && o.LocalFileMissing {
			foundLocalMissing = true
		}
		if o.Hash == hTracked || o.Hash == hDLRecord {
			t.Fatalf("正常追踪种子不应被判定为孤儿: %+v", o)
		}
	}
	if !foundLocalMissing {
		t.Fatalf("未能检测出本地缺失文件的种子")
	}

	// 2. 默认 dry_run=true（省略 DryRun）：绝不执行 Delete
	dryRes, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{CheckLocalFiles: true})
	if err != nil || !dryRes.DryRun || len(fd.deleted) != 0 {
		t.Fatalf("默认 dry-run 失败: dry=%v deleted=%v err=%v", dryRes.DryRun, fd.deleted, err)
	}

	// 3. 安全边界校验
	f := false
	if _, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{DryRun: &f}); !errors.Is(err, ErrInvalidCleanupRequest) {
		t.Fatalf("dry_run=false 空 hashes 应报错，实际 %v", err)
	}
	if _, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{DryRun: &f, Hashes: []string{hRemovable}, DeleteFiles: true}); !errors.Is(err, ErrInvalidCleanupRequest) {
		t.Fatalf("delete_files=true 未二次确认应报错，实际 %v", err)
	}
	tooMany := make([]string, MaxOrphanDeleteBatch+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("%040x", i+1)
	}
	if _, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{DryRun: &f, Hashes: tooMany}); !errors.Is(err, ErrInvalidCleanupRequest) {
		t.Fatalf("超出批量上限应报错，实际 %v", err)
	}

	// 4. 断网状态拒绝执行清理
	fd.snap.ConnectionStatus = "disconnected"
	if _, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{DryRun: &f, Hashes: []string{hRemovable}}); !errors.Is(err, ErrDownloaderDisconnected) {
		t.Fatalf("断网状态应拒绝清理，实际 %v", err)
	}
	fd.snap.ConnectionStatus = "connected"

	// 5. 实删混合列表：仅 hRemovable 允许删除，其余全部安全跳过
	res, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		DryRun: &f,
		Hashes: []string{hTracked, hSharedOrg, hUnmanaged, hActiveDL, hSeeding, hHighProg, hRecent, hRemovable},
	})
	if err != nil {
		t.Fatalf("实删执行失败: %v", err)
	}
	if len(res.Deleted) != 1 || res.Deleted[0].Hash != hRemovable {
		t.Fatalf("期望仅删除 hRemovable，实际 deleted=%+v", res.Deleted)
	}
	if len(fd.deleted) != 1 || fd.deleted[0].deleteFiles {
		t.Fatalf("期望调用 Delete 一次且 deleteFiles=false，实际 %+v", fd.deleted)
	}
	if len(res.Skipped) != 7 {
		t.Fatalf("期望跳过 7 项，实际 skipped=%+v", res.Skipped)
	}

	// 6. 追踪中的缺失文件种子即使确认 delete_files=true 也禁止删物理文件
	resTracked, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		DryRun:             &f,
		Hashes:             []string{hTrackedMissing},
		DeleteFiles:        true,
		ConfirmDeleteFiles: true,
	})
	if err != nil || len(resTracked.Deleted) != 0 || len(resTracked.Skipped) != 1 ||
		!strings.Contains(resTracked.Skipped[0].Reason, "refuse_delete_files_for_tracked_record") {
		t.Fatalf("应拦截对关联剧集物理文件的删除，实际 res=%+v err=%v", resTracked, err)
	}

	// 7. 非 Ani-Go 创建的种子不在托管范围内，即使显式传 confirm_unmanaged=true 也不得删除
	resUnmanaged, err := CleanupOrphanTorrents(context.Background(), fd, db, core.OrphanCleanupRequest{
		DryRun:           &f,
		Hashes:           []string{hUnmanaged},
		ConfirmUnmanaged: true,
	})
	if err != nil || len(resUnmanaged.Deleted) != 0 || len(resUnmanaged.Skipped) != 1 {
		t.Fatalf("非 Ani-Go 种子不应被孤儿清理删除，实际 res=%+v err=%v", resUnmanaged, err)
	}
}
