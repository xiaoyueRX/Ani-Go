package api

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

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
	const maxSize = 20 << 20
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "图片服务器未返回可用图片", http.StatusBadGateway)
		return
	}
	if resp.ContentLength > maxSize {
		http.Error(w, "图片超过大小限制", http.StatusBadGateway)
		return
	}
	body := bufio.NewReader(resp.Body)
	header, err := body.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "无法读取图片", http.StatusBadGateway)
		return
	}
	mime := http.DetectContentType(header)
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/x-icon":
	default:
		http.Error(w, "不支持的图片格式", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=604800")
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
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if err := checkIP(ip); err != nil {
				return err
			}
		}
	}
	return nil
}
