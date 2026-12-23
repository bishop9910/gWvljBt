package main

// TouchGal adapter for kun-touchgal-next. Search is a read-only POST; resource
// GET includes external share links. Managed files must be obtained on the site.
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gWvljBt/config"
)

const touchgalUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
const touchgalTimeout = 20 * time.Second
const touchgalMaxResponse = 8 << 20
const touchgalNSFWCookie = "kun-patch-setting-store|state|data|kunNsfwEnable"

type TouchGalHit struct {
	ID       int     `json:"id"`
	UniqueID string  `json:"uniqueId"`
	Name     string  `json:"name"`
	Banner   string  `json:"banner"`
	Rating   float64 `json:"rating"`
	Language string  `json:"language"`
	Platform string  `json:"platform"`
	Type     string  `json:"type"`
	PageURL  string  `json:"pageUrl"`
}

type TouchGalPage struct {
	Items []TouchGalHit `json:"items"`
	Total int           `json:"total"`
	Page  int           `json:"page"`
	Limit int           `json:"limit"`
}

type TouchGalLink struct {
	Storage  string `json:"storage"`
	Size     string `json:"size"`
	URL      string `json:"url"`
	Code     string `json:"code"`
	Password string `json:"password"`
	Notice   string `json:"notice"`
}

type TouchGalResource struct {
	ID        int            `json:"id"`
	Name      string         `json:"name"`
	Section   string         `json:"section"`
	Type      string         `json:"type"`
	Language  string         `json:"language"`
	Note      string         `json:"note"`
	Platform  string         `json:"platform"`
	CreatedAt string         `json:"createdAt"`
	PageURL   string         `json:"pageUrl"`
	Links     []TouchGalLink `json:"links"`
}

type TouchGalService struct {
	cfg    *config.Config
	client *http.Client
}

func NewTouchGalService(cfg *config.Config) *TouchGalService {
	return &TouchGalService{cfg: cfg, client: &http.Client{Timeout: touchgalTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Ping performs only a public read and never increments download counters.
func (s *TouchGalService) Ping() (string, error) {
	var result struct {
		UniqueID string `json:"uniqueId"`
	}
	if err := s.do("api/home/random", http.MethodGet, nil, &result, s.cfg.Get()); err != nil {
		return "", err
	}
	if strings.TrimSpace(result.UniqueID) == "" {
		return "", fmt.Errorf("TouchGal 测试接口没有返回作品，站点可能已改版")
	}
	return "TouchGal 连接正常（当前会话可见的公开内容）", nil
}

// Search remains compatible with existing callers. New UI uses SearchPage.
func (s *TouchGalService) Search(query string, limit int) ([]TouchGalHit, error) {
	if limit <= 0 || limit > 24 {
		limit = 12
	}
	result, err := s.search(query, 1, limit, s.cfg.Get())
	return result.Items, err
}
func (s *TouchGalService) SearchPage(query string, page int) (TouchGalPage, error) {
	return s.search(query, page, 12, s.cfg.Get())
}

func (s *TouchGalService) search(query string, page, limit int, cfg config.ConfigData) (TouchGalPage, error) {
	result := TouchGalPage{Items: []TouchGalHit{}, Page: page, Limit: limit}
	q := strings.TrimSpace(query)
	if q == "" || len([]rune(q)) > 107 {
		return result, fmt.Errorf("作品标题应为 1～107 个字")
	}
	if page < 1 || page > 500 {
		return result, fmt.Errorf("TouchGal 页码超出范围")
	}
	conditions, _ := json.Marshal([]map[string]string{{"type": "keyword", "mode": "include", "name": q}})
	body := map[string]any{
		"queryString": string(conditions), "limit": limit, "page": page,
		"searchOption": map[string]bool{"searchInIntroduction": false, "searchInAlias": true, "searchInTag": false},
		"selectedType": "all", "selectedLanguage": "all", "selectedPlatform": "all",
		"sortField": "resource_update_time", "sortOrder": "desc", "selectedYears": []string{"all"}, "selectedMonths": []string{"all"}, "minRatingCount": 0,
	}
	var payload struct {
		Galgames []struct {
			ID            int      `json:"id"`
			UniqueID      string   `json:"uniqueId"`
			Name          string   `json:"name"`
			Banner        string   `json:"banner"`
			AverageRating float64  `json:"averageRating"`
			Type          []string `json:"type"`
			Language      []string `json:"language"`
			Platform      []string `json:"platform"`
		} `json:"galgames"`
		Total int `json:"total"`
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return result, err
	}
	if err = s.do("api/search", http.MethodPost, encoded, &payload, cfg); err != nil {
		return result, err
	}
	if payload.Galgames == nil || payload.Total < 0 {
		return result, fmt.Errorf("TouchGal 搜索接口结构已变化，请打开站点查看")
	}
	for _, item := range payload.Galgames {
		if item.ID <= 0 || item.UniqueID == "" {
			return result, fmt.Errorf("TouchGal 返回的作品编号无效")
		}
		result.Items = append(result.Items, TouchGalHit{ID: item.ID, UniqueID: item.UniqueID, Name: item.Name, Banner: item.Banner, Rating: math.Round(item.AverageRating*100) / 100, Type: strings.Join(item.Type, " / "), Language: strings.Join(item.Language, " / "), Platform: strings.Join(item.Platform, " / "), PageURL: cfg.TouchgalURL + url.PathEscape(item.UniqueID)})
	}
	result.Total = payload.Total
	return result, nil
}

func (s *TouchGalService) Resources(patchID int) ([]TouchGalResource, error) {
	result := []TouchGalResource{}
	if patchID <= 0 {
		return result, fmt.Errorf("TouchGal 作品编号无效")
	}
	cfg := s.cfg.Get()
	var payload []struct {
		ID       int      `json:"id"`
		Name     string   `json:"name"`
		Section  string   `json:"section"`
		UniqueID string   `json:"uniqueId"`
		Type     []string `json:"type"`
		Language []string `json:"language"`
		Platform []string `json:"platform"`
		Note     string   `json:"note"`
		Created  string   `json:"created"`
		Links    []struct {
			Storage  string `json:"storage"`
			Size     string `json:"size"`
			Content  string `json:"content"`
			Code     string `json:"code"`
			Password string `json:"password"`
		} `json:"links"`
	}
	if err := s.do("api/patch/resource?patchId="+strconv.Itoa(patchID), http.MethodGet, nil, &payload, cfg); err != nil {
		return result, err
	}
	if payload == nil {
		return result, fmt.Errorf("TouchGal 资源接口结构已变化，请打开原帖查看")
	}
	for _, item := range payload {
		pageURL := cfg.TouchgalURL
		if item.UniqueID != "" {
			pageURL += url.PathEscape(item.UniqueID) + "/resource/" + strconv.Itoa(item.ID)
		}
		resource := TouchGalResource{ID: item.ID, Name: item.Name, Section: item.Section, Type: strings.Join(item.Type, " / "), Language: strings.Join(item.Language, " / "), Platform: strings.Join(item.Platform, " / "), Note: item.Note, CreatedAt: item.Created, PageURL: pageURL, Links: []TouchGalLink{}}
		for _, link := range item.Links {
			entry := TouchGalLink{Storage: link.Storage, Size: link.Size, Code: link.Code, Password: link.Password}
			if link.Storage == "s3" || link.Storage == "touchgal" {
				entry.Notice = "站内托管文件，请到原帖按站点权限获取"
			} else if shareLink(link.Content) {
				entry.URL = strings.TrimSpace(link.Content)
			} else {
				entry.Notice = "此链接无法直接打开，请到原帖查看"
			}
			resource.Links = append(resource.Links, entry)
		}
		result = append(result, resource)
	}
	return result, nil
}

func shareLink(value string) bool {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ftp", "ftps":
		return u.Hostname() != "" && u.User == nil
	case "magnet", "ed2k", "thunder":
		return true
	}
	return false
}

func touchgalCookieHeader(cfg config.ConfigData) (string, error) {
	values := map[string]string{}
	order := []string{}
	set := func(key, value string) {
		if _, ok := values[key]; !ok {
			order = append(order, key)
		}
		values[key] = value
	}
	raw := strings.TrimSpace(cfg.TouchgalCookie)
	if strings.EqualFold(raw[:minInt(len(raw), 7)], "Cookie:") {
		raw = strings.TrimSpace(raw[7:])
	}
	if strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("TouchGal Cookie 不能包含换行，请仅粘贴 Cookie 内容")
	}
	if raw != "" && !strings.Contains(raw, "=") {
		raw = "cf_clearance=" + raw
	}
	for _, part := range strings.Split(raw, ";") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || key == "" {
			continue
		}
		decoded, _ := url.PathUnescape(key)
		if decoded == touchgalNSFWCookie {
			continue
		}
		set(key, value)
	}
	if token := strings.TrimSpace(cfg.TouchgalToken); token != "" {
		if strings.ContainsAny(token, "\r\n;") {
			return "", fmt.Errorf("TouchGal 登录令牌格式无效")
		}
		set("kun-galgame-patch-moe-token", token)
	}
	visibility := "sfw"
	if cfg.TouchgalIncludeNSFW {
		visibility = "all"
	}
	set(touchgalNSFWCookie, visibility)
	parts := make([]string, 0, len(order))
	for _, key := range order {
		parts = append(parts, key+"="+values[key])
	}
	return strings.Join(parts, "; "), nil
}

func (s *TouchGalService) do(path, method string, body []byte, out any, cfg config.ConfigData) error {
	base, err := resourceSiteOrigin(cfg.TouchgalURL, config.DefaultTouchgalURL)
	if err != nil {
		return err
	}
	cookie, err := touchgalCookieHeader(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), touchgalTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, base+"/"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", touchgalUA)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Referer", base+"/")
	req.Header.Set("Origin", base)
	req.Header.Set("X-Requested-With", "kun-fetch")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("暂时无法连接 TouchGal，请检查网络或打开站点")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, touchgalMaxResponse+1))
	if err != nil {
		return fmt.Errorf("读取 TouchGal 响应失败")
	}
	if len(data) > touchgalMaxResponse {
		return fmt.Errorf("TouchGal 响应过大，请到原帖查看")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("TouchGal 请求过于频繁，请稍后重试")
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("TouchGal 站点发生重定向，请在「设置 → 找资源 → TouchGal」确认站点地址")
	}
	text := strings.ToLower(string(data))
	trimmed := strings.TrimSpace(text)
	looksHTML := strings.HasPrefix(trimmed, "<!doctype html") || strings.HasPrefix(trimmed, "<html") || strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html")
	if strings.EqualFold(resp.Header.Get("Cf-Mitigated"), "challenge") || (looksHTML && (strings.Contains(text, "cf-chl") || strings.Contains(text, "just a moment"))) {
		return fmt.Errorf("TouchGal 要求浏览器验证，当前无法在软件内读取。请使用网页搜索，或切回鲲 Galgame")
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return fmt.Errorf("TouchGal 拒绝访问（HTTP %d），请检查该站会话或到原帖查看", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("TouchGal 暂时不可用（HTTP %d）", resp.StatusCode)
	}
	var businessError string
	if json.Unmarshal(data, &businessError) == nil {
		if len([]rune(businessError)) > 300 {
			businessError = string([]rune(businessError)[:300]) + "…"
		}
		return fmt.Errorf("TouchGal：%s", businessError)
	}
	if err = json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("TouchGal 返回的不是预期 JSON，站点可能改版或要求验证，请打开站点查看")
	}
	return nil
}

// No embedded credentials or cross-site redirects for either provider.
func resourceSiteOrigin(value, fallback string) (string, error) {
	if strings.TrimSpace(value) == "" {
		value = fallback
	}
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("资源站点地址无效，请填写 HTTP(S) 站点根地址")
	}
	return u.Scheme + "://" + u.Host, nil
}
