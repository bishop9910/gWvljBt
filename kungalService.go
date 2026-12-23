package main

import (
	"context"
	"encoding/json"
	"fmt"
	"gWvljBt/config"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const kungalOrigin = "https://www.kungal.com"
const kungalPageSize = 50
const kungalMaxResponse = 4 << 20

// KungalService uses the site's public v1 API. Browsing never requests download
// secrets: Download is called only after the player chooses 获取链接.
type KungalService struct {
	client          *http.Client
	origin          string
	mu              sync.Mutex
	nextRequest     time.Time
	cache           map[string]kungalCached
	requestInterval time.Duration
	cfg             *config.Config
}

type kungalCached struct {
	body    []byte
	expires time.Time
}

type KungalWork struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	OriginalName string   `json:"originalName"`
	Cover        string   `json:"cover"`
	Developer    string   `json:"developer"`
	ReleaseDate  string   `json:"releaseDate"`
	Rating       float64  `json:"rating"`
	Languages    []string `json:"languages"`
	Platforms    []string `json:"platforms"`
	PageURL      string   `json:"pageUrl"`
}

type KungalWorkPage struct {
	Items []KungalWork `json:"items"`
	Total int          `json:"total"`
	Page  int          `json:"page"`
	Limit int          `json:"limit"`
}

type KungalResource struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Languages []string `json:"languages"`
	Platforms []string `json:"platforms"`
	Runtimes  []string `json:"runtimes"`
	Providers []string `json:"providers"`
	Size      string   `json:"size"`
	Note      string   `json:"note"`
	State     string   `json:"state"`
	UpdatedAt string   `json:"updatedAt"`
	PageURL   string   `json:"pageUrl"`
}

type KungalResourcePage struct {
	Items []KungalResource `json:"items"`
	Total int              `json:"total"`
	Page  int              `json:"page"`
	Limit int              `json:"limit"`
}

type KungalDownloadLink struct {
	URL     string `json:"url"`
	Expired bool   `json:"expired"`
}

type KungalDownload struct {
	Links           []KungalDownloadLink `json:"links"`
	ExtractionCode  string               `json:"extractionCode"`
	ArchivePassword string               `json:"archivePassword"`
}

func NewKungalService(configs ...*config.Config) *KungalService {
	s := &KungalService{
		origin: kungalOrigin,
		client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		cache:  map[string]kungalCached{}, requestInterval: 350 * time.Millisecond,
	}
	if len(configs) > 0 {
		s.cfg = configs[0]
	}
	return s
}

func (s *KungalService) baseURL() string {
	if s.cfg != nil {
		return strings.TrimSuffix(s.cfg.Get().KungalURL, "/")
	}
	return s.origin
}

func (s *KungalService) Ping() (string, error) {
	_, err := s.Search("CLANNAD", 1, false)
	if err != nil {
		return "", err
	}
	return "鲲 Galgame 连接正常（公开搜索，无需 Cookie）", nil
}

type kungalWorkResponse struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Localized   map[string]struct {
		Value string `json:"value"`
	} `json:"localized"`
	Cover struct {
		URL string `json:"url"`
	} `json:"cover"`
	Maker *struct {
		DisplayName string `json:"display_name"`
	} `json:"maker"`
	ReleaseDate string   `json:"release_date"`
	Rating      float64  `json:"rating_score"`
	Languages   []string `json:"resource_languages"`
	Platforms   []string `json:"resource_platforms"`
}

func (s *KungalService) Search(query string, page int, includeNSFW bool) (KungalWorkPage, error) {
	q := strings.TrimSpace(query)
	result := KungalWorkPage{Items: []KungalWork{}, Page: page, Limit: 12}
	if q == "" || len([]rune(q)) > 107 {
		return result, fmt.Errorf("作品标题应为 1～107 个字")
	}
	if page < 1 || page > 833 {
		return result, fmt.Errorf("搜索页码无效")
	}
	params := url.Values{"q": {q}, "page": {strconv.Itoa(page)}, "limit": {"12"}, "sort": {"relevance_desc"}, "include_nsfw": {strconv.FormatBool(includeNSFW)}}
	var payload struct {
		Object string               `json:"object"`
		Items  []kungalWorkResponse `json:"items"`
		Total  int                  `json:"total"`
	}
	if err := s.request(http.MethodGet, "/search/works?"+params.Encode(), &payload); err != nil {
		return result, err
	}
	if payload.Object != "list" || payload.Items == nil {
		return result, fmt.Errorf("鲲 Galgame 搜索接口结构已变化，请打开站点查看")
	}
	result.Total = payload.Total
	for _, item := range payload.Items {
		if !validKungalID(item.ID) {
			return result, fmt.Errorf("鲲 Galgame 返回了无效的作品编号")
		}
		name := strings.TrimSpace(item.Localized["zh-Hans"].Value)
		if name == "" {
			name = item.DisplayName
		}
		if name == "" {
			name = item.Localized["en"].Value
		}
		developer := ""
		if item.Maker != nil {
			developer = item.Maker.DisplayName
		}
		result.Items = append(result.Items, KungalWork{ID: item.ID, Name: name, OriginalName: item.DisplayName, Cover: item.Cover.URL, Developer: developer, ReleaseDate: item.ReleaseDate, Rating: item.Rating, Languages: nonNilStrings(item.Languages), Platforms: nonNilStrings(item.Platforms), PageURL: s.baseURL() + "/galgame/" + item.ID})
	}
	return result, nil
}

func (s *KungalService) Resources(workID string, page int) (KungalResourcePage, error) {
	result := KungalResourcePage{Items: []KungalResource{}, Page: page, Limit: kungalPageSize}
	if !validKungalID(workID) {
		return result, fmt.Errorf("作品编号无效")
	}
	if page < 1 || page > 10000/kungalPageSize {
		return result, fmt.Errorf("资源页码无效")
	}
	var payload struct {
		Object string `json:"object"`
		Items  []struct {
			ID        string         `json:"id"`
			Title     string         `json:"title"`
			Kind      string         `json:"resource_type"`
			Languages []string       `json:"resource_languages"`
			Platforms []string       `json:"resource_platforms"`
			Runtimes  []string       `json:"resource_runtimes"`
			Providers []string       `json:"provider_names"`
			Size      string         `json:"size"`
			Content   kungalDocument `json:"content"`
			State     string         `json:"state"`
			UpdatedAt string         `json:"updated_at"`
		} `json:"items"`
		Total int `json:"total"`
	}
	path := "/works/" + workID + "/resources?page=" + strconv.Itoa(page) + "&limit=" + strconv.Itoa(kungalPageSize)
	if err := s.request(http.MethodGet, path, &payload); err != nil {
		return result, err
	}
	if payload.Object != "list" || payload.Items == nil {
		return result, fmt.Errorf("鲲 Galgame 资源接口结构已变化，请打开原帖查看")
	}
	result.Total = payload.Total
	for _, item := range payload.Items {
		if !validKungalID(item.ID) {
			return result, fmt.Errorf("鲲 Galgame 返回了无效的资源编号")
		}
		result.Items = append(result.Items, KungalResource{ID: item.ID, Name: item.Title, Kind: item.Kind, Languages: nonNilStrings(item.Languages), Platforms: nonNilStrings(item.Platforms), Runtimes: nonNilStrings(item.Runtimes), Providers: nonNilStrings(item.Providers), Size: item.Size, Note: documentText(item.Content, 0), State: item.State, UpdatedAt: item.UpdatedAt, PageURL: s.baseURL() + "/galgame/resource/" + item.ID})
	}
	return result, nil
}

// POST issues download secrets and increments the site's download count. Do not
// prefetch, retry automatically, or call while merely listing resources.
func (s *KungalService) Download(resourceID string) (KungalDownload, error) {
	result := KungalDownload{Links: []KungalDownloadLink{}}
	if !validKungalID(resourceID) {
		return result, fmt.Errorf("资源编号无效")
	}
	var payload struct {
		Object   string   `json:"object"`
		URLs     []string `json:"download_urls"`
		Expired  []string `json:"expired_download_urls"`
		Code     string   `json:"extraction_code"`
		Password string   `json:"archive_password"`
	}
	if err := s.request(http.MethodPost, "/galgame-resources/"+resourceID+"/downloads", &payload); err != nil {
		return result, err
	}
	if payload.Object != "galgame_resource_download" || len(payload.URLs) == 0 {
		return result, fmt.Errorf("鲲 Galgame 未返回下载链接，请打开原帖查看")
	}
	dead := map[string]bool{}
	for _, link := range payload.Expired {
		dead[link] = true
	}
	for _, link := range payload.URLs {
		u, err := url.Parse(link)
		if err != nil {
			continue
		}
		switch strings.ToLower(u.Scheme) {
		case "http", "https", "ftp", "ftps", "magnet", "ed2k", "thunder":
			result.Links = append(result.Links, KungalDownloadLink{URL: link, Expired: dead[link]})
		}
	}
	if len(result.Links) == 0 {
		return result, fmt.Errorf("没有可展示的链接，请打开原帖查看")
	}
	result.ExtractionCode = payload.Code
	result.ArchivePassword = payload.Password
	return result, nil
}

func validKungalID(id string) bool {
	if id == "" || len(id) > 19 || id[0] == '0' {
		return false
	}
	for _, ch := range id {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(id, 10, 64)
	return err == nil
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

type kungalDocument struct {
	Object   string           `json:"object"`
	Value    string           `json:"value"`
	URL      string           `json:"url"`
	Children []kungalDocument `json:"children"`
}

// Render the structured document as text, never HTML from remote uploaders.
func documentText(doc kungalDocument, depth int) string {
	if depth > 32 {
		return ""
	}
	if doc.Object == "text" || doc.Object == "code" || doc.Object == "inline_code" {
		return doc.Value
	}
	parts := make([]string, 0, len(doc.Children))
	for _, child := range doc.Children {
		parts = append(parts, documentText(child, depth+1))
	}
	separator := ""
	switch doc.Object {
	case "document", "blockquote", "list", "list_item", "table", "table_row":
		separator = "\n"
	}
	text := strings.Join(parts, separator)
	if doc.Object == "link" && doc.URL != "" && text != doc.URL {
		if text == "" {
			text = doc.URL
		} else {
			text += " (" + doc.URL + ")"
		}
	}
	return strings.TrimSpace(text)
}

func (s *KungalService) request(method, path string, out any) error {
	base, err := resourceSiteOrigin(s.baseURL(), config.DefaultKungalURL)
	if err != nil {
		return err
	}
	cacheKey := base + path
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s.mu.Lock()
	if method == http.MethodGet {
		if cached, ok := s.cache[cacheKey]; ok && time.Now().Before(cached.expires) {
			body := cached.body
			s.mu.Unlock()
			return json.Unmarshal(body, out)
		}
	}
	now := time.Now()
	start := s.nextRequest
	if start.Before(now) {
		start = now
	}
	s.nextRequest = start.Add(s.requestInterval)
	s.mu.Unlock()
	if delay := time.Until(start); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return fmt.Errorf("鲲 Galgame 请求等待超时，请稍后重试")
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, base+"/api/v1"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "gWvljBt/0.0.4 (Windows; Galgame library)")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("暂时无法连接鲲 Galgame，请检查网络或打开站点：%w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, kungalMaxResponse+1))
	if err != nil {
		return fmt.Errorf("读取鲲 Galgame 响应失败：%w", err)
	}
	if len(body) > kungalMaxResponse {
		return fmt.Errorf("鲲 Galgame 响应过大，请打开原帖查看")
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("鲲 Galgame 暂不允许当前请求（HTTP %d），请在浏览器打开站点查看", resp.StatusCode)
	case http.StatusTooManyRequests:
		return fmt.Errorf("鲲 Galgame 请求过于频繁，请稍后重试")
	case http.StatusNotFound:
		return fmt.Errorf("作品或资源已不存在、未公开或已迁移，请打开原帖查看")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("鲲 Galgame 暂时无法提供数据（HTTP %d），请稍后重试", resp.StatusCode)
	}
	if err = json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("鲲 Galgame 返回了无法识别的数据，请打开站点查看")
	}
	if method == http.MethodGet {
		s.mu.Lock()
		if len(s.cache) >= 64 {
			for key, item := range s.cache {
				if now.After(item.expires) {
					delete(s.cache, key)
				}
			}
			if len(s.cache) >= 64 {
				s.cache = map[string]kungalCached{}
			}
		}
		s.cache[cacheKey] = kungalCached{body: body, expires: time.Now().Add(2 * time.Minute)}
		s.mu.Unlock()
	}
	return nil
}
