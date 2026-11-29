package gui

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xmdemt/xdev/internal/config"
)

// Every new test uses a temporary config and blocks host env writes. The export
// test removes envVars from its generated JSON before import, because GetEnvVars
// reads the host's actual user registry; no user value is logged or imported.
func r2ProfileApp(t *testing.T, mirrors map[string]string) *App {
	t.Helper()
	a := newTestAppWithDirs(t, t.TempDir())
	a.noEnvWrite = true
	a.cfg.Mirror = mirrors
	if err := a.cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := a.cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return a
}

func r2Disk(t *testing.T, a *App) *config.Config {
	t.Helper()
	c, err := config.LoadReadOnly(a.getCfg().Core.XMDevDir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestR2ProfileMirrorRoundTrip(t *testing.T) {
	one := map[string]string{"demo": "https://1.1.1.1/source"}
	other := map[string]string{"other": "https://8.8.8.8/target"}
	cases := []struct {
		name           string
		source, target map[string]string
		clearSetting   bool
	}{
		{"nonempty_to_empty_control", one, map[string]string{}, false},
		{"nonempty_replaces_existing_control", one, other, false},
		{"empty_to_empty_control", map[string]string{}, map[string]string{}, false},
		{"empty_to_existing", map[string]string{}, other, false},
		{"settings_clear_control", map[string]string{}, other, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, dst := r2ProfileApp(t, tc.source), r2ProfileApp(t, tc.target)
			file := filepath.Join(t.TempDir(), "export.json")
			if err := src.ExportProfile(file); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			fields := map[string]json.RawMessage{}
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			var exported map[string]string
			if err := json.Unmarshal(fields["mirrors"], &exported); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(exported, tc.source) {
				t.Fatalf("export changed mirrors: %v", exported)
			}
			var exportedEnv []json.RawMessage
			if err := json.Unmarshal(fields["envVars"], &exportedEnv); err != nil {
				t.Fatal(err)
			}
			fields["envVars"] = json.RawMessage(`[]`)
			safeData, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, safeData, 0600); err != nil {
				t.Fatal(err)
			}
			if tc.clearSetting {
				if err := dst.SetMirrorConfig(tc.source); err != nil {
					t.Fatal(err)
				}
			} else {
				r := dst.ImportProfile(file)
				if !r.Success || len(r.Errors) != 0 {
					t.Fatalf("unexpected import result: %+v", r)
				}
			}
			live, disk := dst.GetMirrorConfig(), r2Disk(t, dst).Mirror
			t.Logf("R2_MIRROR case=%s exported=%v before=%v live=%v disk=%v strippedEnvCount=%d", tc.name, exported, tc.target, live, disk, len(exportedEnv))
			if !reflect.DeepEqual(live, tc.source) || !reflect.DeepEqual(disk, tc.source) {
				t.Errorf("CONTRACT_ROUNDTRIP: importing exported mirror settings did not restore them (live=%v disk=%v want=%v)", live, disk, tc.source)
			}
		})
	}
}

func TestR2ProfileValidationState(t *testing.T) {
	const old = "http://127.0.0.1:49151"
	cases := []struct{ name, payload, expected string }{
		{"malformed_json_control", `{"proxy":`, "parse-reject"},
		{"array_top_level_control", `[]`, "parse-reject"},
		{"invalid_proxy_control", `{"proxy":{"http":"file:///invalid","enabled":true}}`, "field-reject"},
		{"null_profile_observation", `null`, "zero-proxy"},
		{"empty_object_observation", `{}`, "zero-proxy"},
		{"explicit_disabled_control", `{"proxy":{"http":"","https":"","no_proxy":"","enabled":false}}`, "zero-proxy"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := r2ProfileApp(t, map[string]string{"demo": "https://1.1.1.1/original"})
			if err := a.cfg.SetProxy(old, old, "", true); err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(a.getCfg().Core.XMDevDir, "config.yaml")
			before, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(t.TempDir(), "input.json")
			if err := os.WriteFile(p, []byte(tc.payload), 0600); err != nil {
				t.Fatal(err)
			}
			r := a.ImportProfile(p)
			after, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			live, disk := a.getCfg(), r2Disk(t, a)
			sameBytes := bytes.Equal(before, after)
			t.Logf("R2_VALIDATION case=%s success=%t errorCount=%d message=%q liveProxy=%+v diskProxy=%+v diskBytesUnchanged=%t", tc.name, r.Success, len(r.Errors), r.Message, live.Proxy, disk.Proxy, sameBytes)
			if !reflect.DeepEqual(live.Mirror, map[string]string{"demo": "https://1.1.1.1/original"}) {
				t.Fatal("unrelated mirrors changed")
			}
			switch tc.expected {
			case "parse-reject":
				if r.Success || !strings.Contains(r.Message, "解析文件失败") || !sameBytes || live.Proxy.HTTP != old || disk.Proxy.HTTP != old {
					t.Fatal("parse failure changed settings or was not rejected")
				}
			case "field-reject":
				if !strings.Contains(strings.Join(r.Errors, ";"), "set proxy:") || !sameBytes || live.Proxy.HTTP != old || disk.Proxy.HTTP != old {
					t.Fatal("invalid proxy changed settings or was not reported")
				}
			case "zero-proxy":
				// Observational assertion only: null/{} schema semantics are not
				// specified enough to turn acceptance into a confirmed defect.
				if !r.Success || len(r.Errors) != 0 || live.Proxy.Enabled || disk.Proxy.Enabled || live.Proxy.HTTP != "" || disk.Proxy.HTTP != "" {
					t.Fatal("observed zero-value proxy behavior changed")
				}
			}
		})
	}
}
