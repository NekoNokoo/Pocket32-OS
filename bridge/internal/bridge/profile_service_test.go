package bridge

import (
	"encoding/json"
	"testing"
)

func TestProfileCatalogRequiresStudioAndTracksActiveRevision(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	readType(t, device, "profile.snapshot")
	send(t, device, "profile.list", "device-list", struct{}{})
	requireErrorCode(t, readType(t, device, "error"), "forbidden")

	var old Record
	if err := json.Unmarshal(readType(t, studio, "profile.snapshot").Payload, &old); err != nil {
		t.Fatal(err)
	}
	alternate := old
	alternate.Profile.ID = "second"
	send(t, studio, "profile.update", "publish-second", alternate)
	readType(t, studio, "profile.saved")
	readType(t, device, "profile.snapshot")

	send(t, studio, "profile.list", "list", struct{}{})
	var catalog ProfileCatalog
	if err := json.Unmarshal(readType(t, studio, "profile.catalog").Payload, &catalog); err != nil {
		t.Fatal(err)
	}
	if catalog.Revision != 2 || catalog.ActiveID != "second" || len(catalog.Profiles) != 2 {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}

	send(t, studio, "profile.activate", "activate", map[string]any{"id": old.Profile.ID, "revision": 2})
	readType(t, studio, "profile.saved")
	var activated Record
	if err := json.Unmarshal(readType(t, device, "profile.snapshot").Payload, &activated); err != nil {
		t.Fatal(err)
	}
	if activated.Revision != 3 || activated.Profile.ID != old.Profile.ID {
		t.Fatalf("unexpected published activation: %+v", activated)
	}
}
