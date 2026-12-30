package bridge

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pocket32.local/pocket32/protocol"
)

func TestNativeWindowsActionIconImportsExplorerResource(t *testing.T) {
	system, err := windowsSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(filepath.Dir(system), "explorer.exe")
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		t.Skip("Windows shell executable is unavailable")
	} else if err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(t.TempDir(), "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{ID: "shell", Label: "File Explorer", Kind: "application", Path: &target})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := host.(*windowsHost).actionIcon("shell")
	if err != nil {
		t.Fatal(err)
	}
	bits, err := base64.StdEncoding.Strict().DecodeString(asset.Bits)
	if err != nil || asset.Name != "File Explorer" || asset.Width != 32 || asset.Height != 32 || len(bits) != 128 {
		t.Fatalf("invalid Explorer icon: %+v, %v", asset, err)
	}
	if bytes.Count(bits, []byte{0}) == len(bits) || bytes.Count(bits, []byte{255}) == len(bits) {
		t.Fatal("Explorer icon rendered as a solid square")
	}
}

func TestNativeWindowsActionIconRejectsMissingResourceAndInvalidatedTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "no-icon.exe")
	if err := os.WriteFile(target, []byte("no executable resources"), 0600); err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(dir, "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{ID: "no-icon", Label: "No icon", Kind: "application", Path: &target})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	server := Server{host: host}
	request := protocol.NewMessage("asset.actionIcon", "import", actionRequest{ID: "no-icon"})
	out, _ := server.handle(credential{role: "studio"}, request)
	requireErrorCode(t, out, "icon_unavailable")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	out, _ = server.handle(credential{role: "studio"}, request)
	requireErrorCode(t, out, "icon_unavailable")
}
