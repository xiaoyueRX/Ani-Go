package auth

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

const (
	defaultAuthLogFoldWindow     = 30 * time.Second
	defaultAuthLogFoldMaxEntries = 512
)

type authLogFoldEntry struct {
	windowStart time.Time
	suppressed  int
}

type authLogFolder struct {
	mu         sync.Mutex
	window     time.Duration
	maxEntries int
	nowFunc    func() time.Time
	entries    map[string]*authLogFoldEntry
}

func newAuthLogFolder(window time.Duration) *authLogFolder {
	if window <= 0 {
		window = defaultAuthLogFoldWindow
	}
	return &authLogFolder{
		window:     window,
		maxEntries: defaultAuthLogFoldMaxEntries,
		nowFunc:    time.Now,
		entries:    make(map[string]*authLogFoldEntry),
	}
}

func (f *authLogFolder) now() time.Time {
	if f.nowFunc != nil {
		return f.nowFunc()
	}
	return time.Now()
}

func extractClientHost(remoteAddr string) string {
	addr := strings.TrimSpace(remoteAddr)
	if addr == "" {
		return "unknown"
	}
	if idx := strings.IndexByte(addr, ','); idx >= 0 {
		addr = strings.TrimSpace(addr[:idx])
	}
	if host, _, err := net.SplitHostPort(addr); err == nil && host != "" {
		return host
	}
	return addr
}

func (f *authLogFolder) shouldLog(remoteAddr, errorKind string) (bool, int) {
	key := extractClientHost(remoteAddr) + "|" + errorKind
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.entries[key]
	if !ok {
		maxEntries := f.maxEntries
		if maxEntries <= 0 {
			maxEntries = defaultAuthLogFoldMaxEntries
		}
		if len(f.entries) >= maxEntries {
			// 先回收过期条目
			for k, e := range f.entries {
				if now.Sub(e.windowStart) >= f.window {
					delete(f.entries, k)
				}
			}
			// 若仍达到上限，淘汰最旧键
			for len(f.entries) >= maxEntries {
				var oldestKey string
				var oldestTime time.Time
				first := true
				for k, e := range f.entries {
					if first || e.windowStart.Before(oldestTime) {
						oldestKey = k
						oldestTime = e.windowStart
						first = false
					}
				}
				if first {
					break
				}
				delete(f.entries, oldestKey)
			}
		}
		f.entries[key] = &authLogFoldEntry{windowStart: now}
		return true, 0
	}
	if now.Sub(entry.windowStart) >= f.window {
		suppressed := entry.suppressed
		entry.windowStart = now
		entry.suppressed = 0
		return true, suppressed
	}
	entry.suppressed++
	return false, 0
}

func (f *authLogFolder) logFolded(remoteAddr, errorKind, format string, args ...any) {
	emit, suppressed := f.shouldLog(remoteAddr, errorKind)
	if !emit {
		return
	}
	if suppressed > 0 {
		log.Printf(format+" (窗口内已折叠 %d 次重复日志)", append(args, suppressed)...)
		return
	}
	log.Printf(format, args...)
}

var defaultAuthLogFolder = newAuthLogFolder(defaultAuthLogFoldWindow)

// CORSMiddleware 处理跨域请求
// allowedOrigins 非空时进行 Origin 白名单校验，为空则允许所有来源
func CORSMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	originSet := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		originSet[o] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin == "" {
				origin = r.Header.Get("Referer")
			}

			if origin != "" {
				if len(originSet) > 0 {
					if originSet[origin] {
						w.Header().Set("Access-Control-Allow-Origin", origin)
						w.Header().Set("Vary", "Origin")
					}
				} else {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, Accept, Mcp-Session-Id, MCP-Protocol-Version, Last-Event-ID")
				w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Type, Mcp-Session-Id, MCP-Protocol-Version")
				w.Header().Set("Access-Control-Max-Age", "86400")
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func writeAuthJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// AuthMiddleware JWT 鉴权中间件
// 拦截 /api/* 路径，放行 /api/login 和 /api/health
func AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		if path == "/api/login" || path == "/api/login/" ||
			path == "/api/health" || path == "/api/health/" ||
			path == "/api/v1/health" || path == "/api/v1/health/" ||
			path == "/api/bangumi/auth/callback" ||
			strings.HasPrefix(path, "/api/proxy/image") ||
			((r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(path, "/api/user/avatar")) ||
			path == "/api/events/stream" {
			next.ServeHTTP(w, r)
			return
		}

		if !strings.HasPrefix(path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			writeAuthJSONError(w, http.StatusUnauthorized, "缺少 Authorization 头")
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeAuthJSONError(w, http.StatusUnauthorized, "Authorization 格式错误，应为 Bearer <token>")
			return
		}

		tokenString := parts[1]
		claims, err := ValidateToken(tokenString)
		if err != nil {
			clientHost := extractClientHost(r.RemoteAddr)
			defaultAuthLogFolder.logFolded(r.RemoteAddr, "jwt_invalid", "⚠️  JWT 校验失败: %v (来源: %s)", err, clientHost)
			writeAuthJSONError(w, http.StatusUnauthorized, "Token 无效或已过期")
			return
		}

		var user database.User
		if err := database.DB.WithContext(r.Context()).Where("username = ? AND token_version = ?", claims.Username, claims.TokenVersion).First(&user).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				writeAuthJSONError(w, http.StatusServiceUnavailable, "账户数据暂时不可用")
				return
			}
			defaultAuthLogFolder.logFolded(r.RemoteAddr, "token_version_mismatch", "⚠️  Token 版本不匹配或用户已失效: %s", claims.Username)
			writeAuthJSONError(w, http.StatusUnauthorized, "登录已过期，请重新登录")
			return
		}

		ctx := context.WithValue(r.Context(), "claims", claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func parseTrustedProxyCIDRs(raw string) []*net.IPNet {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if strings.Contains(p, "/") {
			if _, cidr, err := net.ParseCIDR(p); err == nil {
				out = append(out, cidr)
			}
			continue
		}
		if ip := net.ParseIP(p); ip != nil {
			bits := 128
			if ip4 := ip.To4(); ip4 != nil {
				ip = ip4
				bits = 32
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		}
	}
	return out
}

func isTrustedProxyAddr(remoteAddr string, extraCIDRs []*net.IPNet) bool {
	host := extractClientHost(remoteAddr)
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, cidr := range extraCIDRs {
		if cidr != nil && cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// ProxyHeadersMiddleware 处理反向代理转发的头信息
// 仅当直连 RemoteAddr 属于可信代理（回环/私网/链路本地或 TRUSTED_PROXIES 配置网段）时采信转发头，
// 防止公网直连客户端伪造 X-Forwarded-For / X-Real-IP 绕过限流。
func ProxyHeadersMiddleware(next http.Handler) http.Handler {
	extraCIDRs := parseTrustedProxyCIDRs(os.Getenv("TRUSTED_PROXIES"))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isTrustedProxyAddr(r.RemoteAddr, extraCIDRs) {
			if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
				r.URL.Scheme = proto
			}
			if host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); host != "" {
				r.Host = host
			}

			realIP := ""
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				realIP = strings.TrimSpace(strings.Split(xff, ",")[0])
			}
			if realIP == "" {
				realIP = strings.TrimSpace(r.Header.Get("X-Real-IP"))
			}
			if realIP != "" {
				r.RemoteAddr = realIP
			}
		}

		next.ServeHTTP(w, r)
	})
}
