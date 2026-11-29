// app_profile_b6_guard_test.go 守卫票 29 的 profile 导入 / 版本切换一侧：
//
//   - 29-2（B-06 / P1-19）UseVersion 存在性门：切换到未安装的版本必须
//     明确报「未安装」，而不是走到 Activate 才失败（旧行为会先建/删
//     current/<tool> 链接，留下悬挂链接或链接层错误信息）。
//   - Profile must wait for installation before final explicit activation.
//     A faulty installer returning nil without a directory must produce a clear
//     error, while preserving the no-dangling-link existence guard.
package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xmdemt/xdev/internal/plugin"
)

// TestUseVersion_NotInstalled_Rejected：未安装版本 → 明确报错且不动
// current/<tool> 链接；已安装版本仍可正常切换（防过度收紧）。
func TestUseVersion_NotInstalled_Rejected(t *testing.T) {
	base := t.TempDir()
	reg := plugin.NewRegistry()
	// 不声明 shims：Activate 只建 current 链接，不在测试里装 shim。
	// （也不能叫 "go"——Activate 对 go 会做真实 GOROOT 注册表自愈。）
	reg.Register(&guiFakePlugin{name: "node"})
	app := integrityTestApp(t, reg, base)

	cfg := app.getCfg()
	currentLink := filepath.Join(cfg.Core.XMDevDir, "current", "node")

	err := app.UseVersion("node", "9.9.9")
	if err == nil {
		t.Fatal("切换到未安装版本必须报错（B-06 存在性门）")
	}
	if !strings.Contains(err.Error(), "not installed") {
		t.Errorf("错误信息应明确「未安装」，实际: %v", err)
	}
	if _, statErr := os.Lstat(currentLink); statErr == nil {
		t.Error("存在性门必须在创建 current/<tool> 链接之前失败（旧行为会留下悬挂链接）")
	}

	// 反向守卫：已安装的版本仍必须能切换成功。
	installed := filepath.Join(cfg.Core.InstallDir, "node", "1.0.0")
	writeInstallBinary(t, filepath.Join(installed, "node"))
	if err := app.UseVersion("node", "1.0.0"); err != nil {
		t.Fatalf("已安装版本切换失败（存在性门过度收紧）: %v", err)
	}
	target, linkErr := os.Readlink(currentLink)
	if linkErr != nil {
		t.Fatalf("切换成功后 current/node 链接缺失: %v", linkErr)
	}
	if target != installed && !strings.EqualFold(target, installed) {
		t.Errorf("current/node 指向 %q, want %q", target, installed)
	}
}

// b6InstallRecorder 替换 ImportProfile 的安装入口：记录调用并模拟「安装
// 意图已提交、版本目录尚未落地」的窗口（正是旧代码产生假错误的时刻）。
type b6InstallRecorder struct {
	calls [][2]string
}

// InstallTool now waits for session.done, so a nil result must describe a
// completed installation. If a faulty implementation returns before publishing
// a directory, explicit activation must report that failure without a dangling link.
func TestImportProfile_CompletedInstallMissingDirectoryIsRejected(t *testing.T) {
	base := t.TempDir()
	reg := plugin.NewRegistry()
	reg.Register(&guiFakePlugin{name: "demo"})
	app := integrityTestApp(t, reg, base)

	rec := &b6InstallRecorder{}
	oldInstall := installToolForProfile
	installToolForProfile = func(_ *App, tool, version string) error {
		rec.calls = append(rec.calls, [2]string{tool, version})
		return nil // 模拟安装成功发起；版本目录此刻还没落地
	}
	t.Cleanup(func() { installToolForProfile = oldInstall })

	profilePath := filepath.Join(base, "profile.json")
	payload := map[string]any{
		"version": "test",
		"proxy":   map[string]any{"http": "", "https": "", "noProxy": "", "enabled": false},
		"mirrors": map[string]string{},
		"tools": []map[string]any{
			{"tool": "demo", "version": "1.0.0", "active": "true"},
		},
		"envVars": []any{},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profilePath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	result := app.ImportProfile(profilePath)
	if len(rec.calls) != 1 || rec.calls[0] != [2]string{"demo", "1.0.0"} {
		t.Fatalf("安装入口调用记录 = %v, want [[demo 1.0.0]]", rec.calls)
	}
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0], "not installed") {
		t.Fatalf("missing completed directory must be reported: %+v", result)
	}
	if result.Installed != 1 {
		t.Errorf("result.Installed = %d, want 1", result.Installed)
	}
	if result.Failed != 0 {
		t.Errorf("result.Failed = %d, want 0", result.Failed)
	}
	// UseVersion must reject the nonexistent target before changing current/.
	currentLink := filepath.Join(app.getCfg().Core.XMDevDir, "current", "demo")
	if _, statErr := os.Lstat(currentLink); statErr == nil {
		t.Error("未安装的版本不得被切换（current/demo 链接出现 = 旧行为）")
	}
}
