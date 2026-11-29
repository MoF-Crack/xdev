package profile

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xmdemt/xdev/internal/config"
	"github.com/xmdemt/xdev/internal/manifest"
	"github.com/xmdemt/xdev/internal/remote"
	"gopkg.in/yaml.v3"
)

func TestUniqueToolsPreservesOrderAndActiveSelection(t *testing.T) {
	d := Document{Tools: []Tool{{Tool: "demo", Version: "2"}, {Tool: "other", Version: "1"}, {Tool: "demo", Version: "2", Active: "true"}, {Tool: "demo", Version: "1"}}}
	tools := d.UniqueTools()
	if len(tools) != 3 || tools[0].Version != "2" || tools[1].Tool != "other" || tools[2].Version != "1" {
		t.Fatal(tools)
	}
	active, err := d.ActiveVersions()
	if err != nil || active["demo"] != "2" {
		t.Fatal("dedup lost active designation", active, err)
	}
}

func TestSameCustomToolDefaultIsIdempotent(t *testing.T) {
	a := config.CustomToolConfig{Name: "demo", SourceURL: "owner/repo", SourceType: "github"}
	b := a
	b.Pattern = `v?(\d+\.\d+\.\d+)$`
	if !SameCustomTool(a, b) {
		t.Fatal("saved default became a conflict")
	}
	b.SourceURL = "other/repo"
	if SameCustomTool(a, b) {
		t.Fatal("a changed source was accepted as equal")
	}
	b = a
	b.SourceType = "html"
	b.Pattern = `v?(\d+\.\d+\.\d+)$`
	a.SourceType = "html"
	if SameCustomTool(a, b) {
		t.Fatal("non-GitHub patterns must not normalize")
	}
}

func newProfileConfig(t *testing.T) *config.Config {
	t.Helper()
	c, e := config.Load(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = c.EnsureDirs(); e != nil {
		t.Fatal(e)
	}
	if e = c.Save(); e != nil {
		t.Fatal(e)
	}
	return c
}
func TestActiveSelectionsRejectConflict(t *testing.T) {
	for _, d := range []Document{{Tools: []Tool{{Tool: "demo", Version: "1", Active: "true"}, {Tool: "demo", Version: "1", Active: "true"}}}, {Tools: []Tool{{Tool: "demo", Version: "1", Active: "true"}, {Tool: "demo", Version: "2", Active: "true"}}}} {
		a, e := d.ActiveVersions()
		conflict := d.Tools[0].Version != d.Tools[1].Version
		if (e != nil) != conflict {
			t.Fatal(a, e)
		}
	}
}
func TestRegisterCustomToolValidationPersistenceAndRollback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"dist-tags":{"latest":"2.1.0"},"versions":{"2.1.0":{},"1.0.0":{}}}`))
	}))
	defer server.Close()
	old := remote.SetNPMRegistryBaseForTest(server.URL)
	defer remote.SetNPMRegistryBaseForTest(old)
	for _, mode := range []string{"success", "unsafe-source", "unknown-source-type", "existing-catalog", "existing-manifest", "save-failure"} {
		t.Run(mode, func(t *testing.T) {
			c := newProfileConfig(t)
			d := config.CustomToolConfig{Name: "repair-pkg", SourceURL: server.URL + "/demo-pkg", SourceType: "npm", Shim: "repair-pkg", EnvVar: "REPAIR_PKG_HOME"}
			path := filepath.Join(c.Core.ManifestDir, d.Name+".yaml")
			known := func(string) bool { return mode == "existing-catalog" }
			if mode == "unsafe-source" {
				d.SourceURL = "file:///bad"
			}
			if mode == "unknown-source-type" {
				d.SourceType = "shell"
			}
			if mode == "existing-manifest" {
				os.WriteFile(path, []byte("original"), 0600)
			}
			if mode == "save-failure" {
				p := filepath.Join(c.Core.XMDevDir, "config.yaml")
				os.Rename(p, p+".old")
				os.Mkdir(p, 0700)
			}
			versions, e := RegisterCustomTool(context.Background(), c, d, known)
			if mode == "success" {
				if e != nil || len(versions) != 2 || len(c.CustomTools) != 1 {
					t.Fatal(versions, e, c.CustomTools)
				}
				raw, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				var m manifest.Tool
				if e = yaml.Unmarshal(raw, &m); e != nil {
					t.Fatal(e)
				}
				if m.Remote.Package != "demo-pkg" || m.Remote.Type != "npm" {
					t.Fatal("definition missing", m.Remote)
				}
				disk, e := config.LoadReadOnly(c.Core.XMDevDir)
				if e != nil || len(disk.CustomTools) != 1 || disk.CustomTools[0] != d {
					t.Fatal("not persisted", disk, e)
				}
			} else {
				if e == nil || len(c.CustomTools) != 0 {
					t.Fatal("invalid/failed registration published", e)
				}
				raw, err := os.ReadFile(path)
				if mode == "existing-manifest" {
					if err != nil || string(raw) != "original" {
						t.Fatal("overwrote existing file")
					}
				} else if !os.IsNotExist(err) {
					t.Fatal("orphan manifest", err)
				}
			}
		})
	}
}
func TestMergeFavoritesValidatesAndPreserves(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "favorites.json")
	os.WriteFile(file, []byte(`[{"name":"keep","displayName":"Existing"}]`), 0600)
	valid := func(n string) bool { return n == "new" || n == "keep" }
	e := MergeFavorites(dir, []Favorite{{Name: "new"}, {Name: "missing"}, {Name: "new"}}, valid)
	if e == nil || !strings.Contains(e.Error(), "missing") {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(file)
	var rows []map[string]interface{}
	if e = json.Unmarshal(raw, &rows); e != nil || len(rows) != 2 || rows[0]["displayName"] != "Existing" || rows[1]["name"] != "new" {
		t.Fatal(string(raw), e)
	}
	if e = MergeFavorites(dir, []Favorite{{Name: "new"}}, valid); e != nil {
		t.Fatal(e)
	}
	raw2, _ := os.ReadFile(file)
	if string(raw) != string(raw2) {
		t.Fatal("idempotent merge changed bytes")
	}
}
