// Package downloader 实现各下载客户端的 Downloader 接口
// qBittorrent 客户端通过 Web API 与 qBittorrent 服务交互
package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

// ============================================================
// QBittorrent 客户端
// ============================================================

const (
	defaultQBListAttemptTimeout   = 20 * time.Second
	defaultQBListRetryBackoff     = 2 * time.Second
	defaultQBListTimeoutThreshold = 2
	defaultQBListCooldown         = 20 * time.Second
	defaultQBListMaxCooldown      = 2 * time.Minute
	defaultQBListRefusedCooldown  = 2 * time.Minute
	defaultQBListRefusedMaxCooldown = 5 * time.Minute
	defaultQBListCacheTTL         = 3 * time.Second
	defaultQBTransferCacheTTL     = 5 * time.Second
	defaultQBLoginAttemptTimeout  = 7 * time.Second
	defaultQBLoginFailThreshold   = 3
	defaultQBLoginBaseCooldown    = 30 * time.Second
	defaultQBLoginMaxCooldown     = 5 * time.Minute
	defaultQBSessionRebuildWindow = 10 * time.Minute
)

// ErrQBLoginCooldown 表示 qBittorrent 登录阶段因连续超时处于冷却熔断窗口
var ErrQBLoginCooldown = errors.New("qBittorrent 登录冷却熔断")

// ErrQBListCooldown 表示 qBittorrent 列表阶段因连续超时处于冷却熔断窗口
var ErrQBListCooldown = errors.New("qBittorrent 列表拉取冷却熔断")

type QBittorrent struct {
	httpClient           *http.Client
	host                 string
	username             string
	password             string
	category             string
	loginMu              sync.Mutex
	loggedIn                  bool
	lastLogin                 time.Time
	sessionGen                uint64 // 登录时间可能相同，用代次区分不同会话
	lastLoginInvalidated      bool
	lastInvalidateReason      string
	lastRoutineLoginLog       time.Time
	sessionRebuildWindow      time.Duration
	sessionRebuildWindowStart time.Time
	sessionRebuildSuppressed  int
	sessionRebuildCount       uint64
	retryCount           int
	listAttemptTimeout   time.Duration
	listRetryBackoff     time.Duration
	listMu               sync.Mutex
	listTimeoutThreshold int
	listCooldownDuration time.Duration
	listNowFunc          func() time.Time
	listConsecTimeouts   int
	listCooldownUntil    time.Time
	listCooldownSkip     uint64
	listCacheTTL         time.Duration
	listCacheTasks       []core.DownloadTask
	listCacheExpiresAt   time.Time
	listCacheGen         uint64
	listInflight         *qbListFlight
	transferMu             sync.Mutex
	transferCacheTTL       time.Duration
	transferCacheSnap      core.QBTransferSnapshot
	transferCacheExpiresAt time.Time
	transferCacheGen       uint64
	transferInflight       *qbTransferFlight
	loginAttemptTimeout  time.Duration
	loginFailThreshold   int
	loginBaseCooldown    time.Duration
	loginMaxCooldown     time.Duration
	loginNowFunc         func() time.Time
	loginConsecFails     int
	loginCooldownUntil    time.Time
	loginCooldownSkip     uint64
	loginCooldownLevel    int
	hasSuccessfulLogin    bool
	coldStartGrace        time.Duration
	coldStartStartedAt    time.Time
	coldStartRefusedCount int
}

// SetColdStartGrace 配置冷启动连接被拒绝缓冲窗口：首次成功登录前，瞬态 connection refused 暂缓触发长熔断。
func (q *QBittorrent) SetColdStartGrace(d time.Duration) {
	q.loginMu.Lock()
	defer q.loginMu.Unlock()
	q.coldStartGrace = d
	if d > 0 {
		q.coldStartStartedAt = q.loginNow()
	} else {
		q.coldStartStartedAt = time.Time{}
	}
	q.coldStartRefusedCount = 0
}

// NewQBittorrent 创建 qBittorrent 下载器实例
func NewQBittorrent(host, username, password, category string) *QBittorrent {
	jar, _ := cookiejar.New(nil)
	client := httpx.NewHTTP1(30*time.Second, 15*time.Second)
	client.Jar = jar
	return &QBittorrent{
		httpClient: client,
		host:       strings.TrimRight(host, "/"),
		username:   username,
		password:   password,
		category:   category,
	}
}

func (q *QBittorrent) Name() string { return "qBittorrent" }

// Category 返回当前 qBittorrent 客户端配置的默认分类
func (q *QBittorrent) Category() string { return strings.TrimSpace(q.category) }

// GetAppVersion 获取 qBittorrent 版本字符串
func (q *QBittorrent) GetAppVersion(ctx context.Context) (string, error) {
	resp, err := q.getWithSession(ctx, "/api/v2/app/version")
	if err != nil {
		return "", fmt.Errorf("查询 qBittorrent 版本失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("查询 qBittorrent 版本返回状态码: %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		return "", fmt.Errorf("读取 qBittorrent 版本响应失败: %w", err)
	}
	return strings.TrimSpace(string(body)), nil
}

type qbTransferFlight struct {
	done chan struct{}
	snap core.QBTransferSnapshot
	err  error
}

func cloneQBTransferSnapshot(src core.QBTransferSnapshot) core.QBTransferSnapshot {
	out := src
	if src.FreeSpaceBytes != nil {
		v := *src.FreeSpaceBytes
		out.FreeSpaceBytes = &v
	}
	return out
}

func (q *QBittorrent) transferCacheTTLDuration() time.Duration {
	if q.transferCacheTTL > 0 {
		return q.transferCacheTTL
	}
	return defaultQBTransferCacheTTL
}

func (q *QBittorrent) invalidateTransferCache() {
	q.transferMu.Lock()
	q.transferCacheGen++
	q.transferCacheExpiresAt = time.Time{}
	q.transferCacheSnap = core.QBTransferSnapshot{}
	q.transferMu.Unlock()
}

// GetTransferSnapshotFresh 绕过短周期快照缓存，直接拉取实时 qBittorrent 传输状态（用于破坏性清理前连通性校验）
func (q *QBittorrent) GetTransferSnapshotFresh(ctx context.Context) (core.QBTransferSnapshot, error) {
	q.invalidateTransferCache()
	return q.GetTransferSnapshot(ctx)
}

// GetTransferSnapshot 获取 qBittorrent 连通性、实时速率、DHT 节点及剩余磁盘空间（短 TTL 快照缓存 + singleflight 并发合并）
func (q *QBittorrent) GetTransferSnapshot(ctx context.Context) (core.QBTransferSnapshot, error) {
	parentCtx := ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	q.transferMu.Lock()
	now := q.listNow()
	if !q.transferCacheExpiresAt.IsZero() && now.Before(q.transferCacheExpiresAt) {
		cached := cloneQBTransferSnapshot(q.transferCacheSnap)
		q.transferMu.Unlock()
		return cached, nil
	}
	if flight := q.transferInflight; flight != nil {
		q.transferMu.Unlock()
		select {
		case <-flight.done:
			if flight.err != nil {
				return flight.snap, flight.err
			}
			return cloneQBTransferSnapshot(flight.snap), nil
		case <-parentCtx.Done():
			return core.QBTransferSnapshot{ConnectionStatus: "unknown"}, fmt.Errorf("查询 qBittorrent 传输状态失败: %w", parentCtx.Err())
		}
	}
	flight := &qbTransferFlight{done: make(chan struct{})}
	gen := q.transferCacheGen
	q.transferInflight = flight
	q.transferMu.Unlock()

	snap, err := q.fetchTransferSnapshotUncached(parentCtx)

	q.transferMu.Lock()
	flight.snap = cloneQBTransferSnapshot(snap)
	flight.err = err
	if err == nil && q.transferCacheGen == gen {
		q.transferCacheSnap = cloneQBTransferSnapshot(snap)
		q.transferCacheExpiresAt = q.listNow().Add(q.transferCacheTTLDuration())
	}
	q.transferInflight = nil
	close(flight.done)
	q.transferMu.Unlock()

	if err != nil {
		return snap, err
	}
	return cloneQBTransferSnapshot(snap), nil
}

func (q *QBittorrent) fetchTransferSnapshotUncached(ctx context.Context) (core.QBTransferSnapshot, error) {
	snap := core.QBTransferSnapshot{ConnectionStatus: "unknown"}
	resp, err := q.getWithSession(ctx, "/api/v2/transfer/info")
	if err != nil {
		return snap, fmt.Errorf("查询 qBittorrent 传输状态失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return snap, fmt.Errorf("查询 qBittorrent 传输状态返回状态码: %d", resp.StatusCode)
	}
	var payload struct {
		ConnectionStatus string `json:"connection_status"`
		DHTNodes         int    `json:"dht_nodes"`
		DLInfoSpeed      int64  `json:"dl_info_speed"`
		UPInfoSpeed      int64  `json:"up_info_speed"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&payload); err != nil {
		return snap, fmt.Errorf("解析 qBittorrent 传输状态失败: %w", err)
	}
	if status := strings.TrimSpace(payload.ConnectionStatus); status != "" {
		snap.ConnectionStatus = strings.ToLower(status)
	}
	snap.DHTNodes = payload.DHTNodes
	snap.DownloadSpeed = payload.DLInfoSpeed
	snap.UploadSpeed = payload.UPInfoSpeed

	// 尽力读取 qB 报告的剩余磁盘空间（适用于 Ani-Go 未挂载 qB 下载目录的场景）
	mainResp, mainErr := q.getWithSession(ctx, "/api/v2/sync/maindata?rid=0")
	if mainErr == nil {
		defer mainResp.Body.Close()
		if mainResp.StatusCode == http.StatusOK {
			var mainPayload struct {
				ServerState struct {
					FreeSpaceOnDisk *int64 `json:"free_space_on_disk"`
				} `json:"server_state"`
			}
			if err := json.NewDecoder(io.LimitReader(mainResp.Body, 8*1024*1024)).Decode(&mainPayload); err == nil {
				if mainPayload.ServerState.FreeSpaceOnDisk != nil && *mainPayload.ServerState.FreeSpaceOnDisk >= 0 {
					free := *mainPayload.ServerState.FreeSpaceOnDisk
					snap.FreeSpaceBytes = &free
				}
			}
		}
	}
	return snap, nil
}

type qbStageError struct {
	stage string
	err   error
}

func (e *qbStageError) Error() string { return e.err.Error() }
func (e *qbStageError) Unwrap() error { return e.err }

func qbErrorStage(err error, fallback string) string {
	var se *qbStageError
	if errors.As(err, &se) && se.stage != "" {
		return se.stage
	}
	return fallback
}

func (q *QBittorrent) loginNow() time.Time {
	if q.loginNowFunc != nil {
		return q.loginNowFunc()
	}
	return time.Now()
}

func (q *QBittorrent) loginAttemptTimeoutDuration() time.Duration {
	if q.loginAttemptTimeout > 0 {
		return q.loginAttemptTimeout
	}
	return defaultQBLoginAttemptTimeout
}

func (q *QBittorrent) loginFailThresholdCount() int {
	if q.loginFailThreshold > 0 {
		return q.loginFailThreshold
	}
	return defaultQBLoginFailThreshold
}

func (q *QBittorrent) loginBaseCooldownDuration() time.Duration {
	if q.loginBaseCooldown > 0 {
		return q.loginBaseCooldown
	}
	return defaultQBLoginBaseCooldown
}

func (q *QBittorrent) loginMaxCooldownDuration() time.Duration {
	if q.loginMaxCooldown > 0 {
		return q.loginMaxCooldown
	}
	return defaultQBLoginMaxCooldown
}

func isQBLoginTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded")
}

func isQBConnectionRefusedError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "connection refused")
}

func classifyQBTransientFailureLabel(err error, stage string) string {
	isLogin := stage == "login"
	switch {
	case isQBConnectionRefusedError(err):
		if isLogin {
			return "登录连接被拒绝"
		}
		return "列表拉取连接被拒绝"
	case isQBLoginTimeoutError(err):
		if isLogin {
			return "登录超时"
		}
		return "列表拉取超时"
	default:
		if isLogin {
			return "登录连接异常"
		}
		return "列表拉取连接异常"
	}
}

func isQBTransientFailureError(err error) bool {
	if isQBLoginTimeoutError(err) {
		return true
	}
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "eof")
}

func isQBStaleConnError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "eof") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "connection refused")
}

func (q *QBittorrent) isInLoginCooldown() bool {
	q.loginMu.Lock()
	defer q.loginMu.Unlock()
	return !q.loginCooldownUntil.IsZero() && q.loginNow().Before(q.loginCooldownUntil)
}

func (q *QBittorrent) checkLoginCooldownLocked(now time.Time) error {
	if q.loginCooldownUntil.IsZero() {
		return nil
	}
	if now.Before(q.loginCooldownUntil) {
		q.loginCooldownSkip++
		rem := q.loginCooldownUntil.Sub(now)
		return &qbStageError{
			stage: "login",
			err:   fmt.Errorf("%w (stage=login, 剩余 %s, 已跳过 %d 次)", ErrQBLoginCooldown, rem.Round(time.Second), q.loginCooldownSkip),
		}
	}
	if q.loginCooldownSkip > 0 {
		log.Printf("ℹ️ [qBittorrent] stage=login 冷却熔断窗口结束，期间共跳过 %d 次登录请求", q.loginCooldownSkip)
	}
	q.loginCooldownUntil = time.Time{}
	q.loginCooldownSkip = 0
	return nil
}

func (q *QBittorrent) recordLoginFailureLocked(now time.Time, err error) {
	if !isQBTransientFailureError(err) {
		return
	}
	// 冷启动缓冲期内首次连接尚未建立，瞬态 connection refused 仅记录轻量缓冲日志，避免误触发长熔断
	if !q.hasSuccessfulLogin && q.coldStartGrace > 0 && isQBConnectionRefusedError(err) {
		if q.coldStartStartedAt.IsZero() {
			q.coldStartStartedAt = now
		}
		if elapsed := now.Sub(q.coldStartStartedAt); elapsed >= 0 && elapsed < q.coldStartGrace {
			q.coldStartRefusedCount++
			rem := (q.coldStartGrace - elapsed).Round(time.Second)
			if q.coldStartRefusedCount == 1 {
				log.Printf("ℹ️ [qBittorrent] 冷启动缓冲期连接被拒绝 (stage=login, 剩余缓冲 %s)，暂缓触发长熔断", rem)
			}
			return
		}
	}
	q.loginConsecFails++
	threshold := q.loginFailThresholdCount()
	if q.loginConsecFails < threshold {
		return
	}
	base := q.loginBaseCooldownDuration()
	maxCD := q.loginMaxCooldownDuration()
	cd := base
	for i := 0; i < q.loginCooldownLevel && cd < maxCD; i++ {
		cd *= 2
	}
	if cd > maxCD {
		cd = maxCD
	}
	q.loginCooldownUntil = now.Add(cd)
	if cd < maxCD {
		q.loginCooldownLevel++
	}
	q.loginCooldownSkip = 0
	log.Printf("⚠️ [qBittorrent] 连续 %d 次%s (stage=login)，已进入冷却熔断 %s: %s", q.loginConsecFails, classifyQBTransientFailureLabel(err, "login"), cd, redactQBTransportError(err))
}

func (q *QBittorrent) recordLoginSuccessLocked() {
	if q.loginCooldownSkip > 0 {
		log.Printf("ℹ️ [qBittorrent] stage=login 恢复正常，此前冷却期间共跳过 %d 次登录请求", q.loginCooldownSkip)
	}
	q.hasSuccessfulLogin = true
	q.coldStartRefusedCount = 0
	q.loginConsecFails = 0
	q.loginCooldownUntil = time.Time{}
	q.loginCooldownSkip = 0
	q.loginCooldownLevel = 0
}

// login 登录 qBittorrent Web UI，获取会话 Cookie（独立短超时 + 连续超时指数退避冷却熔断）
func (q *QBittorrent) login(ctx context.Context) error {
	q.loginMu.Lock()
	defer q.loginMu.Unlock()

	// 双重检查锁定：若已有并发协程刚刚成功完成登录且尚未过期，直接复用已建立的会话
	if q.loggedIn && time.Since(q.lastLogin) < 30*time.Minute {
		return nil
	}

	now := q.loginNow()
	if err := q.checkLoginCooldownLocked(now); err != nil {
		return err
	}

	parentCtx := ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	loginCtx, loginCancel := context.WithTimeout(parentCtx, q.loginAttemptTimeoutDuration())
	defer loginCancel()

	data := url.Values{}
	data.Set("username", q.username)
	data.Set("password", q.password)

	req, err := http.NewRequestWithContext(loginCtx, http.MethodPost,
		q.host+"/api/v2/auth/login", strings.NewReader(data.Encode()))
	if err != nil {
		return &qbStageError{stage: "login", err: fmt.Errorf("创建登录请求失败 (stage=login): %w", err)}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", q.host)
	req.Header.Set("Origin", q.host)

	resp, err := q.httpClient.Do(req)
	if err != nil {
		q.recordLoginFailureLocked(q.loginNow(), err)
		return &qbStageError{stage: "login", err: fmt.Errorf("登录请求失败 (stage=login): %w", err)}
	}
	defer resp.Body.Close()

	// qBittorrent 登录成功返回 204 No Content，也可能是 200 OK
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return &qbStageError{stage: "login", err: fmt.Errorf("登录失败 (stage=login, 状态码 %d): %s", resp.StatusCode, string(body))}
	}

	// Web API 在凭据无效时也会返回 HTTP 200，正文为 Fails.。
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return &qbStageError{stage: "login", err: fmt.Errorf("读取登录响应失败 (stage=login): %w", err)}
	}
	if strings.TrimSpace(string(body)) == "Fails." {
		return &qbStageError{stage: "login", err: errors.New("qBittorrent 拒绝了登录凭据 (stage=login)")}
	}

	hadFailure := q.loginConsecFails > 0 || q.loginCooldownSkip > 0
	reason := q.classifyLoginReasonLocked(hadFailure)
	invalidateReason := q.lastInvalidateReason
	q.recordLoginSuccessLocked()
	q.loggedIn = true
	q.lastLogin = time.Now()
	q.lastLoginInvalidated = false
	q.lastInvalidateReason = ""
	q.sessionGen++
	q.logLoginSuccessLocked(reason, invalidateReason, q.loginNow())
	return nil
}

func (q *QBittorrent) sessionRebuildWindowDuration() time.Duration {
	if q.sessionRebuildWindow > 0 {
		return q.sessionRebuildWindow
	}
	return defaultQBSessionRebuildWindow
}

func (q *QBittorrent) invalidateLogin(session uint64, stage string, statusCode int) {
	q.loginMu.Lock()
	defer q.loginMu.Unlock()
	if q.sessionGen != session {
		return
	}
	q.loggedIn = false
	q.lastLoginInvalidated = true
	stage = strings.TrimSpace(stage)
	if stage == "" {
		stage = "unknown"
	}
	if statusCode > 0 {
		q.lastInvalidateReason = fmt.Sprintf("stage=%s status=%d", stage, statusCode)
	} else {
		q.lastInvalidateReason = fmt.Sprintf("stage=%s", stage)
	}
}

func (q *QBittorrent) logLoginSuccessLocked(reason, invalidateReason string, now time.Time) {
	if reason == "Session 失效重建" {
		q.sessionRebuildCount++
		window := q.sessionRebuildWindowDuration()
		if q.sessionRebuildWindowStart.IsZero() || now.Sub(q.sessionRebuildWindowStart) >= window {
			suppressed := q.sessionRebuildSuppressed
			q.sessionRebuildWindowStart = now
			q.sessionRebuildSuppressed = 0
			trigger := invalidateReason
			if trigger == "" {
				trigger = "stage=unknown"
			}
			if suppressed > 0 {
				log.Printf("✅ qBittorrent 登录成功 (原因: %s, %s, 此前窗口折叠 %d 次, session=%d)", reason, trigger, suppressed, q.sessionGen)
			} else {
				log.Printf("✅ qBittorrent 登录成功 (原因: %s, %s, session=%d)", reason, trigger, q.sessionGen)
			}
			return
		}
		q.sessionRebuildSuppressed++
		return
	}
	if reason == "例行会话续期" && !q.lastRoutineLoginLog.IsZero() && now.Sub(q.lastRoutineLoginLog) < q.sessionRebuildWindowDuration() {
		return
	}
	if reason == "例行会话续期" {
		q.lastRoutineLoginLog = now
	}
	if q.sessionRebuildSuppressed > 0 {
		suppressed := q.sessionRebuildSuppressed
		q.sessionRebuildSuppressed = 0
		q.sessionRebuildWindowStart = time.Time{}
		log.Printf("✅ qBittorrent 登录成功 (原因: %s, 此前窗口折叠 %d 次 Session 重建, session=%d)", reason, suppressed, q.sessionGen)
		return
	}
	log.Printf("✅ qBittorrent 登录成功 (原因: %s, session=%d)", reason, q.sessionGen)
}

func (q *QBittorrent) classifyLoginReasonLocked(hadFailure bool) string {
	switch {
	case hadFailure:
		return "故障恢复"
	case q.sessionGen == 0:
		return "首次登录"
	case q.lastLoginInvalidated:
		return "Session 失效重建"
	default:
		return "例行会话续期"
	}
}

// Add 添加种子到 qBittorrent
func (q *QBittorrent) Add(ctx context.Context, item core.TorrentItem, savePath string) error {
	// 磁盘空间熔断保护：在向下载器投递前执行熔断检查
	if err := CheckDiskSpaceGuard(savePath); err != nil {
		return err
	}
	return q.addWithRetry(ctx, item, savePath, 0)
}

func (q *QBittorrent) addWithRetry(ctx context.Context, item core.TorrentItem, savePath string, attempt int) error {
	if attempt > 1 {
		return fmt.Errorf("添加种子重试次数超限: %s", item.Title)
	}

	if err := q.ensureLogin(ctx); err != nil {
		return err
	}

	data := url.Values{}
	// 优先使用磁力链接，否则使用 torrent URL
	if item.MagnetURL != "" {
		data.Set("urls", item.MagnetURL)
	} else {
		data.Set("urls", item.URL)
	}
	if savePath != "" {
		data.Set("savepath", savePath)
		data.Set("autoTMM", "false")
	}
	data.Set("category", q.category)
	// 构建标签: ani-go + 字幕组 + 分辨率
	tags := []string{"ani-go"}
	if item.TrackingTag != "" {
		tags = append(tags, item.TrackingTag)
	}
	if item.GroupName != "" {
		tags = append(tags, item.GroupName)
	}
	if item.Resolution != "" {
		tags = append(tags, item.Resolution)
	}
	// qBittorrent API 使用逗号分隔标签（分号在 v4.3.4 之后也支持，但 v5.x 建议用逗号或数组）
	data.Set("tags", strings.Join(tags, ","))
	data.Set("paused", "false")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		q.host+"/api/v2/torrents/add", strings.NewReader(data.Encode()))
	if err != nil {
		return fmt.Errorf("创建添加种子请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", q.host)
	req.Header.Set("Origin", q.host)

	q.loginMu.Lock()
	session := q.sessionGen
	q.loginMu.Unlock()

	resp, err := q.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("添加种子请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	log.Printf("📥 添加种子响应: 状态码=%d, body=%s", resp.StatusCode, string(body))

	// qBittorrent API: 200 OK = 成功（但正文为 "Fails." 表示业务拒绝）；201 Created = 成功；202 Accepted = 已接受（待处理）；204 No Content = 成功（无返回体）；403/401 = 未认证；409 = 已存在（幂等）；非瞬态 4xx 直接报错不重试；其他均视为需重试
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		if resp.StatusCode == http.StatusOK && strings.EqualFold(strings.TrimSpace(string(body)), "Fails.") {
			return fmt.Errorf("qBittorrent 拒绝添加种子 (%s): %s", item.Title, strings.TrimSpace(string(body)))
		}
		q.invalidateListCache()
		log.Printf("📥 已添加下载: %s", item.Title)
		return nil
	}

	// 409 = 已存在，也算成功（幂等）
	if resp.StatusCode == http.StatusConflict {
		log.Printf("📥 种子已存在，跳过: %s", item.Title)
		return nil
	}

	// 非瞬态 4xx（如 400 Bad Request / 415 Unsupported Media Type）直接返回错误，不再盲目重试
	if resp.StatusCode >= 400 && resp.StatusCode < 500 &&
		resp.StatusCode != http.StatusUnauthorized &&
		resp.StatusCode != http.StatusForbidden &&
		resp.StatusCode != http.StatusRequestTimeout &&
		resp.StatusCode != http.StatusTooManyRequests {
		return fmt.Errorf("添加种子失败 (状态码 %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		log.Printf("⚠️ 认证失败 (状态码 %d)，重新登录重试", resp.StatusCode)
	} else {
		log.Printf("⚠️ 添加种子返回异常状态码 %d，尝试重新登录重试", resp.StatusCode)
	}

	// 仅在 401/403 且当前代次仍与发起请求时一致时失效旧会话，避免并发竞态或瞬态 5xx 误清 Cookie
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		q.invalidateLogin(session, "add", resp.StatusCode)
		if loginErr := q.login(ctx); loginErr != nil {
			return fmt.Errorf("重新登录失败: %w", loginErr)
		}
	}

	// 重试添加
	log.Printf("🔄 重试添加种子 (%d/1): %s", attempt+1, item.Title)
	return q.addWithRetry(ctx, item, savePath, attempt+1)
}

func isTransientQBListError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "eof") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "broken pipe")
}

func (q *QBittorrent) listAttemptTimeoutDuration() time.Duration {
	if q.listAttemptTimeout > 0 {
		return q.listAttemptTimeout
	}
	return defaultQBListAttemptTimeout
}

func (q *QBittorrent) listRetryBackoffDuration() time.Duration {
	if q.listRetryBackoff > 0 {
		return q.listRetryBackoff
	}
	return defaultQBListRetryBackoff
}

func (q *QBittorrent) listNow() time.Time {
	if q.listNowFunc != nil {
		return q.listNowFunc()
	}
	return time.Now()
}

func (q *QBittorrent) listTimeoutThresholdCount() int {
	if q.listTimeoutThreshold > 0 {
		return q.listTimeoutThreshold
	}
	return defaultQBListTimeoutThreshold
}

func (q *QBittorrent) listCooldownWindow() time.Duration {
	if q.listCooldownDuration > 0 {
		return q.listCooldownDuration
	}
	return defaultQBListCooldown
}

func isQBListTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded")
}

type qbListFlight struct {
	done  chan struct{}
	tasks []core.DownloadTask
	err   error
}

type qbCooldownError struct {
	base      error
	remaining time.Duration
	msg       string
}

func (e *qbCooldownError) Error() string { return e.msg }
func (e *qbCooldownError) Unwrap() error { return e.base }

// ListCooldownRemaining 返回当前列表熔断剩余时间（未处于熔断时返回 0）
func (q *QBittorrent) ListCooldownRemaining() time.Duration {
	q.listMu.Lock()
	defer q.listMu.Unlock()
	if q.listCooldownUntil.IsZero() {
		return 0
	}
	now := q.listNow()
	if !now.Before(q.listCooldownUntil) {
		return 0
	}
	return q.listCooldownUntil.Sub(now)
}

// CooldownRemainingSeconds 从错误或下载器实例中提取冷却熔断剩余秒数（向上取整）
func CooldownRemainingSeconds(err error, dl core.Downloader) int {
	var ce *qbCooldownError
	if errors.As(err, &ce) && ce.remaining > 0 {
		secs := int((ce.remaining + time.Second - 1) / time.Second)
		if secs < 1 {
			return 1
		}
		return secs
	}
	if dyn, ok := dl.(*DynamicDownloader); ok {
		dl = dyn.GetCurrent()
	}
	if qb, ok := dl.(*QBittorrent); ok {
		if rem := qb.ListCooldownRemaining(); rem > 0 {
			secs := int((rem + time.Second - 1) / time.Second)
			if secs < 1 {
				return 1
			}
			return secs
		}
	}
	return 0
}

func (q *QBittorrent) listCacheTTLDuration() time.Duration {
	if q.listCacheTTL > 0 {
		return q.listCacheTTL
	}
	return defaultQBListCacheTTL
}

func (q *QBittorrent) invalidateListCache() {
	q.listMu.Lock()
	q.listCacheGen++
	q.listCacheExpiresAt = time.Time{}
	q.listCacheTasks = nil
	q.listMu.Unlock()
	q.invalidateTransferCache()
}

func cloneDownloadTasks(src []core.DownloadTask) []core.DownloadTask {
	if src == nil {
		return nil
	}
	dst := make([]core.DownloadTask, len(src))
	copy(dst, src)
	return dst
}

func (q *QBittorrent) checkListCooldownLocked() error {
	if q.listCooldownUntil.IsZero() {
		return nil
	}
	now := q.listNow()
	if now.Before(q.listCooldownUntil) {
		q.listCooldownSkip++
		rem := q.listCooldownUntil.Sub(now)
		return &qbStageError{
			stage: "list",
			err: &qbCooldownError{
				base:      ErrQBListCooldown,
				remaining: rem,
				msg:       fmt.Sprintf("%s (stage=list, 剩余 %s, 已跳过 %d 次)", ErrQBListCooldown.Error(), rem.Round(time.Second), q.listCooldownSkip),
			},
		}
	}
	if q.listCooldownSkip > 0 {
		log.Printf("ℹ️ [qBittorrent] stage=list 冷却熔断窗口结束，期间共跳过 %d 次列表请求", q.listCooldownSkip)
	}
	q.listCooldownUntil = time.Time{}
	q.listCooldownSkip = 0
	return nil
}

func (q *QBittorrent) checkListCooldown() error {
	q.listMu.Lock()
	defer q.listMu.Unlock()
	return q.checkListCooldownLocked()
}

func (q *QBittorrent) recordListTimeout(err error) bool {
	if !isQBTransientFailureError(err) {
		return false
	}
	q.listMu.Lock()
	defer q.listMu.Unlock()

	q.listConsecTimeouts++
	threshold := q.listTimeoutThresholdCount()
	if q.listConsecTimeouts < threshold {
		return false
	}
	base := q.listCooldownWindow()
	maxCD := defaultQBListMaxCooldown
	if isQBConnectionRefusedError(err) && q.listCooldownDuration <= 0 {
		base = defaultQBListRefusedCooldown
		maxCD = defaultQBListRefusedMaxCooldown
	}
	strikes := q.listConsecTimeouts - threshold
	if strikes > 3 {
		strikes = 3
	}
	cd := base << strikes
	if q.listCooldownDuration > 0 && q.listCooldownDuration*8 < maxCD {
		maxCD = q.listCooldownDuration * 8
	}
	if cd > maxCD {
		cd = maxCD
	}
	alreadyCooling := !q.listCooldownUntil.IsZero() && q.listNow().Before(q.listCooldownUntil)
	q.listCooldownUntil = q.listNow().Add(cd)
	if !alreadyCooling {
		q.listCooldownSkip = 0
		log.Printf("⚠️ [qBittorrent] 连续 %d 次%s (stage=list)，已进入冷却熔断 %s: %s", q.listConsecTimeouts, classifyQBTransientFailureLabel(err, "list"), cd, classifyQBTransientFailureLabel(err, "list"))
	}
	return true
}

func (q *QBittorrent) recordListSuccess() {
	q.listMu.Lock()
	defer q.listMu.Unlock()

	if q.listCooldownSkip > 0 {
		log.Printf("ℹ️ [qBittorrent] stage=list 恢复正常，此前冷却期间共跳过 %d 次列表请求", q.listCooldownSkip)
	}
	q.listConsecTimeouts = 0
	q.listCooldownUntil = time.Time{}
	q.listCooldownSkip = 0
}

// List 获取所有下载任务列表（短 TTL 缓存 + 并发 singleflight 合并 + 单次尝试独立超时上限 + 瞬时网络抖动退避重试与连续超时冷却熔断）
func (q *QBittorrent) List(ctx context.Context) ([]core.DownloadTask, error) {
	parentCtx := ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	q.listMu.Lock()
	if err := q.checkListCooldownLocked(); err != nil {
		q.listMu.Unlock()
		return nil, fmt.Errorf("查询下载列表失败 (stage=list): %w", err)
	}
	now := q.listNow()
	if !q.listCacheExpiresAt.IsZero() && now.Before(q.listCacheExpiresAt) {
		cached := cloneDownloadTasks(q.listCacheTasks)
		q.listMu.Unlock()
		return cached, nil
	}
	if flight := q.listInflight; flight != nil {
		q.listMu.Unlock()
		select {
		case <-flight.done:
			if flight.err != nil {
				return nil, flight.err
			}
			return cloneDownloadTasks(flight.tasks), nil
		case <-parentCtx.Done():
			return nil, fmt.Errorf("查询下载列表失败 (stage=list): %w", parentCtx.Err())
		}
	}
	flight := &qbListFlight{done: make(chan struct{})}
	gen := q.listCacheGen
	q.listInflight = flight
	q.listMu.Unlock()

	tasks, err := q.fetchListUncached(parentCtx)

	q.listMu.Lock()
	flight.tasks = tasks
	flight.err = err
	if err == nil && q.listCacheGen == gen {
		q.listCacheTasks = cloneDownloadTasks(tasks)
		q.listCacheExpiresAt = q.listNow().Add(q.listCacheTTLDuration())
	}
	q.listInflight = nil
	close(flight.done)
	q.listMu.Unlock()

	if err != nil {
		return nil, err
	}
	return cloneDownloadTasks(tasks), nil
}

func (q *QBittorrent) fetchListUncached(parentCtx context.Context) ([]core.DownloadTask, error) {
	const maxAttempts = 2
	attemptTimeout := q.listAttemptTimeoutDuration()
	retryBackoff := q.listRetryBackoffDuration()
	var lastErr error
	lastStage := "list"
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		attemptCtx, attemptCancel := context.WithTimeout(parentCtx, attemptTimeout)
		resp, err := q.getWithSession(attemptCtx, "/api/v2/torrents/info")
		if err != nil {
			attemptCancel()
			lastErr = err
			lastStage = qbErrorStage(err, "list")
			if errors.Is(err, ErrQBLoginCooldown) {
				return nil, fmt.Errorf("查询下载列表失败 (stage=%s): %w", lastStage, lastErr)
			}
			inLoginCooldown := lastStage == "login" && q.isInLoginCooldown()
			if !inLoginCooldown && attempt < maxAttempts && parentCtx.Err() == nil && isTransientQBListError(err) {
				if isQBStaleConnError(err) && q.httpClient != nil {
					q.httpClient.CloseIdleConnections()
				}
				log.Printf("⚠️ [qBittorrent] 拉取列表发生瞬时异常 (stage=%s, attempt=%d/%d)，%s 后重试: %s", lastStage, attempt, maxAttempts, retryBackoff, redactQBTransportError(err))
				timer := time.NewTimer(retryBackoff)
				select {
				case <-parentCtx.Done():
					timer.Stop()
					return nil, fmt.Errorf("查询下载列表失败 (stage=%s): %w", lastStage, parentCtx.Err())
				case <-timer.C:
				}
				continue
			}
			enteredCooldown := false
			if lastStage == "list" && parentCtx.Err() == nil && isQBTransientFailureError(err) {
				// 整次 List() 所有尝试均失败后再记 1 次熔断计数，避免单次瞬断在一次调用内放大击穿阈值
				enteredCooldown = q.recordListTimeout(err)
			} else if inLoginCooldown {
				enteredCooldown = true
			}
			if enteredCooldown {
				cooldownErr := ErrQBListCooldown
				rem := time.Duration(0)
				if lastStage == "login" {
					cooldownErr = ErrQBLoginCooldown
				} else {
					rem = q.ListCooldownRemaining()
				}
				var wrapped error = cooldownErr
				if rem > 0 {
					wrapped = &qbCooldownError{
						base:      cooldownErr,
						remaining: rem,
						msg:       fmt.Sprintf("%s (stage=%s, 剩余 %s)", cooldownErr.Error(), lastStage, rem.Round(time.Second)),
					}
				}
				if attempt > 1 {
					return nil, fmt.Errorf("查询下载列表失败 (stage=%s，已重试 %d 次): %w: %w", lastStage, attempt-1, wrapped, lastErr)
				}
				return nil, fmt.Errorf("查询下载列表失败 (stage=%s): %w: %w", lastStage, wrapped, lastErr)
			}
			if attempt > 1 {
				return nil, fmt.Errorf("查询下载列表失败 (stage=%s，已重试 %d 次): %w", lastStage, attempt-1, lastErr)
			}
			return nil, fmt.Errorf("查询下载列表失败 (stage=%s): %w", lastStage, lastErr)
		}

		statusCode := resp.StatusCode
		var tasks []core.DownloadTask
		var parseErr error
		if statusCode == http.StatusOK {
			tasks, parseErr = parseQBittorrentList(resp.Body)
		} else {
			_, _ = io.Copy(io.Discard, resp.Body)
		}
		resp.Body.Close()
		attemptCancel()

		// 204 = 空列表，返回空数组
		if statusCode == http.StatusNoContent {
			q.recordListSuccess()
			return []core.DownloadTask{}, nil
		}
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
			log.Printf("⚠️ [qBittorrent] 会话重建重试后仍认证失败 (stage=auth, status=%d)，不计入列表超时冷却", statusCode)
			return nil, &qbStageError{
				stage: "auth",
				err:   fmt.Errorf("查询下载列表认证失败 (stage=auth, status=%d)", statusCode),
			}
		}
		if statusCode != http.StatusOK {
			return nil, fmt.Errorf("查询下载列表返回状态码: %d", statusCode)
		}
		if parseErr != nil {
			return nil, fmt.Errorf("解析下载列表失败: %w", parseErr)
		}
		q.recordListSuccess()
		return tasks, nil
	}
	return nil, fmt.Errorf("查询下载列表失败: %w", lastErr)
}

// GetStatus 获取指定种子状态
func (q *QBittorrent) GetStatus(ctx context.Context, hash string) (core.DownloadTask, error) {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return core.DownloadTask{}, fmt.Errorf("种子 hash 不能为空")
	}

	resp, err := q.getWithSession(ctx, "/api/v2/torrents/info?hashes="+url.QueryEscape(cleanHash))
	if err != nil {
		return core.DownloadTask{}, fmt.Errorf("查询种子状态失败: %w", err)
	}
	defer resp.Body.Close()

	// 204 = 空结果，种子不存在
	if resp.StatusCode == http.StatusNoContent {
		return core.DownloadTask{}, fmt.Errorf("种子未找到: %s", hash)
	}
	if resp.StatusCode != http.StatusOK {
		return core.DownloadTask{}, fmt.Errorf("查询种子状态返回状态码: %d", resp.StatusCode)
	}

	tasks, err := parseQBittorrentList(resp.Body)
	if err != nil {
		return core.DownloadTask{}, fmt.Errorf("解析种子状态失败: %w", err)
	}
	if len(tasks) == 0 {
		return core.DownloadTask{}, fmt.Errorf("种子未找到: %s", hash)
	}

	return tasks[0], nil
}

// Delete 删除下载任务
func (q *QBittorrent) Delete(ctx context.Context, hash string, deleteFiles bool) error {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return fmt.Errorf("种子 hash 不能为空")
	}

	data := url.Values{}
	data.Set("hashes", cleanHash)
	data.Set("deleteFiles", strconv.FormatBool(deleteFiles))

	resp, err := q.postFormWithSession(ctx, "/api/v2/torrents/delete", data)
	if err != nil {
		return fmt.Errorf("删除种子请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("删除种子失败 (状态码 %d): %s", resp.StatusCode, string(body))
	}

	q.invalidateListCache()
	log.Printf("🗑️  已删除下载任务: %s", hash)
	return nil
}

// Pause 暂停下载/做种任务（自适应兼容 qB 5.x 的 /torrents/stop 与 qB 4.x 的 /torrents/pause）
func (q *QBittorrent) Pause(ctx context.Context, hash string) error {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return fmt.Errorf("种子 hash 不能为空")
	}

	data := url.Values{}
	data.Set("hashes", cleanHash)

	// 优先尝试 qB 5.x 标准端点 /api/v2/torrents/stop，遇 404 回退至 qB 4.x 的 /api/v2/torrents/pause
	endpoints := []string{"/api/v2/torrents/stop", "/api/v2/torrents/pause"}
	var lastErr error
	for _, ep := range endpoints {
		resp, err := q.postFormWithSession(ctx, ep, data)
		if err != nil {
			return fmt.Errorf("暂停种子请求失败: %w", err)
		}

		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
			resp.Body.Close()
			q.invalidateListCache()
			log.Printf("⏸️ [qBittorrent] 已暂停任务 (%s): %s", ep, cleanHash)
			return nil
		}

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound {
			lastErr = fmt.Errorf("状态码 404: %s", string(body))
			continue
		}

		return fmt.Errorf("暂停种子失败 (状态码 %d): %s", resp.StatusCode, string(body))
	}

	return fmt.Errorf("暂停种子失败: %w", lastErr)
}

// Resume 恢复下载/做种任务（自适应兼容 qB 5.x 的 /torrents/start 与 qB 4.x 的 /torrents/resume）
func (q *QBittorrent) Resume(ctx context.Context, hash string) error {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return fmt.Errorf("种子 hash 不能为空")
	}

	data := url.Values{}
	data.Set("hashes", cleanHash)

	// 优先尝试 qB 5.x 标准端点 /api/v2/torrents/start，遇 404 回退至 qB 4.x 的 /api/v2/torrents/resume
	endpoints := []string{"/api/v2/torrents/start", "/api/v2/torrents/resume"}
	var lastErr error
	for _, ep := range endpoints {
		resp, err := q.postFormWithSession(ctx, ep, data)
		if err != nil {
			return fmt.Errorf("恢复种子请求失败: %w", err)
		}

		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
			resp.Body.Close()
			q.invalidateListCache()
			log.Printf("▶️ [qBittorrent] 已恢复任务 (%s): %s", ep, cleanHash)
			return nil
		}

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound {
			lastErr = fmt.Errorf("状态码 404: %s", string(body))
			continue
		}

		return fmt.Errorf("恢复种子失败 (状态码 %d): %s", resp.StatusCode, string(body))
	}

	return fmt.Errorf("恢复种子失败: %w", lastErr)
}

// AddTags 给指定种子添加标签（参考 ani-rss 的 addTags 方法）
func (q *QBittorrent) AddTags(ctx context.Context, hash string, tags string) error {
	cleanHash := strings.TrimSpace(hash)
	if cleanHash == "" {
		return fmt.Errorf("种子 hash 不能为空")
	}

	data := url.Values{}
	data.Set("hashes", cleanHash)
	data.Set("tags", tags)

	resp, err := q.postFormWithSession(ctx, "/api/v2/torrents/addTags", data)
	if err != nil {
		return fmt.Errorf("添加标签请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("添加标签失败 (状态码 %d): %s", resp.StatusCode, string(body))
	}
	q.invalidateListCache()
	return nil
}

// GetTorrentHashByURL 通过种子 URL 在下载列表中查找 hash
// qBittorrent Web API 不直接暴露种子来源 URL，因此严格按 tag "ani-go"（及当前 category）过滤并按 AddedAt 倒序取最新项；
// 若无匹配则返回明确未找到错误，避免误返回无关种子的 hash。
func (q *QBittorrent) GetTorrentHashByURL(ctx context.Context, torrentURL string) (string, error) {
	if err := q.checkListCooldown(); err != nil {
		return "", fmt.Errorf("查询下载列表失败 (stage=list): %w", err)
	}
	parentCtx := ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	tasks, err := q.fetchListUncached(parentCtx)
	if err != nil {
		return "", err
	}
	wantCategory := strings.TrimSpace(q.category)
	var best *core.DownloadTask
	for i := range tasks {
		t := &tasks[i]
		if t.Hash == "" || !hasQBTorrentTag(t.Tags, "ani-go") {
			continue
		}
		if wantCategory != "" && !strings.EqualFold(strings.TrimSpace(t.Category), wantCategory) {
			continue
		}
		if best == nil || isNewerQBCandidate(t, best) {
			best = t
		}
	}
	if best != nil {
		return best.Hash, nil
	}
	return "", fmt.Errorf("未找到匹配的 ani-go 种子: %s", torrentURL)
}

func hasQBTorrentTag(tags []string, target string) bool {
	for _, tag := range tags {
		if strings.EqualFold(strings.TrimSpace(tag), target) {
			return true
		}
	}
	return false
}

func isNewerQBCandidate(candidate, current *core.DownloadTask) bool {
	switch {
	case candidate.AddedAt != nil && current.AddedAt != nil:
		if !candidate.AddedAt.Equal(*current.AddedAt) {
			return candidate.AddedAt.After(*current.AddedAt)
		}
	case candidate.AddedAt != nil && current.AddedAt == nil:
		return true
	case candidate.AddedAt == nil && current.AddedAt != nil:
		return false
	}
	candHasTracking := strings.TrimSpace(candidate.TrackingTag) != ""
	currHasTracking := strings.TrimSpace(current.TrackingTag) != ""
	if candHasTracking != currHasTracking {
		return candHasTracking
	}
	return true
}

// IsAvailable 检测 qBittorrent 是否可用
func (q *QBittorrent) IsAvailable(ctx context.Context) bool {
	if strings.TrimSpace(q.host) == "" {
		return false
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	resp, err := q.getWithSession(timeoutCtx, "/api/v2/app/version")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent
}

// getWithSession 只重试一次失效会话；并发请求不能作废其他请求刚续签的会话。
func (q *QBittorrent) getWithSession(ctx context.Context, endpoint string) (*http.Response, error) {
	return q.doWithSession(ctx, http.MethodGet, endpoint, "", "")
}

func (q *QBittorrent) postFormWithSession(ctx context.Context, endpoint string, data url.Values) (*http.Response, error) {
	return q.doWithSession(ctx, http.MethodPost, endpoint, data.Encode(), "application/x-www-form-urlencoded")
}

func isSafeQBRetryRequest(method, endpoint string) bool {
	path := endpoint
	if idx := strings.IndexByte(path, '?'); idx >= 0 {
		path = path[:idx]
	}
	// /api/v2/torrents/info 由 fetchListUncached 独立管理重试、退避与熔断计数，避免双层放大重试。
	if path == "/api/v2/torrents/info" {
		return false
	}
	switch method {
	case http.MethodGet, http.MethodHead:
		return true
	case http.MethodPost:
		switch path {
		case "/api/v2/torrents/pause",
			"/api/v2/torrents/stop",
			"/api/v2/torrents/resume",
			"/api/v2/torrents/start",
			"/api/v2/torrents/delete",
			"/api/v2/torrents/setCategory",
			"/api/v2/torrents/addTags",
			"/api/v2/torrents/removeTags",
			"/api/v2/torrents/reannounce",
			"/api/v2/torrents/recheck",
			"/api/v2/app/setPreferences":
			return true
		}
	}
	return false
}

// doWithSession 执行需登录态的 qBittorrent HTTP 请求；
// 遇幂等/可安全重试请求的瞬态 EOF/connection reset 时清理空闲连接并重试一次；
// 遇 401/403 时排空响应、按代次失效旧会话并重试一次。
func (q *QBittorrent) doWithSession(ctx context.Context, method, endpoint, body, contentType string) (*http.Response, error) {
	staleRetried := false
	authRetried := false
	for {
		if err := q.ensureLogin(ctx); err != nil {
			return nil, err
		}
		var bodyReader io.Reader
		if body != "" {
			bodyReader = strings.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, q.host+endpoint, bodyReader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Referer", q.host)
		if method == http.MethodPost {
			req.Header.Set("Origin", q.host)
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
		}
		q.loginMu.Lock()
		session := q.sessionGen
		q.loginMu.Unlock()
		resp, err := q.httpClient.Do(req)
		if err != nil {
			if !staleRetried && ctx.Err() == nil && isQBStaleConnError(err) && isSafeQBRetryRequest(method, endpoint) {
				staleRetried = true
				if q.httpClient != nil {
					q.httpClient.CloseIdleConnections()
				}
				log.Printf("⚠️ [qBittorrent] 请求发生瞬态连接异常 (%s %s)，已清理空闲连接并重试: %s", method, endpoint, redactQBTransportError(err))
				continue
			}
			return nil, err
		}
		if authRetried || (resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden) {
			return resp, nil
		}
		authRetried = true
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		q.invalidateLogin(session, endpoint, resp.StatusCode)
	}
}

// ensureLogin 确保已登录，如果未登录或 Cookie 过期则登录
func (q *QBittorrent) ensureLogin(ctx context.Context) error {
	q.loginMu.Lock()
	valid := q.loggedIn && time.Since(q.lastLogin) < 30*time.Minute
	q.loginMu.Unlock()
	if valid {
		return nil
	}
	return q.login(ctx)
}

// ============================================================
// qBittorrent JSON 响应解析（使用 encoding/json 标准库）
// ============================================================

// qbTorrentInfo qBittorrent API 返回的单个种子信息
type qbTorrentInfo struct {
	Tags         string  `json:"tags"`
	Category     string  `json:"category"`
	ForceStart   bool    `json:"force_start"`
	NumSeeds     int     `json:"num_seeds"`
	NumLeechs    int     `json:"num_leechs"`
	AddedOn      int64   `json:"added_on"`
	LastActivity int64   `json:"last_activity"`
	ETA          int64   `json:"eta"`
	Hash         string  `json:"hash"`
	Name         string  `json:"name"`
	SavePath     string  `json:"save_path"`
	ContentPath  string  `json:"content_path"`
	State        string  `json:"state"`
	Progress     float64 `json:"progress"`
	AmountLeft   *int64  `json:"amount_left"`
	DlSpeed      int64   `json:"dlspeed"`
	UpSpeed      int64   `json:"upspeed"`
	Size         int64   `json:"size"`
	Completed    *int64  `json:"completed"`
	Uploaded     int64   `json:"uploaded"`
	Ratio        float64 `json:"ratio"`
	SeedingTime  int64   `json:"seeding_time"`
}

func parseQBittorrentList(r io.Reader) ([]core.DownloadTask, error) {
	var infos []qbTorrentInfo
	if err := json.NewDecoder(r).Decode(&infos); err != nil {
		if errors.Is(err, io.EOF) {
			return []core.DownloadTask{}, nil
		}
		return nil, fmt.Errorf("JSON 解码失败: %w", err)
	}

	tasks := make([]core.DownloadTask, 0, len(infos))
	for _, info := range infos {
		trackingTag := ""
		var parsedTags []string
		for _, tag := range strings.Split(info.Tags, ",") {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			parsedTags = append(parsedTags, tag)
			if trackingTag == "" && strings.HasPrefix(tag, "anigo-id-") {
				trackingTag = tag
			}
		}
		var addedAt *time.Time
		if info.AddedOn > 0 {
			t := time.Unix(info.AddedOn, 0).UTC()
			addedAt = &t
		}
		var lastActivityAt *time.Time
		if info.LastActivity > 0 {
			t := time.Unix(info.LastActivity, 0).UTC()
			lastActivityAt = &t
		}
		remaining := info.AmountLeft
		var done int64
		if info.Completed != nil {
			done = *info.Completed
			if remaining == nil && info.Size > 0 && done >= 0 && done <= info.Size {
				left := info.Size - done
				remaining = &left
			}
		}
		if remaining != nil && (info.Size <= 0 || *remaining < 0) {
			remaining = nil
		}
		tasks = append(tasks, core.DownloadTask{
			Hash:           info.Hash,
			TrackingTag:    trackingTag,
			Name:           info.Name,
			SavePath:       info.SavePath,
			ContentPath:    info.ContentPath,
			Category:       strings.TrimSpace(info.Category),
			Tags:           parsedTags,
			ForceStart:     info.ForceStart,
			NumSeeds:       info.NumSeeds,
			NumLeechs:      info.NumLeechs,
			AddedAt:        addedAt,
			LastActivityAt: lastActivityAt,
			ETA:            info.ETA,
			Status:         info.State,
			Progress:       downloadProgress(info.Progress, remaining),
			RemainingBytes: remaining,
			SpeedDown:      info.DlSpeed,
			SpeedUp:        info.UpSpeed,
			Size:           info.Size,
			Done:           done,
			Uploaded:       info.Uploaded,
			Ratio:          info.Ratio,
			SeedingTime:    info.SeedingTime,
		})
	}
	return tasks, nil
}

// QBCooldownHealthSnapshot qBittorrent 冷却熔断与会话重建的只读观测快照
type QBCooldownHealthSnapshot struct {
	ListCooldownActive       bool
	ListCooldownRemainingSec int64
	ListCooldownSkipped      uint64
	SessionRebuildCount      uint64
}

// CooldownHealthSnapshot 返回 qBittorrent 列表冷却状态与累计会话重建次数（只读、零副作用）
func (q *QBittorrent) CooldownHealthSnapshot() QBCooldownHealthSnapshot {
	if q == nil {
		return QBCooldownHealthSnapshot{}
	}
	var snap QBCooldownHealthSnapshot

	q.listMu.Lock()
	if !q.listCooldownUntil.IsZero() {
		now := q.listNow()
		if now.Before(q.listCooldownUntil) {
			rem := q.listCooldownUntil.Sub(now)
			remSec := int64(rem.Seconds())
			if rem > 0 && remSec < 1 {
				remSec = 1
			} else if rem > time.Duration(remSec)*time.Second {
				remSec++
			}
			snap.ListCooldownActive = true
			snap.ListCooldownRemainingSec = remSec
		}
	}
	snap.ListCooldownSkipped = q.listCooldownSkip
	q.listMu.Unlock()

	q.loginMu.Lock()
	snap.SessionRebuildCount = q.sessionRebuildCount
	q.loginMu.Unlock()

	return snap
}
