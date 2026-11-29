package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xmdemt/xdev/internal/config"
	"github.com/xmdemt/xdev/internal/env"
	"github.com/xmdemt/xdev/internal/remote"
)

func TestRepairProfileMirrorsPresenceAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		clear, fail   bool
	}{
		{"missing", `{}`, false, false}, {"null", `{"mirrors":null}`, false, false}, {"explicit_empty", `{"mirrors":{}}`, true, false}, {"all_invalid", `{"mirrors":{"demo":"file:///wrong"}}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestAppWithDirs(t, t.TempDir())
			a.noEnvWrite = true
			if e := a.cfg.EnsureDirs(); e != nil {
				t.Fatal(e)
			}
			old := map[string]string{"old": "https://1.1.1.1/old"}
			if e := a.SetMirrorConfig(old); e != nil {
				t.Fatal(e)
			}
			file := filepath.Join(t.TempDir(), "p.json")
			os.WriteFile(file, []byte(tc.payload), 0600)
			r := a.ImportProfile(file)
			if (len(r.Errors) > 0) != tc.fail {
				t.Fatalf("errors %+v", r)
			}
			live := a.GetMirrorConfig()
			if tc.clear {
				if len(live) != 0 {
					t.Fatal("clear did not publish", live)
				}
			} else if live["old"] != old["old"] {
				t.Fatal("omitted or invalid mirrors replaced old")
			}
		})
	}
	t.Run("input_map_is_copied", func(t *testing.T) {
		a := newTestAppWithDirs(t, t.TempDir())
		a.cfg.EnsureDirs()
		m := map[string]string{"old": "https://1.1.1.1/old"}
		if e := a.SetMirrorConfig(m); e != nil {
			t.Fatal(e)
		}
		m["old"] = "corrupted"
		if a.GetMirrorConfig()["old"] != "https://1.1.1.1/old" {
			t.Fatal("map alias")
		}
	})
}
func TestRepairProfileModeNoopAndFailure(t *testing.T) {
	a := newTestAppWithDirs(t, t.TempDir())
	a.cfg.EnsureDirs()
	a.cfg.Save()
	a.noEnvWrite = true
	r := a.ImportProfile(writeAuditProfile(t, a, map[string]any{"pathMode": a.getCfg().GetPathMode()}))
	if len(r.Errors) > 0 {
		t.Fatal("no-op should not request environment write", r)
	}
	r = a.ImportProfile(writeAuditProfile(t, a, map[string]any{"pathMode": "direct"}))
	if len(r.Errors) == 0 || a.getCfg().GetPathMode() != "shim" {
		t.Fatal("blocked migration changed mode", r)
	}
}
func TestRepairProfileActiveSelections(t *testing.T) {
	for _, scenario := range []string{"new-active-first", "mixed-installed", "conflict", "install-failure", "duplicate-failed-entry"} {
		t.Run(scenario, func(t *testing.T) {
			a := newTestAppWithDirs(t, t.TempDir())
			a.cfg.EnsureDirs()
			a.cfg.Save()
			a.registry.Register(&guiFakePlugin{name: "repair-demo"})
			_, restore := env.UseInMemoryUserPathForTesting("C:\\sentinel")
			defer restore()
			old := installToolForProfile
			defer func() { installToolForProfile = old }()
			calls := 0
			installToolForProfile = func(a *App, tool, ver string) error {
				calls++
				if (scenario == "install-failure" || scenario == "duplicate-failed-entry") && ver == "2.0.0" {
					// A failed extraction may leave an incomplete version directory.
					if e := os.MkdirAll(filepath.Join(a.cfg.Core.InstallDir, tool, ver), 0755); e != nil {
						return e
					}
					return fmt.Errorf("fixture failure")
				}
				p := filepath.Join(a.cfg.Core.InstallDir, tool, ver)
				if e := os.MkdirAll(p, 0755); e != nil {
					return e
				}
				return a.UseVersion(tool, ver)
			}
			if scenario == "mixed-installed" {
				p := filepath.Join(a.cfg.Core.InstallDir, "repair-demo", "2.0.0")
				os.MkdirAll(p, 0755)
			}
			rows := []map[string]string{{"tool": "repair-demo", "version": "2.0.0", "active": "true"}, {"tool": "repair-demo", "version": "1.0.0"}}
			if scenario == "conflict" {
				rows[1]["active"] = "true"
			}
			if scenario == "duplicate-failed-entry" {
				rows = append(rows, rows[0])
			}
			r := a.ImportProfile(writeAuditProfile(t, a, map[string]any{"tools": rows}))
			v, _ := a.currentVersion("repair-demo")
			switch scenario {
			case "conflict":
				if r.Success || calls != 0 || !strings.Contains(r.Message, "conflicting") {
					t.Fatal("conflict had side effects", r, calls)
				}
			case "install-failure", "duplicate-failed-entry":
				if r.Failed != 1 || v == "2.0.0" || len(r.Errors) == 0 {
					t.Fatal("failed target falsely active", r, v)
				}
			default:
				if len(r.Errors) > 0 || v != "2.0.0" {
					t.Fatal("final active not restored", r, v)
				}
			}
		})
	}
}
func TestRepairProfileMetadataRoundTrip(t *testing.T) {
	oldBase := remote.SetNPMRegistryBaseForTest("http://127.0.0.1:1")
	defer remote.SetNPMRegistryBaseForTest(oldBase)
	// A controlled discovery backend is exercised by existing AddCustomTool tests;
	// this case ensures existing definitions round-trip idempotently without rediscovery.
	a := newTestAppWithDirs(t, t.TempDir())
	a.cfg.EnsureDirs()
	a.noEnvWrite = true
	a.registry.Register(&guiFakePlugin{name: "repair-fav"})
	if e := a.AddFavorite("repair-fav"); e != nil {
		t.Fatal(e)
	}
	ct := config.CustomToolConfig{Name: "repair-custom", SourceURL: "https://1.1.1.1/source", SourceType: "html", Pattern: `([0-9.]+)`, Shim: "repair-custom", EnvVar: "REPAIR_HOME"}
	a.cfg.CustomTools = []config.CustomToolConfig{ct}
	a.cfg.Save()
	data := serialExportFields(t, a)
	data["envVars"] = json.RawMessage(`[]`)
	data["pathMode"] = json.RawMessage(`"shim"`)
	bytes, _ := json.Marshal(data)
	file := filepath.Join(t.TempDir(), "portable.json")
	os.WriteFile(file, bytes, 0600)
	r := a.ImportProfile(file)
	if len(r.Errors) > 0 || len(a.GetFavorites()) != 1 || len(a.getCfg().CustomTools) != 1 {
		t.Fatal("idempotent import", r)
	}
	data["customTools"] = json.RawMessage(`[{"name":"repair-custom","sourceURL":"https://8.8.8.8/changed","sourceType":"html"}]`)
	bytes, _ = json.Marshal(data)
	os.WriteFile(file, bytes, 0600)
	r = a.ImportProfile(file)
	if !strings.Contains(strings.Join(r.Errors, ";"), "conflicting") || a.getCfg().CustomTools[0] != ct {
		t.Fatal("conflict overwritten", r)
	}
}
func TestRepairProfileFreshMetadataRestore(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"dist-tags":{"latest":"2.0.0"},"versions":{"2.0.0":{},"1.0.0":{}}}`))
	}))
	defer srv.Close()
	old := remote.SetNPMRegistryBaseForTest(srv.URL)
	defer remote.SetNPMRegistryBaseForTest(old)
	src := newTestAppWithDirs(t, t.TempDir())
	src.cfg.EnsureDirs()
	src.noEnvWrite = true
	ct := config.CustomToolConfig{Name: "portable-pkg", DisplayName: "Portable Package", SourceURL: srv.URL + "/demo-pkg", SourceType: "npm", Shim: "portable-pkg", EnvVar: "PORTABLE_PKG_HOME"}
	added := src.AddCustomTool(ct.Name, ct.DisplayName, ct.SourceURL, ct.SourceType, ct.Pattern, ct.Shim, ct.EnvVar)
	if !added.Success {
		t.Fatal(added)
	}
	if err := src.AddFavorite(ct.Name); err != nil {
		t.Fatal("new definition not registered", err)
	}
	fields := serialExportFields(t, src)
	fields["envVars"] = json.RawMessage(`[]`)
	raw, _ := json.Marshal(fields)
	file := filepath.Join(t.TempDir(), "profile.json")
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	dst := newTestAppWithDirs(t, t.TempDir())
	dst.cfg.EnsureDirs()
	dst.noEnvWrite = true
	r := dst.ImportProfile(file)
	if len(r.Errors) > 0 {
		t.Fatal("fresh metadata restore failed", r)
	}
	if !dst.IsFavorite(ct.Name) || len(dst.getCfg().CustomTools) != 1 || dst.getCfg().CustomTools[0] != ct {
		t.Fatal("portable metadata not restored", dst.getCfg().CustomTools, dst.GetFavorites())
	}
	if _, ok := dst.registry.Get(ct.Name); !ok {
		t.Fatal("restored custom tool not available until restart")
	}
	disk, err := config.LoadReadOnly(dst.getCfg().Core.XMDevDir)
	if err != nil || len(disk.CustomTools) != 1 || disk.CustomTools[0] != ct {
		t.Fatal("custom definition not durable", disk, err)
	}
	again := dst.ImportProfile(file)
	if len(again.Errors) > 0 || len(dst.GetFavorites()) != 1 || len(dst.getCfg().CustomTools) != 1 {
		t.Fatal("repeat restore not idempotent", again)
	}
}

func TestRepairFavoritesSaveFailureKeepsMemory(t *testing.T) {
	a := newTestAppWithDirs(t, t.TempDir())
	a.cfg.EnsureDirs()
	a.registry.Register(&guiFakePlugin{name: "repair-fav"})
	p := filepath.Join(a.getCfg().Core.CacheDir, "favorites.json")
	os.Mkdir(p, 0700)
	if e := a.AddFavorite("repair-fav"); e == nil || a.IsFavorite("repair-fav") {
		t.Fatal("failed favorite was published", e)
	}
}
