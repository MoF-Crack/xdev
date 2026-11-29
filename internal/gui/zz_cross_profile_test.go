package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xmdemt/xdev/internal/env"
)

func TestCrossMirrorImport(t *testing.T) {
	const old = "https://1.1.1.1/old"
	const next = "https://1.1.1.1/new"
	for _, mode := range []string{"writable", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			a := newTestAppWithDirs(t, t.TempDir())
			if err := a.SetMirrorConfig(map[string]string{"demo": old}); err != nil {
				t.Fatal(err)
			}
			if mode == "blocked" {
				cfg := filepath.Join(a.cfg.Core.XMDevDir, "config.yaml")
				if err := os.Rename(cfg, cfg+".backup"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(cfg, 0700); err != nil {
					t.Fatal(err)
				}
			}
			r := a.ImportProfile(writeAuditProfile(t, a, map[string]any{"mirrors": map[string]string{"demo": next}}))
			msg := strings.Join(r.Errors, ";")
			actual := a.GetMirrorConfig()["demo"]
			mirrorErr := strings.Contains(msg, "set mirrors:")
			t.Logf("target=%s mirrorSaveError=%t live=%s", mode, mirrorErr, actual)
			if mode == "writable" {
				if len(r.Errors) > 0 || actual != next {
					t.Fatalf("control failed: %+v", r)
				}
				return
			}
			if !mirrorErr {
				t.Fatal("fixture did not exercise mirror failure")
			}
			if actual != old {
				t.Error("CROSS-MIRROR: failed profile save published mirror")
			}
		})
	}
}

func TestCrossReversePath(t *testing.T) {
	for _, route := range []string{"settings", "profile"} {
		t.Run(route, func(t *testing.T) {
			a := newTestAppWithDirs(t, t.TempDir())
			a.cfg.Path.Mode = "direct"
			if err := a.cfg.EnsureDirs(); err != nil {
				t.Fatal(err)
			}
			if err := a.cfg.Save(); err != nil {
				t.Fatal(err)
			}
			initial := filepath.Join(t.TempDir(), "unrelated")
			get, restore := env.UseInMemoryUserPathForTesting(initial)
			defer restore()
			if route == "settings" {
				if err := a.SetPathMode("shim"); err != nil {
					t.Fatal(err)
				}
			} else {
				r := a.ImportProfile(writeAuditProfile(t, a, map[string]any{"pathMode": "shim"}))
				if len(r.Errors) > 0 || !r.Success {
					t.Fatalf("fixture import failed: %+v", r)
				}
			}
			hasShim, keep := false, false
			for _, e := range filepath.SplitList(get()) {
				hasShim = hasShim || strings.EqualFold(e, a.cfg.Core.ShimDir)
				keep = keep || e == initial
			}
			t.Logf("route=%s mode=%s shimInPath=%t unrelatedPreserved=%t", route, a.getCfg().GetPathMode(), hasShim, keep)
			if !keep || a.getCfg().GetPathMode() != "shim" {
				t.Fatal("fixture mode or unrelated PATH unexpectedly changed")
			}
			if !hasShim {
				t.Error("CROSS-PATH: direct-to-shim did not add shim directory")
			}
		})
	}
}
