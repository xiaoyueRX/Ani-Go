package cloud115

import (
	"encoding/json"
	"log"
	"strings"
	"sync"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var strmAutoStateMu sync.Mutex

// LoadStrmAutoState 在共享互斥锁保护下从数据库读取 115 .strm 自动导出状态。
func LoadStrmAutoState(db *gorm.DB) StrmAutoState {
	strmAutoStateMu.Lock()
	defer strmAutoStateMu.Unlock()
	return loadStrmAutoStateLocked(db)
}

// SaveStrmAutoState 在共享互斥锁保护下持久化完整 115 .strm 自动导出状态。
func SaveStrmAutoState(db *gorm.DB, st StrmAutoState) error {
	strmAutoStateMu.Lock()
	defer strmAutoStateMu.Unlock()
	return saveStrmAutoStateLocked(db, st)
}

// UpdateStrmAutoState 在共享互斥锁保护下原子执行「读取最新状态 → 合入增量变更 → 持久化」，
// 彻底消除手动导出与后台轮询并发写入时的整块盲覆竞态。
func UpdateStrmAutoState(db *gorm.DB, mutate func(*StrmAutoState)) (StrmAutoState, error) {
	strmAutoStateMu.Lock()
	defer strmAutoStateMu.Unlock()

	st := loadStrmAutoStateLocked(db)
	if mutate != nil {
		mutate(&st)
	}
	st.pruneRecords()
	if err := saveStrmAutoStateLocked(db, st); err != nil {
		return st, err
	}
	return st, nil
}

func loadStrmAutoStateLocked(db *gorm.DB) StrmAutoState {
	var st StrmAutoState
	if db == nil {
		return st
	}
	if raw, ok, err := database.GetSettingOptional(db, SettingKeyStrmAutoState); err == nil && ok && strings.TrimSpace(raw) != "" {
		if uerr := json.Unmarshal([]byte(raw), &st); uerr != nil {
			log.Printf("⚠️ [115 .strm 自动导出] 解析状态缓存失败，将重置为空状态: %v", uerr)
		}
	}
	return st
}

func saveStrmAutoStateLocked(db *gorm.DB, st StrmAutoState) error {
	if db == nil {
		return nil
	}
	raw, err := json.Marshal(st)
	if err != nil {
		log.Printf("⚠️ [115 .strm 自动导出] 序列化状态失败: %v", err)
		return err
	}
	if serr := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&database.Setting{
		Key:   SettingKeyStrmAutoState,
		Value: string(raw),
	}).Error; serr != nil {
		log.Printf("⚠️ [115 .strm 自动导出] 持久化状态失败: %v", serr)
		return serr
	}
	return nil
}
