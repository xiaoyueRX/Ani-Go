package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/mcp"
	"gorm.io/gorm"
)

const mcpPolicyMaxBodyBytes = 256 << 10 // 256 KiB

// loadMCPToolPolicy 启动时从数据库 settings 表加载 MCP 工具策略；缺省或损坏时回退至默认 compact 预设。
func (s *Server) loadMCPToolPolicy() {
	if s == nil || s.mcpServer == nil {
		return
	}
	known := s.mcpServer.KnownToolNames()
	policy := mcp.DefaultToolPolicy()

	if database.DB != nil {
		var setting database.Setting
		err := database.DB.Where("key = ?", mcp.SettingKeyToolPolicy).First(&setting).Error
		switch {
		case err == nil && strings.TrimSpace(setting.Value) != "":
			var parsed mcp.ToolPolicy
			if unmarshalErr := json.Unmarshal([]byte(setting.Value), &parsed); unmarshalErr != nil {
				log.Printf("⚠️  [MCP] 解析 %s 失败，回退至默认 compact 策略: %v", mcp.SettingKeyToolPolicy, unmarshalErr)
			} else {
				policy = mcp.SanitizeToolPolicy(parsed, known)
			}
		case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
			log.Printf("⚠️  [MCP] 读取 %s 失败，回退至默认 compact 策略: %v", mcp.SettingKeyToolPolicy, err)
		}
	}

	s.mcpServer.SetToolPolicy(policy)
	snap := s.mcpServer.ListPolicySnapshot()
	log.Printf("🧩 [MCP] 工具策略已加载: profile=%s direct=%d search_only=%d disabled=%d tokens=%d/%d (节省 %.1f%%)",
		snap.Policy.Profile,
		snap.Summary.DirectCount,
		snap.Summary.SearchOnlyCount,
		snap.Summary.DisabledCount,
		snap.Summary.DirectEstimatedTokens,
		snap.Summary.FullEstimatedTokens,
		snap.Summary.SavedPct,
	)
}

// handleGetMCPToolPolicy 获取当前 MCP 工具策略、分类汇总、Token 统计与全部工具明细。
// GET /api/mcp/tools/policy
func (s *Server) handleGetMCPToolPolicy(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.mcpServer == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "MCP 服务未初始化"})
		return
	}
	writeJSON(w, http.StatusOK, s.mcpServer.ListPolicySnapshot())
}

// handleUpdateMCPToolPolicy 校验并持久化 MCP 工具策略，立即热生效无需重启。
// PUT /api/mcp/tools/policy
func (s *Server) handleUpdateMCPToolPolicy(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.mcpServer == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "MCP 服务未初始化"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, mcpPolicyMaxBodyBytes)
	var req mcp.ToolPolicy
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{Error: "请求体过大"})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求 JSON 格式错误"})
		return
	}

	known := s.mcpServer.KnownToolNames()
	if err := mcp.ValidateToolPolicy(req, known); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}

	// SanitizeToolPolicy 同时执行去重、排序与规范化
	normalized := mcp.SanitizeToolPolicy(req, known)
	raw, err := json.Marshal(normalized)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "策略序列化失败"})
		return
	}

	s.settingsMu.Lock()
	setting := database.Setting{
		Key:   mcp.SettingKeyToolPolicy,
		Value: string(raw),
	}
	if err := database.DB.WithContext(r.Context()).Where("key = ?", mcp.SettingKeyToolPolicy).Assign(setting).FirstOrCreate(&setting).Error; err != nil {
		s.settingsMu.Unlock()
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存 MCP 工具策略失败"})
		return
	}

	s.mcpServer.SetToolPolicy(normalized)
	s.settingsMu.Unlock()
	snap := s.mcpServer.ListPolicySnapshot()
	log.Printf("🧩 [MCP] 工具策略已热更新: profile=%s direct=%d search_only=%d disabled=%d tokens=%d/%d (节省 %.1f%%)",
		snap.Policy.Profile,
		snap.Summary.DirectCount,
		snap.Summary.SearchOnlyCount,
		snap.Summary.DisabledCount,
		snap.Summary.DirectEstimatedTokens,
		snap.Summary.FullEstimatedTokens,
		snap.Summary.SavedPct,
	)
	writeJSON(w, http.StatusOK, snap)
}
