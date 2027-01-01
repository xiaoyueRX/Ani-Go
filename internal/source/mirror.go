// Package source 实现各资源站点的 Source 接口
// Mikan 镜像源管理与测速
package source

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
)

// ============================================================
// 镜像延迟测试结果
// ============================================================

// ErrNotFound 表示上游镜像均返回 HTTP 404（条目不存在或已下架）
var ErrNotFound = errors.New("资源不存在")

// MirrorLatency 镜像延迟测试结果
type MirrorLatency struct {
	Domain  string `json:"domain"`
	Latency int64  `json:"latency_ms"` // 毫秒
	OK      bool   `json:"ok"`
}

// MirrorDomains 返回当前主域名与已配置镜像域名的去重副本
func (m *MikanSource) MirrorDomains() []string {
	m.mu.RLock()
	domain := m.domain
	mirrorDomains := append([]string(nil), m.mirrorDomains...)
	m.mu.RUnlock()

	out := make([]string, 0, 1+len(mirrorDomains))
	seen := make(map[string]bool)
	for _, d := range append([]string{domain}, mirrorDomains...) {
		normalized := strings.ToLower(strings.TrimSpace(d))
		if normalized != "" && !seen[normalized] {
			seen[normalized] = true
			out = append(out, normalized)
		}
	}
	return out
}

// TestLatency 并发测试所有镜像延迟，返回结果（不改变内部状态）
func (m *MikanSource) TestLatency(ctx context.Context) []MirrorLatency {
	m.mu.RLock()
	domain := m.domain
	mirrorDomains := m.mirrorDomains
	m.mu.RUnlock()

	domains := make([]string, 0, 1+len(mirrorDomains))
	domains = append(domains, domain)
	domains = append(domains, mirrorDomains...)

	// 归一化并去重
	seen := make(map[string]bool)
	unique := make([]string, 0, len(domains))
	for _, d := range domains {
		normalized := strings.ToLower(strings.TrimSpace(d))
		if normalized != "" && !seen[normalized] {
			seen[normalized] = true
			unique = append(unique, normalized)
		}
	}

	results := make([]MirrorLatency, len(unique))
	var wg sync.WaitGroup
	for i, domain := range unique {
		wg.Add(1)
		go func(idx int, d string) {
			defer wg.Done()
			start := time.Now()
			url := fmt.Sprintf("https://%s/", d)
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
			if err != nil {
				results[idx] = MirrorLatency{Domain: d, Latency: 99999, OK: false}
				return
			}
			req.Header.Set("User-Agent", "Mozilla/5.0")
			client := m.mirrorClient
			if client == nil {
				client = httpx.New(8 * time.Second)
			}
			resp, err := client.Do(req)
			if err != nil {
				results[idx] = MirrorLatency{Domain: d, Latency: time.Since(start).Milliseconds(), OK: false}
				return
			}
			statusCode := resp.StatusCode
			resp.Body.Close()
			if statusCode == http.StatusMethodNotAllowed || statusCode == http.StatusNotImplemented || statusCode == http.StatusForbidden {
				getReq, gerr := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
				if gerr != nil {
					results[idx] = MirrorLatency{Domain: d, Latency: time.Since(start).Milliseconds(), OK: false}
					return
				}
				getReq.Header.Set("User-Agent", "Mozilla/5.0")
				getResp, gerr := client.Do(getReq)
				elapsed := time.Since(start).Milliseconds()
				if gerr != nil {
					results[idx] = MirrorLatency{Domain: d, Latency: elapsed, OK: false}
					return
				}
				statusCode = getResp.StatusCode
				getResp.Body.Close()
				results[idx] = MirrorLatency{
					Domain:  d,
					Latency: elapsed,
					OK:      statusCode >= 200 && statusCode < 400,
				}
				return
			}
			elapsed := time.Since(start).Milliseconds()
			results[idx] = MirrorLatency{
				Domain:  d,
				Latency: elapsed,
				OK:      statusCode >= 200 && statusCode < 400,
			}
		}(i, domain)
	}
	wg.Wait()
	return results
}

// BestDomain 从延迟结果中选择最快的域名
func BestDomain(results []MirrorLatency, fallback string) string {
	best := fallback
	bestLatency := int64(99999)
	for _, r := range results {
		if r.OK && r.Latency < bestLatency {
			bestLatency = r.Latency
			best = r.Domain
		}
	}
	return best
}

// tryMirrors 依次尝试通过代理域名、主域名、镜像域名发起 HTTP GET 请求
// 在 GFW 环境下主域名可能不可达，自动回退到镜像域名
func (m *MikanSource) tryMirrors(ctx context.Context, path string) (*http.Response, error) {
	m.mu.RLock()
	domain := m.domain
	mirrorDomains := m.mirrorDomains
	m.mu.RUnlock()

	domains := make([]string, 0, 1+len(mirrorDomains))
	seen := make(map[string]bool)
	for _, raw := range append([]string{domain}, mirrorDomains...) {
		normalized := strings.ToLower(strings.TrimSpace(raw))
		if normalized != "" && !seen[normalized] {
			seen[normalized] = true
			domains = append(domains, normalized)
		}
	}

	// 复用 6 秒超时探测客户端，防止慢镜像/坏镜像长期阻塞同时避免每次请求重复分配客户端
	fastClient := m.mirrorClient
	if fastClient == nil {
		fastClient = m.httpClient
	}
	if fastClient == nil {
		fastClient = httpx.New(6 * time.Second)
	}

	var lastErr error
	var sawNotFound, sawOtherErr bool
	for _, d := range domains {
		url := fmt.Sprintf("https://%s%s", d, path)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			sawOtherErr = true
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")

		resp, err := fastClient.Do(req)
		if err != nil {
			sawOtherErr = true
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusOK {
			// 成功连通，自动将当前可用的优质镜像置为主域名
			m.SetDomain(d)
			return resp, nil
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			sawNotFound = true
			lastErr = fmt.Errorf("镜像 %s 返回状态码: %d", d, resp.StatusCode)
		} else {
			sawOtherErr = true
			lastErr = fmt.Errorf("镜像 %s 返回状态码: %d", d, resp.StatusCode)
		}
	}
	if sawNotFound && !sawOtherErr {
		return nil, fmt.Errorf("所有镜像均返回 404: %w", ErrNotFound)
	}
	return nil, fmt.Errorf("所有镜像均不可达: %w", lastErr)
}
