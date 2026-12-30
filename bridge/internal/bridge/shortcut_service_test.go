package bridge

import (
	"crypto/tls"
	"crypto/x509"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

type shortcutRecorder struct {
	MockHost
	sent chan []string
}

func (r shortcutRecorder) SendShortcut(keys []string) error {
	r.sent <- slices.Clone(keys)
	return nil
}

func TestShortcutLANRequiresSavedConsentAndPublishedBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	host := shortcutRecorder{sent: make(chan []string, 3)}
	local := httptest.NewUnstartedServer(nil)
	t.Cleanup(local.Close)
	core, codes, err := New(local.Listener.Addr().String(), store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	local.Config.Handler = core
	local.Start()
	studio, _ := pair(t, local, "studio", codes.Studio)
	remote := httptest.NewUnstartedServer(nil)
	t.Cleanup(remote.Close)
	endpoint, code, err := core.NewDeviceEndpoint(remote.Listener.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	remote.Config.Handler = endpoint
	remote.StartTLS()
	pool := x509.NewCertPool()
	pool.AddCert(remote.Certificate())
	socket := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	device, _, err := socket.Dial("wss"+strings.TrimPrefix(remote.URL, "https")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = device.Close() })
	_ = device.SetReadDeadline(time.Now().Add(5 * time.Second))
	readType(t, device, "hello")
	send(t, device, "pair.request", "pair", map[string]string{"role": "device", "code": code})
	readType(t, device, "pair.response")
	expectLaunchers(t, device, 1, "")

	fixture, err := os.ReadFile("../../../protocol/testdata/shortcuts.json")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := protocol.Decode[protocol.ShortcutCatalog](fixture)
	if err != nil {
		t.Fatal(err)
	}
	item := entries.Shortcuts[0]
	send(t, device, "shortcut.save", "forbidden", entries)
	requireErrorCode(t, readType(t, device, "error"), "forbidden")
	send(t, studio, "shortcut.save", "save", entries)
	readType(t, studio, "shortcut.saved")
	send(t, studio, "shortcut.save", "stale", entries)
	requireErrorCode(t, readType(t, studio, "error"), "conflict")

	action := actionRequest{ID: item.ID}
	send(t, device, "action.execute", "off", action)
	requireErrorCode(t, readType(t, device, "error"), "action_not_allowed")
	entries.Revision++
	entries.Shortcuts[0].Device = true
	send(t, studio, "shortcut.save", "allow-device", entries)
	readType(t, studio, "shortcut.saved")
	send(t, device, "action.execute", "unassigned", action)
	requireErrorCode(t, readType(t, device, "error"), "action_not_allowed")
	send(t, device, "action.execute", "raw-keys", map[string]any{"id": item.ID, "keys": []string{"KeyM"}})
	requireErrorCode(t, readType(t, device, "error"), "invalid_payload")

	record := store.Snapshot()
	record.Profile.Buttons = maps.Clone(record.Profile.Buttons)
	record.Profile.Buttons["right.short"] = protocol.Binding{Kind: "action", Target: item.ID}
	send(t, studio, "profile.update", "publish", record)
	readType(t, studio, "profile.saved")
	expectLaunchers(t, device, 2, item.ID)
	send(t, device, "action.execute", "binding", action)
	readType(t, device, "action.started")
	readType(t, device, "action.completed")
	send(t, device, "action.execute", "binding", action)
	readType(t, device, "action.completed")
	if len(host.sent) != 1 || !slices.Equal(<-host.sent, item.Keys) {
		t.Fatal("expected one dispatch of the stored chord")
	}

	entries.Revision++
	entries.Shortcuts[0].Device = false
	send(t, studio, "shortcut.save", "remove-device-permission", entries)
	readType(t, studio, "shortcut.saved")
	expectLaunchers(t, device, 2, "")
	send(t, device, "action.execute", "after-removal", action)
	requireErrorCode(t, readType(t, device, "error"), "action_not_allowed")
	if len(host.sent) != 0 {
		t.Fatal("shortcut dispatched after permission removal")
	}

	saved, err := openShortcuts(path + ".shortcuts.json")
	if err != nil {
		t.Fatal(err)
	}
	persisted := saved.snapshot()
	if persisted.Revision != 4 || len(persisted.Shortcuts) != 1 || persisted.Shortcuts[0].Device {
		t.Fatalf("unexpected persisted shortcut catalog: %+v", persisted)
	}
}

func expectLaunchers(t *testing.T, conn *websocket.Conn, revision uint64, id string) {
	t.Helper()
	for {
		message := readType(t, conn, "device.launchers")
		body, err := protocol.Decode[struct {
			Revision uint64       `json:"revision"`
			Items    []ActionInfo `json:"items"`
		}](message.Payload)
		if err != nil {
			t.Fatal(err)
		}
		if body.Revision != revision {
			continue
		}
		if id == "" && len(body.Items) == 0 {
			return
		}
		if len(body.Items) == 1 && body.Items[0].ID == id {
			return
		}
		t.Fatalf("unexpected launchers: %s", message.Payload)
	}
}
