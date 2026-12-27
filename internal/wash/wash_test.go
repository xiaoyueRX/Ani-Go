package wash

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

type stubDownloader struct {
	mu          sync.Mutex
	deleted     []string
	deleteFiles []bool
	deleteErr   error
}

func (d *stubDownloader) Name() string                                        { return "stub" }
func (d *stubDownloader) Add(context.Context, core.TorrentItem, string) error { return nil }
func (d *stubDownloader) List(context.Context) ([]core.DownloadTask, error)   { return nil, nil }
func (d *stubDownloader) GetStatus(context.Context, string) (core.DownloadTask, error) {
	return core.DownloadTask{}, nil
}
func (d *stubDownloader) Pause(context.Context, string) error  { return nil }
func (d *stubDownloader) Resume(context.Context, string) error { return nil }
func (d *stubDownloader) IsAvailable(context.Context) bool     { return true }
func (d *stubDownloader) Delete(_ context.Context, hash string, deleteFiles bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deleteErr != nil {
		return d.deleteErr
	}
	d.deleted = append(d.deleted, hash)
	d.deleteFiles = append(d.deleteFiles, deleteFiles)
	return nil
}

func (d *stubDownloader) deletedHashes() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.deleted...)
}

func setupWashTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	prev := database.DB
	t.Cleanup(func() {
		if database.DB != nil {
			if sqlDB, err := database.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
		database.DB = prev
	})
	dbPath := filepath.Join(t.TempDir(), "wash-test.db")
	if err := database.Init(dbPath); err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	return database.DB
}

func writeValidMKV(t *testing.T, path string, tag string, size int) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if size < 2048 {
		size = 2048
	}
	buf := make([]byte, size)
	// EBML / Matroska magic header
	copy(buf[:4], []byte{0x1A, 0x45, 0xDF, 0xA3})
	copy(buf[16:], []byte("MATROSKA-"+tag))
	copy(buf[size-32:], []byte("TAIL-"+tag))
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return buf
}

func writeValidMP4(t *testing.T, path string, tag string, size int) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if size < 2048 {
		size = 2048
	}
	buf := make([]byte, size)
	// ISO BMFF ftyp box
	copy(buf[:12], []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	copy(buf[24:], []byte("MP4-"+tag))
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestScoringHierarchyAndMinScoreDeltaDebounce(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.MinScoreDelta = 50

	loliBD := ScoreCandidate(cfg, Candidate{
		Title:     "[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit FLAC][简繁内封字幕]",
		GroupName: "LoliHouse",
	})
	nekomoeWeb := ScoreCandidate(cfg, Candidate{
		Title:     "[喵萌奶茶屋] Frieren - 01 [WebRip 1080p HEVC-10bit][简日双语]",
		GroupName: "喵萌奶茶屋",
	})
	aniWeb1080 := ScoreCandidate(cfg, Candidate{
		Title:     "[ANi] Frieren - 01 [1080P][Baha][WEB-DL][AAC AVC][CHS]",
		GroupName: "ANi",
	})
	aniWeb720 := ScoreCandidate(cfg, Candidate{
		Title:     "[ANi] Frieren - 01 [720P][WebRip][AVC][CHS]",
		GroupName: "ANi",
	})

	// 1. 验证多维度总分严格排序：LoliHouse BDRip > 喵萌 WebRip 1080p HEVC-10bit > ANi WEB-DL 1080p > ANi WebRip 720p
	if !(loliBD.TotalScore > nekomoeWeb.TotalScore && nekomoeWeb.TotalScore > aniWeb1080.TotalScore && aniWeb1080.TotalScore > aniWeb720.TotalScore) {
		t.Fatalf("评分排序不符合预期: loliBD=%d nekomoe=%d ani1080=%d ani720=%d",
			loliBD.TotalScore, nekomoeWeb.TotalScore, aniWeb1080.TotalScore, aniWeb720.TotalScore)
	}

	// 验证单维度明细：字幕组、来源、分辨率、编码、字幕语言
	if loliBD.Subgroup.RuleName != "LoliHouse" || loliBD.Source.RuleName != "BDRip" ||
		loliBD.Resolution.RuleName != "1080p" || loliBD.Codec.RuleName != "HEVC-10bit" ||
		loliBD.Subtitle.RuleName != "简繁内封" {
		t.Fatalf("LoliHouse BDRip 命中明细异常: %+v", loliBD)
	}
	if nekomoeWeb.Subtitle.RuleName != "简日" || aniWeb1080.Subtitle.RuleName != "单简" {
		t.Fatalf("字幕语言权重命中异常: nekomoe=%+v ani=%+v", nekomoeWeb.Subtitle, aniWeb1080.Subtitle)
	}
	if !(loliBD.Subtitle.Score > nekomoeWeb.Subtitle.Score && nekomoeWeb.Subtitle.Score > aniWeb1080.Subtitle.Score) {
		t.Fatalf("字幕语言得分排序应满足 简繁内封 > 简日 > 单简: %d > %d > %d",
			loliBD.Subtitle.Score, nekomoeWeb.Subtitle.Score, aniWeb1080.Subtitle.Score)
	}

	// 验证 2160p > 1080p > 720p 与分离式 [x265][10bit] 复合规则命中 HEVC-10bit
	uhd := ScoreCandidate(cfg, Candidate{Title: "[LoliHouse] Demo - 01 [BDRip][2160p][x265][10bit][简繁内封]"})
	if uhd.Resolution.RuleName != "2160p" || uhd.Codec.RuleName != "HEVC-10bit" || uhd.TotalScore <= loliBD.TotalScore {
		t.Fatalf("2160p + 分离式 x265/10bit 识别异常: %+v", uhd)
	}

	// 验证 ASCII 词边界保护：避免 Escalation 误命中 SC、Anime 误命中 ANi、Catch 误命中 TC、RGB 误命中 GB
	boundary := ScoreCandidate(cfg, Candidate{Title: "[UnknownSub] Anime Escalation Catch RGB - 01 [1080p]"})
	if boundary.Subgroup.RuleName != "" || boundary.Subtitle.RuleName != "" {
		t.Fatalf("ASCII 词边界误匹配: subgroup=%+v subtitle=%+v", boundary.Subgroup, boundary.Subtitle)
	}

	// 2. 验证最小提分阈值防抖：单简 (70) vs 单繁 (65) 仅差 +5，小于 min_score_delta=50 时拒绝洗版
	sameTierOld := Candidate{Title: "[ANi] Frieren - 01 [1080P][WEB-DL][AVC][CHT]", GroupName: "ANi"}
	sameTierNew := Candidate{Title: "[ANi] Frieren - 01 [1080P][WEB-DL][AVC][CHS]", GroupName: "ANi"}
	dDebounce := EvaluateUpgrade(cfg, sameTierOld, sameTierNew)
	if dDebounce.ShouldUpgrade || dDebounce.ScoreDelta != 5 {
		t.Fatalf("同级小分差应被 min_score_delta 防抖拦截: %+v", dDebounce)
	}

	// 3. 验证达标提分允许洗版
	dUpgrade := EvaluateUpgrade(cfg,
		Candidate{Title: "[ANi] Frieren - 01 [720P][WebRip][AVC][CHS]", GroupName: "ANi"},
		Candidate{Title: "[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit][简繁内封]", GroupName: "LoliHouse"},
	)
	if !dUpgrade.ShouldUpgrade || dUpgrade.ScoreDelta < cfg.MinScoreDelta {
		t.Fatalf("高分差应触发洗版: %+v", dUpgrade)
	}
}

func TestHotConfigAndPerSubscriptionOverride(t *testing.T) {
	db := setupWashTestDB(t)

	// 初始全局配置默认关闭
	cfg, err := LoadGlobalConfig(db)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.CleanupPolicy != CleanupPolicyDelayed || cfg.CleanupDelayHours != 24 {
		t.Fatalf("默认配置异常: %+v", cfg)
	}

	// 热更新全局配置（无需重启立即生效）
	cfg.Enabled = true
	cfg.MinScoreDelta = 60
	cfg.CleanupPolicy = CleanupPolicyImmediate
	if _, err := SaveGlobalConfig(db, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadGlobalConfig(db)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Enabled || reloaded.MinScoreDelta != 60 || reloaded.CleanupPolicy != CleanupPolicyImmediate {
		t.Fatalf("热重载后的全局配置异常: %+v", reloaded)
	}

	// 单订阅覆盖：关闭洗版
	subDisabled := database.Subscription{
		TitleCN:        "关闭洗版测试番",
		WashPolicyJSON: `{"enabled":false}`,
	}
	effDisabled, ovDisabled, err := LoadEffectiveConfig(db, subDisabled)
	if err != nil || ovDisabled == nil || effDisabled.Enabled {
		t.Fatalf("单订阅关闭洗版覆盖未生效: eff=%+v ov=%+v err=%v", effDisabled, ovDisabled, err)
	}
	decDisabled := EvaluateUpgrade(effDisabled,
		Candidate{Title: "[ANi] Test - 01 [720p][WebRip][CHS]"},
		Candidate{Title: "[LoliHouse] Test - 01 [BDRip 1080p HEVC-10bit][简繁内封]"},
	)
	if decDisabled.ShouldUpgrade {
		t.Fatalf("单订阅禁用后不应触发洗版: %+v", decDisabled)
	}

	// 单订阅覆盖：自定义字幕组顺位（把特定字幕组调至最高，同时切换为延迟 48 小时 + dry_run）
	subCustom := database.Subscription{
		TitleCN: "自定义顺位番",
		WashPolicyJSON: `{
			"dry_run": true,
			"min_score_delta": 20,
			"cleanup_policy": "delayed",
			"cleanup_delay_hours": 48,
			"subgroup_weights": [
				{"name": "CustomFansub", "score": 500},
				{"name": "LoliHouse", "score": 200}
			]
		}`,
	}
	effCustom, _, err := LoadEffectiveConfig(db, subCustom)
	if err != nil {
		t.Fatal(err)
	}
	if !effCustom.Enabled || !effCustom.DryRun || effCustom.MinScoreDelta != 20 ||
		effCustom.CleanupPolicy != CleanupPolicyDelayed || effCustom.CleanupDelayHours != 48 {
		t.Fatalf("单订阅覆盖字段未正确合并: %+v", effCustom)
	}
	decCustom := EvaluateUpgrade(effCustom,
		Candidate{Title: "[LoliHouse] Demo - 01 [1080p][WebRip][简繁内封]"},
		Candidate{Title: "[CustomFansub] Demo - 01 [1080p][WebRip][简繁内封]"},
	)
	if !decCustom.ShouldUpgrade || !decCustom.DryRun || decCustom.ScoreDelta != 300 {
		t.Fatalf("单订阅自定义字幕组顺位未生效: %+v", decCustom)
	}
}

func TestDryRunDoesNotModifyOrDeleteFiles(t *testing.T) {
	db := setupWashTestDB(t)
	dl := &stubDownloader{}
	dir := t.TempDir()

	oldFile := filepath.Join(dir, "library", "Anime S01E01.mkv")
	newSrc := filepath.Join(dir, "downloads", "new_ep01.mkv")
	oldBytes := writeValidMKV(t, oldFile, "OLD-v1", 4096)
	writeValidMKV(t, newSrc, "NEW-BDRIP", 8192)

	sub := database.Subscription{TitleCN: "测试番剧", Season: 1}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	oldEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         1,
		Title:          "[ANi] Anime - 01 [720p][WebRip][CHS]",
		OriginalName:   "[ANi] Anime - 01 [720p][WebRip][CHS]",
		Status:         "organized",
		FinalPath:      oldFile,
		TorrentHash:    strings.Repeat("1", 40),
		GroupName:      "ANi",
	}
	if err := db.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.DryRun = true
	newTitle := "[LoliHouse] Anime - 01 [BDRip 1080p HEVC-10bit][简繁内封]"
	decision := EvaluateUpgrade(cfg,
		Candidate{Title: oldEp.OriginalName, GroupName: oldEp.GroupName},
		Candidate{Title: newTitle, GroupName: "LoliHouse"},
	)

	audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB:              db,
		Downloader:      dl,
		Subscription:    sub,
		OldEpisode:      oldEp,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Title: newTitle, OriginalName: newTitle, GroupName: "LoliHouse", TorrentHash: strings.Repeat("2", 40)},
		NewSourcePath:   newSrc,
		TargetFinalPath: oldFile,
		Policy:          cfg,
		Decision:        decision,
	})
	if err != nil {
		t.Fatalf("dry-run 执行不应报错: %v", err)
	}
	if audit.Status != StatusDryRun || audit.ScoreDelta <= 0 {
		t.Fatalf("期望审计状态 dry_run 且分差 > 0: %+v", audit)
	}

	// 验证旧文件字节纹丝未动、下载器未删除任何种子、旧剧集未被软删
	got, err := os.ReadFile(oldFile)
	if err != nil || !bytes.Equal(got, oldBytes) {
		t.Fatalf("dry-run 模式绝不能修改或删除旧文件")
	}
	if len(dl.deletedHashes()) != 0 {
		t.Fatalf("dry-run 模式绝不能删除旧种子: %v", dl.deletedHashes())
	}
	var alive int64
	db.Model(&database.Episode{}).Where("id = ?", oldEp.ID).Count(&alive)
	if alive != 1 {
		t.Fatalf("dry-run 模式绝不能删除旧剧集记录")
	}

	// 重复记录同一 dry-run 候选项应自动去重，不刷屏
	audit2, err := RecordDryRun(context.Background(), db, sub, oldEp, newTitle, "LoliHouse", strings.Repeat("2", 40), decision, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if audit2.ID != audit.ID {
		t.Fatalf("重复 dry-run 审计记录应复用原 ID (%d != %d)", audit2.ID, audit.ID)
	}
}

func TestVerificationFailureAndCommitRollbackPreserveOldFile(t *testing.T) {
	db := setupWashTestDB(t)
	dl := &stubDownloader{}
	dir := t.TempDir()

	oldFile := filepath.Join(dir, "library", "Anime S01E02.mkv")
	oldBytes := writeValidMKV(t, oldFile, "OLD-KEEP", 4096)

	sub := database.Subscription{TitleCN: "防误删测试", Season: 1}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	oldEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         2,
		Title:          "[ANi] Anime - 02 [720p][WebRip][CHS]",
		OriginalName:   "[ANi] Anime - 02 [720p][WebRip][CHS]",
		Status:         "organized",
		FinalPath:      oldFile,
		TorrentHash:    strings.Repeat("a", 40),
		GroupName:      "ANi",
	}
	if err := db.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.CleanupPolicy = CleanupPolicyImmediate
	newTitle := "[LoliHouse] Anime - 02 [BDRip 1080p HEVC-10bit][简繁内封]"
	decision := EvaluateUpgrade(cfg,
		Candidate{Title: oldEp.OriginalName, GroupName: oldEp.GroupName},
		Candidate{Title: newTitle, GroupName: "LoliHouse"},
	)

	// 场景 A：新文件不存在
	if audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB: db, Downloader: dl, Subscription: sub, OldEpisode: oldEp,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Title: newTitle, TorrentHash: strings.Repeat("b", 40)},
		NewSourcePath:   filepath.Join(dir, "downloads", "missing.mkv"),
		TargetFinalPath: oldFile,
		Policy:          cfg,
		Decision:        decision,
	}); err == nil || audit == nil || audit.Status != StatusFailed {
		t.Fatalf("缺失文件应失败并写入 failed 审计: audit=%+v err=%v", audit, err)
	}

	// 场景 B：伪装成 .mkv 的损坏 HTML 内容
	corruptSrc := filepath.Join(dir, "downloads", "corrupt.mkv")
	if err := os.MkdirAll(filepath.Dir(corruptSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corruptSrc, bytes.Repeat([]byte("<html>404 not found</html>"), 120), 0o644); err != nil {
		t.Fatal(err)
	}
	if audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB: db, Downloader: dl, Subscription: sub, OldEpisode: oldEp,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Title: newTitle, TorrentHash: strings.Repeat("c", 40)},
		NewSourcePath:   corruptSrc,
		TargetFinalPath: oldFile,
		Policy:          cfg,
		Decision:        decision,
	}); err == nil || !errors.Is(err, ErrMediaVerifyFailed) || audit.Status != StatusFailed {
		t.Fatalf("损坏视频头应拦截: audit=%+v err=%v", audit, err)
	}

	// 场景 C：文件校验通过并原子发布后，数据库提交前故障 -> 自动回滚恢复原旧文件
	validSrc := filepath.Join(dir, "downloads", "valid_bd.mkv")
	writeValidMKV(t, validSrc, "NEW-WILL-ROLLBACK", 8192)
	if audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB: db, Downloader: dl, Subscription: sub, OldEpisode: oldEp,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Title: newTitle, TorrentHash: strings.Repeat("d", 40)},
		NewSourcePath:   validSrc,
		TargetFinalPath: oldFile,
		Policy:          cfg,
		Decision:        decision,
		PreCommitHook: func(_, _ string) error {
			return errors.New("模拟提交前磁盘/数据库中断")
		},
	}); err == nil || audit.Status != StatusFailed {
		t.Fatalf("注入提交中断应触发失败回滚: audit=%+v err=%v", audit, err)
	}

	// 所有失败场景后：旧文件字节完整无损、旧剧集仍在、旧种子未被删
	got, err := os.ReadFile(oldFile)
	if err != nil || !bytes.Equal(got, oldBytes) {
		t.Fatalf("校验失败或提交回滚后，旧文件必须完好无损")
	}
	if len(dl.deletedHashes()) != 0 {
		t.Fatalf("失败场景严禁删除旧种子: %v", dl.deletedHashes())
	}
	var alive int64
	db.Model(&database.Episode{}).Where("id = ?", oldEp.ID).Count(&alive)
	if alive != 1 {
		t.Fatalf("失败场景严禁删除旧剧集记录")
	}
}

func TestImmediateCleanupMode(t *testing.T) {
	db := setupWashTestDB(t)
	dl := &stubDownloader{}
	dir := t.TempDir()

	// 不同扩展名替换：旧版 .mp4 -> 新版 .mkv
	oldFile := filepath.Join(dir, "library", "Anime S01E03.mp4")
	newTarget := filepath.Join(dir, "library", "Anime S01E03.mkv")
	newSrc := filepath.Join(dir, "downloads", "bdrip_ep03.mkv")
	writeValidMP4(t, oldFile, "OLD-MP4", 4096)
	newBytes := writeValidMKV(t, newSrc, "NEW-MKV", 8192)

	sub := database.Subscription{TitleCN: "立即清理测试", Season: 1}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	oldHash := strings.Repeat("e", 40)
	newHash := strings.Repeat("f", 40)
	oldEp := database.Episode{
		SubscriptionID: sub.ID,
		Season:         1,
		Number:         3,
		Title:          "[ANi] Anime - 03 [720p][WebRip][CHS]",
		OriginalName:   "[ANi] Anime - 03 [720p][WebRip][CHS]",
		Status:         "organized",
		FinalPath:      oldFile,
		TorrentHash:    oldHash,
		GroupName:      "ANi",
	}
	if err := db.Create(&oldEp).Error; err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.CleanupPolicy = CleanupPolicyImmediate
	newTitle := "[LoliHouse] Anime - 03 [BDRip 1080p HEVC-10bit][简繁内封]"
	decision := EvaluateUpgrade(cfg,
		Candidate{Title: oldEp.OriginalName, GroupName: oldEp.GroupName},
		Candidate{Title: newTitle, GroupName: "LoliHouse"},
	)

	audit, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB:              db,
		Downloader:      dl,
		Subscription:    sub,
		OldEpisode:      oldEp,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 3, Title: newTitle, OriginalName: newTitle, GroupName: "LoliHouse", TorrentHash: newHash},
		NewSourcePath:   newSrc,
		TargetFinalPath: newTarget,
		Policy:          cfg,
		Decision:        decision,
	})
	if err != nil {
		t.Fatalf("immediate 替换失败: %v", err)
	}
	if audit.Status != StatusCleaned || audit.CleanedAt == nil {
		t.Fatalf("immediate 模式完成后状态应为 cleaned: %+v", audit)
	}

	// 新文件到位且内容一致
	got, err := os.ReadFile(newTarget)
	if err != nil || !bytes.Equal(got, newBytes) {
		t.Fatalf("新版入库文件内容不一致")
	}
	// 旧文件已立即删除
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("immediate 模式应立即删除旧视频文件，但文件仍存在")
	}
	// 旧种子已立即删除
	deleted := dl.deletedHashes()
	if len(deleted) != 1 || deleted[0] != oldHash {
		t.Fatalf("immediate 模式应立即删除旧种子 %s，实际=%v", oldHash, deleted)
	}
}

func TestDelayedCleanupBuffer24hAndManualCancelAndImmediateTrigger(t *testing.T) {
	db := setupWashTestDB(t)
	dl := &stubDownloader{}
	dir := t.TempDir()

	baseNow := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	sub := database.Subscription{TitleCN: "延迟清理测试", Season: 1}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.CleanupPolicy = CleanupPolicyDelayed
	cfg.CleanupDelayHours = 24

	// === 剧集 1：同路径替换，走完整 24h 缓冲到期自动清理 ===
	ep1Path := filepath.Join(dir, "library", "Anime S01E01.mkv")
	ep1NewSrc := filepath.Join(dir, "downloads", "ep01_bd.mkv")
	old1Bytes := writeValidMKV(t, ep1Path, "EP1-OLD", 4096)
	new1Bytes := writeValidMKV(t, ep1NewSrc, "EP1-NEW", 8192)
	oldHash1 := strings.Repeat("1", 40)
	newHash1 := strings.Repeat("2", 40)
	oldEp1 := database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 1,
		Title: "[ANi] Anime - 01 [720p][WebRip][CHS]", OriginalName: "[ANi] Anime - 01 [720p][WebRip][CHS]",
		Status: "organized", FinalPath: ep1Path, TorrentHash: oldHash1, GroupName: "ANi",
	}
	if err := db.Create(&oldEp1).Error; err != nil {
		t.Fatal(err)
	}
	newTitle1 := "[LoliHouse] Anime - 01 [BDRip 1080p HEVC-10bit][简繁内封]"
	dec1 := EvaluateUpgrade(cfg, Candidate{Title: oldEp1.OriginalName, GroupName: "ANi"}, Candidate{Title: newTitle1, GroupName: "LoliHouse"})
	audit1, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB: db, Downloader: dl, Subscription: sub, OldEpisode: oldEp1,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Title: newTitle1, OriginalName: newTitle1, GroupName: "LoliHouse", TorrentHash: newHash1},
		NewSourcePath:   ep1NewSrc,
		TargetFinalPath: ep1Path,
		Policy:          cfg,
		Decision:        dec1,
		Now:             func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	if audit1.Status != StatusPendingCleanup || audit1.CleanupAfter == nil || audit1.BackupFilePath == "" {
		t.Fatalf("delayed 同路径替换应进入 pending_cleanup 并保留隔离备份: %+v", audit1)
	}
	if !audit1.CleanupAfter.Equal(baseNow.Add(24 * time.Hour)) {
		t.Fatalf("期望 24h 缓冲时间 %v，实际 %v", baseNow.Add(24*time.Hour), audit1.CleanupAfter)
	}
	// 新路径已立即更新为新版，同时旧版隔离备份仍完好保留
	gotNew1, _ := os.ReadFile(ep1Path)
	gotBak1, _ := os.ReadFile(audit1.BackupFilePath)
	if !bytes.Equal(gotNew1, new1Bytes) || !bytes.Equal(gotBak1, old1Bytes) {
		t.Fatalf("delayed 同路径替换后应同时满足新版生效 + 旧版备份完整保留")
	}
	if len(dl.deletedHashes()) != 0 {
		t.Fatalf("缓冲期内不应删除旧种子")
	}

	// 23h59m 时尚未到期，定时清理不应删除
	n, err := ProcessDueCleanups(context.Background(), db, dl, baseNow.Add(24*time.Hour-time.Minute))
	if err != nil || n != 0 || len(dl.deletedHashes()) != 0 {
		t.Fatalf("未到期前不应清理: n=%d err=%v deleted=%v", n, err, dl.deletedHashes())
	}

	// === 剧集 2：不同路径替换，用户手动取消清理 ===
	ep2OldPath := filepath.Join(dir, "library", "Anime S01E02.mp4")
	ep2NewPath := filepath.Join(dir, "library", "Anime S01E02.mkv")
	ep2NewSrc := filepath.Join(dir, "downloads", "ep02_bd.mkv")
	writeValidMP4(t, ep2OldPath, "EP2-OLD", 4096)
	writeValidMKV(t, ep2NewSrc, "EP2-NEW", 8192)
	oldHash2 := strings.Repeat("3", 40)
	newHash2 := strings.Repeat("4", 40)
	oldEp2 := database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 2,
		Title: "[ANi] Anime - 02 [720p][WebRip][CHS]", OriginalName: "[ANi] Anime - 02 [720p][WebRip][CHS]",
		Status: "organized", FinalPath: ep2OldPath, TorrentHash: oldHash2, GroupName: "ANi",
	}
	if err := db.Create(&oldEp2).Error; err != nil {
		t.Fatal(err)
	}
	newTitle2 := "[LoliHouse] Anime - 02 [BDRip 1080p HEVC-10bit][简繁内封]"
	dec2 := EvaluateUpgrade(cfg, Candidate{Title: oldEp2.OriginalName, GroupName: "ANi"}, Candidate{Title: newTitle2, GroupName: "LoliHouse"})
	audit2, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB: db, Downloader: dl, Subscription: sub, OldEpisode: oldEp2,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Title: newTitle2, OriginalName: newTitle2, GroupName: "LoliHouse", TorrentHash: newHash2},
		NewSourcePath:   ep2NewSrc,
		TargetFinalPath: ep2NewPath,
		Policy:          cfg,
		Decision:        dec2,
		Now:             func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatal(err)
	}

	// 手动取消剧集 2 的旧版清理
	cancelled, err := CancelAuditCleanup(context.Background(), db, audit2.ID, "用户保留旧版对比")
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != StatusUpgraded || !cancelled.CleanupCancelled || cancelled.CleanupAfter != nil {
		t.Fatalf("手动取消后应转为 upgraded + cleanup_cancelled=true: %+v", cancelled)
	}

	// 超过 24h 后触发定时清理：仅应清理剧集 1，剧集 2 必须保留！
	n, err = ProcessDueCleanups(context.Background(), db, dl, baseNow.Add(25*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("25h 后应仅清理 1 条到期记录，实际 n=%d err=%v", n, err)
	}
	if _, err := os.Stat(audit1.BackupFilePath); !os.IsNotExist(err) {
		t.Fatalf("剧集 1 的隔离备份应在到期后删除")
	}
	if _, err := os.Stat(ep2OldPath); err != nil {
		t.Fatalf("已取消清理的剧集 2 旧文件必须保留: %v", err)
	}
	deleted := dl.deletedHashes()
	if len(deleted) != 1 || deleted[0] != oldHash1 {
		t.Fatalf("仅应删除剧集 1 的旧种子 %s，实际=%v", oldHash1, deleted)
	}

	// === 剧集 3：手动提前触发立即清理（含共享合集种子保护） ===
	ep3OldPath := filepath.Join(dir, "library", "Anime S01E03.mp4")
	ep3NewPath := filepath.Join(dir, "library", "Anime S01E03.mkv")
	ep3NewSrc := filepath.Join(dir, "downloads", "ep03_bd.mkv")
	writeValidMP4(t, ep3OldPath, "EP3-OLD", 4096)
	writeValidMKV(t, ep3NewSrc, "EP3-NEW", 8192)
	sharedBatchHash := strings.Repeat("5", 40)
	// 另一集（E04）仍在引用同一合集种子
	siblingEp := database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 4,
		Title: "[ANi] Batch", Status: "organized", TorrentHash: sharedBatchHash,
	}
	oldEp3 := database.Episode{
		SubscriptionID: sub.ID, Season: 1, Number: 3,
		Title: "[ANi] Anime - 03 [720p][WebRip][CHS]", OriginalName: "[ANi] Anime - 03 [720p][WebRip][CHS]",
		Status: "organized", FinalPath: ep3OldPath, TorrentHash: sharedBatchHash, GroupName: "ANi",
	}
	if err := db.Create(&siblingEp).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&oldEp3).Error; err != nil {
		t.Fatal(err)
	}
	newTitle3 := "[LoliHouse] Anime - 03 [BDRip 1080p HEVC-10bit][简繁内封]"
	dec3 := EvaluateUpgrade(cfg, Candidate{Title: oldEp3.OriginalName, GroupName: "ANi"}, Candidate{Title: newTitle3, GroupName: "LoliHouse"})
	audit3, err := ExecuteUpgrade(context.Background(), UpgradeRequest{
		DB: db, Downloader: dl, Subscription: sub, OldEpisode: oldEp3,
		NewEpisode:      database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 3, Title: newTitle3, OriginalName: newTitle3, GroupName: "LoliHouse", TorrentHash: strings.Repeat("6", 40)},
		NewSourcePath:   ep3NewSrc,
		TargetFinalPath: ep3NewPath,
		Policy:          cfg,
		Decision:        dec3,
		Now:             func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	// 手动提前清理（不需要等待 24h）
	cleaned3, err := CleanupAuditEntry(context.Background(), db, dl, audit3.ID, baseNow.Add(1*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if cleaned3.Status != StatusCleaned || cleaned3.CleanedAt == nil {
		t.Fatalf("手动立即清理后状态应为 cleaned: %+v", cleaned3)
	}
	if _, err := os.Stat(ep3OldPath); !os.IsNotExist(err) {
		t.Fatalf("手动立即清理应删除旧视频文件")
	}
	// 共享合集种子不能被删除
	if len(dl.deletedHashes()) != 1 {
		t.Fatalf("共享合集种子仍有 E04 引用，不应删除: %v", dl.deletedHashes())
	}
}
