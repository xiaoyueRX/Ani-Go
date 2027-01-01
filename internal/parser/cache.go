package parser

import (
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	// maxCacheTitleRunes 缓存标题最大字符长度，超出截断以防止超长脏数据撑爆数据库
	maxCacheTitleRunes = 1000
	// minCacheConfidence 允许写入持久化缓存的最低置信度阈值（防毒策略）
	minCacheConfidence = 0.2
	// maxMemTitleCacheEntries 内存标题解析缓存总上限，避免 RSS 长期运行导致内存无界增长
	maxMemTitleCacheEntries = 2048
	// maxMemTitleCacheGenEntries 双世代缓存单代上限（active + prev <= 2048），避免整表清空引发缓存悬崖
	maxMemTitleCacheGenEntries = maxMemTitleCacheEntries / 2
)

type memTitleCacheEntry struct {
	parsed   any
	dbResult *CachedTitleResult
}

var (
	// cacheWriteMu 互斥锁，保障 SQLite 并发写入时杜绝 FirstOrCreate 唯一索引冲突
	cacheWriteMu sync.Mutex

	// memTitleCacheActive / memTitleCachePrev 双世代内存标题解析缓存（避免高频重复解析每次都回源正则/SQLite，同时防止周期性整表清空）
	memTitleCacheMu     sync.RWMutex
	memTitleCacheActive = make(map[string]memTitleCacheEntry, 256)
	memTitleCachePrev   = make(map[string]memTitleCacheEntry)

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

func cloneCachedTitleResult(src *CachedTitleResult) *CachedTitleResult {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

func rotateMemTitleCacheLocked() {
	memTitleCachePrev = memTitleCacheActive
	memTitleCacheActive = make(map[string]memTitleCacheEntry, 256)
}

func lookupMemTitleEntry(key string) (memTitleCacheEntry, bool) {
	memTitleCacheMu.RLock()
	if entry, ok := memTitleCacheActive[key]; ok {
		memTitleCacheMu.RUnlock()
		return entry, true
	}
	_, inPrev := memTitleCachePrev[key]
	memTitleCacheMu.RUnlock()
	if !inPrev {
		return memTitleCacheEntry{}, false
	}

	// 命中上一世代时提升到当前世代，保持热条目不被下一轮淘汰
	memTitleCacheMu.Lock()
	defer memTitleCacheMu.Unlock()
	if entry, ok := memTitleCacheActive[key]; ok {
		return entry, true
	}
	entry, ok := memTitleCachePrev[key]
	if !ok {
		return memTitleCacheEntry{}, false
	}
	delete(memTitleCachePrev, key)
	if len(memTitleCacheActive) >= maxMemTitleCacheGenEntries {
		rotateMemTitleCacheLocked()
	}
	memTitleCacheActive[key] = entry
	return entry, true
}

func upsertMemTitleEntry(key string, mutate func(*memTitleCacheEntry)) {
	memTitleCacheMu.Lock()
	defer memTitleCacheMu.Unlock()

	entry, ok := memTitleCacheActive[key]
	if !ok {
		if prevEntry, inPrev := memTitleCachePrev[key]; inPrev {
			entry = prevEntry
			delete(memTitleCachePrev, key)
		}
		if len(memTitleCacheActive) >= maxMemTitleCacheGenEntries {
			rotateMemTitleCacheLocked()
		}
	}
	mutate(&entry)
	memTitleCacheActive[key] = entry
}

func deleteMemDBResult(key string) {
	memTitleCacheMu.Lock()
	defer memTitleCacheMu.Unlock()

	if entry, ok := memTitleCacheActive[key]; ok {
		entry.dbResult = nil
		if entry.parsed == nil {
			delete(memTitleCacheActive, key)
		} else {
			memTitleCacheActive[key] = entry
		}
	}
	if entry, ok := memTitleCachePrev[key]; ok {
		entry.dbResult = nil
		if entry.parsed == nil {
			delete(memTitleCachePrev, key)
		} else {
			memTitleCachePrev[key] = entry
		}
	}
}

// LookupTitleParseCache 查询内存级标题解析缓存并记录命中/未命中统计。
func LookupTitleParseCache(rawTitle string) (any, bool) {
	key := NormalizeCacheTitle(rawTitle)
	if key == "" {
		return nil, false
	}
	if entry, ok := lookupMemTitleEntry(key); ok && entry.parsed != nil {
		parserCacheL1Hits.Add(1)
		parserCacheHits.Add(1)
		return entry.parsed, true
	}
	parserCacheL1Misses.Add(1)
	parserCacheMisses.Add(1)
	return nil, false
}

// StoreTitleParseCache 写入内存级标题解析缓存（双世代有界淘汰，避免周期性缓存悬崖）。
func StoreTitleParseCache(rawTitle string, value any) {
	key := NormalizeCacheTitle(rawTitle)
	if key == "" || value == nil {
		return
	}
	upsertMemTitleEntry(key, func(entry *memTitleCacheEntry) {
		entry.parsed = value
	})
}

// InvalidateTitleParseCache 清空内存级标题解析缓存（自定义正则热更新或清空缓存时调用）。
func InvalidateTitleParseCache() {
	memTitleCacheMu.Lock()
	memTitleCacheActive = make(map[string]memTitleCacheEntry, 256)
	memTitleCachePrev = make(map[string]memTitleCacheEntry)
	memTitleCacheMu.Unlock()
}

// MemCacheLen 返回内存级标题解析缓存当前条目数（active + prev 去重总数）。
func MemCacheLen() int {
	memTitleCacheMu.RLock()
	n := len(memTitleCacheActive) + len(memTitleCachePrev)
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

// sanitizeCacheDisplayTitle 清洗展示用标题（去除控制字符、剥离首尾空白并截断），保留原始大小写。
func sanitizeCacheDisplayTitle(rawTitle string) string {
	s := sanitizeControlRunes(rawTitle)
	s = truncateRunes(s, maxCacheTitleRunes)
	return strings.TrimSpace(s)
}

// NormalizeCacheTitle 规范化缓存键字符串（清洗控制字符、NFKC 归一、折叠连续空白含不换行/全角空格、统一小写并实施长度保护）
func NormalizeCacheTitle(rawTitle string) string {
	s := sanitizeControlRunes(rawTitle)
	s = norm.NFKC.String(s)
	s = strings.Join(strings.Fields(s), " ")
	s = strings.ToLower(s)
	s = truncateRunes(s, maxCacheTitleRunes)
	return strings.TrimSpace(s)
}

// GetCachedTitleResult 先查内存 L1、未命中时回源持久化数据库缓存并在命中时回填 L1。
func GetCachedTitleResult(rawTitle string) (*CachedTitleResult, bool) {
	return getCachedTitleResult(rawTitle, true)
}

// GetCachedTitleResultAfterL1Miss 供同一次查询已计过 L1 miss 的链路使用，避免 parserCacheMisses 重复计数。
func GetCachedTitleResultAfterL1Miss(rawTitle string) (*CachedTitleResult, bool) {
	return getCachedTitleResult(rawTitle, false)
}

func getCachedTitleResult(rawTitle string, countAggregateMiss bool) (*CachedTitleResult, bool) {
	title := NormalizeCacheTitle(rawTitle)
	if title == "" {
		return nil, false
	}

	if entry, ok := lookupMemTitleEntry(title); ok && entry.dbResult != nil {
		parserCacheL1Hits.Add(1)
		parserCacheHits.Add(1)
		return cloneCachedTitleResult(entry.dbResult), true
	}

	db := silentDB()
	if db == nil {
		return nil, false
	}

	var record database.ParserCache
	err := db.Where("raw_title = ?", title).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if legacy := sanitizeCacheDisplayTitle(rawTitle); legacy != "" && legacy != title {
			err = db.Where("raw_title = ?", legacy).First(&record).Error
		}
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			parserCacheDBMisses.Add(1)
			if countAggregateMiss {
				parserCacheMisses.Add(1)
			}
		} else {
			parserCacheErrors.Add(1)
		}
		return nil, false
	}

	res := &CachedTitleResult{
		RawTitle:   record.RawTitle,
		CleanTitle: record.CleanTitle,
		Season:     record.Season,
		Episode:    record.Episode,
		Subgroup:   record.Subgroup,
		Resolution: record.Resolution,
		Confidence: record.Confidence,
		ResolvedBy: record.ResolvedBy,
		CreatedAt:  record.CreatedAt,
	}
	upsertMemTitleEntry(title, func(entry *memTitleCacheEntry) {
		entry.dbResult = cloneCachedTitleResult(res)
	})
	parserCacheDBHits.Add(1)
	parserCacheHits.Add(1)
	return res, true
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

	clean := sanitizeCacheDisplayTitle(cleanTitle)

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
		// 存在旧缓存：更新解析结果并失效 L1 旧副本，确保下次读取回填最新值
		uerr := database.DB.Model(&existing).Updates(map[string]interface{}{
			"clean_title": clean,
			"season":      season,
			"episode":     episode,
			"subgroup":    truncateRunes(strings.TrimSpace(subgroup), 128),
			"resolution":  truncateRunes(strings.ToLower(strings.TrimSpace(resolution)), 32),
			"confidence":  confidence,
			"resolved_by": truncateRunes(strings.TrimSpace(resolvedBy), 32),
		}).Error
		if uerr == nil {
			deleteMemDBResult(title)
		}
		return uerr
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
		cerr := database.DB.Create(&record).Error
		if cerr == nil {
			deleteMemDBResult(title)
		}
		return cerr
	}

	parserCacheErrors.Add(1)
	return err
}

// DeleteCachedTitleResult 从数据库中删除指定标题的缓存记录并清理对应 L1 副本
func DeleteCachedTitleResult(rawTitle string) error {
	title := NormalizeCacheTitle(rawTitle)
	if title == "" {
		return nil
	}
	deleteMemDBResult(title)
	if database.DB == nil {
		return nil
	}
	cacheWriteMu.Lock()
	defer cacheWriteMu.Unlock()
	if legacy := sanitizeCacheDisplayTitle(rawTitle); legacy != "" && legacy != title {
		return database.DB.Where("raw_title IN ?", []string{title, legacy}).Delete(&database.ParserCache{}).Error
	}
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
