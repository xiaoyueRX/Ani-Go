package api

import (
	"net/http"

	"github.com/xiaoyueRX/Ani-Go/internal/update"
)

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	v := s.version
	if v == "" {
		v = "v0.6.0"
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"version": v,
		"changelog": []string{
			"🏛️ 微内核与插件解耦架构：主干专注于五步极速流水线，周边生态全插拔，停用时 0 协程、0 网络、0 错误日志",
			"🧠 智能消歧与 Token 熔断保护：Bangumi 放送时间对齐（0 Token 化解 95% 歧义）、终身唯一 SQLite 解析缓存与每日限额熔断",
			"🤖 原生外部 AI 控制 (MCP Server)：标准 SSE + Bearer 强鉴权，暴露 6 项业务运维工具与 4 项系统治理工具",
			"🛡️ 做种生命周期与磁盘防爆急停：完成做种仅删任务记录永不删物理硬链接，剩余空间 < 5GB 自动熔断阻断新增下载",
			"👁️ 媒体整理 Dry-Run 预检：提供路径预览与冲突检测 API，无写入安全预测整理结果",
			"⚡ 下载器高可用与深度加固：Aria2 / Transmission URL 自动清洗、qB 超时防护、下载器连通性一键测试",
		},
	})
}

// handleCheckUpdate 检查云端最新版本
func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	mgr := update.DefaultManager
	if mgr == nil {
		mgr = update.InitManager(s.version)
	}
	info, err := mgr.CheckUpdate(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"current_version": s.version,
			"has_update":      false,
			"error":           err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// handleGetUpdateProgress 获取更新进度
func (s *Server) handleGetUpdateProgress(w http.ResponseWriter, r *http.Request) {
	mgr := update.DefaultManager
	if mgr == nil {
		mgr = update.InitManager(s.version)
	}
	writeJSON(w, http.StatusOK, mgr.GetProgress())
}

// handleExecuteUpdate 执行一键平滑更新
func (s *Server) handleExecuteUpdate(w http.ResponseWriter, r *http.Request) {
	mgr := update.DefaultManager
	if mgr == nil {
		mgr = update.InitManager(s.version)
	}
	if err := mgr.ExecuteUpdate(r.Context()); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "已成功下发平滑更新指令"})
}

// countStalledEpisodes 统计订阅下所有卡住的剧集数
