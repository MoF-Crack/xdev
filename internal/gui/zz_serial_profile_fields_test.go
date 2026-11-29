package gui

import (
	"encoding/json"
	"github.com/xmdemt/xdev/internal/config"
	"os"
	"path/filepath"
	"testing"
)

func serialExportFields(t *testing.T, a *App) map[string]json.RawMessage {
	t.Helper()
	file := filepath.Join(t.TempDir(), "profile.json")
	if e := a.ExportProfile(file); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	var fields map[string]json.RawMessage
	if e = json.Unmarshal(data, &fields); e != nil {
		t.Fatal(e)
	}
	return fields
}
func TestSerialProfileDocumentedFields(t *testing.T) {
	t.Run("core_fields_control", func(t *testing.T) {
		a := newTestAppWithDirs(t, t.TempDir())
		a.noEnvWrite = true
		if e := a.cfg.EnsureDirs(); e != nil {
			t.Fatal(e)
		}
		if e := a.cfg.Save(); e != nil {
			t.Fatal(e)
		}
		f := serialExportFields(t, a)
		for _, k := range []string{"version", "pathMode", "proxy", "mirrors", "tools", "envVars"} {
			if _, ok := f[k]; !ok {
				t.Fatal("missing core field", k)
			}
		}
	})
	t.Run("favorites_omitted", func(t *testing.T) {
		a := newTestAppWithDirs(t, t.TempDir())
		a.noEnvWrite = true
		if e := a.cfg.EnsureDirs(); e != nil {
			t.Fatal(e)
		}
		a.registry.Register(&guiFakePlugin{name: "serial-demo"})
		if e := a.AddFavorite("serial-demo"); e != nil {
			t.Fatal(e)
		}
		if !a.IsFavorite("serial-demo") {
			t.Fatal("favorite fixture absent")
		}
		f := serialExportFields(t, a)
		raw, ok := f["favorites"]
		t.Logf("actual_favorite_count=%d export_has_favorites=%t", len(a.GetFavorites()), ok)
		var entries []map[string]interface{}
		if !ok || json.Unmarshal(raw, &entries) != nil || len(entries) != 1 {
			t.Error("SERIAL-PROFILE-FIELDS: documented favorite is omitted from GUI export")
		}
	})
	t.Run("custom_tools_omitted", func(t *testing.T) {
		a := newTestAppWithDirs(t, t.TempDir())
		a.noEnvWrite = true
		if e := a.cfg.EnsureDirs(); e != nil {
			t.Fatal(e)
		}
		a.cfg.CustomTools = []config.CustomToolConfig{{Name: "serial-custom", DisplayName: "Serial", SourceURL: "https://1.1.1.1/releases", SourceType: "html", Pattern: "([0-9.]+)", Shim: "serial-custom", EnvVar: "SERIAL_CUSTOM_HOME"}}
		if e := a.cfg.Save(); e != nil {
			t.Fatal(e)
		}
		if len(a.ListCustomTools()) != 1 {
			t.Fatal("custom fixture absent")
		}
		f := serialExportFields(t, a)
		raw, ok := f["customTools"]
		t.Logf("actual_custom_count=%d export_has_customTools=%t", len(a.ListCustomTools()), ok)
		var entries []map[string]interface{}
		if !ok || json.Unmarshal(raw, &entries) != nil || len(entries) != 1 {
			t.Error("SERIAL-PROFILE-FIELDS: documented custom tool is omitted from GUI export")
		}
	})
}
