package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"gorm.io/gorm"
)

// handleEventStream 实时事件流 (SSE)
func (s *Server) handleEventStream(w http.ResponseWriter, r *http.Request) {
	// 从 Query 参数提取 Token (针对 EventSource 无法设置 Header 的限制)
	tokenString := r.URL.Query().Get("token")
	if tokenString == "" {
		// 如果 Query 没带，尝试从 Header 拿
		authHeader := r.Header.Get("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenString = authHeader[7:]
		}
	}

	if tokenString != "" {
		claims, err := auth.ValidateToken(tokenString)
		if err != nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		// 简单的 Token 版本校验
		var user database.User
		if err := database.DB.WithContext(r.Context()).Where("username = ? AND token_version = ?", claims.Username, claims.TokenVersion).First(&user).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				http.Error(w, "账户数据暂时不可用", http.StatusServiceUnavailable)
				return
			}

			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
	} else {
		// 强制要求鉴权
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	_, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported!", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// 订阅所有事件
	eventChan := make(chan core.Event, 32)
	handler := func(ev core.Event) {
		select {
		case eventChan <- ev:
		default:
			// 缓冲区满，丢弃旧事件
		}
	}

	// 订阅所有类型的事件
	// 这里我们需要 EventBus 支持订阅所有，或者手动枚举
	// 暂且订阅几个关键事件
	types := []string{
		core.EventSubscriptionAdded,
		core.EventDownloadStarted,
		core.EventDownloadCompleted,
		core.EventFileOrganized,
		core.EventSupplementTriggered,
		core.EventSupplementCompleted,
		"supplement.progress", // 新增进度事件
		"alert.created",       // 站内告警实时红点更新
	}

	ids := make([]core.SubscriptionID, 0, len(types))
	for _, t := range types {
		id := s.eventBus.Subscribe(t, handler)
		ids = append(ids, id)
	}
	defer func() {
		for i, t := range types {
			s.eventBus.Unsubscribe(t, ids[i])
		}
	}()

	if err := httpx.WriteSSEFrame(w, "data: {\"type\": \"connected\"}\n\n"); err != nil {
		return
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if err := httpx.WriteSSEFrame(w, ": heartbeat\n\n"); err != nil {
				return
			}
		case ev := <-eventChan:
			data, _ := json.Marshal(ev)
			if err := httpx.WriteSSEFrame(w, fmt.Sprintf("data: %s\n\n", data)); err != nil {
				return
			}
		}
	}
}
