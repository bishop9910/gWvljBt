package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func kungalTestService(t *testing.T, handler http.HandlerFunc) *KungalService {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	s := NewKungalService()
	s.origin = server.URL
	s.client = server.Client()
	s.requestInterval = 0
	return s
}

func TestKungalSearchParametersNamesAndCache(t *testing.T) {
	var requests atomic.Int32
	s := kungalTestService(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.URL.Path != "/api/v1/search/works" || r.URL.Query().Get("q") != "标题 & alias" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("include_nsfw") != "true" || r.URL.Query().Get("limit") != "12" {
			t.Errorf("wrong request: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected credentials")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","total":13,"items":[{"id":"86","display_name":"原名","localized":{"zh-Hans":{"value":"中文标题"}},"cover":{"url":"https://example.com/cover.webp"},"maker":{"display_name":"会社"},"release_date":"2004-04-28","rating_score":8.6,"resource_languages":["zh-cn"],"resource_platforms":["win"]},{"id":"9007199254740993","display_name":"Fallback"}]}`))
	})
	for i := 0; i < 2; i++ {
		result, err := s.Search(" 标题 & alias ", 2, true)
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != 13 || result.Items[0].Name != "中文标题" || result.Items[0].OriginalName != "原名" || result.Items[0].Developer != "会社" || result.Items[1].ID != "9007199254740993" || result.Items[1].Name != "Fallback" {
			t.Fatalf("wrong mapping: %+v", result)
		}
		if result.Items[1].Languages == nil || result.Items[1].Platforms == nil {
			t.Fatal("nil collections")
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("GET cache missed: %d requests", requests.Load())
	}
}

func TestKungalResourceListNeverIssuesDownloads(t *testing.T) {
	s := kungalTestService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/works/86/resources" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("limit") != "50" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"object":"list","total":51,"items":[{"id":"123","title":"汉化版","resource_type":"game","resource_languages":["zh-cn"],"resource_platforms":["win"],"resource_runtimes":["native-win"],"provider_names":["网盘"],"size":"1 GB","state":"expired","updated_at":"2026-12-01T00:00:00Z","content":{"object":"document","children":[{"object":"paragraph","children":[{"object":"text","value":"注意解压"}]},{"object":"paragraph","children":[{"object":"link","url":"https://example.com/help","children":[{"object":"text","value":"帮助"}]}]}]}}]}`))
	})
	result, err := s.Resources("86", 2)
	if err != nil {
		t.Fatal(err)
	}
	item := result.Items[0]
	if result.Total != 51 || item.State != "expired" || item.Note != "注意解压\n帮助 (https://example.com/help)" || item.PageURL != s.origin+"/galgame/resource/123" || item.Platforms[0] != "win" {
		t.Fatalf("wrong resource mapping: %+v", result)
	}
}

func TestKungalDownloadIsExplicitPostAndNotCachedOrRetried(t *testing.T) {
	var requests atomic.Int32
	s := kungalTestService(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "POST" || r.URL.Path != "/api/v1/galgame-resources/123/downloads" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"object":"galgame_resource_download","download_urls":["https://example.com/share","magnet:?xt=urn:btih:example","javascript:alert(1)"],"expired_download_urls":["https://example.com/share"],"extraction_code":"ab12","archive_password":"password"}`))
	})
	for i := 0; i < 2; i++ {
		result, err := s.Download("123")
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Links) != 2 || !result.Links[0].Expired || result.ExtractionCode != "ab12" || result.ArchivePassword != "password" {
			t.Fatalf("wrong download mapping: %+v", result)
		}
	}
	if requests.Load() != 2 {
		t.Fatal("POST was cached or duplicated")
	}
	requests.Store(0)
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: http.NoBody, Header: http.Header{}, Request: r}, nil
	})
	if _, err := s.Download("123"); err == nil || !strings.Contains(err.Error(), "频繁") {
		t.Fatalf("missing rate error: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestKungalInvalidInputsNeverReachServer(t *testing.T) {
	s := kungalTestService(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid input made request") })
	for _, id := range []string{"", "0", "01", "-1", "1/../../x", "90000000000000000000", "9223372036854775808"} {
		if _, err := s.Resources(id, 1); err == nil {
			t.Errorf("accepted id %q", id)
		}
		if _, err := s.Download(id); err == nil {
			t.Errorf("accepted download id %q", id)
		}
	}
	for _, page := range []int{0, -1, 834} {
		if _, err := s.Search("title", page, false); err == nil {
			t.Errorf("accepted page %d", page)
		}
	}
	if _, err := s.Search("  ", 1, false); err == nil {
		t.Fatal("accepted empty query")
	}
	if _, err := s.Search(strings.Repeat("中", 108), 1, false); err == nil {
		t.Fatal("accepted long query")
	}
}

func TestKungalErrorsAndChangedContract(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"blocked", 403, "<html>challenge</html>", "不允许"},
		{"login", 401, "{}", "不允许"},
		{"missing", 404, "{}", "迁移"},
		{"rate", 429, "{}", "频繁"},
		{"upstream", 503, "{}", "503"},
		{"html", 200, "<html>unexpected</html>", "无法识别"},
		{"changed", 200, `{"items":[],"total":0}`, "结构已变化"},
		{"too-large", 200, strings.Repeat(" ", kungalMaxResponse+1), "过大"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := kungalTestService(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			})
			if _, err := s.Search("test", 1, false); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("wrong error: %v", err)
			}
		})
	}
}

func TestKungalLive(t *testing.T) {
	if os.Getenv("GWVLJBT_KUNGAL_LIVE") != "1" {
		t.Skip("set GWVLJBT_KUNGAL_LIVE=1 for public API smoke test")
	}
	s := NewKungalService()
	works, err := s.Search("CLANNAD", 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(works.Items) == 0 {
		t.Fatal("no live search result")
	}
	resources, err := s.Resources(works.Items[0].ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources.Items) == 0 {
		t.Fatal("no live resource result")
	}
	t.Logf("Search OK: %d works; resource list OK: %d resources", works.Total, resources.Total)
	if os.Getenv("GWVLJBT_KUNGAL_LINK_TEST") != "1" {
		return
	}
	// Explicit opt-in: one request increments the site's download count once.
	links, err := s.Download(resources.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links.Links) == 0 {
		t.Fatal("no download links")
	}
	// Report only counts; don't put actual share URLs/passwords into test logs.
	encoded, _ := json.Marshal(map[string]any{"links": len(links.Links), "hasCode": links.ExtractionCode != "", "hasPassword": links.ArchivePassword != ""})
	t.Log(string(encoded))
}
