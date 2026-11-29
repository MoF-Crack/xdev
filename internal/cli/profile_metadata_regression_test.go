package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/xmdemt/xdev/internal/config"
	"github.com/xmdemt/xdev/internal/env"
	profiles "github.com/xmdemt/xdev/internal/profile"
	"github.com/xmdemt/xdev/internal/remote"
)

func TestRepairCLIProfileMetadataUsesRealStore(t *testing.T) {
	restore := env.UseInMemoryUserEnvForTesting(map[string]string{})
	defer restore()
	injectHome(t, t.TempDir())
	c := Cfg()
	if e := c.EnsureDirs(); e != nil {
		t.Fatal(e)
	}
	ct := config.CustomToolConfig{Name: "portable-cli", DisplayName: "CLI", SourceURL: "https://1.1.1.1/releases", SourceType: "html", Pattern: `([0-9.]+)`, Shim: "portable-cli", EnvVar: "PORTABLE_CLI_HOME"}
	if e := c.Update(func(n *config.Config) error { n.CustomTools = []config.CustomToolConfig{ct}; return nil }); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(c.Core.CacheDir, "custom_tools.json"), []byte(`[{"name":"obsolete"}]`), 0600)
	os.WriteFile(filepath.Join(c.Core.CacheDir, "favorites.json"), []byte(`[{"name":"node","localPath":"machine-specific"}]`), 0600)
	file := filepath.Join(t.TempDir(), "portable.json")
	cmd := newExportCmd()
	cmd.SetOut(&bytes.Buffer{})
	if e := cmd.RunE(cmd, []string{file}); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	var d profiles.Document
	if e = json.Unmarshal(data, &d); e != nil {
		t.Fatal(e)
	}
	if len(d.CustomTools) != 1 || d.CustomTools[0] != ct || len(d.Favorites) != 1 || d.Favorites[0].Name != "node" {
		t.Fatal("incorrect source", d)
	}
	if bytes.Contains(data, []byte("machine-specific")) || bytes.Contains(data, []byte("obsolete")) {
		t.Fatal("leaked stale/machine-specific metadata")
	}
}
func TestRepairCLIProfileImportsDefinitionsBeforeFavorites(t *testing.T) {
	restore := env.UseInMemoryUserEnvForTesting(map[string]string{})
	defer restore()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"dist-tags":{"latest":"2.0.0"},"versions":{"2.0.0":{},"1.0.0":{}}}`))
	}))
	defer srv.Close()
	old := remote.SetNPMRegistryBaseForTest(srv.URL)
	defer remote.SetNPMRegistryBaseForTest(old)
	injectHome(t, t.TempDir())
	c := Cfg()
	c.EnsureDirs()
	ct := config.CustomToolConfig{Name: "portable-cli", SourceURL: srv.URL + "/demo-pkg", SourceType: "npm", Shim: "portable-cli", EnvVar: "PORTABLE_CLI_HOME"}
	d := profiles.Document{CustomTools: []config.CustomToolConfig{ct}, Favorites: []profiles.Favorite{{Name: ct.Name}}, Tools: []profiles.Tool{}, EnvVars: []profiles.EnvVar{}, Mirrors: map[string]string{}}
	data, _ := json.Marshal(d)
	file := filepath.Join(t.TempDir(), "in.json")
	os.WriteFile(file, data, 0600)
	for i := 0; i < 2; i++ {
		cmd := newImportCmd()
		cmd.SetArgs([]string{file})
		if e := cmd.Execute(); e != nil {
			t.Fatal("import", i, e)
		}
	}
	disk, e := config.LoadReadOnly(c.Core.XMDevDir)
	if e != nil || len(disk.CustomTools) != 1 || disk.CustomTools[0] != ct {
		t.Fatal("definitions not durable", disk, e)
	}
	raw, e := os.ReadFile(filepath.Join(c.Core.CacheDir, "favorites.json"))
	if e != nil {
		t.Fatal(e)
	}
	var favs []profiles.Favorite
	if e = json.Unmarshal(raw, &favs); e != nil || len(favs) != 1 || favs[0].Name != ct.Name {
		t.Fatal("favorite not restored/idempotent", string(raw), e)
	}
}
