package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

const stagingParentDirName = ".anigo-relay-staging"

// RemoteQBFactory 根据当前热配置构造远程 qBittorrent 客户端。
type RemoteQBFactory func(cfg Config) (RemoteQB, error)

// TransferAdapterFactory 根据当前热配置构造回传适配器。
type TransferAdapterFactory func(cfg Config) (TransferAdapter, error)

// ManagerOption Manager 可选配置项。
type ManagerOption func(*Manager)

// WithClock 注入时钟函数（便于单测稳定控制时间推进）。
func WithClock(fn func() time.Time) ManagerOption {
	return func(m *Manager) {
		if fn != nil {
			m.now = fn
		}
	}
}

// WithOnCompleted 注入中转完成后的入库触发回调（例如触发文件整理器）。
func WithOnCompleted(fn func(context.Context)) ManagerOption {
	return func(m *Manager) {
		m.onCompleted = fn
	}
}

// WithRemoteQBFactory 注入自定义远程 qB 构造器。
func WithRemoteQBFactory(fn RemoteQBFactory) ManagerOption {
	return func(m *Manager) {
		if fn != nil {
			m.remoteQBFactory = fn
		}
	}
}

// WithTransferAdapterFactory 注入自定义回传适配器构造器。
func WithTransferAdapterFactory(fn TransferAdapterFactory) ManagerOption {
	return func(m *Manager) {
		if fn != nil {
			m.transferAdapterFactory = fn
		}
	}
}

// Manager 远程中转下载核心编排器，负责慢种判定、并发控制、全状态机流转、校验保护与回退恢复。
type Manager struct {
	db                     *gorm.DB
	localDL                core.Downloader
	bus                    core.EventBus
	onCompleted            func(context.Context)
	now                    func() time.Time
	remoteQBFactory        RemoteQBFactory
	transferAdapterFactory TransferAdapterFactory

	scanMu       sync.Mutex
	slowMu       sync.Mutex
	slowSince    map[string]time.Time
	taskMu       sync.Mutex
	runningTasks map[uint]context.CancelFunc
}

// NewManager 创建远程中转下载管理器。
func NewManager(db *gorm.DB, localDL core.Downloader, bus core.EventBus, opts ...ManagerOption) *Manager {
	m := &Manager{
		db:      db,
		localDL: localDL,
		bus:     bus,
		now:     func() time.Time { return time.Now().UTC() },
		remoteQBFactory: func(cfg Config) (RemoteQB, error) {
			return NewRemoteQBClient(cfg.RemoteQBURL, cfg.RemoteQBUser, cfg.RemoteQBPass)
		},
		transferAdapterFactory: NewTransferAdapter,
		slowSince:              make(map[string]time.Time),
		runningTasks:           make(map[uint]context.CancelFunc),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

func (m *Manager) currentDB() *gorm.DB {
	if m.db != nil {
		return m.db
	}
	return database.DB
}

// StopAll 取消全部在途的中转传输任务。
func (m *Manager) StopAll() {
	m.taskMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.runningTasks))
	for _, cancel := range m.runningTasks {
		cancels = append(cancels, cancel)
	}
	m.taskMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// GetConfig 热读取当前配置。
func (m *Manager) GetConfig() (Config, error) {
	db := m.currentDB()
	if db == nil {
		return DefaultConfig(), ErrDatabaseUnavailable
	}
	return LoadConfig(db)
}

// GetConfigView 热读取当前脱敏配置视图。
func (m *Manager) GetConfigView() (ConfigView, error) {
	cfg, err := m.GetConfig()
	if err != nil {
		return DefaultConfig().Redacted(), err
	}
	return cfg.Redacted(), nil
}

// UpdateConfig 事务保存并热生效配置（密码留空或脱敏占位符时保留原值）。
func (m *Manager) UpdateConfig(update ConfigUpdate) (ConfigView, error) {
	db := m.currentDB()
	if db == nil {
		return ConfigView{}, ErrDatabaseUnavailable
	}
	cfg, err := SaveConfig(db, update)
	if err != nil {
		return ConfigView{}, err
	}
	return cfg.Redacted(), nil
}

// TestConnectivity 测试远程 qBittorrent 与当前选定回传适配器的连通性（支持传入未保存草稿覆盖）。
func (m *Manager) TestConnectivity(ctx context.Context, draft *ConfigUpdate) TestResult {
	baseCfg, err := m.GetConfig()
	if err != nil && !errors.Is(err, ErrDatabaseUnavailable) {
		return TestResult{
			Success: false,
			Message: fmt.Sprintf("读取中转配置失败: %v", err),
		}
	}
	cfg := baseCfg
	if draft != nil {
		cfg = MergeConfig(baseCfg, *draft)
	}
	if err := cfg.Validate(); err != nil {
		return TestResult{
			Success: false,
			RemoteQB: ComponentTestResult{
				OK:    false,
				Error: err.Error(),
			},
			Transfer: ComponentTestResult{
				OK:    false,
				Mode:  cfg.TransferMode,
				Error: err.Error(),
			},
			Message: err.Error(),
		}
	}

	var res TestResult
	res.Transfer.Mode = cfg.TransferMode

	// 1. 测试远程 qBittorrent
	qbStart := time.Now()
	remoteQB, qbErr := m.remoteQBFactory(cfg)
	if qbErr != nil {
		res.RemoteQB = ComponentTestResult{
			OK:        false,
			LatencyMs: time.Since(qbStart).Milliseconds(),
			Error:     qbErr.Error(),
		}
	} else {
		ver, connErr := remoteQB.TestConnection(ctx)
		res.RemoteQB = ComponentTestResult{
			OK:        connErr == nil,
			Version:   ver,
			LatencyMs: time.Since(qbStart).Milliseconds(),
		}
		if connErr != nil {
			res.RemoteQB.Error = connErr.Error()
		}
	}

	// 2. 测试选定的回传适配器
	txStart := time.Now()
	adapter, adErr := m.transferAdapterFactory(cfg)
	if adErr != nil {
		res.Transfer = ComponentTestResult{
			OK:        false,
			Mode:      cfg.TransferMode,
			LatencyMs: time.Since(txStart).Milliseconds(),
			Error:     adErr.Error(),
		}
	} else {
		connErr := adapter.TestConnection(ctx)
		res.Transfer = ComponentTestResult{
			OK:        connErr == nil,
			Mode:      adapter.Mode(),
			LatencyMs: time.Since(txStart).Milliseconds(),
		}
		if connErr != nil {
			res.Transfer.Error = connErr.Error()
		}
	}

	res.Success = res.RemoteQB.OK && res.Transfer.OK
	switch {
	case res.Success:
		res.Message = fmt.Sprintf("远程 qB (%s) 与 %s 回传通道均连通正常", res.RemoteQB.Version, res.Transfer.Mode)
	case !res.RemoteQB.OK && !res.Transfer.OK:
		res.Message = "远程 qB 与回传通道均未连通，请检查地址与凭据"
	case !res.RemoteQB.OK:
		res.Message = "回传通道正常，但远程 qB 连通失败"
	default:
		res.Message = "远程 qB 连通正常，但回传通道测试失败"
	}
	return res
}

// Tick 周期性调度入口：若未启用则直接返回，已启用则先推进活动任务再扫描新慢种。
func (m *Manager) Tick(ctx context.Context) {
	cfg, err := m.GetConfig()
	if err != nil || !cfg.Enabled {
		return
	}
	if err := m.AdvanceTasks(ctx); err != nil && ctx.Err() == nil {
		log.Printf("⚠️ [RemoteRelay] 推进活动任务异常: %v", err)
	}
	report, err := m.ScanOnce(ctx, ScanOptions{})
	if err != nil && ctx.Err() == nil {
		log.Printf("⚠️ [RemoteRelay] 慢种扫描失败: %v", err)
		return
	}
	if len(report.Dispatched) > 0 {
		log.Printf("🚀 [RemoteRelay] 本轮转交 %d 个慢速任务至远程节点", len(report.Dispatched))
	} else if report.DryRun && len(report.Eligible) > 0 {
		log.Printf("🔎 [RemoteRelay] Dry-Run 检测到 %d 个慢速候选任务（未暂停本地任务）", len(report.Eligible))
	}
}

// ScanOnce 执行一次慢种扫描；dry_run 模式下严格只读预览，绝不暂停本地任务或推送远程节点。
func (m *Manager) ScanOnce(ctx context.Context, opts ScanOptions) (ScanReport, error) {
	m.scanMu.Lock()
	defer m.scanMu.Unlock()

	now := m.now()
	report := ScanReport{
		ScannedAt:  now,
		Eligible:   []SlowCandidate{},
		Dispatched: []TaskView{},
		Skipped:    []SkippedCandidate{},
	}

	db := m.currentDB()
	if db == nil {
		return report, ErrDatabaseUnavailable
	}
	if m.localDL == nil {
		return report, ErrDownloaderUnavailable
	}

	cfg, err := LoadConfig(db)
	if err != nil {
		return report, err
	}
	if err := cfg.Validate(); err != nil {
		return report, err
	}
	dryRun := cfg.DryRun
	if opts.DryRun != nil {
		dryRun = *opts.DryRun
	}
	report.DryRun = dryRun
	report.Enabled = cfg.Enabled
	report.MaxConcurrent = cfg.MaxConcurrent

	activeCount, err := m.countActiveTasks(db)
	if err != nil {
		return report, err
	}
	report.ActiveCount = activeCount

	localTasks, err := m.localDL.List(ctx)
	if err != nil {
		return report, fmt.Errorf("查询本地下载任务失败: %w", err)
	}
	report.TotalLocal = len(localTasks)

	// 清理已从本地移除的慢速追踪条目
	seenHashes := make(map[string]struct{}, len(localTasks))
	for _, t := range localTasks {
		if h := normalizeHash(t.Hash); h != "" {
			seenHashes[h] = struct{}{}
		}
	}
	m.pruneSlowTracker(seenHashes)

	// 批量查询已有中转记录，用于幂等防重复转交
	existingByHash, err := m.existingTasksByHash(db)
	if err != nil {
		return report, err
	}

	// 批量预加载剧集关联，避免循环 N+1 查询
	episodeByHash := m.loadEpisodesByHash(db)

	candidates := make([]SlowCandidate, 0)
	for _, task := range localTasks {
		h := normalizeHash(task.Hash)
		if h == "" {
			continue
		}
		if existing, ok := existingByHash[h]; ok {
			switch existing.State {
			case StateCompleted:
				report.Skipped = append(report.Skipped, SkippedCandidate{
					Hash:   task.Hash,
					Name:   task.Name,
					Reason: "already_completed",
				})
				continue
			case StateFailed:
				report.Skipped = append(report.Skipped, SkippedCandidate{
					Hash:   task.Hash,
					Name:   task.Name,
					Reason: "previous_task_failed",
				})
				continue
			case StateCancelled:
				report.Skipped = append(report.Skipped, SkippedCandidate{
					Hash:   task.Hash,
					Name:   task.Name,
					Reason: "previous_task_cancelled",
				})
				continue
			default:
				if IsActiveState(existing.State) {
					report.Skipped = append(report.Skipped, SkippedCandidate{
						Hash:   task.Hash,
						Name:   task.Name,
						Reason: "already_active",
					})
					continue
				}
			}
		}

		cand, eligible := m.evaluateSlowCandidate(task, cfg, now)
		if !eligible {
			continue
		}
		if ep, ok := episodeByHash[h]; ok {
			cand.EpisodeID = ep.ID
			cand.SubscriptionID = ep.SubscriptionID
			if cand.SavePath == "" {
				cand.SavePath = ep.DownloadRoot
			}
		}
		candidates = append(candidates, cand)
	}

	// 按速度最慢优先、停滞时间最长优先、哈希字典序稳定排序
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].SpeedDownBps != candidates[j].SpeedDownBps {
			return candidates[i].SpeedDownBps < candidates[j].SpeedDownBps
		}
		if candidates[i].StalledMinutes != candidates[j].StalledMinutes {
			return candidates[i].StalledMinutes > candidates[j].StalledMinutes
		}
		return strings.ToLower(candidates[i].Hash) < strings.ToLower(candidates[j].Hash)
	})
	report.Eligible = candidates

	if dryRun {
		report.Message = fmt.Sprintf("Dry-Run 扫描完成：本地共 %d 个任务，发现 %d 个满足慢种条件的候选任务（未暂停本地任务）",
			report.TotalLocal, len(report.Eligible))
		return report, nil
	}

	slots := cfg.MaxConcurrent - activeCount
	if slots <= 0 {
		for _, cand := range candidates {
			report.Skipped = append(report.Skipped, SkippedCandidate{
				Hash:   cand.Hash,
				Name:   cand.Name,
				Reason: "max_concurrent_reached",
			})
		}
		report.Message = fmt.Sprintf("已达最大并发中转上限 (%d/%d)，本轮跳过 %d 个候选任务",
			activeCount, cfg.MaxConcurrent, len(candidates))
		return report, nil
	}

	if len(candidates) == 0 {
		report.Message = fmt.Sprintf("扫描完成：本地共 %d 个任务，未发现需要中转的慢速任务", report.TotalLocal)
		return report, nil
	}

	remoteQB, err := m.remoteQBFactory(cfg)
	if err != nil {
		return report, err
	}

	for idx, cand := range candidates {
		if idx >= slots {
			report.Skipped = append(report.Skipped, SkippedCandidate{
				Hash:   cand.Hash,
				Name:   cand.Name,
				Reason: "max_concurrent_reached",
			})
			continue
		}
		view, dispatchErr := m.createAndDispatchCandidate(ctx, db, cfg, remoteQB, cand)
		if dispatchErr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", cand.Name, dispatchErr))
			continue
		}
		report.Dispatched = append(report.Dispatched, view)
		report.ActiveCount++
	}

	report.Message = fmt.Sprintf("扫描完成：命中 %d 个慢速任务，成功转交 %d 个，跳过 %d 个",
		len(report.Eligible), len(report.Dispatched), len(report.Skipped))
	return report, nil
}

// AdvanceTasks 推进所有处于活动状态的中转任务。
func (m *Manager) AdvanceTasks(ctx context.Context) error {
	db := m.currentDB()
	if db == nil {
		return ErrDatabaseUnavailable
	}
	cfg, err := LoadConfig(db)
	if err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	var rows []database.RelayTask
	if err := db.Where("state IN ?", ActiveStates()).Order("id ASC").Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	remoteQB, err := m.remoteQBFactory(cfg)
	if err != nil {
		return err
	}

	var errs []error
	for i := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := m.advanceOneTask(ctx, db, cfg, remoteQB, rows[i]); err != nil {
			errs = append(errs, fmt.Errorf("task #%d (%s): %w", rows[i].ID, rows[i].TorrentName, err))
		}
	}
	return errors.Join(errs...)
}

// ListTasks 返回当前活动队列、历史记录与配置状态摘要。
func (m *Manager) ListTasks(filter TaskListFilter) (TaskListResponse, error) {
	db := m.currentDB()
	if db == nil {
		return TaskListResponse{}, ErrDatabaseUnavailable
	}
	cfg, err := LoadConfig(db)
	if err != nil {
		return TaskListResponse{}, err
	}

	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	var activeRows []database.RelayTask
	if err := db.Where("state IN ?", ActiveStates()).Order("id DESC").Find(&activeRows).Error; err != nil {
		return TaskListResponse{}, err
	}
	activeViews := make([]TaskView, 0, len(activeRows))
	for _, r := range activeRows {
		activeViews = append(activeViews, ToTaskView(r))
	}

	var historyRows []database.RelayTask
	if err := db.Where("state NOT IN ?", ActiveStates()).Order("id DESC").Limit(limit).Find(&historyRows).Error; err != nil {
		return TaskListResponse{}, err
	}
	historyViews := make([]TaskView, 0, len(historyRows))
	for _, r := range historyRows {
		historyViews = append(historyViews, ToTaskView(r))
	}

	q := db.Model(&database.RelayTask{})
	switch strings.ToLower(strings.TrimSpace(filter.Status)) {
	case "", "all":
	case "active":
		q = q.Where("state IN ?", ActiveStates())
	case "history":
		q = q.Where("state NOT IN ?", ActiveStates())
	default:
		q = q.Where("state = ?", strings.ToLower(strings.TrimSpace(filter.Status)))
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return TaskListResponse{}, err
	}
	var filteredRows []database.RelayTask
	if err := q.Order("id DESC").Limit(limit).Offset(offset).Find(&filteredRows).Error; err != nil {
		return TaskListResponse{}, err
	}
	filteredViews := make([]TaskView, 0, len(filteredRows))
	for _, r := range filteredRows {
		filteredViews = append(filteredViews, ToTaskView(r))
	}

	return TaskListResponse{
		Active:        activeViews,
		History:       historyViews,
		Tasks:         filteredViews,
		Total:         total,
		ActiveCount:   len(activeViews),
		MaxConcurrent: cfg.MaxConcurrent,
		Enabled:       cfg.Enabled,
		DryRun:        cfg.DryRun,
		TransferMode:  cfg.TransferMode,
	}, nil
}

// CancelTask 手动取消指定中转任务，安全恢复本地任务并清理远程临时任务。
func (m *Manager) CancelTask(ctx context.Context, id uint) (TaskView, error) {
	db := m.currentDB()
	if db == nil {
		return TaskView{}, ErrDatabaseUnavailable
	}

	var row database.RelayTask
	if err := db.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return TaskView{}, ErrTaskNotFound
		}
		return TaskView{}, err
	}
	if row.State == StateCompleted || row.State == StateCancelled {
		return ToTaskView(row), fmt.Errorf("%w: 任务当前为 %s，无法取消", ErrInvalidTransition, row.State)
	}

	now := m.now()
	row.State = StateCancelled
	row.LastError = ""
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      now,
		State:   StateCancelled,
		Message: "用户手动取消中转任务",
	})
	if err := db.Save(&row).Error; err != nil {
		return TaskView{}, err
	}

	// 取消在途传输协程
	m.cancelRunningTask(row.ID)

	// 清理本地暂存目录
	m.cleanupStageDir(row.LocalSavePath, row.ID)

	// 恢复本地未清理任务
	if m.localDL != nil && row.LocalHash != "" && !row.LocalCleaned {
		if err := m.localDL.Resume(ctx, row.LocalHash); err != nil {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateCancelled,
				Message: "恢复本地下载任务时出现警告",
				Detail:  err.Error(),
			})
		} else {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateCancelled,
				Message: "已恢复本地下载任务继续下载",
			})
		}
	}

	// 若存在未清理的远程任务，尽力清理释放远程空间
	if row.RemoteHash != "" && !row.RemoteCleaned {
		if cfg, err := LoadConfig(db); err == nil && cfg.RemoteQBURL != "" {
			if remoteQB, err := m.remoteQBFactory(cfg); err == nil {
				if err := remoteQB.DeleteTorrent(ctx, row.RemoteHash, true); err == nil {
					row.RemoteCleaned = true
					row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
						At:      m.now(),
						State:   StateCancelled,
						Message: "已清理远程节点中转任务",
					})
				}
			}
		}
	}

	_ = db.Save(&row).Error
	return ToTaskView(row), nil
}

// RetryTask 手动重试失败或已取消的中转任务（若远程完整副本仍在，优先从断点直接续传）。
func (m *Manager) RetryTask(ctx context.Context, id uint) (TaskView, error) {
	db := m.currentDB()
	if db == nil {
		return TaskView{}, ErrDatabaseUnavailable
	}

	var row database.RelayTask
	if err := db.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return TaskView{}, ErrTaskNotFound
		}
		return TaskView{}, err
	}
	if row.State != StateFailed && row.State != StateCancelled {
		return ToTaskView(row), fmt.Errorf("%w: 仅 failed 或 cancelled 状态支持重试（当前: %s）", ErrInvalidTransition, row.State)
	}

	cfg, err := LoadConfig(db)
	if err != nil {
		return TaskView{}, err
	}
	if err := cfg.Validate(); err != nil {
		return TaskView{}, err
	}

	activeCount, err := m.countActiveTasks(db)
	if err != nil {
		return TaskView{}, err
	}
	if activeCount >= cfg.MaxConcurrent {
		return ToTaskView(row), ErrConcurrencyLimitReached
	}

	nextState := StateDetectedSlow
	resumeMsg := "手动触发重试，将重新推送至远程节点"
	if row.RemoteHash != "" && !row.RemoteCleaned && cfg.RemoteQBURL != "" {
		if remoteQB, err := m.remoteQBFactory(cfg); err == nil {
			if _, err := remoteQB.GetTorrent(ctx, row.RemoteHash); err == nil {
				// 远程副本仍存在：先暂停本地任务（尽力）再直接进入远程轮询/回传阶段，避免重复下载
				if m.localDL != nil && row.LocalHash != "" && !row.LocalCleaned {
					_ = m.localDL.Pause(ctx, row.LocalHash)
				}
				nextState = StateDispatchedRemote
				resumeMsg = "手动触发重试，检测到远程副本仍存在，将直接接续拉取与校验"
			}
		}
	}

	now := m.now()
	row.State = nextState
	row.RetryCount++
	row.TransferMode = cfg.TransferMode
	row.LastError = ""
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      now,
		State:   nextState,
		Message: resumeMsg,
	})
	if err := db.Save(&row).Error; err != nil {
		return TaskView{}, err
	}
	return ToTaskView(row), nil
}

// ============================================================
// 内部状态机实现
// ============================================================

func normalizeHash(hash string) string {
	return strings.ToLower(strings.TrimSpace(hash))
}

func isEligibleLocalState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "downloading", "stalleddl", "metadl", "forceddl", "forcedmetadl", "queueddl", "allocating", "stalled", "active":
		return true
	default:
		return false
	}
}

func isStalledState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "stalleddl", "metadl", "forcedmetadl", "stalled":
		return true
	default:
		return false
	}
}

func (m *Manager) pruneSlowTracker(seen map[string]struct{}) {
	m.slowMu.Lock()
	defer m.slowMu.Unlock()
	for h := range m.slowSince {
		if _, ok := seen[h]; !ok {
			delete(m.slowSince, h)
		}
	}
}

func (m *Manager) evaluateSlowCandidate(task core.DownloadTask, cfg Config, now time.Time) (SlowCandidate, bool) {
	if task.IsComplete() || !isEligibleLocalState(task.Status) {
		m.slowMu.Lock()
		delete(m.slowSince, normalizeHash(task.Hash))
		m.slowMu.Unlock()
		return SlowCandidate{}, false
	}

	h := normalizeHash(task.Hash)
	thresholdBps := int64(cfg.MinSpeedKBps) * 1024
	isSlow := false
	if thresholdBps > 0 {
		isSlow = task.SpeedDown < thresholdBps
	} else {
		isSlow = task.SpeedDown <= 0
	}

	m.slowMu.Lock()
	if !isSlow {
		delete(m.slowSince, h)
		m.slowMu.Unlock()
		return SlowCandidate{}, false
	}
	firstSeen, exists := m.slowSince[h]
	if !exists {
		firstSeen = now
		m.slowSince[h] = firstSeen
	}
	m.slowMu.Unlock()

	stallThreshold := time.Duration(cfg.StallMinutes) * time.Minute
	stalledDur := now.Sub(firstSeen)

	// 若任务已彻底停滞（0 B/s 或 stalledDL/metaDL），参考 qB 的最后活动时间或添加时间，防止进程重启后重新计时。
	if task.SpeedDown <= 0 || isStalledState(task.Status) {
		if task.LastActivityAt != nil && !task.LastActivityAt.IsZero() && now.After(*task.LastActivityAt) {
			if d := now.Sub(*task.LastActivityAt); d > stalledDur {
				stalledDur = d
			}
		} else if task.AddedAt != nil && !task.AddedAt.IsZero() && now.After(*task.AddedAt) {
			if d := now.Sub(*task.AddedAt); d > stalledDur {
				stalledDur = d
			}
		}
	} else if task.AddedAt != nil && !task.AddedAt.IsZero() && now.After(*task.AddedAt) {
		// 对持续低速爬行任务：若自添加起已超过 stall_minutes 且平均速率也低于阈值，则客观确认长期低速。
		elapsed := now.Sub(*task.AddedAt)
		if elapsed >= stallThreshold {
			avgSpeed := float64(task.Done) / elapsed.Seconds()
			if task.Done <= 0 || avgSpeed < float64(thresholdBps) {
				if elapsed > stalledDur {
					stalledDur = elapsed
				}
			}
		}
	}

	if stalledDur < stallThreshold {
		return SlowCandidate{}, false
	}

	reason := fmt.Sprintf("下载速度 %.1f KB/s 低于阈值 %d KB/s，持续 %.1f 分钟（阈值 %d 分钟）",
		float64(task.SpeedDown)/1024, cfg.MinSpeedKBps, stalledDur.Minutes(), cfg.StallMinutes)
	return SlowCandidate{
		Hash:           task.Hash,
		Name:           task.Name,
		Status:         task.Status,
		SpeedDownBps:   task.SpeedDown,
		Progress:       float64(task.Progress),
		Size:           task.Size,
		SavePath:       task.SavePath,
		StalledMinutes: stalledDur.Minutes(),
		Reason:         reason,
		DetectedAt:     now,
	}, true
}

func (m *Manager) countActiveTasks(db *gorm.DB) (int, error) {
	var count int64
	if err := db.Model(&database.RelayTask{}).Where("state IN ?", ActiveStates()).Count(&count).Error; err != nil {
		return 0, err
	}
	return int(count), nil
}

func (m *Manager) existingTasksByHash(db *gorm.DB) (map[string]database.RelayTask, error) {
	var rows []database.RelayTask
	if err := db.Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	byHash := make(map[string]database.RelayTask, len(rows))
	for _, r := range rows {
		h := normalizeHash(r.LocalHash)
		if h == "" {
			continue
		}
		// 保留最新记录；若存在更早的活动/完成记录则优先保护活动状态
		prev, exists := byHash[h]
		if !exists {
			byHash[h] = r
			continue
		}
		if IsActiveState(r.State) && !IsActiveState(prev.State) {
			byHash[h] = r
		}
	}
	return byHash, nil
}

func (m *Manager) loadEpisodesByHash(db *gorm.DB) map[string]database.Episode {
	res := make(map[string]database.Episode)
	var eps []database.Episode
	if err := db.Where("torrent_hash <> ''").Find(&eps).Error; err != nil {
		return res
	}
	for _, ep := range eps {
		h := normalizeHash(ep.TorrentHash)
		if h != "" {
			if _, ok := res[h]; !ok {
				res[h] = ep
			}
		}
	}
	return res
}

func (m *Manager) resolveTorrentSource(db *gorm.DB, hash, name string) (magnetURL, torrentURL string) {
	norm := normalizeHash(hash)
	if db != nil && norm != "" {
		var ep database.Episode
		if err := db.Where("LOWER(torrent_hash) = ?", norm).First(&ep).Error; err == nil {
			magnetURL = strings.TrimSpace(ep.MagnetURL)
			torrentURL = strings.TrimSpace(ep.TorrentURL)
		}
		if magnetURL == "" && torrentURL == "" {
			var rec database.DownloadRecord
			if err := db.Where("LOWER(torrent_hash) = ?", norm).First(&rec).Error; err == nil {
				torrentURL = strings.TrimSpace(rec.TorrentURL)
			}
		}
	}
	if magnetURL == "" && torrentURL == "" && norm != "" {
		magnetURL = fmt.Sprintf("magnet:?xt=urn:btih:%s", norm)
		if cleanName := strings.TrimSpace(name); cleanName != "" {
			magnetURL += "&dn=" + url.QueryEscape(cleanName)
		}
	}
	return magnetURL, torrentURL
}

func (m *Manager) createAndDispatchCandidate(
	ctx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	cand SlowCandidate,
) (TaskView, error) {
	now := m.now()
	magnetURL, torrentURL := m.resolveTorrentSource(db, cand.Hash, cand.Name)

	row := database.RelayTask{
		EpisodeID:      cand.EpisodeID,
		SubscriptionID: cand.SubscriptionID,
		TorrentName:    cand.Name,
		LocalHash:      normalizeHash(cand.Hash),
		MagnetURL:      magnetURL,
		TorrentURL:     torrentURL,
		LocalSavePath:  cand.SavePath,
		RemoteSavePath: cfg.RemoteDir,
		TransferMode:   cfg.TransferMode,
		State:          StateDetectedSlow,
		DryRun:         false,
		LocalSpeedBps:  cand.SpeedDownBps,
		TotalBytes:     cand.Size,
		DetectedAt:     &now,
		TimelineJSON: encodeTimeline([]TimelineEntry{
			{
				At:      now,
				State:   StateDetectedSlow,
				Message: "检测到本地慢速下载任务，准备接力至远程下载器",
				Detail:  cand.Reason,
			},
		}),
	}
	if err := db.Create(&row).Error; err != nil {
		return TaskView{}, err
	}

	if err := m.dispatchTask(ctx, db, cfg, remoteQB, &row); err != nil {
		return ToTaskView(row), err
	}
	return ToTaskView(row), nil
}

func (m *Manager) dispatchTask(
	ctx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row *database.RelayTask,
) error {
	sourceURL := strings.TrimSpace(row.MagnetURL)
	if sourceURL == "" {
		sourceURL = strings.TrimSpace(row.TorrentURL)
	}
	if sourceURL == "" {
		sourceURL, _ = m.resolveTorrentSource(db, row.LocalHash, row.TorrentName)
	}
	if sourceURL == "" {
		return m.failTask(ctx, db, row, "无法解析可用于远程投递的磁力链接或种子地址", false)
	}

	if m.localDL == nil {
		return m.failTask(ctx, db, row, ErrDownloaderUnavailable.Error(), false)
	}

	// 1. 先暂停本地慢速任务，避免双端竞争带宽与本地磁盘写入冲突
	if err := m.localDL.Pause(ctx, row.LocalHash); err != nil {
		return m.failTask(ctx, db, row, fmt.Sprintf("暂停本地慢速任务失败: %v", err), false)
	}

	// 2. 推送至远程 qBittorrent；失败时自动恢复本地任务回退
	if err := remoteQB.AddTorrent(ctx, sourceURL, cfg.RemoteDir, cfg.RemoteQBCategory, []string{"ani-go-relay"}); err != nil {
		return m.failTask(ctx, db, row, fmt.Sprintf("推送至远程 qBittorrent 失败: %v", err), true)
	}

	now := m.now()
	row.RemoteHash = normalizeHash(row.LocalHash)
	if cfg.RemoteDir != "" {
		row.RemoteSavePath = cfg.RemoteDir
	}
	row.TransferMode = cfg.TransferMode
	row.State = StateDispatchedRemote
	row.DispatchedAt = &now
	row.LastError = ""
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      now,
		State:   StateDispatchedRemote,
		Message: "已暂停本地慢种并成功推送至远程 qBittorrent",
	})
	return db.Save(row).Error
}

func (m *Manager) registerRunningTask(id uint, parent context.Context) (context.Context, func(), bool) {
	m.taskMu.Lock()
	defer m.taskMu.Unlock()
	if _, busy := m.runningTasks[id]; busy {
		return nil, nil, false
	}
	taskCtx, cancel := context.WithCancel(parent)
	m.runningTasks[id] = cancel
	release := func() {
		m.taskMu.Lock()
		delete(m.runningTasks, id)
		m.taskMu.Unlock()
		cancel()
	}
	return taskCtx, release, true
}

func (m *Manager) cancelRunningTask(id uint) {
	m.taskMu.Lock()
	cancel, ok := m.runningTasks[id]
	m.taskMu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
}

func (m *Manager) isTaskCancelled(db *gorm.DB, id uint) bool {
	var state string
	if err := db.Model(&database.RelayTask{}).Select("state").Where("id = ?", id).Scan(&state).Error; err != nil {
		return false
	}
	return state == StateCancelled
}

func (m *Manager) advanceOneTask(
	ctx context.Context,
	db *gorm.DB,
	cfg Config,
	remoteQB RemoteQB,
	row database.RelayTask,
) error {
	taskCtx, release, acquired := m.registerRunningTask(row.ID, ctx)
	if !acquired {
		return nil
	}
	defer release()

	// 重新加载最新数据库行，防止并发 cancel/update 脏写
	if err := db.First(&row, row.ID).Error; err != nil {
		return err
	}
	if !IsActiveState(row.State) {
		return nil
	}

	// Step 1: detected_slow -> dispatched_remote
	if row.State == StateDetectedSlow {
		if err := m.dispatchTask(taskCtx, db, cfg, remoteQB, &row); err != nil {
			return err
		}
	}

	var remoteFiles []TransferFile

	// Step 2: dispatched_remote / remote_downloading -> transferring
	if row.State == StateDispatchedRemote || row.State == StateRemoteDownloading {
		remoteTask, err := remoteQB.GetTorrent(taskCtx, row.RemoteHash)
		if err != nil {
			// 刚推送的种子可能短暂未索引完成，在 dispatched_remote 阶段宽容等待；若已被删除且超过 5 分钟再判失败
			if row.State == StateDispatchedRemote && row.DispatchedAt != nil && m.now().Sub(*row.DispatchedAt) < 5*time.Minute {
				return nil
			}
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("查询远程任务状态失败: %v", err), true)
		}

		lowerStatus := strings.ToLower(strings.TrimSpace(remoteTask.Status))
		if lowerStatus == "error" || lowerStatus == "missingfiles" {
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("远程 qBittorrent 任务异常 (%s)", remoteTask.Status), true)
		}

		row.RemoteSpeedBps = remoteTask.SpeedDown
		row.RemoteProgress = float64(remoteTask.Progress)
		if remoteTask.Size > 0 {
			row.TotalBytes = remoteTask.Size
		}
		if strings.TrimSpace(remoteTask.SavePath) != "" {
			row.RemoteSavePath = remoteTask.SavePath
		}

		if row.State == StateDispatchedRemote {
			row.State = StateRemoteDownloading
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateRemoteDownloading,
				Message: "远程 qBittorrent 已接管下载",
				Detail:  fmt.Sprintf("progress=%.1f%% speed=%d B/s", remoteTask.Progress*100, remoteTask.SpeedDown),
			})
			if err := db.Save(&row).Error; err != nil {
				return err
			}
		}

		if !remoteTask.IsComplete() {
			return db.Save(&row).Error
		}

		// 远程已下载完成：先停种再拉取文件清单
		if err := remoteQB.StopTorrent(taskCtx, row.RemoteHash); err != nil {
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("远程任务完成后停种失败: %v", err), true)
		}
		files, err := remoteQB.ListFiles(taskCtx, row.RemoteHash)
		if err != nil {
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("获取远程文件清单失败: %v", err), true)
		}
		remoteFiles = files

		now := m.now()
		row.State = StateTransferring
		row.TransferMode = cfg.TransferMode
		row.TransferStartedAt = &now
		row.RemoteProgress = 1.0
		row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
			At:      now,
			State:   StateTransferring,
			Message: fmt.Sprintf("远程下载完成并已停种，开始通过 %s 回传 %d 个文件", cfg.TransferMode, len(files)),
		})
		if err := db.Save(&row).Error; err != nil {
			return err
		}
	}

	// Step 3: transferring -> verifying
	if row.State == StateTransferring {
		if len(remoteFiles) == 0 {
			files, err := remoteQB.ListFiles(taskCtx, row.RemoteHash)
			if err != nil {
				return m.failTask(taskCtx, db, &row, fmt.Sprintf("重新获取远程文件清单失败: %v", err), true)
			}
			remoteFiles = files
		}
		if strings.TrimSpace(row.LocalSavePath) == "" {
			return m.failTask(taskCtx, db, &row, "本地下载保存目录为空，无法落盘回传文件", true)
		}
		adapter, err := m.transferAdapterFactory(cfg)
		if err != nil {
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("初始化回传适配器失败: %v", err), true)
		}

		stageDir := m.stageDir(row.LocalSavePath, row.ID)
		_ = os.RemoveAll(stageDir)
		if err := os.MkdirAll(stageDir, 0755); err != nil {
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("创建本地暂存目录失败: %v", err), true)
		}

		txRes, err := adapter.Transfer(taskCtx, TransferRequest{
			TaskID:             row.ID,
			TorrentName:        row.TorrentName,
			RemoteSavePath:     row.RemoteSavePath,
			LocalStageDir:      stageDir,
			Files:              remoteFiles,
			BandwidthLimitKBps: cfg.BandwidthLimitKBps,
			OnProgress: func() func(int64, int64) {
				var lastWrite time.Time
				var lastBytes int64
				return func(transferredBytes int64, speedBps int64) {
					now := time.Now()
					finished := row.TotalBytes > 0 && transferredBytes >= row.TotalBytes
					if !finished && !lastWrite.IsZero() && now.Sub(lastWrite) < 1500*time.Millisecond && transferredBytes-lastBytes < 8<<20 {
						return
					}
					lastWrite = now
					lastBytes = transferredBytes
					_ = db.Model(&database.RelayTask{}).Where("id = ?", row.ID).Updates(map[string]any{
						"transferred_bytes":  transferredBytes,
						"transfer_speed_bps": speedBps,
					}).Error
				}
			}(),
		})
		if err != nil {
			m.cleanupStageDir(row.LocalSavePath, row.ID)
			if m.isTaskCancelled(db, row.ID) {
				return nil
			}
			// 回传失败绝不删除远程副本
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("回传远程文件失败（已保留远程副本）: %v", err), true)
		}

		if m.isTaskCancelled(db, row.ID) {
			m.cleanupStageDir(row.LocalSavePath, row.ID)
			return nil
		}

		row.TransferredBytes = txRes.TransferredBytes
		row.TransferSpeedBps = txRes.AverageSpeedBps
		if txRes.TotalBytes > 0 {
			row.TotalBytes = txRes.TotalBytes
		}
		row.State = StateVerifying
		row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
			At:      m.now(),
			State:   StateVerifying,
			Message: fmt.Sprintf("回传完成 (%d 字节)，开始文件大小与完整性校验", txRes.TransferredBytes),
		})
		if err := db.Save(&row).Error; err != nil {
			return err
		}
	}

	// Step 4: verifying -> completed
	if row.State == StateVerifying {
		if len(remoteFiles) == 0 {
			files, err := remoteQB.ListFiles(taskCtx, row.RemoteHash)
			if err != nil {
				m.cleanupStageDir(row.LocalSavePath, row.ID)
				return m.failTask(taskCtx, db, &row, fmt.Sprintf("校验阶段获取远程文件清单失败（已保留远程副本）: %v", err), true)
			}
			remoteFiles = files
		}

		stageDir := m.stageDir(row.LocalSavePath, row.ID)
		verifiedFiles, verifyErr := verifyStagedFiles(stageDir, remoteFiles)
		if verifyErr != nil {
			// 核心红线保护：大小/完整性校验失败绝不删除远程副本！
			m.cleanupStageDir(row.LocalSavePath, row.ID)
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("文件完整性校验失败（已保护并保留远程副本）: %v", verifyErr), true)
		}

		if m.isTaskCancelled(db, row.ID) {
			m.cleanupStageDir(row.LocalSavePath, row.ID)
			return nil
		}

		verifiedAt := m.now()
		row.VerifiedAt = &verifiedAt
		row.VerifiedFiles = len(verifiedFiles)

		// 1) 校验通过后，先移除本地僵死任务（deleteFiles=false 避免误删本地目标目录中既有文件），释放句柄
		if m.localDL != nil && row.LocalHash != "" && !row.LocalCleaned {
			if err := m.localDL.Delete(taskCtx, row.LocalHash, false); err != nil {
				row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
					At:      m.now(),
					State:   StateVerifying,
					Message: "清理本地僵死任务返回提示（继续落盘入库）",
					Detail:  err.Error(),
				})
			} else {
				row.LocalCleaned = true
			}
		}

		// 2) 将已校验文件从暂存目录原子落盘至本地下载目录
		installed, installErr := installVerifiedFiles(row.LocalSavePath, verifiedFiles)
		m.cleanupStageDir(row.LocalSavePath, row.ID)
		if installErr != nil {
			return m.failTask(taskCtx, db, &row, fmt.Sprintf("已校验文件落盘失败（已保留远程副本）: %v", installErr), false)
		}

		// 3) 绑定校验后的文件元数据并交由 Ani-Go 整理入库
		m.handoffToOrganizer(taskCtx, db, row, installed)

		// 4) 按热配置决定是否清理远程副本（仅在校验通过并落盘后执行）
		if cfg.CleanupRemoteAfterVerify && row.RemoteHash != "" {
			if err := remoteQB.DeleteTorrent(taskCtx, row.RemoteHash, true); err != nil {
				row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
					At:      m.now(),
					State:   StateVerifying,
					Message: "本地已校验落盘，但清理远程副本失败（请手动检查远程节点）",
					Detail:  err.Error(),
				})
			} else {
				row.RemoteCleaned = true
			}
		}

		completedAt := m.now()
		row.State = StateCompleted
		row.CompletedAt = &completedAt
		row.LastError = ""
		row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
			At:      completedAt,
			State:   StateCompleted,
			Message: fmt.Sprintf("中转校验与入库交接完成（文件=%d，远程已清理=%t，本地僵死任务已清理=%t）", row.VerifiedFiles, row.RemoteCleaned, row.LocalCleaned),
		})
		return db.Save(&row).Error
	}

	return nil
}

func (m *Manager) failTask(ctx context.Context, db *gorm.DB, row *database.RelayTask, reason string, resumeLocal bool) error {
	now := m.now()
	row.State = StateFailed
	row.LastError = reason
	row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
		At:      now,
		State:   StateFailed,
		Message: "中转流程失败",
		Detail:  reason,
	})
	if resumeLocal && m.localDL != nil && row.LocalHash != "" && !row.LocalCleaned {
		if err := m.localDL.Resume(ctx, row.LocalHash); err != nil {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateFailed,
				Message: "失败回退恢复本地任务警告",
				Detail:  err.Error(),
			})
		} else {
			row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
				At:      m.now(),
				State:   StateFailed,
				Message: "已回退恢复本地下载任务",
			})
		}
	}
	_ = db.Save(row).Error
	return errors.New(reason)
}

func (m *Manager) stageDir(localSavePath string, taskID uint) string {
	return filepath.Join(localSavePath, stagingParentDirName, fmt.Sprintf("task-%d", taskID))
}

func (m *Manager) cleanupStageDir(localSavePath string, taskID uint) {
	if strings.TrimSpace(localSavePath) == "" {
		return
	}
	_ = os.RemoveAll(m.stageDir(localSavePath, taskID))
	_ = os.Remove(filepath.Join(localSavePath, stagingParentDirName))
}

type verifiedStageFile struct {
	RelPath      string
	StagePath    string
	ExpectedSize int64
	ActualSize   int64
}

func verifyStagedFiles(stageDir string, expected []TransferFile) ([]verifiedStageFile, error) {
	if len(expected) == 0 {
		return nil, errors.New("待校验文件清单为空")
	}
	verified := make([]verifiedStageFile, 0, len(expected))
	var expectedTotal, actualTotal int64
	for _, f := range expected {
		if f.Size <= 0 {
			return nil, fmt.Errorf("文件 %s 期望大小异常: %d", f.RelPath, f.Size)
		}
		stagePath, err := safeStagePath(stageDir, f.RelPath)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(stagePath)
		if err != nil {
			return nil, fmt.Errorf("缺少已回传文件 %s: %w", f.RelPath, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("回传文件 %s 不是普通文件 (%s)", f.RelPath, info.Mode().Type())
		}
		if info.Size() != f.Size {
			return nil, fmt.Errorf("文件大小校验失败: %s 期望 %d 字节，实际 %d 字节", f.RelPath, f.Size, info.Size())
		}
		expectedTotal += f.Size
		actualTotal += info.Size()
		verified = append(verified, verifiedStageFile{
			RelPath:      normalizeRelPath(f.RelPath),
			StagePath:    stagePath,
			ExpectedSize: f.Size,
			ActualSize:   info.Size(),
		})
	}
	if actualTotal != expectedTotal || actualTotal <= 0 {
		return nil, fmt.Errorf("总字节数校验不一致: 期望 %d，实际 %d", expectedTotal, actualTotal)
	}
	return verified, nil
}

type installedFile struct {
	RelPath   string
	FinalPath string
	Size      int64
	ModTime   int64
}

func installVerifiedFiles(localSavePath string, verified []verifiedStageFile) ([]installedFile, error) {
	if err := os.MkdirAll(localSavePath, 0755); err != nil {
		return nil, err
	}
	installed := make([]installedFile, 0, len(verified))
	for _, vf := range verified {
		destPath, err := safeStagePath(localSavePath, vf.RelPath)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return nil, err
		}
		// 清理可能残留的 qBittorrent 未完成后缀文件
		_ = os.Remove(destPath + ".!qB")
		if err := moveFileAtomically(vf.StagePath, destPath); err != nil {
			return nil, fmt.Errorf("移动 %s 至下载目录失败: %w", vf.RelPath, err)
		}
		info, err := os.Lstat(destPath)
		if err != nil {
			return nil, err
		}
		installed = append(installed, installedFile{
			RelPath:   filepath.FromSlash(vf.RelPath),
			FinalPath: destPath,
			Size:      info.Size(),
			ModTime:   info.ModTime().UnixNano(),
		})
	}
	return installed, nil
}

func moveFileAtomically(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".anigo-relay.swap"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(src)
	return nil
}

func (m *Manager) handoffToOrganizer(ctx context.Context, db *gorm.DB, row database.RelayTask, installed []installedFile) {
	if db == nil {
		return
	}
	var episodes []database.Episode
	if row.LocalHash != "" {
		_ = db.Where("LOWER(torrent_hash) = ?", normalizeHash(row.LocalHash)).Find(&episodes).Error
	}
	if len(episodes) == 0 && row.EpisodeID > 0 {
		var ep database.Episode
		if err := db.First(&ep, row.EpisodeID).Error; err == nil {
			episodes = append(episodes, ep)
		}
	}

	var videos []installedFile
	for _, f := range installed {
		if core.IsVideoFile(f.FinalPath) {
			videos = append(videos, f)
		}
	}

	now := m.now()
	for _, ep := range episodes {
		if ep.Status == "organized" {
			continue
		}
		updates := map[string]any{
			"status":               "downloaded",
			"download_finished_at": now,
		}
		var bound *installedFile
		if ep.SourceFile != "" {
			for i := range installed {
				if installed[i].RelPath == filepath.FromSlash(normalizeRelPath(ep.SourceFile)) {
					bound = &installed[i]
					break
				}
			}
		} else if len(videos) == 1 {
			bound = &videos[0]
		} else if len(videos) > 0 && len(episodes) == 1 {
			bound = &videos[0]
		}
		if bound != nil {
			updates["download_root"] = row.LocalSavePath
			updates["source_file"] = bound.RelPath
			updates["file_size"] = bound.Size
			updates["source_mod_time"] = bound.ModTime
		}
		if err := db.Model(&database.Episode{}).Where("id = ?", ep.ID).Updates(updates).Error; err != nil {
			log.Printf("⚠️ [RemoteRelay] 更新剧集 %d 入库状态失败: %v", ep.ID, err)
			continue
		}

		if m.bus != nil {
			var animeTitle string
			if ep.SubscriptionID > 0 {
				var sub database.Subscription
				if err := db.Select("title_cn").First(&sub, ep.SubscriptionID).Error; err == nil {
					animeTitle = sub.TitleCN
				}
			}
			m.bus.Publish(core.Event{
				Type: core.EventDownloadCompleted,
				Payload: map[string]any{
					"episode_id":  ep.ID,
					"title":       ep.Title,
					"anime_title": animeTitle,
					"episode":     ep.Number,
					"hash":        row.LocalHash,
					"size":        row.TotalBytes,
					"relayed":     true,
				},
				Time: now,
			})
		}
	}

	if m.onCompleted != nil {
		m.onCompleted(ctx)
	}
}
