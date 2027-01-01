package api

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/httpx"
	"github.com/xiaoyueRX/Ani-Go/internal/source"
)

var rssPreviewClientFactory = func() *http.Client {
	return httpx.New(8 * time.Second)
}

type rssPreviewItem struct {
	Title       string  `json:"title"`
	Link        string  `json:"link"`
	PubDate     string  `json:"pub_date"`
	Magnet      string  `json:"magnet"`
	Size        int64   `json:"size"`
	ParsedTitle string  `json:"parsed_title"`
	Episode     float32 `json:"episode"`
	Season      int     `json:"season"`
	Subgroup    string  `json:"subgroup"`
	Resolution  string  `json:"resolution"`
	IsBatch     bool    `json:"is_batch"`
	IsSpecial   bool    `json:"is_special"`
}

// handlePreviewRSS 实时拉取并解析任意 RSS 订阅源内容与正则特征
// POST /api/rss/preview
func (s *Server) handlePreviewRSS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || strings.TrimSpace(req.URL) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "必须提供有效的 RSS URL"})
		return
	}

	targetURL := strings.TrimSpace(req.URL)
	if err := validatePublicRSSURL(targetURL); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	urlsToTry := []string{targetURL}
	if u, err := url.Parse(targetURL); err == nil && (strings.Contains(u.Host, "mikanani.me") || strings.Contains(u.Host, "mikanime.tv")) {
		mirrors := []string{"mikanime.tv", "mikanani.me"}
		for _, m := range mirrors {
			altURL := *u
			altURL.Host = m
			s := altURL.String()
			if s != targetURL {
				urlsToTry = append(urlsToTry, s)
			}
		}
	}

	client := rssPreviewClientFactory()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("重定向次数过多")
		}
		return validatePublicRSSURL(req.URL.String())
	}
	var resp *http.Response
	var lastErr error

	for _, tryURL := range urlsToTry {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, tryURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (Ani-Go/0.5.4 RSS-Inspector)")

		r, err := client.Do(httpReq)
		if err == nil && r.StatusCode == http.StatusOK {
			resp = r
			break
		}
		if r != nil {
			r.Body.Close()
			lastErr = fmt.Errorf("RSS 服务器返回状态码: %d", r.StatusCode)
		} else {
			lastErr = err
		}
	}

	if resp == nil {
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: fmt.Sprintf("拉取 RSS 内容失败: %v", lastErr)})
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 5*1024*1024))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fmt.Sprintf("读取 RSS 数据失败: %v", err)})
		return
	}

	type genericRSSItem struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		PubDate     string `xml:"pubDate"`
		Description string `xml:"description"`
		Enclosure   struct {
			URL    string `xml:"url,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"enclosure"`
		Torrent struct {
			MagnetURI string `xml:"magnetURI"`
		} `xml:"torrent"`
	}

	type genericRSS struct {
		Channel struct {
			Title string           `xml:"title"`
			Items []genericRSSItem `xml:"item"`
		} `xml:"channel"`
	}

	results := make([]rssPreviewItem, 0)
	feedTitle := ""

	var parsed genericRSS
	rssErr := xml.Unmarshal(body, &parsed)
	if rssErr == nil && (len(parsed.Channel.Items) > 0 || strings.TrimSpace(parsed.Channel.Title) != "") {
		feedTitle = parsed.Channel.Title
		for _, it := range parsed.Channel.Items {
			info := source.ParseMikanTitle(it.Title)

			magnet := it.Torrent.MagnetURI
			if magnet == "" && strings.HasPrefix(it.Enclosure.URL, "magnet:") {
				magnet = it.Enclosure.URL
			}
			if magnet == "" && strings.Contains(it.Description, "magnet:?xt=") {
				start := strings.Index(it.Description, "magnet:?xt=")
				end := strings.IndexAny(it.Description[start:], " \"'<>\n\r\t")
				if end > 0 {
					magnet = it.Description[start : start+end]
				} else {
					magnet = it.Description[start:]
				}
			}

			results = append(results, rssPreviewItem{
				Title:       it.Title,
				Link:        it.Link,
				PubDate:     it.PubDate,
				Magnet:      magnet,
				Size:        it.Enclosure.Length,
				ParsedTitle: info.Title,
				Episode:     info.Episode,
				Season:      info.Season,
				Subgroup:    info.Subgroup,
				Resolution:  info.Resolution,
				IsBatch:     info.IsBatch,
				IsSpecial:   info.IsSpecial,
			})
		}
	} else {
		// Fallback to Atom <feed><entry>
		type atomLink struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
			Len  int64  `xml:"length,attr"`
		}
		type atomEntry struct {
			Title     string     `xml:"title"`
			Links     []atomLink `xml:"link"`
			Updated   string     `xml:"updated"`
			Published string     `xml:"published"`
			Summary   string     `xml:"summary"`
			Content   string     `xml:"content"`
		}
		type atomFeed struct {
			XMLName xml.Name    `xml:"feed"`
			Title   string      `xml:"title"`
			Entries []atomEntry `xml:"entry"`
		}
		var atomParsed atomFeed
		if atomErr := xml.Unmarshal(body, &atomParsed); atomErr == nil && atomParsed.XMLName.Local == "feed" {
			feedTitle = atomParsed.Title
			for _, en := range atomParsed.Entries {
				info := source.ParseMikanTitle(en.Title)
				link := ""
				magnet := ""
				var size int64
				for _, l := range en.Links {
					if l.Href == "" {
						continue
					}
					if strings.HasPrefix(l.Href, "magnet:") && magnet == "" {
						magnet = l.Href
					}
					if l.Rel == "enclosure" && l.Len > 0 && size == 0 {
						size = l.Len
					}
					if link == "" && (l.Rel == "" || l.Rel == "alternate") {
						link = l.Href
					}
				}
				if link == "" && len(en.Links) > 0 {
					link = en.Links[0].Href
				}
				bodyText := en.Summary
				if bodyText == "" {
					bodyText = en.Content
				}
				if magnet == "" && strings.Contains(bodyText, "magnet:?xt=") {
					start := strings.Index(bodyText, "magnet:?xt=")
					end := strings.IndexAny(bodyText[start:], " \"'<>\n\r\t")
					if end > 0 {
						magnet = bodyText[start : start+end]
					} else {
						magnet = bodyText[start:]
					}
				}
				pubDate := en.Published
				if pubDate == "" {
					pubDate = en.Updated
				}
				results = append(results, rssPreviewItem{
					Title:       en.Title,
					Link:        link,
					PubDate:     pubDate,
					Magnet:      magnet,
					Size:        size,
					ParsedTitle: info.Title,
					Episode:     info.Episode,
					Season:      info.Season,
					Subgroup:    info.Subgroup,
					Resolution:  info.Resolution,
					IsBatch:     info.IsBatch,
					IsSpecial:   info.IsSpecial,
				})
			}
		} else if rssErr != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: fmt.Sprintf("解析 RSS/Atom XML 失败: %v", rssErr)})
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"feed": map[string]interface{}{
			"title": feedTitle,
			"url":   targetURL,
		},
		"total": len(results),
		"items": results,
	})
}
