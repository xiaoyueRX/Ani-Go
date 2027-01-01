package database

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

// OrganizerQueuePredicate 与部分索引共用固定状态，让 SQLite 能识别队列条件。
const OrganizerQueuePredicate = "status IN ('downloaded', 'renaming')"

// DownloadQueuePredicate 与部分索引共用活动任务和待绑定条件，让空载下载轮询无需扫描已整理历史。
const DownloadQueuePredicate = "status IN ('downloading', 'submitting', 'retrying', 'downloaded') OR (status = 'organized' AND (torrent_hash = '' OR (torrent_hash >= 'url:' AND torrent_hash < 'url;')))"

// StalledEpisodePredicate 与部分索引共用超时统计的待查状态。
const StalledEpisodePredicate = "status IN ('pending', 'downloading') AND COALESCE(manual_status, '') NOT IN ('failed', 'completed', 'skipped')"

func Init(dbPath string) error {
	// 普通磁盘路径可能位于首次挂载的空卷内。
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		filename, _, _ := strings.Cut(dbPath, "?")
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			return fmt.Errorf("创建数据库目录: %w", err)
		}
	}
	separator := "?"
	if strings.Contains(dbPath, "?") {
		separator = "&"
	}
	var err error
	// 单连接下，事务与后台查询共享 GORM 的预编译缓存会互相等待连接和语句；
	// 限制页缓存为 2 MiB，临时表存内存，控制 NAS 低内存占用。
	DB, err = gorm.Open(sqlite.Open(dbPath+separator+"_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-2000)"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return err
	}

	sqlDB, err := DB.DB()
	if err == nil {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		existingEpisodes := tx.Migrator().HasTable(&Episode{})
		legacyEpisodeStatus := existingEpisodes && !tx.Migrator().HasColumn(&Episode{}, "ManualStatus")
		legacyMovieFeature := existingEpisodes && !tx.Migrator().HasColumn(&Episode{}, "MovieFeature")
		if tx.Migrator().HasIndex(&Episode{}, "idx_episodes_torrent_hash") {
			if err := tx.Migrator().DropIndex(&Episode{}, "idx_episodes_torrent_hash"); err != nil {
				return err
			}
		}
		if err := tx.AutoMigrate(
			&Subscription{},
			&Episode{},
			&DownloadRecord{},
			&Setting{},
			&User{},
			&NotificationLog{},
			&NotificationChannel{},
			&NotificationAlert{},
			&ParserCache{},
			&WashAuditLog{},
			&MediaSyncHistory{},
			&RelayTask{},
		); err != nil {
			return err
		}
		// 整理轮询也负责清理移动后保留的源文件，两次查询只需访问这些待办记录。
		if err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_episode_organizer_work ON episodes(status, deleted_at)
			WHERE deleted_at IS NULL AND (` + OrganizerQueuePredicate + ` OR move_source_path <> '')`).Error; err != nil {
			return err
		}
		var downloadIdxSQL string
		_ = tx.Raw("SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_episode_download_work'").Scan(&downloadIdxSQL).Error
		if downloadIdxSQL != "" && !strings.Contains(strings.ToLower(downloadIdxSQL), "episodes(status, deleted_at, torrent_hash)") {
			if err := tx.Exec(`DROP INDEX IF EXISTS idx_episode_download_work`).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_episode_download_work ON episodes(status, deleted_at, torrent_hash)
			WHERE deleted_at IS NULL AND (` + DownloadQueuePredicate + `)`).Error; err != nil {
			return err
		}
		var stalledIdxSQL string
		_ = tx.Raw("SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_episode_stalled_work'").Scan(&stalledIdxSQL).Error
		if stalledIdxSQL != "" && !strings.Contains(strings.ToLower(stalledIdxSQL), "manual_status") {
			if err := tx.Exec(`DROP INDEX IF EXISTS idx_episode_stalled_work`).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_episode_stalled_work ON episodes(subscription_id, status)
			WHERE deleted_at IS NULL AND ` + StalledEpisodePredicate).Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_episode_client_hash_nocase ON episodes(torrent_hash COLLATE NOCASE)`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_wash_audit_pending ON wash_audit_logs(status, cleanup_after)
			WHERE deleted_at IS NULL AND status = 'pending_cleanup' AND cleanup_cancelled = 0`).Error; err != nil {
			return err
		}
		if err := migrateEpisodeLabels(tx, legacyEpisodeStatus); err != nil {
			return err
		}
		if legacyMovieFeature {
			return migrateMovieFeatures(tx)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// 使用 analysis_limit 限制采样页数后执行 ANALYZE（兼容 modernc.org/sqlite v1.23.1 的 SQLite 3.41.2），
	// 为已有数据表生成 sqlite_stat1，避免大库在 MULTI-INDEX OR / IN / COLLATE NOCASE 查询时误选 deleted_at 索引。
	if err := DB.Connection(func(tx *gorm.DB) error {
		if err := tx.Exec("PRAGMA analysis_limit=400").Error; err != nil {
			return err
		}
		return tx.Exec("ANALYZE").Error
	}); err != nil {
		log.Printf("⚠️ 执行数据库查询统计分析失败: %v", err)
	}

	log.Printf("✅ 数据库初始化完成: %s", dbPath)
	return nil
}

// LoadSettingsMap 单次批量加载全部系统设置，避免启动和热重载阶段逐键 N+1 查询。
func LoadSettingsMap(db *gorm.DB) map[string]string {
	result := make(map[string]string)
	if db == nil {
		return result
	}
	var rows []Setting
	if err := db.Select("key", "value").Find(&rows).Error; err != nil {
		return result
	}
	for _, r := range rows {
		result[r.Key] = r.Value
	}
	return result
}

// InitDefaultUser 只在空用户表中创建管理员，支持部署预置口令。
// 密码使用 Bcrypt 加盐哈希存储，绝不保存明文
func InitDefaultUser(hashFunc func(string) (string, error)) error {
	var count int64
	if err := DB.Model(&User{}).Count(&count).Error; err != nil {
		return fmt.Errorf("查询用户数量失败: %w", err)
	}
	if count > 0 {
		return nil // 已有用户，跳过
	}

	password := os.Getenv("ANIGO_ADMIN_PASSWORD")
	generated := password == ""
	if generated {
		var secret [24]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return err
		}
		password = base64.RawURLEncoding.EncodeToString(secret[:])
	} else if len(password) < 6 || len(password) > 72 {
		return fmt.Errorf("ANIGO_ADMIN_PASSWORD 长度应为 6 到 72 字节")
	}
	hash, err := hashFunc(password)
	if err != nil {
		return err
	}

	user := User{
		Username:     "admin",
		PasswordHash: hash,
	}
	result := DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "username"}}, DoNothing: true}).Create(&user)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return nil
	}

	if generated {
		// 仅向部署控制台显示一次，避免将口令写入 Web 可读取的应用日志。
		fmt.Fprintf(os.Stderr, "Ani-Go 管理员 admin 的首次登录密码：%s\n", password)
	}
	log.Println("已创建管理员账号 admin")
	return nil
}

// GetSettingOptional 静默读取单个 settings 键值，未配置（ErrRecordNotFound）不输出红字 GORM 错误日志。
func GetSettingOptional(db *gorm.DB, key string) (string, bool, error) {
	if db == nil {
		return "", false, nil
	}
	silentLogger := logger.Default.LogMode(logger.Silent)
	if db.Logger != nil {
		silentLogger = db.Logger.LogMode(logger.Silent)
	}
	var s Setting
	err := db.Session(&gorm.Session{Logger: silentLogger}).Where("key = ?", key).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return s.Value, true, nil
}
