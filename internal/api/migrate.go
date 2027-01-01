package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/migrate"
)

type migrateRequest struct {
	SourcePath string `json:"source_path"`
}

// handleMigrateData 导入 AutoBangumi SQLite 或 ani-rss 的订阅清单与备份
// 支持 JSON ({"source_path": "data/..."}) 与 multipart/form-data (上传 .db 文件)
// POST /api/migrate
func (s *Server) handleMigrateData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}

	if s.pluginManager != nil && !s.pluginManager.IsPluginActive("data-migrate") {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "数据导入与迁移插件 (data-migrate) 当前未运行，请在插件管理中检查状态"})
		return
	}

	var sourcePath string
	var needCleanup bool

	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		// 处理文件上传
		r.Body = http.MaxBytesReader(w, r.Body, (50<<20)+(1<<20))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "上传文件解析失败: " + err.Error()})
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		file, handler, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请选择要上传的数据库文件 (file)"})
			return
		}
		defer file.Close()
		if handler.Size > 50<<20 {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{Error: "导入文件不能超过 50 MiB"})
			return
		}

		ext := strings.ToLower(filepath.Ext(handler.Filename))
		if ext != ".db" && ext != ".sqlite" && ext != ".sqlite3" && ext != ".json" && ext != ".zip" {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请上传 AutoBangumi SQLite、ani.v2.json 或 ani-rss ZIP 备份"})
			return
		}

		if err := os.MkdirAll("data", 0755); err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "创建 data 目录失败"})
			return
		}

		dest, err := os.CreateTemp("data", "upload_migrate_*"+ext)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存上传文件失败: " + err.Error()})
			return
		}
		tempPath := dest.Name()
		if _, err := io.Copy(dest, file); err != nil {
			dest.Close()
			os.Remove(tempPath)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "写入文件失败: " + err.Error()})
			return
		}
		if err := dest.Close(); err != nil {
			os.Remove(tempPath)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "导入文件写入失败"})
			return
		}

		sourcePath = tempPath
		needCleanup = true
	} else {
		// JSON 路径参数
		var req migrateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
			return
		}
		if req.SourcePath == "" {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请提供 source_path（源数据库文件路径）或上传文件"})
			return
		}

		// 安全校验：限制迁移文件只能在 data/ 目录下，防止读取任意 SQLite 文件
		cleanPath := filepath.ToSlash(filepath.Clean(req.SourcePath))
		dataDir := "data"
		if !filepath.IsAbs(req.SourcePath) {
			if !strings.HasPrefix(cleanPath, dataDir+"/") && cleanPath != dataDir {
				writeJSON(w, http.StatusForbidden, errorResponse{Error: "迁移文件路径必须在 data/ 目录下"})
				return
			}
		} else {
			absDataDir, _ := filepath.Abs(dataDir)
			slashAbsDataDir := filepath.ToSlash(absDataDir)
			if !strings.HasPrefix(cleanPath, slashAbsDataDir+"/") && cleanPath != slashAbsDataDir {
				writeJSON(w, http.StatusForbidden, errorResponse{Error: "迁移文件路径必须在 data/ 目录下"})
				return
			}
		}
		sourcePath = req.SourcePath
	}

	if needCleanup {
		defer os.Remove(sourcePath)
	}

	stats, err := migrate.MigrateFromPath(sourcePath)
	if err != nil {
		if errors.Is(err, migrate.ErrInvalidInput) {
			log.Printf("⚠️  数据迁移输入格式无效: %v", err)
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "迁移文件格式无效: " + err.Error()})
			return
		}
		log.Printf("❌ 数据迁移失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "迁移失败: " + err.Error()})
		return
	}

	log.Printf("✅ 数据迁移成功: 迁移了 %d 条订阅, %d 集, %d 下载记录",
		stats.Subscriptions, stats.Episodes, stats.Downloads)

	if s.eventBus != nil {
		s.eventBus.Publish(core.Event{
			Type: "data.migrate",
			Time: time.Now(),
			Payload: map[string]interface{}{
				"subscriptions": stats.Subscriptions,
				"episodes":      stats.Episodes,
				"downloads":     stats.Downloads,
			},
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "迁移成功",
		"stats":   stats,
	})
}
