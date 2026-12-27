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
	var count int64
	err = database.DB.WithContext(r.Context()).Model(&database.User{}).Where("username = ? AND token_version = ?", username, tokenVersion).Count(&count).Error
	return err == nil && count == 1
}

func (s *Server) handleBangumiAuthLink(w http.ResponseWriter, r *http.Request) {
	clientID := os.Getenv("BANGUMI_CLIENT_ID")
	if clientID == "" {
		var setting database.Setting
		if err := database.DB.Where("key = ?", "BANGUMI_CLIENT_ID").First(&setting).Error; err == nil && setting.Value != "" {
			clientID = setting.Value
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
		http.Error(w, "管理员会话无效", http.StatusUnauthorized)
		return
	}
	redirectURI := s.getPublicBaseURL(r) + bangumiCallbackPath
	state, err := s.bgmFlows.start(w, claims, redirectURI)
	if err != nil {
		http.Error(w, "无法创建授权会话", http.StatusInternalServerError)
		return
	}
	params := url.Values{"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {redirectURI}, "state": {state}}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"url": "https://bgm.tv/oauth/authorize?" + params.Encode()})
}

func (s *Server) handleBangumiAuthCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}

	redirectURI := s.getPublicBaseURL(r) + bangumiCallbackPath
	if !s.bgmFlows.consume(r, redirectURI) {
		http.Error(w, "授权会话无效或已过期，请从设置页重新授权", http.StatusBadRequest)
		return
	}
	clientID := os.Getenv("BANGUMI_CLIENT_ID")
	if clientID == "" {
		var setting database.Setting
		if err := database.DB.Where("key = ?", "BANGUMI_CLIENT_ID").First(&setting).Error; err == nil && setting.Value != "" {
			clientID = setting.Value
		}
	}

	clientSecret := os.Getenv("BANGUMI_CLIENT_SECRET")
	if clientSecret == "" {
		var setting database.Setting
		if err := database.DB.Where("key = ?", "BANGUMI_CLIENT_SECRET").First(&setting).Error; err == nil && setting.Value != "" {
			clientSecret = setting.Value
		}
	}

	if clientID == "" || clientSecret == "" {
		http.Error(w, "BANGUMI_CLIENT_ID 或 BANGUMI_CLIENT_SECRET 未配置", http.StatusInternalServerError)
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
		http.Error(w, "创建授权请求失败", http.StatusInternalServerError)
		return
	}
	exchange.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpClient := bangumiOAuthHTTPClient()
	resp, err := httpClient.Do(exchange)
	if err != nil {
		http.Error(w, "连接 Bangumi 授权服务失败", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "Bangumi 拒绝了授权请求", http.StatusBadRequest)
		return
	}
	var tokenResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokenResp); err != nil || tokenResp.AccessToken == "" {
		http.Error(w, "Bangumi 返回的授权令牌无效", http.StatusBadGateway)
		return
	}
	meCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	meReq, err := http.NewRequestWithContext(meCtx, http.MethodGet, "https://api.bgm.tv/v0/me", nil)
	if err != nil {
		http.Error(w, "创建账户查询失败", http.StatusInternalServerError)
		return
	}
	meReq.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)
	meReq.Header.Set("User-Agent", "Ani-Go/1.0")
	meResp, err := httpClient.Do(meReq)
	if err != nil {
		http.Error(w, "无法确认 Bangumi 账户", http.StatusBadGateway)
		return
	}
	defer meResp.Body.Close()
	var me struct {
		Username string `json:"username"`
		ID       int    `json:"id"`
	}
	if meResp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(meResp.Body, 1<<20)).Decode(&me) != nil || (me.Username == "" && me.ID <= 0) {
		http.Error(w, "无法确认 Bangumi 账户", http.StatusBadGateway)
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
		http.Error(w, "无法保存 Bangumi 账户绑定", http.StatusInternalServerError)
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
