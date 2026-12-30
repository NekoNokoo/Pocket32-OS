package bridge

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsProfileSaveSupportsLongPath(t *testing.T) {
	dir := t.TempDir()
	for len(dir) < 320 {
		dir = filepath.Join(dir, strings.Repeat("x", 42))
	}
	path := filepath.Join(dir, "profile.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	record := store.Snapshot()
	record.Profile.Title = "Long path"
	if _, err := store.Save(record); err != nil {
		t.Fatal(err)
	}
	record = store.Snapshot()
	record.Profile.Title = "Long path updates"
	if _, err := store.Save(record); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(path)
	if err != nil || reopened.Snapshot().Profile.Title != "Long path updates" {
		t.Fatalf("failed to reload long path record: %v", err)
	}
}
