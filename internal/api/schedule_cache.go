package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

const (
	scheduleSnapshotTTL        = 30 * time.Minute
	scheduleRefreshInterval    = 30 * time.Minute
	scheduleSnapshotMaxCount   = 24
	scheduleSnapshotFileName   = "schedule_snapshots.json"
	mikanSparseSeasonThreshold = 5
)

var scheduleNotModifiedCount atomic.Uint64

type scheduleSnapshot struct {
	Days           []source.WeekDayItem `json:"days"`
	FallbackSource string               `json:"fallback_source,omitempty"`
	FallbackYear   int                  `json:"fallback_year,omitempty"`
	FallbackSeason int                  `json:"fallback_season,omitempty"`
	UpdatedAt      time.Time            `json:"updated_at"`
}

func countScheduleItems(days []source.WeekDayItem) int {
	total := 0
	for _, d := range days {
		total += len(d.Items)
	}
	return total
}

type scheduleSnapshotStore struct {
	mu          sync.RWMutex
	entries     map[string]scheduleSnapshot
	inflight    map[string]struct{}
	diskPath    string
	hits        atomic.Uint64
	misses      atomic.Uint64
	staleHits   atomic.Uint64
	notModified atomic.Uint64
	errors      atomic.Uint64
}

func newScheduleSnapshotStore(cacheDir string) *scheduleSnapshotStore {
	diskPath := ""
	if cacheDir != "" {
		diskPath = filepath.Join(cacheDir, scheduleSnapshotFileName)
	}
	store := &scheduleSnapshotStore{
		entries:  make(map[string]scheduleSnapshot),
		inflight: make(map[string]struct{}),
		diskPath: diskPath,
	}
	store.loadFromDisk()
	return store
}

func scheduleCacheKey(src string, year, season int) string {
	return fmt.Sprintf("%s:%d:%d", strings.ToLower(strings.TrimSpace(src)), year, season)
}

func (st *scheduleSnapshotStore) get(key string) (scheduleSnapshot, bool) {
	if st == nil {
		return scheduleSnapshot{}, false
	}
	st.mu.RLock()
	defer st.mu.RUnlock()
	snap, ok := st.entries[key]
	if !ok || len(snap.Days) == 0 {
		return scheduleSnapshot{}, false
	}
	snap.Days = cloneScheduleDays(snap.Days)
	return snap, true
}

func (st *scheduleSnapshotStore) set(key string, snap scheduleSnapshot) {
	if st == nil || len(snap.Days) == 0 {
		return
	}
	snap.Days = cloneScheduleDays(snap.Days)
	if snap.UpdatedAt.IsZero() {
		snap.UpdatedAt = time.Now()
	}

	st.mu.Lock()
	st.entries[key] = snap
	if len(st.entries) > scheduleSnapshotMaxCount {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range st.entries {
			if oldestKey == "" || v.UpdatedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.UpdatedAt
			}
		}
		if oldestKey != "" && oldestKey != key {
			delete(st.entries, oldestKey)
		}
	}
	st.mu.Unlock()

	st.saveToDisk()
}

func (st *scheduleSnapshotStore) beginRefresh(key string) bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, busy := st.inflight[key]; busy {
		return false
	}
	st.inflight[key] = struct{}{}
	return true
}

func (st *scheduleSnapshotStore) endRefresh(key string) {
	if st == nil {
		return
	}
	st.mu.Lock()
	delete(st.inflight, key)
	st.mu.Unlock()
}

func normalizeScheduleSnapshot(snap *scheduleSnapshot, src string) {
	if snap == nil || len(snap.Days) == 0 {
		return
	}
	effective := strings.ToLower(strings.TrimSpace(snap.FallbackSource))
	if effective == "" {
		effective = strings.ToLower(strings.TrimSpace(src))
	}
	defaultSourceName := ""
	switch effective {
	case "yuc":
		defaultSourceName = "Yuc"
	case "bangumi":
		defaultSourceName = "BGM.tv"
	case "mikan":
		defaultSourceName = "Mikan"
	}
	for i := range snap.Days {
		if snap.Days[i].DayOfWeek == 0 && (snap.Days[i].Label == "" || snap.Days[i].Label == "0") {
			snap.Days[i].DayOfWeek = 7
			snap.Days[i].Label = "星期日"
		}
		if defaultSourceName != "" {
			for j := range snap.Days[i].Items {
				if strings.TrimSpace(snap.Days[i].Items[j].SourceName) == "" {
					snap.Days[i].Items[j].SourceName = defaultSourceName
				}
			}
		}
	}
}

func (st *scheduleSnapshotStore) loadFromDisk() {
	if st == nil || st.diskPath == "" {
		return
	}
	data, err := os.ReadFile(st.diskPath)
	if err != nil {
		return
	}
	var loaded map[string]scheduleSnapshot
	if err := json.Unmarshal(data, &loaded); err != nil {
		return
	}
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	for k, v := range loaded {
		// 丢弃超过 7 天的陈旧磁盘快照，避免展示过时季度
		if len(v.Days) == 0 || now.Sub(v.UpdatedAt) > 7*24*time.Hour {
			continue
		}
		srcKey := ""
		if idx := strings.Index(k, ":"); idx > 0 {
			srcKey = k[:idx]
		}
		normalizeScheduleSnapshot(&v, srcKey)
		st.entries[k] = v
	}
}

func (st *scheduleSnapshotStore) saveToDisk() {
	if st == nil || st.diskPath == "" {
		return
	}
	st.mu.RLock()
	copyMap := make(map[string]scheduleSnapshot, len(st.entries))
	for k, v := range st.entries {
		copyMap[k] = v
	}
	st.mu.RUnlock()

	raw, err := json.Marshal(copyMap)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(st.diskPath), 0700); err != nil {
		return
	}
	tmp := st.diskPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return
	}
	_ = os.Rename(tmp, st.diskPath)
}

func cloneScheduleDays(days []source.WeekDayItem) []source.WeekDayItem {
	if days == nil {
		return nil
	}
	out := make([]source.WeekDayItem, len(days))
	for i, d := range days {
		items := make([]core.TorrentItem, len(d.Items))
		copy(items, d.Items)
		out[i] = source.WeekDayItem{
			DayOfWeek: d.DayOfWeek,
			Label:     d.Label,
			Items:     items,
		}
	}
	return out
}

func currentYearSeason() (int, int) {
	now := time.Now()
	return now.Year(), int((now.Month()-1)/3) + 1
}

func (s *Server) cacheDir() string {
	if strings.TrimSpace(s.logPath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.logPath), "cache")
}

func (s *Server) ensureScheduleStore() *scheduleSnapshotStore {
	s.scheduleStoreOnce.Do(func() {
		s.scheduleStore = newScheduleSnapshotStore(s.cacheDir())
	})
	return s.scheduleStore
}

func (s *Server) fetchBangumiCurrentSeason(ctx context.Context, weekLabel map[int]string) ([]source.WeekDayItem, error) {
	p := s.getBGMProvider()
	if p == nil {
		return nil, nil
	}
	items, bErr := p.GetCalendar(ctx)
	if bErr != nil || len(items) == 0 {
		return nil, bErr
	}
	groups := make(map[int][]core.TorrentItem)
	for _, item := range items {
		day, _ := strconv.Atoi(item.EpisodeURL)
		if day == 0 {
			day = 7
		}
		item.EpisodeURL = ""
		groups[day] = append(groups[day], item)
	}
	schedule := make([]source.WeekDayItem, 0, 7)
	for i := 1; i <= 7; i++ {
		dayItems := groups[i]
		if dayItems == nil {
			dayItems = []core.TorrentItem{}
		}
		schedule = append(schedule, source.WeekDayItem{
			DayOfWeek: i,
			Label:     weekLabel[i],
			Items:     dayItems,
		})
	}
	return schedule, nil
}

// fetchScheduleLive 从上游抓取指定数据源与季度的时间表（不含用户订阅叠加）
func (s *Server) fetchScheduleLive(ctx context.Context, src string, year, season int) (scheduleSnapshot, error) {
	currYear, currSeason := currentYearSeason()
	if year <= 0 || season <= 0 {
		year, season = currYear, currSeason
	}
	src = strings.ToLower(strings.TrimSpace(src))
	if src == "" {
		src = "mikan"
	}

	weekLabel := map[int]string{
		1: "星期一", 2: "星期二", 3: "星期三", 4: "星期四",
		5: "星期五", 6: "星期六", 7: "星期日",
	}

	yucEnabled := s.pluginManager != nil && s.pluginManager.IsPluginActive("yuc_schedule")
	var schedule []source.WeekDayItem
	var fallbackSource string
	var err error

	switch src {
	case "bangumi":
		if year != currYear || season != currSeason {
			if s.mikanSrc != nil {
				schedule, err = s.mikanSrc.FetchWeekSchedule(ctx, year, season)
			}
			if (err != nil || countScheduleItems(schedule) == 0) && yucEnabled && s.yucSrc != nil {
				yucCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				schedule, _ = s.yucSrc.FetchWeekSchedule(yucCtx, year, season)
				cancel()
			}
		} else {
			schedule, err = s.fetchBangumiCurrentSeason(ctx, weekLabel)
			if countScheduleItems(schedule) == 0 && s.mikanSrc != nil {
				schedule, err = s.mikanSrc.FetchWeekSchedule(ctx, currYear, currSeason)
				if countScheduleItems(schedule) > 0 {
					fallbackSource = "mikan"
				}
			}
		}

	case "yuc":
		if yucEnabled && s.yucSrc != nil {
			yucCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			schedule, err = s.yucSrc.FetchWeekSchedule(yucCtx, year, season)
			cancel()
		}
		if countScheduleItems(schedule) == 0 && s.mikanSrc != nil {
			schedule, err = s.mikanSrc.FetchWeekSchedule(ctx, year, season)
			if countScheduleItems(schedule) > 0 {
				fallbackSource = "mikan"
			}
		}

	default: // "mikan"
		if s.mikanSrc != nil {
			schedule, err = s.mikanSrc.FetchWeekSchedule(ctx, year, season)
		}
		mikanCount := countScheduleItems(schedule)
		if err != nil || mikanCount < mikanSparseSeasonThreshold {
			if err != nil {
				log.Printf("⚠️  Mikan 获取时间表失败: %v", err)
			} else {
				log.Printf("ℹ️  Mikan %d 年 %d 季度时间表稀疏 (%d 部 < %d)，尝试兜底源", year, season, mikanCount, mikanSparseSeasonThreshold)
			}
			if yucEnabled && s.yucSrc != nil {
				yucCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				yucDays, yucErr := s.yucSrc.FetchWeekSchedule(yucCtx, year, season)
				cancel()
				if yucErr == nil && countScheduleItems(yucDays) > countScheduleItems(schedule) {
					schedule = yucDays
					fallbackSource = "yuc"
					err = nil
				}
			}
			if countScheduleItems(schedule) < mikanSparseSeasonThreshold && year == currYear && season == currSeason {
				bgmCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				bgmDays, bgmErr := s.fetchBangumiCurrentSeason(bgmCtx, weekLabel)
				cancel()
				if bgmErr == nil && countScheduleItems(bgmDays) > countScheduleItems(schedule) {
					schedule = bgmDays
					fallbackSource = "bangumi"
					err = nil
					log.Printf("ℹ️  [时间表/mikan] 已兜底切换至 Bangumi 当季时间表 (%d 部)", countScheduleItems(bgmDays))
				}
			}
		}
	}

	fallbackYear, fallbackSeason := 0, 0
	if countScheduleItems(schedule) == 0 {
		if candidate, fy, fs := s.fallbackPreviousSeason(ctx, year, season, 3); countScheduleItems(candidate) > 0 {
			schedule = candidate
			fallbackYear, fallbackSeason = fy, fs
			err = nil
			log.Printf("ℹ️  [时间表/%s] %d 年 %d 季度暂无内容，已自动回退至 %d 年 %d 季度", src, year, season, fy, fs)
		}
	}

	if countScheduleItems(schedule) == 0 && err != nil {
		return scheduleSnapshot{}, err
	}

	snap := scheduleSnapshot{
		Days:           schedule,
		FallbackSource: fallbackSource,
		FallbackYear:   fallbackYear,
		FallbackSeason: fallbackSeason,
		UpdatedAt:      time.Now(),
	}
	normalizeScheduleSnapshot(&snap, src)
	return snap, nil
}

// getOrFetchSchedule 采用 Stale-While-Revalidate 策略返回时间表：
// - 缓存新鲜：直接命中返回（0ms 上游延迟）
// - 缓存过期：立即返回旧快照，并异步单飞刷新，绝不阻塞登录/打开页面
// - 冷未命中或显式刷新：同步抓取并写入缓存与磁盘快照
func (s *Server) getOrFetchSchedule(ctx context.Context, src string, year, season int, forceRefresh bool) (scheduleSnapshot, string, error) {
	currYear, currSeason := currentYearSeason()
	if year <= 0 || season <= 0 {
		year, season = currYear, currSeason
	}
	store := s.ensureScheduleStore()
	key := scheduleCacheKey(src, year, season)

	if !forceRefresh {
		if snap, ok := store.get(key); ok {
			if time.Since(snap.UpdatedAt) < scheduleSnapshotTTL {
				store.hits.Add(1)
				return snap, "HIT", nil
			}
			// 过期快照：立即返回并后台单飞刷新
			store.hits.Add(1)
			store.staleHits.Add(1)
			if store.beginRefresh(key) {
				go func() {
					defer store.endRefresh(key)
					bgCtx, cancel := context.WithTimeout(s.jobContext(), 25*time.Second)
					defer cancel()
					if fresh, err := s.fetchScheduleLive(bgCtx, src, year, season); err == nil && len(fresh.Days) > 0 {
						store.set(key, fresh)
					} else if err != nil {
						store.errors.Add(1)
					}
				}()
			}
			return snap, "STALE", nil
		}
	}

	snap, err := s.fetchScheduleLive(ctx, src, year, season)
	if err != nil {
		store.errors.Add(1)
		// 显式刷新失败时若仍有旧缓存则优雅降级
		if old, ok := store.get(key); ok {
			store.hits.Add(1)
			store.staleHits.Add(1)
			return old, "STALE", nil
		}
		store.misses.Add(1)
		return scheduleSnapshot{}, "MISS", err
	}
	store.misses.Add(1)
	if len(snap.Days) > 0 {
		store.set(key, snap)
	}
	return snap, "MISS", nil
}

// warmCurrentSeasonSchedules 后台预热/定时刷新当前季度的时间表快照
func (s *Server) warmCurrentSeasonSchedules(ctx context.Context) {
	store := s.ensureScheduleStore()
	year, season := currentYearSeason()
	sources := []string{"mikan", "bangumi"}
	if s.pluginManager != nil && s.pluginManager.IsPluginActive("yuc_schedule") {
		sources = append(sources, "yuc")
	}

	for _, src := range sources {
		if ctx.Err() != nil {
			return
		}
		key := scheduleCacheKey(src, year, season)
		if !store.beginRefresh(key) {
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		snap, err := s.fetchScheduleLive(reqCtx, src, year, season)
		cancel()
		if err == nil && len(snap.Days) > 0 {
			store.set(key, snap)
			log.Printf("🗓️  [定时时间表] 已预热 %s (%d Q%d)，共 %d 天分组", src, year, season, len(snap.Days))
		} else if err != nil && ctx.Err() == nil {
			log.Printf("⚠️  [定时时间表] 预热 %s (%d Q%d) 失败: %v", src, year, season, err)
		}
		store.endRefresh(key)
	}
}

// startScheduleRefresher 启动后台时间表定时预热与周期刷新协程
func (s *Server) startScheduleRefresher(ctx context.Context, done chan<- struct{}) {
	go func() {
		defer close(done)
		// 先加载磁盘持久化快照，保证冷启动也有热数据
		s.ensureScheduleStore()

		// 稍作等待，避开启动瞬时与镜像测速
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}

		s.warmCurrentSeasonSchedules(ctx)

		ticker := time.NewTicker(scheduleRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.warmCurrentSeasonSchedules(ctx)
			}
		}
	}()
}

// writeJSONWithETag 输出 JSON 响应并附带内容哈希 ETag；
// 当客户端携带匹配的 If-None-Match 时直接返回 304 Not Modified（零冗余传输）。
func writeJSONWithETag(w http.ResponseWriter, r *http.Request, data interface{}) {
	raw, err := json.Marshal(data)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "响应编码失败"})
		return
	}
	sum := sha256.Sum256(raw)
	etag := fmt.Sprintf(`W/"%s"`, hex.EncodeToString(sum[:8]))

	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && etagMatches(inm, etag) {
		if strings.HasPrefix(r.URL.Path, "/api/schedule") {
			scheduleNotModifiedCount.Add(1)
			w.Header().Set("X-Cache-Not-Modified", "1")
		}
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func etagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "*" {
		return true
	}
	norm := func(v string) string {
		v = strings.TrimSpace(v)
		v = strings.TrimPrefix(v, "W/")
		return strings.TrimSpace(v)
	}
	target := norm(etag)
	for _, part := range strings.Split(ifNoneMatch, ",") {
		if norm(part) == target {
			return true
		}
	}
	return false
}
