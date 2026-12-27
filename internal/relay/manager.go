package relay

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
)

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
		cfg, cfgErr := LoadConfig(db)
		if cfgErr != nil {
			log.Printf("⚠️ [RemoteRelay] 取消任务 #%d 时读取配置失败，跳过远程清理: %v", row.ID, cfgErr)
		} else if cfg.RemoteQBURL != "" {
			remoteQB, qbErr := m.remoteQBFactory(cfg)
			if qbErr != nil {
				log.Printf("⚠️ [RemoteRelay] 取消任务 #%d 时构造远程 qB 客户端失败: %v", row.ID, qbErr)
			} else if delErr := remoteQB.DeleteTorrent(ctx, row.RemoteHash, true); delErr != nil {
				log.Printf("⚠️ [RemoteRelay] 取消任务 #%d 时清理远程副本失败: %v", row.ID, delErr)
			} else {
				row.RemoteCleaned = true
				row.TimelineJSON = appendTimelineEntry(row.TimelineJSON, TimelineEntry{
					At:      m.now(),
					State:   StateCancelled,
					Message: "已清理远程节点中转任务",
				})
			}
		}
	}

	if err := db.Save(&row).Error; err != nil {
		log.Printf("⚠️ [RemoteRelay] 保存任务 #%d 取消后时间线失败: %v", row.ID, err)
	}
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
		if remoteQB, qbErr := m.remoteQBFactory(cfg); qbErr == nil {
			if _, getErr := remoteQB.GetTorrent(ctx, row.RemoteHash); getErr == nil {
				// 远程副本仍存在：先暂停本地任务（尽力）再直接进入远程轮询/回传阶段，避免重复下载
				if m.localDL != nil && row.LocalHash != "" && !row.LocalCleaned {
					if pauseErr := m.localDL.Pause(ctx, row.LocalHash); pauseErr != nil {
						log.Printf("⚠️ [RemoteRelay] 重试任务 #%d 接续远程副本前暂停本地任务失败: %v", row.ID, pauseErr)
					}
				}
				nextState = StateDispatchedRemote
				resumeMsg = "手动触发重试，检测到远程副本仍存在，将直接接续拉取与校验"
			}
		} else {
			log.Printf("⚠️ [RemoteRelay] 重试任务 #%d 检查远程副本时初始化客户端失败: %v", row.ID, qbErr)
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
// 慢种判定与查询辅助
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
		log.Printf("⚠️ [RemoteRelay] 预加载剧集哈希映射失败: %v", err)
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
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Printf("⚠️ [RemoteRelay] 从剧集表查询种子源失败 (hash=%s): %v", norm, err)
		}
		if magnetURL == "" && torrentURL == "" {
			var rec database.DownloadRecord
			if err := db.Where("LOWER(torrent_hash) = ?", norm).First(&rec).Error; err == nil {
				torrentURL = strings.TrimSpace(rec.TorrentURL)
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				log.Printf("⚠️ [RemoteRelay] 从下载记录表查询种子源失败 (hash=%s): %v", norm, err)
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
