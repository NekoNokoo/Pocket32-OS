package main

import (
	"os"
	"path/filepath"
	"testing"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

func TestActionAddLoadsInNativeWindowsBridge(t *testing.T) {
	catalog := filepath.Join(t.TempDir(), "actions.json")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--catalog", catalog, "--kind", "application", "--id", "app.fixture", "--label", "Fixture", "--path", exe}
	if err := runActionAdd(args); err != nil {
		t.Fatal(err)
	}
	host, err := bridge.NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	entries := host.Catalog()
	if len(entries) != 1 || entries[0].ID != "app.fixture" || !host.Allows("app.fixture") {
		t.Fatalf("the new action is absent from the native catalog: %+v", entries)
	}
	args[5], args[9] = "app.missing", filepath.Join(filepath.Dir(catalog), "missing.exe")
	if err := runActionAdd(args); err == nil {
		t.Fatal("registered a missing Windows executable")
	}
}
