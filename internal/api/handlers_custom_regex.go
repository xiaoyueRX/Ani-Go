package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/parser"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

func loadCustomRegexSettingsMap() map[string]string {
	result, _ := loadCustomRegexSettingsMapWithErr()
	return result
}

func loadCustomRegexSettingsMapWithErr() (map[string]string, error) {
	result := make(map[string]string, 10)
	if database.DB == nil {
		return result, nil
	}
	var rows []database.Setting
	if err := database.DB.Select("key", "value").Where("key LIKE ?", "custom_regex_%").Find(&rows).Error; err != nil {
		return result, fmt.Errorf("读取自定义正则配置失败: %w", err)
	}
	for _, r := range rows {
		result[r.Key] = r.Value
	}
	return result, nil
}

func hasCustomRegexKey(updates map[string]string) bool {
	for i := 0; i < 10; i++ {
		if _, ok := updates[fmt.Sprintf("custom_regex_%d", i)]; ok {
			return true
		}
	}
	return false
}

// validateCustomRegexSettings 在写库前校验合并后的 custom_regex_0~9 槽位，避免非法正则写入数据库或静默生效。
func validateCustomRegexSettings(updates map[string]string) error {
	if !hasCustomRegexKey(updates) {
		return nil
	}
	merged, err := loadCustomRegexSettingsMapWithErr()
	if err != nil {
		return err
	}
	for i := 0; i < 10; i++ {
		key := fmt.Sprintf("custom_regex_%d", i)
		if val, ok := updates[key]; ok {
			merged[key] = val
		}
	}
	patterns := make([]string, 10)
	for i := 0; i < 10; i++ {
		patterns[i] = strings.TrimSpace(merged[fmt.Sprintf("custom_regex_%d", i)])
	}
	return parser.ValidateCustomRegexSlots(patterns)
}

func loadCustomPatternsFromDB() error {
	m, err := loadCustomRegexSettingsMapWithErr()
	if err != nil {
		return err
	}
	return source.LoadCustomPatternsFromSettings(func(key string) (string, bool) {
		v, ok := m[key]
		return v, ok
	})
}

// handleGetCustomRegex 获取当前自定义正则规则
// GET /api/settings/custom-regex
func (s *Server) handleGetCustomRegex(w http.ResponseWriter, r *http.Request) {
	m, err := loadCustomRegexSettingsMapWithErr()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}
	rawPatterns := make([]string, 10)
	for i := 0; i < 10; i++ {
		rawPatterns[i] = strings.TrimSpace(m[fmt.Sprintf("custom_regex_%d", i)])
	}
	compiled := source.GetCustomRegexPatterns()
	if compiled == nil {
		compiled = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"patterns":      rawPatterns,
		"compiled":      compiled,
		"builtin_count": 8,
	})
}

// handleReloadCustomRegex 从数据库重新加载自定义正则
// POST /api/settings/custom-regex/reload
func (s *Server) handleReloadCustomRegex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}
	if err := loadCustomPatternsFromDB(); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "自定义正则重载失败: " + err.Error()})
		return
	}
	compiled := source.GetCustomRegexPatterns()
	if compiled == nil {
		compiled = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message":  "自定义正则已重新加载",
		"compiled": compiled,
	})
}

// handleTestCustomRegex 测试自定义正则解析效果
// POST /api/settings/custom-regex/test
func (s *Server) handleTestCustomRegex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请输入测试标题"})
		return
	}

	info := source.ParseMikanTitle(req.Title)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"title":          info.Title,
		"raw_title":      info.RawTitle,
		"subgroup":       info.Subgroup,
		"season":         info.Season,
		"catalog_season": parser.CatalogSeason(req.Title),
		"episode":        info.Episode,
		"resolution":     info.Resolution,
		"is_batch":       info.IsBatch,
		"is_special":     info.IsSpecial,
	})
}

// ============================================================
// 插件管理
// ============================================================

// ============================================================
// 搜索番剧
// ============================================================

// handleSearchAnime 搜索番剧资源
// GET /api/search?q=xxx
