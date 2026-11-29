package remote_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xmdemt/xdev/internal/config"
	"github.com/xmdemt/xdev/internal/gui"
	"github.com/xmdemt/xdev/internal/manifest"
	"github.com/xmdemt/xdev/internal/plugin"
	"github.com/xmdemt/xdev/internal/remote"
)

// Only constructs requests and reads transport.Proxy; never calls Do/RoundTrip.
func TestR2ProfileProxyBoundaries(t *testing.T) {
	const old = "http://127.0.0.1:49151"
	const next = "http://127.0.0.1:49152"
	const environment = "http://127.0.0.1:49153"
	t.Setenv("HTTP_PROXY", environment)
	t.Setenv("HTTPS_PROXY", environment)
	t.Setenv("NO_PROXY", "")
	t.Setenv("http_proxy", environment)
	t.Setenv("https_proxy", environment)
	t.Setenv("no_proxy", "")
	for _, scenario := range []string{"change", "disable", "invalid", "save_failure"} {
		for _, route := range []string{"settings", "profile"} {
			t.Run(scenario+"/"+route, func(t *testing.T) {
				// net/http caches ProxyFromEnvironment process-wide. Isolate the
				// fixed fallback fixture from earlier package tests without changing production.
				if scenario == "disable" && os.Getenv("XDEV_PROXY_FIXTURE_CHILD") != "1" {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestR2ProfileProxyBoundaries$/^disable$/^"+route+"$", "-test.v")
					cmd.Env = append(os.Environ(), "XDEV_PROXY_FIXTURE_CHILD=1")
					output, e := cmd.CombinedOutput()
					t.Logf("isolated proxy fixture:\n%s", output)
					if e != nil {
						t.Fatalf("proxy fixture child: %v", e)
					}
					return
				}
				root := t.TempDir()
				c := &config.Config{}
				c.SetRootDir(root)
				a := gui.NewApp(c, &manifest.Catalog{}, plugin.NewRegistry())
				t.Cleanup(func() { remote.ConfigureHTTPClient("") })
				if err := a.SetProxyConfig(old, old, "", true); err != nil {
					t.Fatal(err)
				}
				req, err := http.NewRequest("GET", "https://sample.invalid/metadata", nil)
				if err != nil {
					t.Fatal(err)
				}
				actual, err := remote.CrossCheckProxy(req)
				if err != nil || actual != old {
					t.Fatalf("initial proxy=%s error=%v", actual, err)
				}
				cfgFile := filepath.Join(root, "config.yaml")
				original, err := os.ReadFile(cfgFile)
				if err != nil {
					t.Fatal(err)
				}
				originalDisk, err := config.LoadReadOnly(root)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "save_failure" {
					if err := os.Rename(cfgFile, cfgFile+".backup"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(cfgFile, 0700); err != nil {
						t.Fatal(err)
					}
				}
				p := config.ProxyConfig{HTTP: next, HTTPS: next, Enabled: true}
				wantURL, wantStored := next, next
				switch scenario {
				case "disable":
					p = config.ProxyConfig{}
					wantURL, wantStored = environment, ""
				case "invalid":
					p.HTTP = "file:///invalid"
					wantURL, wantStored = old, old
				case "save_failure":
					wantURL, wantStored = old, old
				}
				returnedError := false
				if route == "settings" {
					returnedError = a.SetProxyConfig(p.HTTP, p.HTTPS, p.NoProxy, p.Enabled) != nil
				} else {
					payload, err := json.Marshal(map[string]any{"proxy": p, "tools": []any{}, "envVars": []any{}})
					if err != nil {
						t.Fatal(err)
					}
					profile := filepath.Join(root, "input.json")
					if err := os.WriteFile(profile, payload, 0600); err != nil {
						t.Fatal(err)
					}
					r := a.ImportProfile(profile)
					returnedError = strings.Contains(strings.Join(r.Errors, ";"), "set proxy:")
					if !r.Success {
						t.Fatal("unexpected profile-level failure", r.Message)
					}
				}
				if returnedError != (scenario == "invalid" || scenario == "save_failure") {
					t.Fatal("unexpected error status", returnedError)
				}
				live := a.GetProxyConfig()
				disk := originalDisk
				if scenario == "save_failure" {
					// The retained original was loaded before blocking config.yaml.
					// Its exact bytes must still be present in the backup.
					backup, err := os.ReadFile(cfgFile + ".backup")
					if err != nil || !bytes.Equal(backup, original) {
						t.Fatal("original disk config changed", err)
					}
				} else {
					disk, err = config.LoadReadOnly(root)
					if err != nil {
						t.Fatal(err)
					}
				}
				actual, err = remote.CrossCheckProxy(req)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("R2_PROXY scenario=%s route=%s returnedError=%t liveHTTP=%s diskHTTP=%s enabled=%t activeTransport=%s expectedTransport=%s", scenario, route, returnedError, live.HTTP, disk.Proxy.HTTP, live.Enabled, actual, wantURL)
				if live.HTTP != wantStored || disk.Proxy.HTTP != wantStored {
					t.Errorf("proxy persistence drift: live=%s disk=%s want=%s", live.HTTP, disk.Proxy.HTTP, wantStored)
				}
				if actual != wantURL {
					t.Errorf("CONTRACT_F05: transport proxy=%s want=%s after %s via %s", actual, wantURL, scenario, route)
				}
			})
		}
	}
}
