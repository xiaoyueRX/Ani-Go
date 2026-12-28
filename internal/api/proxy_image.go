package api

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

const (
	imageDiskCacheTTL     = 14 * 24 * time.Hour
	imageDiskCacheMaxFile = 5 << 20 // 单张缓存上限 5MB
)

var (
	imageCacheHits        atomic.Uint64
	imageCacheMisses      atomic.Uint64
	imageCacheNotModified atomic.Uint64
	imageCacheErrors      atomic.Uint64
)

func resetImageCacheStats() {
	imageCacheHits.Store(0)
	imageCacheMisses.Store(0)
	imageCacheNotModified.Store(0)
	imageCacheErrors.Store(0)
}

func imageCachePaths(cacheDir, imageURL string) (string, string) {
	sum := sha256.Sum256([]byte(imageURL))
	name := hex.EncodeToString(sum[:16])
	dir := filepath.Join(cacheDir, "images")
	return filepath.Join(dir, name+".img"), filepath.Join(dir, name+".mime")
}

func imageETag(imgPath string, size int64) string {
	return fmt.Sprintf(`"%s-%d"`, filepath.Base(imgPath), size)
}

var lookupRSSIPs = net.LookupIP
var newAPIHTTPClient = httpx.New

// serveCachedImage 尝试从本地磁盘缓存返回代理图片，命中时支持 If-None-Match 304。
func serveCachedImage(w http.ResponseWriter, r *http.Request, cacheDir, imageURL string) bool {
	if cacheDir == "" {
		return false
	}
	imgPath, mimePath := imageCachePaths(cacheDir, imageURL)
	info, err := os.Stat(imgPath)
	if err != nil || info.IsDir() || info.Size() == 0 || time.Since(info.ModTime()) > imageDiskCacheTTL {
		return false
	}
	mimeBytes, err := os.ReadFile(mimePath)
	if err != nil {
		imageCacheErrors.Add(1)
		return false
	}
	mimeType := strings.TrimSpace(string(mimeBytes))
	if mimeType == "" {
		imageCacheErrors.Add(1)
		return false
	}
	etag := imageETag(imgPath, info.Size())
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Image-Cache", "HIT")
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && etagMatches(inm, etag) {
		imageCacheHits.Add(1)
		imageCacheNotModified.Add(1)
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	f, err := os.Open(imgPath)
	if err != nil {
		imageCacheErrors.Add(1)
		return false
	}
	defer f.Close()
	imageCacheHits.Add(1)
	w.Header().Set("Content-Type", mimeType)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
	return true
}

func saveCachedImage(cacheDir, imageURL, mimeType string, data []byte) {
	if cacheDir == "" || len(data) == 0 || len(data) > imageDiskCacheMaxFile {
		return
	}
	imgPath, mimePath := imageCachePaths(cacheDir, imageURL)
	if err := os.MkdirAll(filepath.Dir(imgPath), 0700); err != nil {
		imageCacheErrors.Add(1)
		return
	}
	tmpImg := imgPath + ".tmp"
	if err := os.WriteFile(tmpImg, data, 0600); err != nil {
		imageCacheErrors.Add(1)
		return
	}
	if err := os.Rename(tmpImg, imgPath); err != nil {
		_ = os.Remove(tmpImg)
		imageCacheErrors.Add(1)
		return
	}
	if err := os.WriteFile(mimePath, []byte(mimeType), 0600); err != nil {
		imageCacheErrors.Add(1)
	}
}

func allowedImageURL(u *url.URL) bool {
	if u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return false
	}
	if port := u.Port(); port != "" && !(u.Scheme == "http" && port == "80") && !(u.Scheme == "https" && port == "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"i0.hdslb.com", "i1.hdslb.com", "i2.hdslb.com", "hdslb.com", "lain.bgm.tv", "chii.in", "img.mikanani.me", "mikanani.me", "mikanani.kas.pub", "image.tmdb.org", "bilibili.com", "bgm.tv", "mikanime.tv", "yuc.wiki", "yucc.wiki", "yucwiki.net", "s4.anilist.co", "cdn.myanimelist.net"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func checkImageRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || !allowedImageURL(req.URL) {
		return errors.New("图片重定向目标无效")
	}
	return nil
}

func serveRasterImage(w http.ResponseWriter, resp *http.Response) {
	serveAndCacheRasterImage(w, resp, "", "")
}

func serveAndCacheRasterImage(w http.ResponseWriter, resp *http.Response, cacheDir, imageURL string) {
	const maxSize = 20 << 20
	if resp.StatusCode != http.StatusOK {
		if imageURL != "" {
			imageCacheErrors.Add(1)
		}
		http.Error(w, "图片服务器未返回可用图片", http.StatusBadGateway)
		return
	}
	if resp.ContentLength > maxSize {
		if imageURL != "" {
			imageCacheErrors.Add(1)
		}
		http.Error(w, "图片超过大小限制", http.StatusBadGateway)
		return
	}
	body := bufio.NewReader(resp.Body)
	header, err := body.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		if imageURL != "" {
			imageCacheErrors.Add(1)
		}
		http.Error(w, "无法读取图片", http.StatusBadGateway)
		return
	}
	mime := http.DetectContentType(header)
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/x-icon":
	default:
		if imageURL != "" {
			imageCacheErrors.Add(1)
		}
		http.Error(w, "不支持的图片格式", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=604800")

	if cacheDir != "" && imageURL != "" && (resp.ContentLength <= 0 || resp.ContentLength <= imageDiskCacheMaxFile) {
		raw, readErr := io.ReadAll(io.LimitReader(body, imageDiskCacheMaxFile+1))
		if readErr == nil && len(raw) > 0 {
			imageCacheMisses.Add(1)
			if len(raw) <= imageDiskCacheMaxFile {
				imgPath, _ := imageCachePaths(cacheDir, imageURL)
				saveCachedImage(cacheDir, imageURL, mime, raw)
				w.Header().Set("ETag", imageETag(imgPath, int64(len(raw))))
				w.Header().Set("X-Image-Cache", "MISS")
			}
			_, _ = w.Write(raw)
			if len(raw) > imageDiskCacheMaxFile {
				_, _ = io.Copy(w, io.LimitReader(body, maxSize-int64(len(raw))))
			}
			return
		}
		imageCacheErrors.Add(1)
	} else if imageURL != "" {
		imageCacheMisses.Add(1)
	}
	io.Copy(w, io.LimitReader(body, maxSize))
}

// validatePublicRSSURL 校验 RSS 预览目标地址，阻断非 http(s)、回环、私网与云元数据 IP（SSRF 防护）。
func validatePublicRSSURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("仅允许有效的 http/https RSS 地址")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || host == "metadata.google.internal" {
		return errors.New("禁止访问本地或内网地址")
	}
	checkIP := func(ip net.IP) error {
		if ip == nil {
			return nil
		}
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("禁止访问回环、私网或元数据地址")
		}
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		return checkIP(ip)
	}
	ips, err := lookupRSSIPs(host)
	if err != nil || len(ips) == 0 {
		return errors.New("无法解析目标主机地址")
	}
	for _, ip := range ips {
		if err := checkIP(ip); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) handleProxyImage(w http.ResponseWriter, r *http.Request) {
	imageURL := r.URL.Query().Get("url")
	if imageURL == "" {
		http.Error(w, "missing url", http.StatusBadRequest)
		return
	}

	parsedURL, err := url.Parse(imageURL)
	if err != nil || !allowedImageURL(parsedURL) {
		http.Error(w, "图片地址不在允许范围内", http.StatusForbidden)
		return
	}

	// 优先命中本地磁盘缓存（支持 If-None-Match -> 304）
	cacheDir := s.cacheDir()
	if serveCachedImage(w, r, cacheDir, imageURL) {
		return
	}

	client := newAPIHTTPClient(15 * time.Second)
	client.CheckRedirect = checkImageRedirect
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, imageURL, nil)
	if err != nil {
		http.Error(w, "invalid url", http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")

	if strings.Contains(imageURL, "hdslb.com") || strings.Contains(imageURL, "bilibili.com") {
		req.Header.Set("Referer", "https://www.bilibili.com")
	} else if strings.Contains(imageURL, "lain.bgm.tv") || strings.Contains(imageURL, "bgm.tv") {
		req.Header.Set("Referer", "https://bgm.tv/")
	} else if strings.Contains(imageURL, "mikan") {
		req.Header.Set("Referer", "https://mikanime.tv/")
	} else if strings.Contains(imageURL, "yuc.wiki") || strings.Contains(imageURL, "yucc.wiki") {
		req.Header.Set("Referer", "https://yuc.wiki/")
	}

	resp, err := client.Do(req)
	hostLower := strings.ToLower(parsedURL.Hostname())
	isMikanHost := hostLower == "mikanani.me" || strings.HasSuffix(hostLower, ".mikanani.me") ||
		hostLower == "mikanime.tv" || strings.HasSuffix(hostLower, ".mikanime.tv")
	if (err != nil || (resp != nil && resp.StatusCode != http.StatusOK)) && isMikanHost {
		altHosts := []string{"mikanani.kas.pub", "mikanani.me", "mikanime.tv"}
		for _, altHost := range altHosts {
			if altHost == hostLower {
				continue
			}
			if resp != nil {
				resp.Body.Close()
				resp = nil
			}
			altCopy := *parsedURL
			altCopy.Host = altHost
			altURL := altCopy.String()
			if altParsed, aErr := url.Parse(altURL); aErr == nil && allowedImageURL(altParsed) {
				if altReq, rErr := http.NewRequestWithContext(r.Context(), http.MethodGet, altURL, nil); rErr == nil {
					altReq.Header.Set("User-Agent", req.Header.Get("User-Agent"))
					altReq.Header.Set("Referer", "https://"+altHost+"/")
					resp, err = client.Do(altReq)
					if err == nil && resp != nil && resp.StatusCode == http.StatusOK {
						break
					}
				}
			}
		}
	}
	if err != nil || resp == nil {
		http.Error(w, "fetch failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	serveAndCacheRasterImage(w, resp, cacheDir, imageURL)
}

// getSettingValue 从数据库获取设置值
