package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/config"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/downloader"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/notifier"
	"gorm.io/gorm"
)

// ============================================================
// 设置
// ============================================================

type settingsRequest struct {
	Settings map[string]string `json:"settings"`
}

// handleGetSettings 获取所有设置
// GET /api/settings
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	var settings []database.Setting
	if err := database.DB.WithContext(r.Context()).Find(&settings).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "获取设置失败"})
		return
	}

	result := make(map[string]string, len(settings))
	for _, setting := range settings {
		if internalPluginSetting(setting.Key) || strings.EqualFold(setting.Key, "MCP_TOKEN_CONFIGURED") {
			continue
		}
		val := setting.Value
		if strings.EqualFold(setting.Key, "MCP_TOKEN") {
			result["MCP_TOKEN_CONFIGURED"] = strconv.FormatBool(strings.TrimSpace(val) != "")
			continue
		}
		if sensitiveSetting(setting.Key) {
			val = ""
		}
		result[setting.Key] = val
	}
	writeJSON(w, http.StatusOK, result)
}

// handleUpdateSettings 批量更新设置
// PUT /api/settings
func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	if len(req.Settings) == 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "未提供任何设置项"})
		return
	}

	if err := validatePollingIntervals(req.Settings); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	var cfg config.DownloadersConfig
	var changed bool
	newAvatar, avatarChanged := req.Settings[avatarSettingKey]
	var previousAvatar string
	err := database.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if avatarChanged {
			if err := tx.Model(&database.Setting{}).Select("value").Where("key = ?", avatarSettingKey).Scan(&previousAvatar).Error; err != nil {
				return err
			}
		}
		var err error
		cfg, changed, err = applySettings(tx, req.Settings)
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存设置失败"})
		return
	}

	if avatarChanged && previousAvatar != newAvatar {
		removeUploadedAvatar(previousAvatar)
	}

	log.Printf("✅ 已更新 %d 项设置", len(req.Settings))
	for _, key := range []string{"RSS_INTERVAL", "ORGANIZER_INTERVAL", "SUPPLEMENT_INTERVAL", "BGMTV_SYNC_INTERVAL", "SEED_CLEANUP_INTERVAL", "WASH_CLEANUP_INTERVAL", "MEDIA_SYNC_INTERVAL", "BGMTV_TOKEN_CHECK_INTERVAL", "SEED_AUTO_CLEANUP_INTERVAL"} {
		if _, ok := req.Settings[key]; ok && s.reloadIntervals != nil {
			s.reloadIntervals()
			break
		}
	}

	// 热重载通知系统（全渠道即时生效）
	if s.notifyMgr != nil {
		s.notifyMgr.ReloadNotifiers(notifier.BuildAllNotifiersFromSettingsAndEnv())
	}

	// 热重载下载器实例（支持切换 qBittorrent/Transmission/Aria2 无需重启）
	if dyn, ok := s.downloader.(*downloader.DynamicDownloader); ok && changed {
		dyn.Swap(downloader.NewConfigured(cfg))
	}

	// 热重载自定义正则规则
	loadCustomPatternsFromDB()

	_, cronChanged := req.Settings["BACKUP_CRON"]
	_, keepChanged := req.Settings["BACKUP_KEEP_COUNT"]
	if s.backupManager != nil && (cronChanged || keepChanged) {
		if err := s.backupManager.ReloadSchedule(); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "设置已保存，定时备份重载失败"})
			return
		}
	}

	_, bgmDomainUpdated := req.Settings["BGMTV_DOMAIN"]
	_, bgmMirrorsUpdated := req.Settings["BGMTV_MIRROR_DOMAINS"]
	if bgmDomainUpdated || bgmMirrorsUpdated {
		// 当更新了 Bangumi 域名/镜像配置时，立即热更新常驻 s.md 实例域名
		_ = s.resolveLiveBGMProvider("")
	}

	// 若更新了 Bangumi Token（跳过前端掩码回传的精确空串 ""；纯空白如 "   " 表示显式清空），立即热更新 BGM 客户端并触发 Token 健康校验
	if rawTok, bgmTokenUpdated := req.Settings["BGMTV_USER_TOKEN"]; bgmTokenUpdated && rawTok != "" {
		provider := s.resolveLiveBGMProvider("")
		provider.SetUserToken(strings.TrimSpace(rawTok))
		checkCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		bgmStatus := mediasync.CheckBGMToken(checkCtx, database.DB, provider, "settings_update")
		if isBGMToken401Status(bgmStatus) {
			s.notifyBGMToken401(checkCtx, "settings_update", bgmStatus, "")
		}
		cancel()
		writeJSON(w, http.StatusOK, map[string]any{
			"message":          "设置已更新",
			"bgm_token_status": bgmStatus,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "设置已更新"})
}

// handleGetLogs 读取系统日志尾部，默认返回最近 100 行。
// GET /api/logs?lines=50
func (s *Server) handleGetLogs(w http.ResponseWriter, r *http.Request) {
	linesStr := r.URL.Query().Get("lines")
	lines := 100
	if linesStr != "" {
		if n, err := strconv.Atoi(linesStr); err == nil && n > 0 && n <= 500 {
			lines = n
		}
	}

	f, err := os.Open(s.logPath)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"lines": []string{},
			"total": 0,
		})
		return
	}
	defer f.Close()

	recent, total := readLogTail(f, lines)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"lines": recent,
		"total": total,
	})
}

func readLogTail(f *os.File, limit int) ([]string, int) {
	info, err := f.Stat()
	if err != nil {
		return []string{}, 0
	}
	var buf [4096]byte
	var chunks []string
	breaks := 0
	for pos := info.Size(); pos > 0 && breaks < limit; {
		n := min(pos, int64(len(buf)))
		pos -= n
		if _, err := f.ReadAt(buf[:n], pos); err != nil {
			return []string{}, 0
		}
		// 每个块保留独立内容，只统计本块的换行，最后一次合并。
		chunk := string(buf[:n])
		if len(chunks) == 0 {
			chunk = strings.TrimRight(chunk, "\n")
			if chunk == "" {
				continue
			}
		}
		chunks = append(chunks, chunk)
		breaks += strings.Count(chunk, "\n")
	}
	if len(chunks) == 0 {
		return []string{}, 0
	}
	slices.Reverse(chunks)
	all := strings.Split(strings.Join(chunks, ""), "\n")
	return all[max(0, len(all)-limit):], len(all)
}

func getSettingValue(key string) string {
	var s database.Setting
	if err := database.DB.Where("key = ?", key).Limit(1).Find(&s).Error; err != nil {
		return ""
	}
	return s.Value
}

// ============================================================
// 数据迁移
// ============================================================

type changePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if req.OldPassword == "" || req.NewPassword == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "密码不能为空"})
		return
	}
	if len(req.NewPassword) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "新密码不能少于6位"})
		return
	}
	if req.OldPassword == req.NewPassword {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "新密码不能与旧密码相同"})
		return
	}
	claims, ok := r.Context().Value("claims").(*auth.Claims)
	if !ok || claims == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
		return
	}
	var user database.User
	if err := database.DB.WithContext(r.Context()).Where("username = ? AND token_version = ?", claims.Username, claims.TokenVersion).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "登录已过期，请重新登录"})
		} else {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "账户数据暂时不可用"})
		}
		return
	}
	if !auth.CheckPassword(req.OldPassword, user.PasswordHash) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "旧密码错误"})
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "密码加密失败"})
		return
	}
	result := database.DB.WithContext(r.Context()).Model(&database.User{}).
		Where("id = ? AND token_version = ?", user.ID, user.TokenVersion).
		Updates(map[string]any{"password_hash": hash, "token_version": gorm.Expr("token_version + 1")})
	if result.Error != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "无法保存密码，请稍后重试"})
		return
	}
	if result.RowsAffected == 0 {
		writeJSON(w, http.StatusConflict, errorResponse{Error: "账户已经更新，请重新登录"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "密码修改成功"})
}

// ============================================================
// RSS 源深度解析探针
// ============================================================

// handleGenerateMCPToken 生成并持久化新的 MCP Token
// POST /api/mcp/token/generate
func (s *Server) handleGenerateMCPToken(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "生成 Token 失败"})
		return
	}
	token := hex.EncodeToString(b)

	setting := database.Setting{Key: "MCP_TOKEN", Value: token}
	if err := database.DB.Where("key = ?", "MCP_TOKEN").Assign(setting).FirstOrCreate(&setting).Error; err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "持久化 Token 失败"})
		return
	}

	if s.mcpServer != nil {
		s.mcpServer.Close()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{
		"token": token,
	})
}
