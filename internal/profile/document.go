// Package profile defines the portable JSON shared by CLI and GUI profiles.
package profile

import (
	"fmt"

	"github.com/xmdemt/xdev/internal/config"
)

type Tool struct {
	Tool    string `json:"tool"`
	Version string `json:"version"`
	Active  string `json:"active"`
}
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Level string `json:"level"`
}

// Favorite carries identity only; machine paths and detected versions are not portable.
type Favorite struct {
	Name string `json:"name"`
}
type Document struct {
	Version     string                    `json:"version"`
	PathMode    string                    `json:"pathMode"`
	Proxy       config.ProxyConfig        `json:"proxy"`
	Mirrors     map[string]string         `json:"mirrors"`
	Tools       []Tool                    `json:"tools"`
	EnvVars     []EnvVar                  `json:"envVars"`
	Favorites   []Favorite                `json:"favorites,omitempty"`
	CustomTools []config.CustomToolConfig `json:"customTools,omitempty"`
}

// UniqueTools preserves first-seen install order while processing each version
// exactly once. A repeated row cannot reinterpret a failed partial extraction
// as a preexisting installed version. ActiveVersions still examines all rows.
func (d Document) UniqueTools() []Tool {
	seen := make(map[[2]string]bool)
	tools := make([]Tool, 0, len(d.Tools))
	for _, tool := range d.Tools {
		key := [2]string{tool.Tool, tool.Version}
		if seen[key] {
			continue
		}
		seen[key] = true
		tools = append(tools, tool)
	}
	return tools
}

// SameCustomTool compares effective definitions, including the default pattern
// that registration stores for GitHub sources. Reimporting the original document
// must not conflict merely because a default was made explicit when saving it.
func SameCustomTool(a, b config.CustomToolConfig) bool {
	if a.SourceType == "github" && a.Pattern == "" {
		a.Pattern = `v?(\d+\.\d+\.\d+)$`
	}
	if b.SourceType == "github" && b.Pattern == "" {
		b.Pattern = `v?(\d+\.\d+\.\d+)$`
	}
	return a == b
}

// ActiveVersions rejects contradictory selections before any settings/install side effects.
func (d Document) ActiveVersions() (map[string]string, error) {
	active := map[string]string{}
	for _, t := range d.Tools {
		if t.Active != "true" {
			continue
		}
		if v, ok := active[t.Tool]; ok && v != t.Version {
			return nil, fmt.Errorf("conflicting active versions for %s: %s and %s", t.Tool, v, t.Version)
		}
		active[t.Tool] = t.Version
	}
	return active, nil
}
