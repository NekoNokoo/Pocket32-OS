package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPortablePackageKeepsExistingArchiveIfInputsAreMissing(t *testing.T) {
	root, output := t.TempDir(), t.TempDir()
	path := filepath.Join(output, portableName)
	previous := []byte("previous verified archive")
	if err := os.WriteFile(path, previous, 0600); err != nil {
		t.Fatal(err)
	}
	if err := packagePortable(root, output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("packaging accepted missing inputs: %v", err)
	}
	if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(actual, previous) {
		t.Fatalf("existing archive changed: %v", err)
	}
}
