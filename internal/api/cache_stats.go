package api

import (
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
)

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
}

// SystemCacheStatsResponse 汇总各缓存层命中率、磁盘占用与条目数
type SystemCacheStatsResponse struct {
	ImageProxy     CacheLayerStats `json:"image_proxy"`
	Schedule       CacheLayerStats `json:"schedule"`
	Parser         CacheLayerStats `json:"parser"`
	DiskTotalBytes int64           `json:"disk_total_bytes"`
	UpdatedAt      time.Time       `json:"updated_at"`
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

	// 3. 标题解析持久化缓存（SQLite）
	pStats := parser.GetCacheStats()
	var parserEntries int64
	if database.DB != nil {
		database.DB.Model(&database.ParserCache{}).Count(&parserEntries)
	}
	parserStats := CacheLayerStats{
		Hits:        pStats.Hits,
		Misses:      pStats.Misses,
		NotModified: pStats.NotModified,
		Errors:      pStats.Errors,
		HitRate:     calcHitRate(pStats.Hits, pStats.Misses),
		DiskBytes:   0,
		EntryCount:  parserEntries,
	}

	return SystemCacheStatsResponse{
		ImageProxy:     imgStats,
		Schedule:       schedStats,
		Parser:         parserStats,
		DiskTotalBytes: imgBytes + schedBytes,
		UpdatedAt:      time.Now().UTC(),
	}
}

// handleGetCacheStats 返回受保护的系统缓存命中率与磁盘占用快照（不污染公开 /api/health）
func (s *Server) handleGetCacheStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildCacheStatsResponse())
}
