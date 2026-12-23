package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gWvljBt/config"
)

func touchgalTestService(t *testing.T, handler http.HandlerFunc) (*TouchGalService, *config.Config) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("GWVLJBT_HOME", t.TempDir())
	cfg := &config.Config{}
	if err := cfg.Init(); err != nil {
		t.Fatal(err)
	}
	d := cfg.Get()
	d.TouchgalURL = server.URL + "/"
	if err := cfg.Set(d); err != nil {
		t.Fatal(err)
	}
	s := NewTouchGalService(cfg)
	return s, cfg
}

func TestTouchgalNextSearchContractAndPagination(t *testing.T) {
	var calls atomic.Int32
	s, cfg := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/api/search" {
			t.Errorf("wrong endpoint: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("X-Requested-With") != "kun-fetch" || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Referer") != "http://"+r.Host+"/" {
			t.Error("missing documented site headers")
		}
		if strings.Contains(r.Header.Get("Cookie"), "kun-patch-setting-store=all") {
			t.Error("sent obsolete cookie")
		}
		if !strings.Contains(r.Header.Get("Cookie"), touchgalNSFWCookie+"=all") {
			t.Error("wrong content preference")
		}
		var body struct {
			Page, Limit    int
			QueryString    string
			SearchOption   map[string]bool
			SelectedMonths []string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		var conditions []map[string]string
		_ = json.Unmarshal([]byte(body.QueryString), &conditions)
		if body.Page != 2 || body.Limit != 12 || len(conditions) != 1 || conditions[0]["mode"] != "include" || conditions[0]["name"] != "CLANNAD & 中文" || !body.SearchOption["searchInAlias"] || len(body.SelectedMonths) != 1 {
			t.Errorf("wrong search payload: %+v", body)
		}
		_, _ = w.Write([]byte(`{"galgames":[{"id":86,"uniqueId":"clannad","name":"CLANNAD","banner":"https://image.example/cover.avif","averageRating":8.65,"type":["game"],"language":["chinese"],"platform":["windows"]}],"total":24,"engine":"meili"}`))
	})
	d := cfg.Get()
	d.TouchgalIncludeNSFW = true
	if err := cfg.Set(d); err != nil {
		t.Fatal(err)
	}
	result, err := s.SearchPage(" CLANNAD & 中文 ", 2)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || result.Total != 24 || result.Page != 2 || len(result.Items) != 1 || result.Items[0].PageURL != cfg.Get().TouchgalURL+"clannad" || result.Items[0].Rating != 8.65 {
		t.Fatalf("wrong results: %+v", result)
	}
}

func TestTouchgalExternalLinksAndManagedStorage(t *testing.T) {
	s, cfg := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/patch/resource" || r.URL.Query().Get("patchId") != "86" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`[{"id":123,"uniqueId":"clannad","name":"汉化版","section":"galgame","created":"2026-12-20T10:00:00Z","type":["game"],"language":["zh-cn"],"platform":["win"],"note":"请先读解压说明","links":[{"storage":"baidu","size":"4 GB","content":"https://pan.baidu.com/s/example","code":"ab12","password":"test-password"},{"storage":"s3","size":"1 GB","content":"private/object/key.zip"},{"storage":"touchgal","content":"https://managed.example/private"},{"storage":"custom","content":"javascript:alert(1)"},{"storage":"custom","content":"magnet:?xt=urn:btih:example"}]}]`))
	})
	items, err := s.Resources(86)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("wrong resources: %+v", items)
	}
	item := items[0]
	if item.PageURL != cfg.Get().TouchgalURL+"clannad/resource/123" || item.CreatedAt == "" || item.Note != "请先读解压说明" {
		t.Fatalf("lost resource metadata: %+v", item)
	}
	if item.Links[0].URL == "" || item.Links[0].Code != "ab12" || item.Links[0].Password != "test-password" {
		t.Fatal("lost external share metadata")
	}
	for _, idx := range []int{1, 2, 3} {
		if item.Links[idx].URL != "" || item.Links[idx].Notice == "" {
			t.Errorf("treated private/invalid link %d as URL", idx)
		}
	}
	if !strings.HasPrefix(item.Links[4].URL, "magnet:") {
		t.Fatal("magnet unavailable for copy")
	}
}

func TestTouchgalNextBusinessErrorsAndChallenge(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"business", 200, `"搜索条件格式错误"`, "搜索条件格式错误"},
		{"challenge", 403, `<html>Just a moment cf-chl</html>`, "网页搜索"},
		{"blocked", 403, `"请登录"`, "拒绝访问"},
		{"limited", 429, `{}`, "频繁"},
		{"unexpected", 200, `<html>new website</html>`, "JSON"},
		{"changed", 200, `{"results":[]}`, "结构已变化"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, _ := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			})
			if _, err := s.SearchPage("test", 1); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestTouchgalDoesNotForwardCookiesOnRedirect(t *testing.T) {
	var leaked atomic.Bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer destination.Close()
	s, cfg := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) })
	d := cfg.Get()
	d.TouchgalCookie = "cf_clearance=test"
	if err := cfg.Set(d); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ping(); err == nil || !strings.Contains(err.Error(), "重定向") {
		t.Fatalf("redirect accepted: %v", err)
	}
	if leaked.Load() {
		t.Fatal("redirect forwarded a credentialed request")
	}
}

func TestTouchgalChallengeHeaderAndNormalTitle(t *testing.T) {
	t.Run("challenge header", func(t *testing.T) {
		s, _ := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cf-Mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("browser verification"))
		})
		if _, err := s.SearchPage("test", 1); err == nil || !strings.Contains(err.Error(), "网页搜索") || strings.Contains(err.Error(), "Cookie") {
			t.Fatalf("missing browser fallback guidance: %v", err)
		}
	})
	t.Run("normal title", func(t *testing.T) {
		s, _ := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"galgames":[{"id":1,"uniqueId":"just-a-moment","name":"Just a Moment"}],"total":1}`))
		})
		page, err := s.SearchPage("Just a Moment", 1)
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("ordinary game title mistaken for a challenge: %+v %v", page, err)
		}
	})
}

func TestTouchgalPreferenceCookieUsesNewName(t *testing.T) {
	d := config.DefaultConfig()
	d.TouchgalCookie = "Cookie: cf_clearance=test; kun-patch-setting-store%7Cstate%7Cdata%7CkunNsfwEnable=all; kun-galgame-patch-moe-token=older"
	d.TouchgalToken = "newer-test-token"
	cookie, err := touchgalCookieHeader(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(cookie, touchgalNSFWCookie+"=") != 1 || !strings.Contains(cookie, touchgalNSFWCookie+"=sfw") || strings.Contains(cookie, "=older") || !strings.Contains(cookie, "=newer-test-token") {
		t.Fatalf("wrong cookie composition")
	}
	d.TouchgalCookie = "cf_clearance=test\r\nInjected: header"
	if _, err = touchgalCookieHeader(d); err == nil {
		t.Fatal("accepted newline")
	}
}

func TestTouchgalPingAndInvalidInput(t *testing.T) {
	var calls atomic.Int32
	s, _ := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/api/home/random" {
			t.Error("ping mutated site")
		}
		_, _ = w.Write([]byte(`{"uniqueId":"sample"}`))
	})
	if _, err := s.Ping(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchPage(" ", 1); err == nil {
		t.Fatal("accepted blank")
	}
	if _, err := s.SearchPage("test", 0); err == nil {
		t.Fatal("accepted invalid page")
	}
	if _, err := s.Resources(0); err == nil {
		t.Fatal("accepted invalid id")
	}
	if calls.Load() != 1 {
		t.Fatal("invalid inputs reached site")
	}
}

func TestKungalUsesOnlyItsOwnSettingsAndCache(t *testing.T) {
	s, cfg := touchgalTestService(t, func(w http.ResponseWriter, r *http.Request) { t.Error("Kungal request went to TouchGal") })
	_ = s
	var calls atomic.Int32
	kunServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Cookie") != "" {
			t.Error("TouchGal cookie leaked to Kungal")
		}
		_, _ = w.Write([]byte(`{"object":"list","items":[],"total":0}`))
	}))
	defer kunServer.Close()
	d := cfg.Get()
	d.KungalURL = kunServer.URL + "/"
	d.TouchgalCookie = "cf_clearance=test"
	if err := cfg.Set(d); err != nil {
		t.Fatal(err)
	}
	kun := NewKungalService(cfg)
	if _, err := kun.Ping(); err != nil {
		t.Fatal(err)
	}
	if _, err := kun.Ping(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("public GET cache missed")
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"object":"list","items":[],"total":0}`))
	}))
	defer other.Close()
	d = cfg.Get()
	d.KungalURL = other.URL + "/"
	if err := cfg.Set(d); err != nil {
		t.Fatal(err)
	}
	if _, err := kun.Ping(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatal("cache mixed two site origins")
	}
}
