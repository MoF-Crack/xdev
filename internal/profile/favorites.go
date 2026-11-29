package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/xmdemt/xdev/internal/util"
)

// MergeFavorites preserves legacy display fields already on disk but only adds
// validated portable identities. No arbitrary profile objects are persisted.
func MergeFavorites(cacheDir string, incoming []Favorite, exists func(string) bool) error {
	path := filepath.Join(cacheDir, "favorites.json")
	rows := []map[string]interface{}{}
	seen := map[string]bool{}
	if raw, err := os.ReadFile(path); err == nil {
		if err = json.Unmarshal(raw, &rows); err != nil {
			return fmt.Errorf("read favorites: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read favorites: %w", err)
	}
	for _, row := range rows {
		if name, ok := row["name"].(string); ok {
			seen[name] = true
		}
	}
	var failures []error
	changed := false
	for _, item := range incoming {
		if item.Name == "" || exists == nil || !exists(item.Name) {
			failures = append(failures, fmt.Errorf("favorite %q: tool not found", item.Name))
			continue
		}
		if seen[item.Name] {
			continue
		}
		rows = append(rows, map[string]interface{}{"name": item.Name, "displayName": item.Name, "addedAt": time.Now().Format("2006-01-02")})
		seen[item.Name] = true
		changed = true
	}
	if changed {
		raw, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		if err = os.MkdirAll(cacheDir, 0755); err != nil {
			return err
		}
		if err = util.AtomicWriteFile(path, raw, 0600); err != nil {
			return fmt.Errorf("save favorites: %w", err)
		}
	}
	return errors.Join(failures...)
}
