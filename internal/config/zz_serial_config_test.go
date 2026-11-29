package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func serialNested(t *testing.T) *Config {
	t.Helper()
	c := defaults(t.TempDir())
	c.Plugin = map[string]interface{}{"demo": map[string]interface{}{"endpoint": "old", "paths": []interface{}{"old-bin"}}}
	c.Mirror = map[string]string{"demo": "https://1.1.1.1/old"}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	return c
}
func serialCheckOld(t *testing.T, c *Config) {
	t.Helper()
	p := c.Plugin["demo"].(map[string]interface{})
	t.Logf("nested endpoint=%v paths=%v", p["endpoint"], p["paths"])
	if p["endpoint"] != "old" || p["paths"].([]interface{})[0] != "old-bin" {
		t.Error("SERIAL-CLONE: nested plugin snapshot mutation leaked into live Config")
	}
}
func TestSerialConfigSnapshotIsolation(t *testing.T) {
	t.Run("flat_map_control", func(t *testing.T) {
		c := serialNested(t)
		x := c.Clone()
		x.Mirror["demo"] = "https://1.1.1.1/new"
		if c.Mirror["demo"] != "https://1.1.1.1/old" {
			t.Fatal("flat map alias")
		}
	})
	t.Run("nested_map", func(t *testing.T) {
		c := serialNested(t)
		x := c.Clone()
		x.Plugin["demo"].(map[string]interface{})["endpoint"] = "new"
		serialCheckOld(t, c)
	})
	t.Run("nested_slice", func(t *testing.T) {
		c := serialNested(t)
		x := c.Clone()
		x.Plugin["demo"].(map[string]interface{})["paths"].([]interface{})[0] = "new-bin"
		serialCheckOld(t, c)
	})
}
func TestSerialConfigUpdateFailure(t *testing.T) {
	t.Run("flat_callback_error_control", func(t *testing.T) {
		c := serialNested(t)
		err := c.Update(func(n *Config) error { n.Mirror["demo"] = "https://1.1.1.1/new"; return errors.New("fixture abort") })
		if err == nil || c.Mirror["demo"] != "https://1.1.1.1/old" {
			t.Fatal("flat rollback broken")
		}
	})
	t.Run("nested_callback_error", func(t *testing.T) {
		c := serialNested(t)
		path := filepath.Join(c.Core.XMDevDir, "config.yaml")
		old, _ := os.ReadFile(path)
		err := c.Update(func(n *Config) error {
			n.Plugin["demo"].(map[string]interface{})["endpoint"] = "new"
			return errors.New("fixture abort")
		})
		if err == nil {
			t.Fatal("missing callback error")
		}
		disk, _ := os.ReadFile(path)
		if !bytes.Equal(old, disk) {
			t.Fatal("disk unexpectedly changed")
		}
		serialCheckOld(t, c)
	})
	t.Run("nested_save_error", func(t *testing.T) {
		c := serialNested(t)
		path := filepath.Join(c.Core.XMDevDir, "config.yaml")
		old, _ := os.ReadFile(path)
		if e := os.Rename(path, path+".old"); e != nil {
			t.Fatal(e)
		}
		if e := os.Mkdir(path, 0700); e != nil {
			t.Fatal(e)
		}
		err := c.Update(func(n *Config) error { n.Plugin["demo"].(map[string]interface{})["endpoint"] = "new"; return nil })
		if err == nil {
			t.Fatal("missing save error")
		}
		disk, _ := os.ReadFile(path + ".old")
		if !bytes.Equal(old, disk) {
			t.Fatal("original bytes changed")
		}
		serialCheckOld(t, c)
	})
}
