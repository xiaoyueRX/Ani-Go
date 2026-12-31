package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/plugin"
)

// ============================================================
// AI 模型列表获取
// ============================================================

type aiModelsRequest struct {
	Protocol string `json:"protocol"`
	Endpoint string `json:"endpoint"`
	ApiKey   string `json:"apiKey"`
}

// handleGetAIModels 获取 AI 模型列表
// POST /api/ai/models
func (s *Server) handleGetAIModels(w http.ResponseWriter, r *http.Request) {
	var req aiModelsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}

	if req.Endpoint == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请先填写端点地址"})
		return
	}

	models, err := s.fetchModelsFromProvider(req.Protocol, req.Endpoint, req.ApiKey)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"models":  models,
	})
}

// fetchModelsFromProvider 根据协议从提供商获取模型列表
func (s *Server) fetchModelsFromProvider(protocol, endpoint, apiKey string) ([]string, error) {
	ctx := context.Background()

	switch protocol {
	case "openai", "":
		return s.fetchOpenAIModels(ctx, endpoint, apiKey)
	case "google":
		return s.fetchGoogleModels(ctx, endpoint, apiKey)
	case "anthropic":
		return s.fetchAnthropicModels(ctx, endpoint, apiKey)
	case "ollama":
		return s.fetchOllamaModels(ctx, endpoint)
	default:
		// 默认尝试 OpenAI 兼容格式
		return s.fetchOpenAIModels(ctx, endpoint, apiKey)
	}
}

// normalizeOpenAIModelsEndpoint 规范化 OpenAI 兼容端点为 .../v1/models（剥离 /v1 后的尾部路径，避免拼出 .../v1/chat/completions/models）
func normalizeOpenAIModelsEndpoint(endpoint string) string {
	raw := strings.TrimSpace(endpoint)
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		p := strings.TrimRight(u.Path, "/")
		if idx := strings.Index(p, "/v1/"); idx >= 0 {
			p = p[:idx+3]
		} else if !strings.HasSuffix(p, "/v1") {
			for _, suffix := range []string{"/chat/completions", "/completions", "/responses", "/models"} {
				if strings.HasSuffix(p, suffix) {
					p = strings.TrimSuffix(p, suffix)
					break
				}
			}
			p = strings.TrimRight(p, "/") + "/v1"
		}
		u.Path = p + "/models"
		u.RawQuery = ""
		u.Fragment = ""
		return u.String()
	}

	modelsEndpoint := strings.TrimRight(raw, "/")
	if idx := strings.Index(modelsEndpoint, "/v1/"); idx >= 0 {
		modelsEndpoint = modelsEndpoint[:idx+3]
	} else if !strings.HasSuffix(modelsEndpoint, "/v1") {
		for _, suffix := range []string{"/chat/completions", "/completions", "/responses", "/models"} {
			if strings.HasSuffix(modelsEndpoint, suffix) {
				modelsEndpoint = strings.TrimSuffix(modelsEndpoint, suffix)
				break
			}
		}
		modelsEndpoint = strings.TrimRight(modelsEndpoint, "/") + "/v1"
	}
	return modelsEndpoint + "/models"
}

// fetchOpenAIModels 获取 OpenAI 兼容格式的模型列表
func (s *Server) fetchOpenAIModels(ctx context.Context, endpoint, apiKey string) ([]string, error) {
	// 规范化端点：确保以 /v1/models 结尾
	modelsEndpoint := normalizeOpenAIModelsEndpoint(endpoint)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsEndpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := newAPIHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API 返回状态码 %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("解析响应失败: %w", err)
	}

	models := make([]string, 0, len(result.Data))
	for _, m := range result.Data {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	return models, nil
}

// fetchGoogleModels 获取 Google Gemini 模型列表
func (s *Server) fetchGoogleModels(ctx context.Context, endpoint, apiKey string) ([]string, error) {
	// Google 使用不同的端点格式
	modelsEndpoint := strings.TrimSuffix(endpoint, "/")
	if !strings.Contains(modelsEndpoint, "generativelanguage.googleapis.com") {
		modelsEndpoint = "https://generativelanguage.googleapis.com"
	}
	modelsEndpoint = modelsEndpoint + "/v1beta/models?key=" + url.QueryEscape(apiKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsEndpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := newAPIHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API 返回状态码 %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Models []struct {
			Name string `json:"name"` // 格式: models/gemini-1.5-pro
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("解析响应失败: %w", err)
	}

	models := make([]string, 0, len(result.Models))
	for _, m := range result.Models {
		// 提取模型名: models/gemini-1.5-pro -> gemini-1.5-pro
		if strings.HasPrefix(m.Name, "models/") {
			models = append(models, m.Name[7:])
		} else {
			models = append(models, m.Name)
		}
	}
	return models, nil
}

// fetchAnthropicModels 获取 Anthropic 模型列表
// Anthropic 没有公开的模型列表 API，返回常用模型
func (s *Server) fetchAnthropicModels(ctx context.Context, endpoint, apiKey string) ([]string, error) {
	// Anthropic 官方模型列表（硬编码备选）
	return []string{
		"claude-3-5-sonnet-20241022",
		"claude-3-5-haiku-20241022",
		"claude-3-opus-20240229",
		"claude-3-sonnet-20240229",
		"claude-3-haiku-20240307",
	}, nil
}

// fetchOllamaModels 获取 Ollama 本地模型列表
func (s *Server) fetchOllamaModels(ctx context.Context, endpoint string) ([]string, error) {
	modelsEndpoint := strings.TrimSuffix(endpoint, "/") + "/api/tags"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsEndpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}

	client := newAPIHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API 返回状态码 %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Models []struct {
			Name string `json:"name"` // 格式: llama3.1:8b
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("解析响应失败: %w", err)
	}

	models := make([]string, 0, len(result.Models))
	for _, m := range result.Models {
		if m.Name != "" {
			models = append(models, m.Name)
		}
	}
	return models, nil
}

// handleListPlugins 获取标准化插件列表（含健康状态、错误摘要与订阅事件）
func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	if s.pluginManager == nil {
		writeJSON(w, http.StatusOK, []plugin.PluginInfo{})
		return
	}
	writeJSON(w, http.StatusOK, s.pluginManager.GetPluginList())
}

// handleGetCustomPlugins 获取所有自定义 Webhook 插件列表
func (s *Server) handleGetCustomPlugins(w http.ResponseWriter, r *http.Request) {
	if s.pluginManager == nil {
		writeJSON(w, http.StatusOK, []plugin.PluginInfo{})
		return
	}
	all := s.pluginManager.GetPluginList()
	custom := make([]plugin.PluginInfo, 0, len(all))
	for _, p := range all {
		if !p.IsBuiltIn {
			custom = append(custom, p)
		}
	}
	writeJSON(w, http.StatusOK, custom)
}

// handleTogglePlugin 界面化切换插件状态（支持 POST /api/plugins/toggle 与 POST /api/plugins/{id}/toggle）
func (s *Server) handleTogglePlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "插件管理器未初始化"})
		return
	}

	var req struct {
		ID      string `json:"id"`
		Enabled *bool  `json:"enabled"`
	}

	if !decodePluginRequest(w, r, &req, false) {
		return
	}

	// 兼容支持路径变量: POST /api/plugins/{id}/toggle
	pathID := strings.TrimSpace(r.PathValue("id"))
	if pathID != "" {
		req.ID = pathID
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "插件 ID 不能为空"})
		return
	}
	if req.Enabled == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "缺少 enabled 参数"})
		return
	}

	s.pluginReloadMu.Lock()
	defer s.pluginReloadMu.Unlock()

	if err := s.pluginManager.TogglePlugin(req.ID, *req.Enabled); err != nil {
		if errors.Is(err, plugin.ErrPluginNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "插件不存在"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "更新插件状态失败"})
		return
	}

	st, lastErr := s.pluginManager.GetPluginStatus(req.ID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "插件状态已更新",
		"id":      req.ID,
		"enabled": *req.Enabled,
		"status":  st,
		"error":   lastErr,
	})
}

// handleSavePlugin 添加或编辑自定义插件
func (s *Server) handleSavePlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "插件管理器未初始化"})
		return
	}
	var req struct {
		plugin.PluginInfo
		Secret *string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "请求格式错误"})
		return
	}
	p := req.PluginInfo
	s.pluginReloadMu.Lock()
	defer s.pluginReloadMu.Unlock()

	info, err := s.pluginManager.SaveCustomPluginInfo(p, req.Secret)
	if err != nil {
		switch {
		case errors.Is(err, plugin.ErrReservedPluginID):
			writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
		case errors.Is(err, plugin.ErrInvalidPluginManifest):
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "保存插件配置失败"})
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "插件配置已保存",
		"id":      info.ID,
		"enabled": info.Enabled,
		"status":  info.Status,
	})
}

// handleDeletePlugin 删除自定义插件
func (s *Server) handleDeletePlugin(w http.ResponseWriter, r *http.Request) {
	if s.pluginManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "插件管理器未初始化"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		id = strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/plugins/"))
	}
	if id == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "缺少插件 ID"})
		return
	}

	s.pluginReloadMu.Lock()
	defer s.pluginReloadMu.Unlock()

	if err := s.pluginManager.DeletePlugin(id); err != nil {
		switch {
		case errors.Is(err, plugin.ErrReservedPluginID):
			writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
		case errors.Is(err, plugin.ErrPluginNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "插件不存在"})
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "删除插件配置失败"})
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "插件已删除",
		"id":      id,
	})
}

// handleReloadPlugins 重新加载插件配置（并发防抖与恐慌隔离）
// POST /api/plugins/reload
func (s *Server) handleReloadPlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "仅支持 POST"})
		return
	}
	if s.pluginManager == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "插件管理器未初始化"})
		return
	}

	s.pluginReloadMu.Lock()
	defer s.pluginReloadMu.Unlock()

	defer func() {
		if recover() != nil {
			log.Print("❌ [API] 重载插件时发生异常")
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "重载插件异常"})
		}
	}()

	if err := s.pluginManager.Load(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "重载插件配置失败，请检查数据库和插件配置后重试"})
		return
	}
	if s.notifyMgr != nil && s.notifyMgr.IsEnabled() {
		s.notifyMgr.Reload()
	}
	plugins := s.pluginManager.GetPluginList()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "插件已重新加载",
		"count":   len(plugins),
		"plugins": plugins,
	})
}
