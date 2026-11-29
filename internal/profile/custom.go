package profile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/xmdemt/xdev/internal/config"
	"github.com/xmdemt/xdev/internal/manifest"
	"github.com/xmdemt/xdev/internal/remote"
	"github.com/xmdemt/xdev/internal/util"
	"gopkg.in/yaml.v3"
)

// CustomRemote is the single mapping used for discovery and persisted manifests.
func CustomRemote(c config.CustomToolConfig) manifest.RemoteSource {
	pkg := ""
	if c.SourceType == "npm" {
		pkg = strings.TrimSpace(c.SourceURL)
		if i := strings.Index(pkg, "://"); i >= 0 {
			rest := pkg[i+3:]
			if j := strings.Index(rest, "/"); j >= 0 {
				pkg = rest[j+1:]
			} else {
				pkg = ""
			}
		}
		pkg = strings.TrimSuffix(strings.Trim(pkg, "/"), ".git")
	}
	return manifest.RemoteSource{Type: c.SourceType, URL: c.SourceURL, Pattern: c.Pattern, Package: pkg}
}

// RegisterCustomTool uses normal discovery and manifest validation; import never
// blindly writes arbitrary profile JSON to a cache. Caller serializes cfg writes.
func RegisterCustomTool(ctx context.Context, cfg *config.Config, c config.CustomToolConfig, knownName func(string) bool) ([]string, error) {
	if ok, _ := regexp.MatchString(`^[a-z0-9-]+$`, c.Name); !ok {
		return nil, fmt.Errorf("tool name must match ^[a-z0-9-]+$")
	}
	if knownName != nil && knownName(c.Name) {
		return nil, fmt.Errorf("tool %q already exists in the catalog", c.Name)
	}
	for _, old := range cfg.CustomTools {
		if old.Name == c.Name {
			return nil, fmt.Errorf("custom tool %q is already registered in the config", c.Name)
		}
	}
	path := filepath.Join(cfg.Core.ManifestDir, c.Name+".yaml")
	if _, err := os.Lstat(path); err == nil {
		return nil, fmt.Errorf("manifest %s already exists on disk", path)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("cannot inspect manifest: %w", err)
	}
	if c.Shim != "" {
		if err := util.ValidateShimName(c.Shim); err != nil {
			return nil, fmt.Errorf("invalid shim name: %w", err)
		}
	}
	if c.EnvVar != "" {
		if err := util.ValidateEnvVarName(c.EnvVar); err != nil {
			return nil, fmt.Errorf("invalid env var: %w", err)
		}
	}
	if c.SourceURL == "" {
		return nil, fmt.Errorf("source URL is required")
	}
	switch c.SourceType {
	case "github":
		if strings.Contains(c.SourceURL, "://") || !strings.Contains(c.SourceURL, "/") {
			return nil, fmt.Errorf("GitHub source must use owner/repo format")
		}
		if c.Pattern == "" {
			c.Pattern = `v?(\d+\.\d+\.\d+)$`
		}
	case "html", "json", "npm":
		if err := util.IsSafeExternalURL(c.SourceURL); err != nil {
			return nil, fmt.Errorf("%s source URL is not safe: %w", c.SourceType, err)
		}
	default:
		return nil, fmt.Errorf("unsupported custom tool source type %q", c.SourceType)
	}
	if c.Pattern != "" {
		if _, err := regexp.Compile(c.Pattern); err != nil {
			return nil, fmt.Errorf("invalid version pattern: %w", err)
		}
	}
	versions, err := remote.DiscoverVersions(ctx, CustomRemote(c))
	if err != nil {
		return nil, fmt.Errorf("discover versions: %w", err)
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("no versions discovered from source")
	}
	discovered := make([]manifest.DiscoveredVersion, 0, len(versions))
	for _, v := range versions {
		discovered = append(discovered, manifest.DiscoveredVersion{Version: v})
	}
	data, err := manifest.GenerateCustomManifest(c.Name, c.DisplayName, c.Shim, c.EnvVar, discovered)
	if err != nil {
		return nil, err
	}
	var tool manifest.Tool
	if err = yaml.Unmarshal(data, &tool); err != nil {
		return nil, err
	}
	tool.Remote = CustomRemote(c)
	data, err = yaml.Marshal(tool)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(cfg.Core.ManifestDir, 0755); err != nil {
		return nil, fmt.Errorf("create manifest dir: %w", err)
	}
	// Keep the publication/rollback window exclusive across CLI and GUI processes.
	// Recheck after discovery, then publish one complete fsynced snapshot.
	lock, err := util.AcquireFileLock(path+".register.lock", 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("lock manifest registration: %w", err)
	}
	defer lock.Release()
	if _, e := os.Lstat(path); e == nil {
		return nil, fmt.Errorf("manifest %s already exists on disk", path)
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if err = util.AtomicWriteFile(path, data, 0644); err != nil {
		return nil, fmt.Errorf("write manifest: %w", err)
	}
	err = cfg.Update(func(next *config.Config) error { next.CustomTools = append(next.CustomTools, c); return nil })
	if err != nil {
		return nil, errors.Join(fmt.Errorf("save config: %w", err), os.Remove(path))
	}
	return versions, nil
}
