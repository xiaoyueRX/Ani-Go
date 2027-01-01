package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase99A_ValidateFilterJSONRegex(t *testing.T) {
	if err := validateFilterJSON(`{"include_keywords":["1080p"],"include_regex":"^\\[Sub\\]"}`); err != nil {
		t.Fatalf("expected valid regex to pass, got %v", err)
	}
	if err := validateFilterJSON(`{"exclude_patterns":["NCOP","NCED"]}`); err != nil {
		t.Fatalf("expected valid regex slice to pass, got %v", err)
	}
	if err := validateFilterJSON(`{"include_regex":"[unclosed"}`); err == nil {
		t.Fatalf("expected invalid include_regex to fail")
	}
	if err := validateFilterJSON(`{"exclude_regex":["ok","(broken"]}`); err == nil {
		t.Fatalf("expected invalid exclude_regex element to fail")
	}
}

func TestPhase99A_HandleHealSubscriptionCoversIncludesTimedOut(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodPost, "/api/subscriptions/heal-covers", nil)
	rec := httptest.NewRecorder()
	s.handleHealSubscriptionCovers(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode json: %v", err)
	}
	timedOut, ok := payload["timed_out"].(bool)
	if !ok || timedOut {
		t.Fatalf("expected timed_out=false boolean, got %#v", payload["timed_out"])
	}
}

type phase99ARoundTripFunc func(*http.Request) (*http.Response, error)

func (f phase99ARoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhase99A_RSSPreviewEmptyArrayAndAtomSupport(t *testing.T) {
	origFactory := rssPreviewClientFactory
	defer func() { rssPreviewClientFactory = origFactory }()



	s := newTestServer()

	// 1. Empty RSS 2.0 must serialize items as [] not null
	rssPreviewClientFactory = func() *http.Client {
		return &http.Client{Transport: phase99ARoundTripFunc(func(r *http.Request) (*http.Response, error) {
			xmlBody := `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Empty Feed</title></channel></rss>`
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(xmlBody)),
				Header:     make(http.Header),
			}, nil
		})}
	}
	req1 := httptest.NewRequest(http.MethodPost, "/api/rss/preview", bytes.NewBufferString(`{"url":"https://example.com/rss.xml"}`))
	rec1 := httptest.NewRecorder()
	s.handlePreviewRSS(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec1.Code, rec1.Body.String())
	}
	if !strings.Contains(rec1.Body.String(), `"items":[]`) {
		t.Fatalf("expected empty items array [], got %s", rec1.Body.String())
	}

	// 2. Atom feed <feed><entry> should be parsed
	rssPreviewClientFactory = func() *http.Client {
		return &http.Client{Transport: phase99ARoundTripFunc(func(r *http.Request) (*http.Response, error) {
			atomBody := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Atom Anime Feed</title>
  <entry>
    <title>[Sub] Demo Show - 03 [1080p]</title>
    <link rel="alternate" href="https://example.com/item/3"/>
    <link rel="enclosure" href="magnet:?xt=urn:btih:abcdef123456" length="12345678"/>
    <published>2027-01-01T12:00:00Z</published>
  </entry>
</feed>`
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(atomBody)),
				Header:     make(http.Header),
			}, nil
		})}
	}
	req2 := httptest.NewRequest(http.MethodPost, "/api/rss/preview", bytes.NewBufferString(`{"url":"https://example.com/atom.xml"}`))
	rec2 := httptest.NewRecorder()
	s.handlePreviewRSS(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for atom, got %d body=%s", rec2.Code, rec2.Body.String())
	}
	var atomResp struct {
		Total int `json:"total"`
		Feed  struct {
			Title string `json:"title"`
		} `json:"feed"`
		Items []rssPreviewItem `json:"items"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &atomResp); err != nil {
		t.Fatalf("decode atom resp: %v", err)
	}
	if atomResp.Feed.Title != "Atom Anime Feed" || atomResp.Total != 1 || atomResp.Items[0].Magnet != "magnet:?xt=urn:btih:abcdef123456" {
		t.Fatalf("unexpected atom resp: %+v", atomResp)
	}
}
