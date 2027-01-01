package parser

import (
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	// maxCacheTitleRunes 缓存标题最大字符长度，超出截断以防止超长脏数据撑爆数据库
	maxCacheTitleRunes = 1000
	// minCacheConfidence 允许写入持久化缓存的最低置信度阈值（防毒策略）
	minCacheConfidence = 0.2
	// maxMemTitleCacheEntries 内存标题解析缓存上限，避免 RSS 长期运行导致内存无界增长
	maxMemTitleCacheEntries = 2048
)

var (
	// cacheWriteMu 互斥锁，保障 SQLite 并发写入时杜绝 FirstOrCreate 唯一索引冲突
	cacheWriteMu sync.Mutex

	// memTitleCache 内存级标题解析缓存（避免高频重复解析每次都回源正则/SQLite）
	memTitleCacheMu sync.RWMutex
	memTitleCache   = make(map[string]any, 256)

	parserCacheHits     atomic.Uint64
	parserCacheMisses   atomic.Uint64
	parserCacheErrors   atomic.Uint64
	parserCacheL1Hits   atomic.Uint64
	parserCacheL1Misses atomic.Uint64
	parserCacheDBHits   atomic.Uint64
	parserCacheDBMisses atomic.Uint64
)

// CacheStats 标题解析缓存命中率统计快照
type CacheStats struct {
	Hits        uint64 `json:"hits"`
	Misses      uint64 `json:"misses"`
	NotModified uint64 `json:"not_modified"`
	Errors      uint64 `json:"errors"`
	L1Hits      uint64 `json:"l1_hits"`
	L1Misses    uint64 `json:"l1_misses"`
	DBHits      uint64 `json:"db_hits"`
	DBMisses    uint64 `json:"db_misses"`
}

// GetCacheStats 返回标题解析缓存当前的原子统计快照
func GetCacheStats() CacheStats {
	return CacheStats{
		Hits:     parserCacheHits.Load(),
		Misses:   parserCacheMisses.Load(),
		Errors:   parserCacheErrors.Load(),
		L1Hits:   parserCacheL1Hits.Load(),
		L1Misses: parserCacheL1Misses.Load(),
		DBHits:   parserCacheDBHits.Load(),
		DBMisses: parserCacheDBMisses.Load(),
	}
}

// ResetCacheStats 重置标题解析缓存统计计数器与内存缓存（主要用于单元测试）
func ResetCacheStats() {
	parserCacheHits.Store(0)
	parserCacheMisses.Store(0)
	parserCacheErrors.Store(0)
	parserCacheL1Hits.Store(0)
	parserCacheL1Misses.Store(0)
	parserCacheDBHits.Store(0)
	parserCacheDBMisses.Store(0)
	InvalidateTitleParseCache()
}

// LookupTitleParseCache 查询内存级标题解析缓存并记录命中/未命中统计。
func LookupTitleParseCache(rawTitle string) (any, bool) {
	key := NormalizeCacheTitle(rawTitle)
	if key == "" {
		return nil, false
	}
	memTitleCacheMu.RLock()
	val, ok := memTitleCache[key]
	memTitleCacheMu.RUnlock()
	if ok {
		parserCacheL1Hits.Add(1)
		parserCacheHits.Add(1)
		return val, true
	}
	parserCacheL1Misses.Add(1)
	parserCacheMisses.Add(1)
	return nil, false
}

// StoreTitleParseCache 写入内存级标题解析缓存（超过上限时整体轮换以控制内存占用）。
func StoreTitleParseCache(rawTitle string, value any) {
	key := NormalizeCacheTitle(rawTitle)
	if key == "" || value == nil {
		return
	}
	memTitleCacheMu.Lock()
	if len(memTitleCache) >= maxMemTitleCacheEntries {
		memTitleCache = make(map[string]any, 256)
	}
	memTitleCache[key] = value
	memTitleCacheMu.Unlock()
}

// InvalidateTitleParseCache 清空内存级标题解析缓存（自定义正则热更新或清空缓存时调用）。
func InvalidateTitleParseCache() {
	memTitleCacheMu.Lock()
	memTitleCache = make(map[string]any, 256)
	memTitleCacheMu.Unlock()
}

// MemCacheLen 返回内存级标题解析缓存当前条目数。
func MemCacheLen() int {
	memTitleCacheMu.RLock()
	n := len(memTitleCache)
	memTitleCacheMu.RUnlock()
	return n
}

func silentDB() *gorm.DB {
	if database.DB == nil {
		return nil
	}
	return database.DB.Session(&gorm.Session{
		Logger: logger.Default.LogMode(logger.Silent),
	})
}

// CachedTitleResult 缓存的种子标题结构化解析数据
type CachedTitleResult struct {
	RawTitle   string
	CleanTitle string
	Season     int
	Episode    float32
	Subgroup   string
	Resolution string
	Confidence float32
	ResolvedBy string
	CreatedAt  time.Time
}

// NormalizeCacheTitle 规范化缓存标题字符串（清洗控制字符、剥离首尾空白并实施长度保护）
func NormalizeCacheTitle(rawTitle string) string {
	s := sanitizeControlRunes(rawTitle)
	s = truncateRunes(s, maxCacheTitleRunes)
	return strings.TrimSpace(s)
}

// GetCachedTitleResult 从持久化数据库缓存中读取标题解析结果
func GetCachedTitleResult(rawTitle string) (*CachedTitleResult, bool) {
	db := silentDB()
	if db == nil {
		return nil, false
	}
	title := NormalizeCacheTitle(rawTitle)
	if title == "" {
		return nil, false
	}

	var record database.ParserCache
	if err := db.Where("raw_title = ?", title).First(&record).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			parserCacheDBMisses.Add(1)
			parserCacheMisses.Add(1)
		} else {
			parserCacheErrors.Add(1)
		}
		return nil, false
	}

	parserCacheDBHits.Add(1)
	parserCacheHits.Add(1)
	return &CachedTitleResult{
		RawTitle:   record.RawTitle,
		CleanTitle: record.CleanTitle,
		Season:     record.Season,
		Episode:    record.Episode,
		Subgroup:   record.Subgroup,
		Resolution: record.Resolution,
		Confidence: record.Confidence,
		ResolvedBy: record.ResolvedBy,
		CreatedAt:  record.CreatedAt,
	}, true
}

// SaveCachedTitleResult 将解析结果保存到持久化数据库中（防毒策略：拒绝缓存解析失败或零置信度条目）
func SaveCachedTitleResult(rawTitle, cleanTitle string, season int, episode float32, subgroup, resolution string, confidence float32, resolvedBy string) error {
	db := silentDB()
	if db == nil {
		return nil
	}

	title := NormalizeCacheTitle(rawTitle)
	if title == "" {
		return nil
	}

	clean := NormalizeCacheTitle(cleanTitle)

	// 防毒策略 (Cache Poisoning Prevention)：
	// 1. 置信度为 NaN/Inf 或低于阈值（< 0.2）时不存入缓存；
	// 2. 标题完全为空且无有效集数时不存入缓存；
	// 3. 季号或集数出现非法负值时不存入缓存。
	conf64 := float64(confidence)
	if math.IsNaN(conf64) || math.IsInf(conf64, 0) || confidence < minCacheConfidence {
		return nil
	}
	if clean == "" && episode <= 0 {
		return nil
	}
	if season < 0 || season > maxSeasonNumber || episode < 0 || episode > maxEpisodeNumber {
		return nil
	}

	if confidence > 1.0 {
		confidence = 1.0
	}

	// 并发写保护：加锁后先查后更/建，根除 SQLite 下高并发导致的 UNIQUE constraint 报错
	cacheWriteMu.Lock()
	defer cacheWriteMu.Unlock()

	var existing database.ParserCache
	err := db.Where("raw_title = ?", title).First(&existing).Error
	if err == nil {
		// 存在旧缓存：更新解析结果
		return database.DB.Model(&existing).Updates(map[string]interface{}{
			"clean_title": clean,
			"season":      season,
			"episode":     episode,
			"subgroup":    truncateRunes(strings.TrimSpace(subgroup), 128),
			"resolution":  truncateRunes(strings.ToLower(strings.TrimSpace(resolution)), 32),
			"confidence":  confidence,
			"resolved_by": truncateRunes(strings.TrimSpace(resolvedBy), 32),
		}).Error
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		record := database.ParserCache{
			RawTitle:   title,
			CleanTitle: clean,
			Season:     season,
			Episode:    episode,
			Subgroup:   truncateRunes(strings.TrimSpace(subgroup), 128),
			Resolution: truncateRunes(strings.ToLower(strings.TrimSpace(resolution)), 32),
			Confidence: confidence,
			ResolvedBy: truncateRunes(strings.TrimSpace(resolvedBy), 32),
		}
		return database.DB.Create(&record).Error
	}

	parserCacheErrors.Add(1)
	return err
}

// DeleteCachedTitleResult 从数据库中删除指定标题的缓存记录
func DeleteCachedTitleResult(rawTitle string) error {
	if database.DB == nil {
		return nil
	}
	title := NormalizeCacheTitle(rawTitle)
	if title == "" {
		return nil
	}
	cacheWriteMu.Lock()
	defer cacheWriteMu.Unlock()
	return database.DB.Where("raw_title = ?", title).Delete(&database.ParserCache{}).Error
}

// ClearParserCache 清空全部持久化标题缓存与内存缓存
func ClearParserCache() error {
	InvalidateTitleParseCache()
	if database.DB == nil {
		return nil
	}
	cacheWriteMu.Lock()
	defer cacheWriteMu.Unlock()
	return database.DB.Exec("DELETE FROM parser_caches").Error
}
