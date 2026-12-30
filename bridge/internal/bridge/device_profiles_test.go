package bridge

import (
	"crypto/tls"
	"crypto/x509"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

func TestDeviceProfileActivationUsesPublishedLibrary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewUnstartedServer(nil)
	t.Cleanup(local.Close)
	core, codes, err := New(local.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	local.Config.Handler = core
	local.Start()
	studio, _ := pair(t, local, "studio", codes.Studio)
	first := store.Snapshot()
	secondProfile := protocol.DefaultProfile()
	secondProfile.ID = "secondary"
	secondProfile.Title = "Второй"
	// The second profile has a different control surface from the original profile.
	for i := range secondProfile.Pages {
		secondProfile.Pages[i].Widgets = []protocol.Widget{}
	}
	secondProfile.Buttons = nil
	send(t, studio, "profile.update", "publish-new", Record{Revision: first.Revision, Profile: secondProfile})
	readType(t, studio, "profile.saved")

	remote := httptest.NewUnstartedServer(nil)
	t.Cleanup(remote.Close)
	endpoint, code, err := core.NewDeviceEndpointWithOptions(remote.Listener.Addr().String(), DeviceEndpointOptions{
		Actions: []string{"demo.ping"}, ProfileSwitching: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	remote.Config.Handler = endpoint
	remote.StartTLS()
	pool := x509.NewCertPool()
	pool.AddCert(remote.Certificate())
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	device, _, err := dialer.Dial("wss"+strings.TrimPrefix(remote.URL, "https")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = device.Close() })
	_ = device.SetReadDeadline(time.Now().Add(5 * time.Second))
	readType(t, device, "hello")
	send(t, device, "pair.request", "pair", map[string]string{"role": "device", "code": code})
	readType(t, device, "pair.response")
	readType(t, device, "profile.snapshot")
	expectLaunchers(t, device, 2, "")
	catalog, err := protocol.Decode[ProfileCatalog](readType(t, device, "device.profile.catalog").Payload)
	if err != nil || catalog.Revision != 2 || catalog.ActiveID != "secondary" || len(catalog.Profiles) != 2 {
		t.Fatalf("unexpected catalog: %+v (%v)", catalog, err)
	}
	send(t, device, "action.execute", "disabled-before", map[string]string{"id": "demo.ping"})
	requireErrorCode(t, readType(t, device, "error"), "action_not_allowed")
	send(t, studio, "device.profile.activate", "local-device", protocol.DeviceProfileActivation{ID: "desk", Revision: 2})
	requireErrorCode(t, readType(t, studio, "error"), "unknown_type")
	send(t, device, "device.profile.activate", "stale", protocol.DeviceProfileActivation{ID: "desk", Revision: 1})
	requireErrorCode(t, readType(t, device, "error"), "conflict")
	send(t, device, "device.profile.activate", "unknown", protocol.DeviceProfileActivation{ID: "missing", Revision: 2})
	requireErrorCode(t, readType(t, device, "error"), "profile_missing")
	send(t, device, "device.profile.activate", "apply", protocol.DeviceProfileActivation{ID: "desk", Revision: 2})
	result, err := protocol.Decode[protocol.DeviceProfileActivation](readType(t, device, "device.profile.activated").Payload)
	if err != nil || result.ID != "desk" || result.Revision != 3 {
		t.Fatalf("unexpected activation %+v: %v", result, err)
	}
	expectLaunchers(t, device, 3, "demo.ping")
	send(t, device, "action.execute", "enabled-after", map[string]string{"id": "demo.ping"})
	readType(t, device, "action.started")
	readType(t, device, "action.completed")
	for {
		published, err := protocol.Decode[Record](readType(t, studio, "profile.snapshot").Payload)
		if err != nil {
			t.Fatal(err)
		}
		if published.Revision < 3 {
			continue
		}
		if published.Profile.ID != "desk" {
			t.Fatalf("Studio received %q", published.Profile.ID)
		}
		break
	}
	persisted, err := OpenStore(path)
	if err != nil || persisted.Snapshot().Profile.ID != "desk" {
		t.Fatalf("activation must survive Bridge restart: %v", err)
	}
}

func TestDeviceProfileActivationRequiresLocalPermission(t *testing.T) {
	core := &Server{host: MockHost{}}
	device, _, err := core.NewDeviceEndpoint("127.0.0.1:47323", nil)
	if err != nil {
		t.Fatal(err)
	}
	message := protocol.NewMessage("device.profile.activate", "blocked", protocol.DeviceProfileActivation{ID: "desk", Revision: 1})
	response, _ := device.handle(credential{role: "device"}, message)
	requireErrorCode(t, response, "forbidden")
}
