package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyTouchgalMigrationPersistsAndKeepsOtherSettings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GWVLJBT_HOME", root)
	old := `{"preset":"washi","touchgalUrl":"https://www.touchgal.ink/","touchgalCookie":"cf_clearance=old-test-value","touchgalToken":"old-test-token","vndbToken":"keep-test-value"}`
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{}
	if err := cfg.Init(); err != nil {
		t.Fatal(err)
	}
	d := cfg.Get()
	if d.TouchgalURL != DefaultTouchgalURL || d.KungalURL != DefaultKungalURL || d.TouchgalCookie != "" || d.TouchgalToken != "" || d.Preset != "washi" || d.VNDBToken != "keep-test-value" {
		t.Fatalf("unexpected migration: %+v", d)
	}
	stored, err := os.ReadFile(cfg.Path())
	if err != nil {
		t.Fatal(err)
	}
	var persisted ConfigData
	if err = json.Unmarshal(stored, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.TouchgalURL != DefaultTouchgalURL || persisted.TouchgalCookie != "" || persisted.TouchgalToken != "" {
		t.Fatal("migration was not persisted")
	}
}

func TestProviderSettingsStayIndependent(t *testing.T) {
	t.Setenv("GWVLJBT_HOME", t.TempDir())
	cfg := &Config{}
	if err := cfg.Init(); err != nil {
		t.Fatal(err)
	}
	d := cfg.Get()
	d.TouchgalURL = "https://touch.example/"
	d.TouchgalCookie = "cf_clearance=test"
	d.TouchgalToken = "test-token"
	d.TouchgalIncludeNSFW = true
	d.KungalURL = "https://kun.example/"
	d.KungalIncludeNSFW = false
	if err := cfg.Set(d); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Change("kungalIncludeNsfw", true); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Change("touchgalIncludeNsfw", false); err != nil {
		t.Fatal(err)
	}
	next := &Config{}
	if err := next.Init(); err != nil {
		t.Fatal(err)
	}
	d = next.Get()
	if d.TouchgalURL != "https://touch.example/" || d.KungalURL != "https://kun.example/" || d.TouchgalCookie != "cf_clearance=test" || d.TouchgalToken != "test-token" || d.TouchgalIncludeNSFW || !d.KungalIncludeNSFW {
		t.Fatalf("provider settings crossed: %+v", d)
	}
}

func TestProviderSiteValidation(t *testing.T) {
	for _, value := range []string{"javascript:alert(1)", "file:///C:/secret", "https://user:password@example.com/", "https://example.com/page", "https://example.com/?token=test", "https://example.com/#fragment"} {
		d := DefaultConfig()
		d.TouchgalURL = value
		d.KungalURL = value
		d = sanitize(d)
		if d.TouchgalURL != DefaultTouchgalURL || d.KungalURL != DefaultKungalURL {
			t.Errorf("accepted invalid site %q", value)
		}
	}
	d := DefaultConfig()
	d.TouchgalURL = "touch.example"
	d = sanitize(d)
	if d.TouchgalURL != "https://touch.example/" {
		t.Fatalf("host normalization failed: %s", d.TouchgalURL)
	}
}
