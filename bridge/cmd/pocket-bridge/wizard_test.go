package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/bridge"
	"testing"
)

func TestWizardRetainsPermissions(t *testing.T) {
	dir := t.TempDir()
	card := t.TempDir()
	profile := filepath.Join(dir, "profile.json")
	old := bridge.DeviceLANPreference{Listen: "192.168.10.3:48111", Actions: []string{"demo.ping"}, Media: true, ProfileSwitching: true}
	if err := bridge.SaveDeviceLANPreference(profile, old); err != nil {
		t.Fatal(err)
	}
	if err := prepareWizard(dir, profile, card, netip.MustParseAddr("8.8.8.8")); err == nil {
		t.Fatal("public IP accepted")
	}
	ip := netip.MustParseAddr("192.168.10.6")
	if err := prepareWizard(dir, profile, card, ip); err != nil {
		t.Fatal(err)
	}
	pref, err := bridge.LoadDeviceLANPreference(profile)
	if err != nil || !pref.Media || !pref.ProfileSwitching || len(pref.Actions) != 1 || pref.Listen != "192.168.10.6:48111" {
		t.Fatal(pref, err)
	}
	if err := prepareWizard(dir, profile, card, ip); err == nil {
		t.Fatal("replaced existing setup")
	}
	if _, err := os.Stat(filepath.Join(card, deviceCardSetupName)); err != nil {
		t.Fatal(err)
	}
}

func TestMediaDefaultAndExplicitOptOut(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "profile.json")
	ip := netip.MustParseAddr("192.168.10.8")
	check := func(expected bool) {
		t.Helper()
		var o deviceOptions
		if ok, err := o.applySavedLAN(profile, false); err != nil || !ok || o.media != expected {
			t.Fatalf("expected media=%t, got %t (%v)", expected, o.media, err)
		}
	}
	if err := prepareWizard(dir, profile, t.TempDir(), ip); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := os.WriteFile(profile+".lan.json", []byte(`{"v":1,"listen":"192.168.10.8:47323"}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := runDeviceLAN([]string{"media-off", "--profile", profile}); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := prepareWizard(dir, profile, t.TempDir(), ip); err != nil {
		t.Fatal(err)
	}
	check(false)
}
