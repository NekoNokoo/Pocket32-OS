package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

func TestSavedDeviceLANConfiguration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	if err := configureDeviceLAN(path, bridge.DeviceLANPreference{}, dir); err != nil {
		t.Fatal(err)
	}
	options := deviceOptions{}
	if saved, err := options.applySavedLAN(path, false); err != nil || saved || options.listen != "" {
		t.Fatalf("LAN should initially be off: %+v %v", options, err)
	}
	if err := configureDeviceLAN(path, bridge.DeviceLANPreference{Listen: "127.0.0.1:47323"}, dir); err == nil {
		t.Fatal("enabled LAN without a prepared identity")
	}
	if _, err := prepareDeviceCard(dir, dir, netip.MustParseAddr("127.0.0.1"), 47323); err != nil {
		t.Fatal(err)
	}
	if err := configureDeviceLAN(path, bridge.DeviceLANPreference{Listen: "127.0.0.1:47323"}, dir); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"127.0.0.1:0", "0.0.0.0:47323", "192.0.2.1:47323"} {
		if err := configureDeviceLAN(path, bridge.DeviceLANPreference{Listen: invalid}, dir); err == nil {
			t.Fatalf("accepted invalid or unprepared address %q", invalid)
		}
	}
	options = deviceOptions{}
	if saved, err := options.applySavedLAN(path, false); err != nil || !saved ||
		options.listen != "127.0.0.1:47323" || !options.managedTLS || len(options.allowed) != 0 {
		t.Fatalf("saved LAN endpoint missing: %+v %v", options, err)
	}
	explicit := deviceOptions{listen: "192.0.2.1:47324", cert: "server.pem", key: "key.pem"}
	if saved, err := explicit.applySavedLAN(path, true); err != nil || saved || explicit.listen != "192.0.2.1:47324" {
		t.Fatalf("saved configuration replaced explicit flags: %+v %v", explicit, err)
	}
	if err := configureDeviceLAN(path, bridge.DeviceLANPreference{}, dir); err != nil {
		t.Fatal(err)
	}
	options = deviceOptions{}
	if saved, err := options.applySavedLAN(path, false); err != nil || saved || options.listen != "" {
		t.Fatal("disabled configuration still launches LAN")
	}
	if _, err := os.Stat(managedDeviceIdentity(dir, netip.MustParseAddr("127.0.0.1"))); err != nil {
		t.Fatalf("disabling LAN removed its identity: %v", err)
	}
}

func TestDeviceLANCheckVerifiesCardAndLiveBridge(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "profiles.json")
	if _, err := checkDeviceLAN(t.Context(), profile, dir, dir); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected a disabled LAN setting, got %v", err)
	}
	ip := netip.MustParseAddr("127.0.0.1")
	identity := managedDeviceIdentity(dir, ip)
	if err := createManagedDeviceIdentity(identity, ip); err != nil {
		t.Fatal(err)
	}
	store, err := bridge.OpenStore(profile)
	if err != nil {
		t.Fatal(err)
	}
	server, _, err := bridge.New("127.0.0.1:47322", store, bridge.MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	options := deviceOptions{listen: "127.0.0.1:0", cert: identity, key: identity}
	service, err := options.open(server)
	if err != nil {
		t.Fatal(err)
	}
	defer service.listener.Close()
	address := netip.MustParseAddrPort(service.listener.Addr().String())
	if _, err := prepareDeviceCard(dir, dir, ip, address.Port()); err != nil {
		t.Fatal(err)
	}
	if err := configureDeviceLAN(profile, bridge.DeviceLANPreference{Listen: address.String()}, dir); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err = service.run(ctx, func(ctx context.Context) error {
		if got, err := checkDeviceLAN(ctx, profile, dir, dir); err != nil || got != address {
			return fmt.Errorf("check with matching card: %s (%v)", got, err)
		}
		badCard := t.TempDir()
		if _, err := prepareDeviceCard(dir, badCard, ip, 1); err != nil {
			return err
		}
		if _, err := checkDeviceLAN(ctx, profile, badCard, dir); err == nil || !strings.Contains(err.Error(), "address") {
			return fmt.Errorf("expected a card address mismatch, got %v", err)
		}
		oldCard := t.TempDir()
		if _, err := prepareDeviceCard(oldCard, oldCard, ip, address.Port()); err != nil {
			return err
		}
		if _, err := checkDeviceLAN(ctx, profile, oldCard, dir); err == nil || !strings.Contains(err.Error(), "certificate") {
			return fmt.Errorf("expected a card certificate mismatch, got %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := checkDeviceLAN(ctx, profile, dir, dir); err == nil || !strings.Contains(err.Error(), "WSS") {
		t.Fatalf("expected an offline listener error, got %v", err)
	}
}

func TestSavedLANActionPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	const address = "127.0.0.1:47323"
	if _, err := prepareDeviceCard(dir, dir, netip.MustParseAddr("127.0.0.1"), 47323); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".lan.json", []byte(`{"v":1,"listen":"127.0.0.1:47323"}`), 0600); err != nil {
		t.Fatal(err)
	}
	old := deviceOptions{}
	if saved, err := old.applySavedLAN(path, false); err != nil || !saved || old.listen != address || len(old.allowed) != 0 {
		t.Fatalf("legacy LAN settings: %+v, %v", old, err)
	}
	pref := bridge.DeviceLANPreference{Listen: address, Actions: []string{"demo.ping", "app.notes"}, ProfileSwitching: true}
	if err := configureDeviceLAN(path, pref, dir); err != nil {
		t.Fatal(err)
	}
	saved := deviceOptions{}
	if _, err := saved.applySavedLAN(path, false); err != nil || !slices.Equal(saved.allowed, pref.Actions) || !saved.profileSwitching {
		t.Fatalf("saved permissions: %+v, %v", saved, err)
	}
	override := deviceOptions{allowed: []string{"one-off"}}
	if _, err := override.applySavedLAN(path, false); err != nil || !slices.Equal(override.allowed, []string{"one-off"}) {
		t.Fatalf("explicit permissions: %+v, %v", override, err)
	}
	pref.Actions = []string{"app.notes", "app.notes"}
	if err := configureDeviceLAN(path, pref, dir); err == nil {
		t.Fatal("duplicate ID accepted")
	}
}

func TestSavedLANRetriesOccupiedAddressAndStopsOnCancel(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().String()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	attempts := 0
	service, err := waitForDeviceListener(ctx, time.Millisecond, func() (*deviceService, error) {
		attempts++
		next, err := net.Listen("tcp4", address)
		if err != nil {
			_ = listener.Close()
			return nil, err
		}
		return &deviceService{listener: next}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer service.listener.Close()
	if attempts < 2 || service.listener.Addr().String() != address {
		t.Fatal("saved address was not retried")
	}
	cancel()
	if _, err := waitForDeviceListener(ctx, time.Millisecond, func() (*deviceService, error) {
		t.Fatal("cancelled retry opened a LAN listener")
		return nil, nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled retry returned %v", err)
	}
}
