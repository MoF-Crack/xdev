package gui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xmdemt/xdev/internal/env"
)

func writeAuditProfile(t *testing.T, a *App, fields map[string]any) string {
	t.Helper()
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "profile.json")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestAuditProfilePathMode(t *testing.T) {
	for _, kind := range []string{"direct-setter-control", "profile-import"} {
		t.Run(kind, func(t *testing.T) {
			a := newTestAppWithDirs(t, t.TempDir())
			if err := a.cfg.EnsureDirs(); err != nil {
				t.Fatal(err)
			}
			if err := a.cfg.Save(); err != nil {
				t.Fatal(err)
			}
			initial := a.cfg.Core.ShimDir + string(os.PathListSeparator) + "C:\\audit-sentinel"
			get, restore := env.UseInMemoryUserPathForTesting(initial)
			defer restore()
			if kind == "direct-setter-control" {
				if err := a.SetPathMode("direct"); err != nil {
					t.Fatal(err)
				}
			} else {
				result := a.ImportProfile(writeAuditProfile(t, a, map[string]any{"pathMode": "direct", "tools": []any{}, "envVars": []any{}}))
				if !result.Success || len(result.Errors) > 0 {
					t.Fatalf("unexpected import failure %+v", result)
				}
			}
			actual := get()
			fmt.Printf("AUDIT_PROFILE_MODE kind=%s config=%s before=%q after=%q\n", kind, a.getCfg().Path.Mode, initial, actual)
			if a.getCfg().Path.Mode != "direct" {
				t.Fatal("mode was not imported")
			}
			if actual == initial {
				t.Errorf("CONTRACT: direct PATH mode retained shim routing, although import reported success")
			}
		})
	}
}

func TestAuditProfileActiveVersion(t *testing.T) {
	for _, activeLast := range []bool{true, false} {
		t.Run(fmt.Sprintf("activeLast=%v", activeLast), func(t *testing.T) {
			a := newTestAppWithDirs(t, t.TempDir())
			a.registry.Register(&guiFakePlugin{name: "audit-demo"})
			if err := a.cfg.EnsureDirs(); err != nil {
				t.Fatal(err)
			}
			if err := a.cfg.Save(); err != nil {
				t.Fatal(err)
			}
			_, restore := env.UseInMemoryUserPathForTesting("C:\\audit-sentinel")
			defer restore()
			old := installToolForProfile
			defer func() { installToolForProfile = old }()
			installToolForProfile = func(app *App, tool, version string) error {
				// Network/install boundary only: match InstallTool's successful postcondition,
				// and use the actual activation routine and actual temporary current link.
				path := filepath.Join(app.cfg.Core.InstallDir, tool, version)
				if err := os.MkdirAll(path, 0755); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(path, "audit-demo"), []byte("fixture"), 0755); err != nil {
					return err
				}
				return app.UseVersion(tool, version)
			}
			active := map[string]string{"tool": "audit-demo", "version": "2.0.0", "active": "true"}
			inactive := map[string]string{"tool": "audit-demo", "version": "1.0.0", "active": ""}
			entries := []map[string]string{inactive, active}
			if !activeLast {
				entries = []map[string]string{active, inactive}
			}
			result := a.ImportProfile(writeAuditProfile(t, a, map[string]any{"tools": entries, "envVars": []any{}}))
			actual, found := a.currentVersion("audit-demo")
			fmt.Printf("AUDIT_PROFILE_ACTIVE activeLast=%v actual=%s installed=%d errors=%v\n", activeLast, actual, result.Installed, result.Errors)
			if !found || !result.Success || result.Installed != 2 || len(result.Errors) != 0 {
				t.Fatal("fixture import failed", found, result)
			}
			if actual != "2.0.0" {
				t.Errorf("CONTRACT: profile active version was replaced by installation order: got %s want 2.0.0", actual)
			}
		})
	}
}

func TestAuditMirrorSaveFailure(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(fmt.Sprintf("saveFailure=%v", failure), func(t *testing.T) {
			a := newTestAppWithDirs(t, t.TempDir())
			a.cfg.Mirror = map[string]string{"demo": "https://example.com/old"}
			if err := a.cfg.EnsureDirs(); err != nil {
				t.Fatal(err)
			}
			if err := a.cfg.Save(); err != nil {
				t.Fatal(err)
			}
			configFile := filepath.Join(a.cfg.Core.XMDevDir, "config.yaml")
			original, err := os.ReadFile(configFile)
			if err != nil {
				t.Fatal(err)
			}
			if failure {
				if err = os.Rename(configFile, configFile+".saved"); err != nil {
					t.Fatal(err)
				}
				if err = os.Mkdir(configFile, 0700); err != nil {
					t.Fatal(err)
				}
			}
			update := map[string]string{"demo": "https://example.com/new"}
			err = a.SetMirrorConfig(update)
			fmt.Printf("AUDIT_MIRROR failure=%v returnedError=%v actual=%v\n", failure, err, a.getCfg().Mirror)
			if !failure {
				if err != nil || !reflect.DeepEqual(a.getCfg().Mirror, update) {
					t.Fatalf("valid save failed: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("fixture did not cause save failure")
			}
			saved, readErr := os.ReadFile(configFile + ".saved")
			if readErr != nil || string(saved) != string(original) {
				t.Fatal("original disk fixture not preserved", readErr)
			}
			if !reflect.DeepEqual(a.getCfg().Mirror, map[string]string{"demo": "https://example.com/old"}) {
				t.Error("CONTRACT: failed settings save published uncommitted mirror config into live App")
			}
		})
	}
}
