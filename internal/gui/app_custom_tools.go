// app_custom_tools.go implements the custom tool management methods for the GUI.
//
// Provides:
//   - PreviewCustomToolVersions: discover versions without writing a manifest
//   - AddCustomTool: discover versions, generate manifest, save config
//   - RemoveCustomTool: delete on-disk manifest and config entry
//   - ListCustomTools: return all registered custom tools
package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xmdemt/xdev/internal/config"
	"github.com/xmdemt/xdev/internal/manifest"
	"github.com/xmdemt/xdev/internal/plugin"
	profiles "github.com/xmdemt/xdev/internal/profile"
	"github.com/xmdemt/xdev/internal/remote"
	"github.com/xmdemt/xdev/internal/util"
)

// CustomToolResult is the return type for AddCustomTool.
type CustomToolResult struct {
	Success  bool     `json:"success"`
	Message  string   `json:"message"`
	Versions []string `json:"versions,omitempty"`
}

// CustomToolInfo is the return type for ListCustomTools.
type CustomToolInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	SourceURL   string `json:"sourceUrl"`
	SourceType  string `json:"sourceType"`
}

// customToolRemote builds the manifest RemoteSource for a custom tool out of
// the GUI's single "source URL" field.
//
// B-07（票 29 / P1-20）：自定义工具的 RemoteSource 有**三个构造点**——
// Preview 的版本发现、AddCustomTool 的版本发现、以及落盘 manifest 的持久化
// 块（tool.Remote = …）。三点必须逐字段一致，尤其是 npm 的 Package：
// 只改前两处时「预览能出结果」，但落盘 manifest 缺 package，之后
// sniff/mergeIntoManifest 重新发现版本时仍报 "npm remote: package is
// required"——死功能只修了一半。三点统一走本构造函数，从结构上排除
// 「只改一处」的可能。
func customToolRemote(sourceURL, sourceType, pattern string) manifest.RemoteSource {
	return manifest.RemoteSource{
		Type:    sourceType,
		URL:     sourceURL,
		Pattern: pattern,
		Package: npmPackageFromSource(sourceURL, sourceType),
	}
}

// npmPackageFromSource 推导 npm 远程类型的包名；非 npm 类型返回 ""。
//
// 为什么需要推导：前端自定义工具表单只有「源 URL」一个输入框
// （frontend/src/pages/SettingsPage.vue 的 ct-url，没有 path/package 字段；
// 前端不在本票白名单内，仅记录在报告里），因此 npm 包名只能由服务端从该
// 字段派生。接受带 registry 前缀的 URL 形式
// （"https://registry.npmjs.org/typescript" → "typescript"），作用域包
// （"…/@scope/pkg" → "@scope/pkg"）保留 scope 段。
//
// registry 地址本身不参与请求：discoverNPM 使用固定的 registry base
// （SSRF 姿态，manifest 不得让 xdev 请求任意主机），只有包名进入请求路径。
func npmPackageFromSource(sourceURL, sourceType string) string {
	if sourceType != "npm" {
		return ""
	}
	s := strings.TrimSpace(sourceURL)
	if s == "" {
		return ""
	}
	// 去掉 scheme://host，只保留路径部分（即包名）。
	if i := strings.Index(s, "://"); i >= 0 {
		rest := s[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			s = rest[j+1:]
		} else {
			s = ""
		}
	}
	s = strings.Trim(s, "/")
	s = strings.TrimSuffix(s, ".git")
	return s
}

// PreviewCustomToolVersions discovers available versions from a remote
// source without writing any manifest.  Returns a CustomToolResult whose
// Success flag distinguishes "source reachable, zero versions" from
// failure; Message carries the reason on error.
//
// F-2（前端复审）：旧签名返回 []string 且所有失败路径都返回 nil——Wails
// promise 恒 resolve，前端的 catch（preview_failed toast）是死代码：非法
// URL/格式错误/发现失败一律表现为「Preview 静默无结果」。与同文件
// AddCustomTool 的 CustomToolResult 契约对齐后，失败可携带原因直达 UI。
func (a *App) PreviewCustomToolVersions(sourceURL, sourceType, pattern string) *CustomToolResult {
	if sourceURL == "" {
		return &CustomToolResult{Success: false, Message: "source URL is required"}
	}
	switch sourceType {
	case "html", "json", "npm":
		if err := util.IsSafeExternalURL(sourceURL); err != nil {
			logWarn("[PreviewCustomToolVersions] unsafe URL %q: %v", sourceURL, err)
			return &CustomToolResult{
				Success: false,
				Message: fmt.Sprintf("%s source URL is not safe: %v", sourceType, err),
			}
		}
	case "github":
		if strings.Contains(sourceURL, "://") || !strings.Contains(sourceURL, "/") {
			logWarn("[PreviewCustomToolVersions] github source must use owner/repo format, got %q", sourceURL)
			return &CustomToolResult{
				Success: false,
				Message: "GitHub source must use owner/repo format (e.g. golang/go)",
			}
		}
	}
	if pattern == "" && sourceType == "github" {
		pattern = `v?(\d+\.\d+\.\d+)$`
	}

	rs := customToolRemote(sourceURL, sourceType, pattern)
	versions, err := remote.DiscoverVersions(context.Background(), rs)
	if err != nil {
		logWarn("[PreviewCustomToolVersions] discover failed: %v", err)
		return &CustomToolResult{
			Success:  false,
			Message:  fmt.Sprintf("version discovery failed: %v", err),
			Versions: nil,
		}
	}
	return &CustomToolResult{Success: true, Versions: versions}
}

// AddCustomTool discovers versions for a custom tool, generates its
// manifest YAML, writes it to disk, saves the config entry, and reloads
// the catalog.  Returns a CustomToolResult with the discovered versions
// on success, or error details on failure.
func (a *App) AddCustomTool(name, displayName, sourceURL, sourceType, pattern, shim, envVar string) *CustomToolResult {
	definition := config.CustomToolConfig{Name: name, DisplayName: displayName, SourceURL: sourceURL, SourceType: sourceType, Pattern: pattern, Shim: shim, EnvVar: envVar}
	a.cfgMu.Lock()
	versions, err := profiles.RegisterCustomTool(a.rootContext(), a.cfg, definition, func(name string) bool {
		if cat := a.getCat(); cat != nil {
			if _, exists := cat.Tool(name); exists {
				return true
			}
		}
		if a.registry != nil {
			_, exists := a.registry.Get(name)
			return exists
		}
		return false
	})
	a.cfgMu.Unlock()
	if err != nil {
		return &CustomToolResult{Success: false, Message: err.Error()}
	}
	if err := a.reloadCatalog(); err != nil {
		return &CustomToolResult{Success: false, Message: fmt.Sprintf("tool saved but reload catalog failed: %v", err), Versions: versions}
	}
	// Imports can install or favorite the new definition without a restart.
	if a.registry != nil {
		if cat := a.getCat(); cat != nil {
			if tool, ok := cat.Tool(name); ok {
				a.registry.Register(plugin.NewGeneric(tool))
			}
		}
	}
	return &CustomToolResult{Success: true, Message: fmt.Sprintf("tool %q added with %d versions", name, len(versions)), Versions: versions}
}

// RemoveCustomTool deletes the on-disk manifest for a custom tool and
// removes it from the config.  Returns an error if the tool is not
// found.
func (a *App) RemoveCustomTool(name string) error {
	// Validate name (same regex — prevent path traversal)
	matched, err := regexp.MatchString(`^[a-z0-9-]+$`, name)
	if err != nil || !matched {
		return fmt.Errorf("invalid tool name %q", name)
	}

	cfg := a.getCfg()

	// Find and remove from config
	a.cfgMu.Lock()
	idx := -1
	for i, ct := range a.cfg.CustomTools {
		if ct.Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		a.cfgMu.Unlock()
		return fmt.Errorf("custom tool %q not found in config", name)
	}
	a.cfg.CustomTools = append(a.cfg.CustomTools[:idx], a.cfg.CustomTools[idx+1:]...)
	if err := a.cfg.Save(); err != nil {
		a.cfgMu.Unlock()
		return fmt.Errorf("save config: %w", err)
	}
	a.cfgMu.Unlock()

	// Delete manifest file (best-effort — no error if already gone)
	manifestPath := filepath.Join(cfg.Core.ManifestDir, name+".yaml")
	if err := os.Remove(manifestPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove manifest %s: %w", manifestPath, err)
	}

	if err := a.reloadCatalog(); err != nil {
		logWarn("[custom-tool] reload catalog after remove: %v", err)
	}

	return nil
}

// ListCustomTools returns the list of registered custom tools from config.
func (a *App) ListCustomTools() []CustomToolInfo {
	cfg := a.getCfg()
	out := make([]CustomToolInfo, 0, len(cfg.CustomTools))
	for _, ct := range cfg.CustomTools {
		out = append(out, CustomToolInfo{
			Name:        ct.Name,
			DisplayName: ct.DisplayName,
			SourceURL:   ct.SourceURL,
			SourceType:  ct.SourceType,
		})
	}
	return out
}
