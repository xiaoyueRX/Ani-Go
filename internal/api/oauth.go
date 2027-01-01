package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/auth"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"github.com/xiaoyueRX/Ani-Go/internal/mediasync"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"gorm.io/gorm"
)

const bangumiStateCookie = "anigo_bangumi_flow"
const bangumiCallbackPath = "/api/bangumi/auth/callback"
const bangumiFlowLifetime = 10 * time.Minute

var bangumiOAuthHTTPClient = func() *http.Client {
	return httpx.Default
}

type bangumiFlow struct {
	state        string
	redirectURI  string
	tokenVersion int
	expires      time.Time
}

// 每个管理员只保留最近一次授权，浏览器凭证仅随回调路径发送。
type bangumiFlows struct {
	mu     sync.Mutex
	byUser map[string]bangumiFlow
}

func (f *bangumiFlows) start(w http.ResponseWriter, claims *auth.Claims, redirectURI string) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	state := hex.EncodeToString(raw[:])
	f.mu.Lock()
	if f.byUser == nil {
		f.byUser = make(map[string]bangumiFlow)
	}
	f.byUser[claims.Username] = bangumiFlow{state, redirectURI, claims.TokenVersion, time.Now().Add(bangumiFlowLifetime)}
	f.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: bangumiStateCookie, Value: state, Path: bangumiCallbackPath,
		HttpOnly: true, Secure: strings.HasPrefix(redirectURI, "https://"), SameSite: http.SameSiteLaxMode,
		MaxAge: int(bangumiFlowLifetime.Seconds()),
	})
	return state, nil
}

func (f *bangumiFlows) consume(r *http.Request, redirectURI string) bool {
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(bangumiStateCookie)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		return false
	}
	f.mu.Lock()
	var username string
	var tokenVersion int
	for name, flow := range f.byUser {
		if time.Now().After(flow.expires) {
			delete(f.byUser, name)
			continue
		}
		if flow.redirectURI == redirectURI && subtle.ConstantTimeCompare([]byte(flow.state), []byte(state)) == 1 {
			username, tokenVersion = name, flow.tokenVersion
			delete(f.byUser, name)
			break
		}
	}
	f.mu.Unlock()
	if username == "" {
		return false
	}
	if database.DB == nil {
		return false
	}
	var count int64
	err = database.DB.WithContext(r.Context()).Model(&database.User{}).Where("username = ? AND token_version = ?", username, tokenVersion).Count(&count).Error
	return err == nil && count == 1
}

func (s *Server) handleBangumiAuthLink(w http.ResponseWriter, r *http.Request) {
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未初始化"})
		return
	}
	clientID := os.Getenv("BANGUMI_CLIENT_ID")
	if clientID == "" {
		if val, ok, err := database.GetSettingOptional(database.DB, "BANGUMI_CLIENT_ID"); err == nil && ok && val != "" {
			clientID = val
		}
	}
	if clientID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "请先在下方配置 Client ID（需在 bgm.tv/dev/app 创建应用），或直接在下方填入 Bangumi 访问令牌 (Token)",
		})
		return
	}

	claims, ok := r.Context().Value("claims").(*auth.Claims)
	if !ok || claims == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "管理员会话无效"})
		return
	}
	redirectURI := s.getPublicBaseURL(r) + bangumiCallbackPath
	state, err := s.bgmFlows.start(w, claims, redirectURI)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "无法创建授权会话"})
		return
	}
	params := url.Values{"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {redirectURI}, "state": {state}}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"url": "https://bgm.tv/oauth/authorize?" + params.Encode()})
}

func (s *Server) handleBangumiAuthCallback(w http.ResponseWriter, r *http.Request) {
	if database.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "数据库未初始化"})
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "missing code"})
		return
	}

	redirectURI := s.getPublicBaseURL(r) + bangumiCallbackPath
	if !s.bgmFlows.consume(r, redirectURI) {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "授权会话无效或已过期，请从设置页重新授权"})
		return
	}
	clientID := os.Getenv("BANGUMI_CLIENT_ID")
	if clientID == "" {
		if val, ok, err := database.GetSettingOptional(database.DB, "BANGUMI_CLIENT_ID"); err == nil && ok && val != "" {
			clientID = val
		}
	}

	clientSecret := os.Getenv("BANGUMI_CLIENT_SECRET")
	if clientSecret == "" {
		if val, ok, err := database.GetSettingOptional(database.DB, "BANGUMI_CLIENT_SECRET"); err == nil && ok && val != "" {
			clientSecret = val
		}
	}

	if clientID == "" || clientSecret == "" {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "BANGUMI_CLIENT_ID 或 BANGUMI_CLIENT_SECRET 未配置"})
		return
	}

	data := url.Values{}
	data.Set("grant_type", "authorization_code")
	data.Set("client_id", clientID)
	data.Set("client_secret", clientSecret)
	data.Set("code", code)
	data.Set("redirect_uri", redirectURI)

	exchange, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://bgm.tv/oauth/access_token", strings.NewReader(data.Encode()))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "创建授权请求失败"})
		return
	}
	exchange.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpClient := bangumiOAuthHTTPClient()
	resp, err := httpClient.Do(exchange)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "连接 Bangumi 授权服务失败"})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "Bangumi 拒绝了授权请求"})
		return
	}
	var tokenResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokenResp); err != nil || tokenResp.AccessToken == "" {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "Bangumi 返回的授权令牌无效"})
		return
	}
	meCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	meReq, err := http.NewRequestWithContext(meCtx, http.MethodGet, "https://api.bgm.tv/v0/me", nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "创建账户查询失败"})
		return
	}
	meReq.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)
	meReq.Header.Set("User-Agent", "Ani-Go/1.0")
	meResp, err := httpClient.Do(meReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "无法确认 Bangumi 账户"})
		return
	}
	defer meResp.Body.Close()
	var me struct {
		Username string `json:"username"`
		ID       int    `json:"id"`
	}
	if meResp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(meResp.Body, 1<<20)).Decode(&me) != nil || (me.Username == "" && me.ID <= 0) {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "无法确认 Bangumi 账户"})
		return
	}
	if me.Username == "" {
		me.Username = strconv.Itoa(me.ID)
	}
	err = database.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		for _, setting := range []database.Setting{
			{Key: "BGMTV_USER_TOKEN", Value: tokenResp.AccessToken},
			{Key: "BANGUMI_USER_TOKEN", Value: tokenResp.AccessToken},
			{Key: "BGMTV_USERNAME", Value: me.Username},
		} {
			if err := tx.Save(&setting).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "无法保存 Bangumi 账户绑定"})
		return
	}
	if p, ok := s.md.(*metadata.BGMTVProvider); ok {
		p.SetUserToken(tokenResp.AccessToken)
	}
	_ = mediasync.RecordOAuthValidStatus(database.DB, me.Username, me.ID)
	http.Redirect(w, r, "/settings?tab=bangumi&status=success", http.StatusFound)
}

func (s *Server) getPublicBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}
