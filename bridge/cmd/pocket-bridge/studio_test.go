package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDesktopStudioCommandUsesOnlySiblingExecutable(t *testing.T) {
	dir := t.TempDir()
	bridge := filepath.Join(dir, "Pocket32-Bridge-win64.exe")
	address := "127.0.0.1:48124"
	path, args, err := desktopStudioCommand(bridge, address)
	if err != nil || path != "" || args != nil {
		t.Fatalf("missing Studio: %q %q %v", path, args, err)
	}
	studio := filepath.Join(dir, "Pocket32-Studio.exe")
	if err := os.WriteFile(studio, nil, 0600); err != nil {
		t.Fatal(err)
	}
	path, args, err = desktopStudioCommand(bridge, address)
	if err != nil || path != studio || !reflect.DeepEqual(args, []string{"--port", "48124"}) {
		t.Fatalf("desktop launch: %q %q %v", path, args, err)
	}
	if _, _, err := desktopStudioCommand(bridge, "localhost:48124"); err == nil {
		t.Fatal("accepted a noncanonical host")
	}
}

func TestDesktopStudioFallsBackToBrowserWhenExecutableCannotStart(t *testing.T) {
	dir := t.TempDir()
	bridge := filepath.Join(dir, "Pocket32-Bridge.exe")
	if err := os.WriteFile(filepath.Join(dir, "Pocket32-Studio.exe"), []byte("truncated executable"), 0700); err != nil {
		t.Fatal(err)
	}
	var visited string
	if err := openDesktopStudio(bridge, "127.0.0.1:48124", func(url string) error {
		visited = url
		return nil
	}); err != nil || visited != "http://127.0.0.1:48124/studio" {
		t.Fatalf("browser fallback: %q, %v", visited, err)
	}
	refused := errors.New("browser launch refused")
	err := openDesktopStudio(bridge, "127.0.0.1:48124", func(string) error { return refused })
	var launchError *os.PathError
	if !errors.Is(err, refused) || !errors.As(err, &launchError) {
		t.Fatalf("both failures must be visible: %v", err)
	}
	if err := openDesktopStudio(bridge, "invalid.example:48124", func(string) error {
		t.Fatal("opened a non-loopback address")
		return nil
	}); err == nil {
		t.Fatal("invalid address was accepted")
	}
}

func TestDesktopStudioCommandRejectsDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Pocket32-Studio.exe"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := desktopStudioCommand(filepath.Join(dir, "bridge.exe"), "127.0.0.1:47322"); err == nil {
		t.Fatal("accepted a directory as the Studio executable")
	}
}
