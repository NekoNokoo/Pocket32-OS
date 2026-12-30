//go:build windows

package bridge

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestWindowsAppxOutputIsBounded(t *testing.T) {
	var output packageListOutput
	input := io.LimitReader(strings.NewReader(strings.Repeat("a", maxPackageListBytes+1)), maxPackageListBytes+1)
	if written, err := io.Copy(&output, input); written != maxPackageListBytes || err == nil {
		t.Fatalf("expected bounded output, got %d bytes (%v)", written, err)
	}
}

func TestWindowsRegistryApplicationInventory(t *testing.T) {
	path := `Software\Pocket32-` + filepath.Base(filepath.Dir(t.TempDir()))
	root, existed, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	if existed {
		root.Close()
		t.Fatal("temporary registry fixture already exists")
	}
	t.Cleanup(func() {
		root.Close()
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"visible", "hidden"} {
		key, _, err := registry.CreateKey(root, name, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			key.Close()
			if err := registry.DeleteKey(root, name); err != nil {
				t.Error(err)
			}
		})
		for field, value := range map[string]string{
			"DisplayName": "Тестовое приложение", "DisplayVersion": "1.0", "Publisher": "Pocket32", "UninstallString": `C:\private\remove.exe`,
		} {
			if err := key.SetStringValue(field, value); err != nil {
				t.Fatal(err)
			}
		}
		if name == "hidden" {
			if err := key.SetDWordValue("SystemComponent", 1); err != nil {
				t.Fatal(err)
			}
		}
	}
	snapshot, err := readDesktopApplications(registry.CURRENT_USER, path, 0)
	want := installedApplication{Name: "Тестовое приложение", Version: "1.0", Publisher: "Pocket32", Source: "desktop"}
	if err != nil || snapshot.Partial || len(snapshot.Items) != 1 || snapshot.Items[0] != want {
		t.Fatalf("unexpected inventory: %+v (%v)", snapshot, err)
	}
}
