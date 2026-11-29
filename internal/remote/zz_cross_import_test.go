package remote_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/xmdemt/xdev/internal/config"
	"github.com/xmdemt/xdev/internal/gui"
	"github.com/xmdemt/xdev/internal/manifest"
	"github.com/xmdemt/xdev/internal/plugin"
	"github.com/xmdemt/xdev/internal/remote"
)

func TestCrossProxyImport(t *testing.T) {
	const old = "http://127.0.0.1:49151"
	const next = "http://127.0.0.1:49152"
	for _, route := range []string{"settings", "profile"} {
		t.Run(route, func(t *testing.T) {
			tmp := t.TempDir()
			c := &config.Config{}
			c.SetRootDir(tmp)
			a := gui.NewApp(c, &manifest.Catalog{}, plugin.NewRegistry())
			t.Cleanup(func() { remote.ConfigureHTTPClient("") })
			if err := a.SetProxyConfig(old, old, "", true); err != nil {
				t.Fatal(err)
			}
			request, err := http.NewRequest("GET", "https://sample.invalid/metadata", nil)
			if err != nil {
				t.Fatal(err)
			}
			start, err := remote.CrossCheckProxy(request)
			if err != nil || start != old {
				t.Fatal("invalid fixture", start, err)
			}
			if route == "settings" {
				if err := a.SetProxyConfig(next, next, "", true); err != nil {
					t.Fatal(err)
				}
			} else {
				encoded, err := json.Marshal(map[string]any{"version": "test", "proxy": config.ProxyConfig{HTTP: next, HTTPS: next, Enabled: true}, "tools": []any{}, "envVars": []any{}})
				if err != nil {
					t.Fatal(err)
				}
				f := filepath.Join(tmp, "sample.json")
				if err = os.WriteFile(f, encoded, 0600); err != nil {
					t.Fatal(err)
				}
				r := a.ImportProfile(f)
				if !r.Success || len(r.Errors) != 0 {
					t.Fatalf("fixture import: %+v", r)
				}
			}
			disk, err := config.LoadReadOnly(tmp)
			if err != nil {
				t.Fatal(err)
			}
			p, err := remote.CrossCheckProxy(request)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("route=%s disk=%s activeTransport=%s", route, disk.GetProxyURL("https"), p)
			if disk.GetProxyURL("https") != next {
				t.Fatal("new proxy not persisted")
			}
			if p != next {
				t.Error("CROSS-PROXY: active transport did not adopt saved proxy")
			}
		})
	}
}
