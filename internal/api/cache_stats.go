package api

import (
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

var processStartTime = time.Now()

const (
	cacheLowHitMinSamples    = 20
	cacheLowHitThreshold     = 35.0
	cacheLowHitAlertInterval = 30 * time.Minute
)

var (
	cacheLowHitMu      sync.Mutex
	cacheLowHitLastLog = map[string]time.Time{}
	cacheLowHitNow     = time.Now
	cacheLowHitLogf    = log.Printf
)

func maybeLogLowCacheHitRate(layer string, stats CacheLayerStats) bool {
	if stats.Hits+stats.Misses < cacheLowHitMinSamples || stats.HitRate >= cacheLowHitThreshold {
		return false
	}
	now := cacheLowHitNow()
	cacheLowHitMu.Lock()
	if last, ok := cacheLowHitLastLog[layer]; ok && now.Sub(last) < cacheLowHitAlertInterval {
		cacheLowHitMu.Unlock()
		return false
	}
	cacheLowHitLastLog[layer] = now
	cacheLowHitMu.Unlock()
	cacheLowHitLogf("⚠️ [CacheStats] low_hit_rate layer=%s hit_rate=%.1f%% hits=%d misses=%d errors=%d",
		layer, stats.HitRate, stats.Hits, stats.Misses, stats.Errors)
	return true
}

// CacheLayerStats 单个缓存层的可观测性统计信息
type CacheLayerStats struct {
	Hits        uint64  `json:"hits"`
	Misses      uint64  `json:"misses"`
	NotModified uint64  `json:"not_modified"`
	Errors      uint64  `json:"errors"`
	StaleHits   uint64  `json:"stale_hits,omitempty"`
	HitRate     float64 `json:"hit_rate"`
	DiskBytes   int64   `json:"disk_bytes"`
	EntryCount  int64   `json:"entry_count"`
	L1Hits      uint64  `json:"l1_hits,omitempty"`
	L1Misses    uint64  `json:"l1_misses,omitempty"`
	L1HitRate   float64 `json:"l1_hit_rate,omitempty"`
	DBHits      uint64  `json:"db_hits"`
	DBMisses    uint64  `json:"db_misses,omitempty"`
	DBHitRate   float64 `json:"db_hit_rate"`
	MemEntries  int64   `json:"mem_entries,omitempty"`
	DBEntries   int64   `json:"db_entries,omitempty"`
}

// SourceHealthStats 上游资源站熔断与跳过统计
type SourceHealthStats struct {
	AnimeToshoCooldownActive       bool   `json:"animetosho_cooldown_active"`
	AnimeToshoCooldownRemainingSec int64  `json:"animetosho_cooldown_remaining_sec"`
	AnimeToshoCooldownSkipped      uint64 `json:"animetosho_cooldown_skipped"`
	ACGRIPCooldownActive           bool   `json:"acgrip_cooldown_active,omitempty"`
	ACGRIPCooldownRemainingSec     int64  `json:"acgrip_cooldown_remaining_sec,omitempty"`
	ACGRIPCooldownSkipped          uint64 `json:"acgrip_cooldown_skipped,omitempty"`
	BGMAuthCooldownActive          bool   `json:"bgm_auth_cooldown_active,omitempty"`
	BGMAuthCooldownRemainingSec    int64  `json:"bgm_auth_cooldown_remaining_sec,omitempty"`
	BGMAuthCooldownSkipped         uint64 `json:"bgm_auth_cooldown_skipped,omitempty"`
	QBListCooldownActive           bool   `json:"qb_list_cooldown_active,omitempty"`
	QBListCooldownRemainingSec     int64  `json:"qb_list_cooldown_remaining_sec,omitempty"`
	QBListCooldownSkipped          uint64 `json:"qb_list_cooldown_skipped,omitempty"`
	QBSessionRebuildCount          uint64 `json:"qb_session_rebuild_count,omitempty"`
}

// SystemCacheStatsResponse 汇总各缓存层命中率、磁盘占用、资源站健康与运行时长
type SystemCacheStatsResponse struct {
	ImageProxy     CacheLayerStats    `json:"image_proxy"`
	Schedule       CacheLayerStats    `json:"schedule"`
	Parser         CacheLayerStats    `json:"parser"`
	MikanSource    *CacheLayerStats   `json:"mikan_source,omitempty"`
	SourceHealth   *SourceHealthStats `json:"source_health,omitempty"`
	UptimeSeconds  int64              `json:"uptime_seconds,omitempty"`
	DiskTotalBytes int64              `json:"disk_total_bytes"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

func calcHitRate(hits, misses uint64) float64 {
	total := hits + misses
	if total == 0 {
		return 0
	}
	rate := float64(hits) * 100.0 / float64(total)
	return math.Round(rate*10) / 10
}

func imageCacheDiskStats(cacheDir string) (int64, int64) {
	if cacheDir == "" {
		return 0, 0
	}
	imgDir := filepath.Join(cacheDir, "images")
	entries, err := os.ReadDir(imgDir)
	if err != nil {
		return 0, 0
	}
	var totalBytes int64
	var imgCount int64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".tmp") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		totalBytes += info.Size()
		if strings.HasSuffix(name, ".img") {
			imgCount++
		}
	}
	return totalBytes, imgCount
}

func (s *Server) buildCacheStatsResponse() SystemCacheStatsResponse {
	cacheDir := s.cacheDir()

	// 1. 图片代理磁盘缓存
	imgBytes, imgCount := imageCacheDiskStats(cacheDir)
	imgHits := imageCacheHits.Load()
	imgMisses := imageCacheMisses.Load()
	imgStats := CacheLayerStats{
		Hits:        imgHits,
		Misses:      imgMisses,
		NotModified: imageCacheNotModified.Load(),
		Errors:      imageCacheErrors.Load(),
		HitRate:     calcHitRate(imgHits, imgMisses),
		DiskBytes:   imgBytes,
		EntryCount:  imgCount,
	}

	// 2. 新番时间表快照缓存
	schedStore := s.ensureScheduleStore()
	schedHits := schedStore.hits.Load()
	schedMisses := schedStore.misses.Load()
	var schedBytes int64
	if schedStore.diskPath != "" {
		if info, err := os.Stat(schedStore.diskPath); err == nil && !info.IsDir() {
			schedBytes = info.Size()
		}
	}
	schedStore.mu.RLock()
	schedEntries := int64(len(schedStore.entries))
	schedStore.mu.RUnlock()
	schedStats := CacheLayerStats{
		Hits:        schedHits,
		Misses:      schedMisses,
		NotModified: schedStore.notModified.Load() + scheduleNotModifiedCount.Load(),
		Errors:      schedStore.errors.Load(),
		StaleHits:   schedStore.staleHits.Load(),
		HitRate:     calcHitRate(schedHits, schedMisses),
		DiskBytes:   schedBytes,
		EntryCount:  schedEntries,
	}

	// 3. 标题解析缓存（内存 L1 + SQLite L2）
	pStats := parser.GetCacheStats()
	var dbParserEntries int64
	if database.DB != nil {
		database.DB.Model(&database.ParserCache{}).Count(&dbParserEntries)
	}
	memParserEntries := int64(parser.MemCacheLen())
	parserEntryCount := memParserEntries
	if dbParserEntries > parserEntryCount {
		parserEntryCount = dbParserEntries
	}
	parserMisses := pStats.Misses
	if pStats.L1Misses > 0 && pStats.DBMisses > 0 {
		if pStats.DBMisses <= pStats.L1Misses {
			parserMisses = pStats.L1Misses
		} else {
			parserMisses = pStats.DBMisses
		}
	}
	parserStats := CacheLayerStats{
		Hits:        pStats.Hits,
		Misses:      parserMisses,
		NotModified: pStats.NotModified,
		Errors:      pStats.Errors,
		HitRate:     calcHitRate(pStats.Hits, parserMisses),
		DiskBytes:   0,
		EntryCount:  parserEntryCount,
		L1Hits:      pStats.L1Hits,
		L1Misses:    pStats.L1Misses,
		L1HitRate:   calcHitRate(pStats.L1Hits, pStats.L1Misses),
		DBHits:      pStats.DBHits,
		DBMisses:    pStats.DBMisses,
		DBHitRate:   calcHitRate(pStats.DBHits, pStats.DBMisses),
		MemEntries:  memParserEntries,
		DBEntries:   dbParserEntries,
	}

	// 4. Mikan 资源站内存缓存（搜索 LRU + 时间表/字幕组 TTL）
	var mStats source.MikanCacheStats
	if s.mikanSrc != nil {
		mStats = s.mikanSrc.CacheStats()
	} else {
		mStats = source.GetMikanCacheStats()
	}
	mikanStats := &CacheLayerStats{
		Hits:       mStats.Hits,
		Misses:     mStats.Misses,
		HitRate:    calcHitRate(mStats.Hits, mStats.Misses),
		DiskBytes:  0,
		EntryCount: mStats.EntryCount,
	}

	// 5. 上游资源站熔断健康状态（AnimeTosho EOF 熔断窗口）
	sourceHealth := &SourceHealthStats{}
	switch src := s.multiSrc.(type) {
	case *source.MultiSource:
		snap := src.AnimeToshoHealth()
		sourceHealth.AnimeToshoCooldownActive = snap.AnimeToshoCooldownActive
		sourceHealth.AnimeToshoCooldownRemainingSec = snap.AnimeToshoCooldownRemainingSec
		sourceHealth.AnimeToshoCooldownSkipped = snap.AnimeToshoCooldownSkipped
		sourceHealth.ACGRIPCooldownActive = snap.ACGRIPCooldownActive
		sourceHealth.ACGRIPCooldownRemainingSec = snap.ACGRIPCooldownRemainingSec
		sourceHealth.ACGRIPCooldownSkipped = snap.ACGRIPCooldownSkipped
	case *source.ACGRIPSource:
		rem := src.CooldownRemaining()
		var remSec int64
		if rem > 0 {
			remSec = int64(math.Ceil(rem.Seconds()))
			if remSec < 1 {
				remSec = 1
			}
		}
		sourceHealth.ACGRIPCooldownActive = rem > 0
		sourceHealth.ACGRIPCooldownRemainingSec = remSec
		sourceHealth.ACGRIPCooldownSkipped = src.CooldownSkippedCount()
	case *source.AnimeToshoSource:
		rem := src.CooldownRemaining()
		var remSec int64
		if rem > 0 {
			remSec = int64(math.Ceil(rem.Seconds()))
			if remSec < 1 {
				remSec = 1
			}
		}
		sourceHealth.AnimeToshoCooldownActive = rem > 0
		sourceHealth.AnimeToshoCooldownRemainingSec = remSec
		sourceHealth.AnimeToshoCooldownSkipped = src.CooldownSkippedCount()
	}

	if bgm, ok := s.md.(*metadata.BGMTVProvider); ok && bgm != nil {
		if active, rem, skipped := bgm.AuthCooldownStatus(); active || skipped > 0 {
			var remSec int64
			if rem > 0 {
				remSec = int64(math.Ceil(rem.Seconds()))
				if remSec < 1 {
					remSec = 1
				}
			}
			sourceHealth.BGMAuthCooldownActive = active
			sourceHealth.BGMAuthCooldownRemainingSec = remSec
			sourceHealth.BGMAuthCooldownSkipped = skipped
		}
	}

	dl := s.downloader
	if dyn, ok := dl.(*downloader.DynamicDownloader); ok && dyn != nil {
		dl = dyn.GetCurrent()
	}
	if qb, ok := dl.(*downloader.QBittorrent); ok && qb != nil {
		qbSnap := qb.CooldownHealthSnapshot()
		sourceHealth.QBListCooldownActive = qbSnap.ListCooldownActive
		sourceHealth.QBListCooldownRemainingSec = qbSnap.ListCooldownRemainingSec
		sourceHealth.QBListCooldownSkipped = qbSnap.ListCooldownSkipped
		sourceHealth.QBSessionRebuildCount = qbSnap.SessionRebuildCount
	}

	// 6. 服务运行时长（秒）
	startedAt := s.startedAt
	if startedAt.IsZero() {
		startedAt = processStartTime
	}
	uptimeSec := int64(time.Since(startedAt).Seconds())
	if uptimeSec < 0 {
		uptimeSec = 0
	}

	maybeLogLowCacheHitRate("image_proxy", imgStats)
	maybeLogLowCacheHitRate("schedule", schedStats)
	maybeLogLowCacheHitRate("parser", parserStats)
	maybeLogLowCacheHitRate("mikan_source", *mikanStats)

	return SystemCacheStatsResponse{
		ImageProxy:     imgStats,
		Schedule:       schedStats,
		Parser:         parserStats,
		MikanSource:    mikanStats,
		SourceHealth:   sourceHealth,
		UptimeSeconds:  uptimeSec,
		DiskTotalBytes: imgBytes + schedBytes,
		UpdatedAt:      time.Now().UTC(),
	}
}

// handleGetCacheStats 返回受保护的系统缓存命中率与磁盘占用快照（不污染公开 /api/health）
func (s *Server) handleGetCacheStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildCacheStatsResponse())
}
