package main

import (
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/bridge"
	"testing"
)

func TestDeviceMediaPermissionIsExplicitAndPreservesLAN(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile.json")
	if runDeviceLAN([]string{"media-on", "--profile", profile}) == nil {
		t.Fatal("enabled without listener")
	}
	pref := bridge.DeviceLANPreference{Listen: "192.168.10.1:8800", Actions: []string{"player.open"}, ProfileSwitching: true}
	if err := bridge.SaveDeviceLANPreference(profile, pref); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"media-on", "media-off"} {
		if err := runDeviceLAN([]string{cmd, "--profile", profile}); err != nil {
			t.Fatal(err)
		}
		var o deviceOptions
		if ok, err := o.applySavedLAN(profile, false); err != nil || !ok || o.media != (cmd == "media-on") || !o.profileSwitching || len(o.allowed) != 1 || o.allowed[0] != "player.open" || o.listen != pref.Listen {
			t.Fatal(cmd, err, o)
		}
	}
}
