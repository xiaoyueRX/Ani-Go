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
	"regexp"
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
			if strings.TrimSpace(val) == "" {
				continue
			}
			val = ""
		}
		result[setting.Key] = val
	}
	writeJSON(w, http.StatusOK, result)
}

// handleUpdateSettings 批量更新设置
// reloadDownloader 使用最新配置热替换动态下载器实例（供设置更新与恢复备份共用）
func (s *Server) reloadDownloader(cfg config.DownloadersConfig) {
	if dyn, ok := s.downloader.(*downloader.DynamicDownloader); ok && dyn != nil {
		dyn.Swap(downloader.NewConfigured(cfg))
	}
}

// reloadSourceAndMetadata 热重载 Mikan 主域名与常驻 Bangumi Provider 的域名/镜像/Token
func (s *Server) reloadSourceAndMetadata(mikanDomain string, updateMikan bool, updateBGM bool) {
	if updateMikan && s.mikanSrc != nil {
		if trimmed := strings.TrimSpace(mikanDomain); trimmed != "" {
			s.mikanSrc.SetDomain(trimmed)
		}
	}
	if updateBGM {
		_ = s.resolveLiveBGMProvider("")
	}
}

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
	if err := validateCustomRegexSettings(req.Settings); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	s.settingsMu.Lock()
	settingsLocked := true
	unlockSettings := func() {
		if settingsLocked {
			settingsLocked = false
			s.settingsMu.Unlock()
		}
	}
	defer unlockSettings()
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
	if changed {
		s.reloadDownloader(cfg)
	}

	// 热重载自定义正则规则
	if err := loadCustomPatternsFromDB(); err != nil {
		if hasCustomRegexKey(req.Settings) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "自定义正则重载失败: " + err.Error()})
			return
		}
		log.Printf("⚠️  自定义正则重载失败: %v", err)
	}

	_, cronChanged := req.Settings["BACKUP_CRON"]
	_, keepChanged := req.Settings["BACKUP_KEEP_COUNT"]
	if s.backupManager != nil && (cronChanged || keepChanged) {
		if err := s.backupManager.ReloadSchedule(); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "设置已保存，定时备份重载失败"})
			return
		}
	}

	mikanDomain, mikanDomainUpdated := req.Settings["MIKAN_DOMAIN"]
	_, bgmDomainUpdated := req.Settings["BGMTV_DOMAIN"]
	_, bgmMirrorsUpdated := req.Settings["BGMTV_MIRROR_DOMAINS"]
	s.reloadSourceAndMetadata(mikanDomain, mikanDomainUpdated, bgmDomainUpdated || bgmMirrorsUpdated)

	// 若更新了 Bangumi Token（跳过前端掩码回传的精确空串 ""；纯空白如 "   " 表示显式清空），立即热更新 BGM 客户端并触发 Token 健康校验
	if rawTok, bgmTokenUpdated := req.Settings["BGMTV_USER_TOKEN"]; bgmTokenUpdated && rawTok != "" {
		provider := s.resolveLiveBGMProvider("")
		provider.SetUserToken(strings.TrimSpace(rawTok))
		// 提前释放全局设置锁，避免外部 HTTP 请求阻塞其他设置写入
		unlockSettings()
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

	unlockSettings()
	writeJSON(w, http.StatusOK, map[string]string{"message": "设置已更新"})
}

var logRedactionRules = []struct {
	re   *regexp.Regexp
	repl string
}{
	// Query / key-value credentials: access_token=, token=, api_key=, apikey=, secret=, password=, key= (in URL query)
	{regexp.MustCompile(`(?i)\b(access_token|api_key|apikey|token|secret|password|passwd)(\s*[=:]\s*)([^\s&'",;\]}]+)`), `${1}${2}[REDACTED]`},
	{regexp.MustCompile(`(?i)([?&]key=)([^&\s"'\]}]+)`), `${1}[REDACTED]`},
	// Bearer authorization tokens
	{regexp.MustCompile(`(?i)\b(Bearer\s+)([A-Za-z0-9._~+/=-]{6,})`), `${1}[REDACTED]`},
	// Common webhook / bot credential path segments
	{regexp.MustCompile(`(https?://api\.telegram\.org/bot)([^/\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://(?:discord\.com|discordapp\.com)/api/webhooks/\d+/)([^\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://hooks\.slack\.com/services/)([^\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://open\.feishu\.cn/open-apis/bot/v2/hook/)([^\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://api\.day\.app/)([^/\s"'?]+)`), `${1}[REDACTED]`},
	{regexp.MustCompile(`(https?://sctapi\.ftqq\.com/)([^/\s"'?.]+)(\.send)`), `${1}[REDACTED]${3}`},
}

func sanitizeLogLine(line string) string {
	for _, rule := range logRedactionRules {
		line = rule.re.ReplaceAllString(line, rule.repl)
	}
	return line
}

func sanitizeLogLines(lines []string) []string {
	if len(lines) == 0 {
		return lines
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = sanitizeLogLine(line)
	}
	return out
}

// handleGetLogs 读取系统日志尾部，默认返回最近 100 行。
// 响应字段说明：
//   - lines: 最近至多 limit 行日志内容（返回前执行轻量凭据脱敏）；
//   - total: 本次尾部扫描窗口内的总行数（truncated 为 false 时等于文件真实总行数，truncated 为 true 时仅为已读取尾部窗口内的行数，并非全文件总行数）；
//   - truncated: 若未读到文件开头（pos > 0），为 true，表示存在更早的未扫描日志。
// GET /api/logs?lines=50
func (s *Server) handleGetLogs(w http.ResponseWriter, r *http.Request) {
	linesStr := r.URL.Query().Get("lines")
	lines := 100
	if linesStr != "" {
		n, err := strconv.Atoi(strings.TrimSpace(linesStr))
		if err != nil || n <= 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "lines 参数必须是正整数"})
			return
		}
		if n > 500 {
			n = 500
		}
		lines = n
	}

	f, err := os.Open(s.logPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"lines":     []string{},
				"total":     0,
				"truncated": false,
			})
			return
		}
		log.Printf("⚠️  读取系统日志失败 [%s]: %v", s.logPath, err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "读取系统日志失败"})
		return
	}
	defer f.Close()

	recent, total, truncated := readLogTail(f, lines)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"lines":     sanitizeLogLines(recent),
		"total":     total,
		"truncated": truncated,
	})
}

// readLogTail 从文件末尾按 4KB 分块倒序读取至多 limit 行日志。
// 返回值：
//   - lines: 尾部至多 limit 行日志；
//   - total: 本次已扫描尾部块内的行数（truncated == false 时为完整文件行数）；
//   - truncated: 是否因达到 limit 提前停止而未读到文件开头（pos > 0）。
func readLogTail(f *os.File, limit int) ([]string, int, bool) {
	info, err := f.Stat()
	if err != nil {
		return []string{}, 0, false
	}
	var buf [4096]byte
	var chunks []string
	breaks := 0
	pos := info.Size()
	for pos > 0 && breaks < limit {
		n := min(pos, int64(len(buf)))
		pos -= n
		if _, err := f.ReadAt(buf[:n], pos); err != nil {
			return []string{}, 0, false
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
	truncated := pos > 0
	if len(chunks) == 0 {
		return []string{}, 0, truncated
	}
	slices.Reverse(chunks)
	all := strings.Split(strings.Join(chunks, ""), "\n")
	return all[max(0, len(all)-limit):], len(all), truncated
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
