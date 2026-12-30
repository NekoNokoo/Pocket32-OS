package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocket32.local/pocket32/protocol"
)

func TestProfileLibraryMigratesSingleProfileAndPersistsActiveSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	base := protocol.DefaultProfile()
	legacy, err := json.Marshal(Record{Revision: 14, Profile: base})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(Record{Revision: 14, Profile: protocol.Profile{
		Version: 1, ID: "portable", Title: "Second layout", Orientation: "portrait", RefreshMS: 1000,
		Pages: []protocol.Page{{ID: "home", Title: "Home", Widgets: []protocol.Widget{}}},
	}})
	if err != nil || saved.Revision != 15 {
		t.Fatalf("save second profile: %+v, %v", saved, err)
	}

	store, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	summary := store.ListProfiles()
	if summary.Revision != 15 || summary.ActiveID != "portable" || len(summary.Profiles) != 2 {
		t.Fatalf("unexpected profile list: %+v", summary)
	}
	if _, err := store.ActivateProfile(14, base.ID); !errors.Is(err, errConflict) {
		t.Fatalf("stale activation: %v", err)
	}
	activated, err := store.ActivateProfile(15, base.ID)
	if err != nil || activated.Revision != 16 || activated.Profile.Title != base.Title {
		t.Fatalf("restore original profile: %+v, %v", activated, err)
	}
	if _, err := store.DeleteProfile(16, base.ID); !errors.Is(err, errActiveProfile) {
		t.Fatalf("active profile deletion: %v", err)
	}
	deleted, err := store.DeleteProfile(16, "portable")
	if err != nil || deleted.Revision != 17 {
		t.Fatalf("delete inactive profile: %+v, %v", deleted, err)
	}

	store, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	summary = store.ListProfiles()
	if summary.ActiveID != base.ID || summary.Revision != 17 || len(summary.Profiles) != 1 {
		t.Fatalf("reload library: %+v", summary)
	}
}

func TestProfileLibraryKeepsPreviousSnapshotWhenWriteFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	candidate := protocol.DefaultProfile()
	candidate.ID = "dup"
	if _, err := store.Save(Record{Revision: 1, Profile: candidate}); err == nil {
		t.Fatal("reported success replacing a directory")
	}
	summary := store.ListProfiles()
	if summary.ActiveID != "desk" || summary.Revision != 1 || len(summary.Profiles) != 1 {
		t.Fatalf("library changed after failed write: %+v", summary)
	}
}

func TestProfileLibraryPreservesLegacyRecordAtSizeLimit(t *testing.T) {
	profile := protocol.DefaultProfile()
	profile.Pages = make([]protocol.Page, 12)
	for i := range profile.Pages {
		page := protocol.Page{ID: fmt.Sprintf("p%d", i), Title: "Page", Widgets: make([]protocol.Widget, 32)}
		for j := range page.Widgets {
			page.Widgets[j] = protocol.Widget{
				ID: fmt.Sprintf("w%d", j), Kind: "text", Label: "x", W: 48, H: 40,
			}
		}
		profile.Pages[i] = page
	}
	record := Record{Revision: 1, Profile: profile}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	remaining := maxRecordBytes - len(data)
	for _, page := range record.Profile.Pages {
		for j := range page.Widgets {
			units := min(79, remaining/4)
			remaining -= units * 4
			extra := min(79-units, remaining)
			remaining -= extra
			page.Widgets[j].Label += strings.Repeat("🟦", units) + strings.Repeat("x", extra)
		}
	}
	data, err = json.Marshal(record)
	if err != nil || len(data) != maxRecordBytes {
		t.Fatalf("legacy test fixture size: %d / %d, %v", len(data), maxRecordBytes, err)
	}
	path := filepath.Join(t.TempDir(), "profile.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	other := protocol.DefaultProfile()
	other.ID = "other"
	if _, err := store.Save(Record{Revision: 1, Profile: other}); err != nil {
		t.Fatal(err)
	}
	store, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ActivateProfile(2, profile.ID); err != nil {
		t.Fatal(err)
	}
}
