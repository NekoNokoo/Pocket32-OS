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

func TestStudioManagesLANDevice(t *testing.T) { testLANDevice(t, false) }
func TestStudioManagesEink(t *testing.T)      { testLANDevice(t, true) }

func testLANDevice(t *testing.T, eink bool) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewUnstartedServer(nil)
	bridge, codes, err := New(local.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	local.Config.Handler = bridge
	local.Start()
	t.Cleanup(local.Close)
	studio, _ := pair(t, local, "studio", codes.Studio)
	getState := func() protocol.DeviceStatus {
		t.Helper()
		send(t, studio, "device.status", "status", struct{}{})
		state, err := protocol.Decode[protocol.DeviceStatus](readType(t, studio, "device.status").Payload)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	if state := getState(); state.State != "disabled" {
		t.Fatalf("initial state: %+v", state)
	}
	remote := httptest.NewUnstartedServer(nil)
	device, _, err := bridge.NewDeviceEndpoint(remote.Listener.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	remote.Config.Handler = device
	remote.StartTLS()
	t.Cleanup(remote.Close)
	t.Cleanup(func() { _ = device.Close() })
	before := getState()
	if before.State != "unpaired" || !before.CodeAvailable || before.Address == "" {
		t.Fatalf("unpaired device: %+v", before)
	}
	send(t, studio, "device.pairing.renew", "renew-code", struct{}{})
	code, err := protocol.Decode[protocol.DevicePairingCode](readType(t, studio, "device.pairing.code").Payload)
	if err != nil || len(code.Code) != 12 || code.Revision <= before.CodeRevision {
		t.Fatal("code renewal failed")
	}
	simulator, _ := pair(t, local, "device", codes.Device)
	send(t, simulator, "device.status", "status", struct{}{})
	requireErrorCode(t, readType(t, simulator, "error"), "forbidden")
	send(t, simulator, "device.pairing.renew", "forbidden-renew", struct{}{})
	requireErrorCode(t, readType(t, simulator, "error"), "forbidden")
	pool := x509.NewCertPool()
	pool.AddCert(remote.Certificate())
	socket := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: pool}}
	deviceConn, _, err := socket.Dial("wss"+strings.TrimPrefix(remote.URL, "https")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = deviceConn.Close() })
	_ = deviceConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	readType(t, deviceConn, "hello")
	send(t, deviceConn, "pair.request", "pair", map[string]string{"role": "device", "code": code.Code})
	readType(t, deviceConn, "pair.response")
	readType(t, deviceConn, "profile.snapshot")
	if state := getState(); state.State != "online" || state.CodeAvailable {
		t.Fatalf("connected device: %+v", state)
	}
	send(t, deviceConn, "device.revoke", "forbidden", struct{}{})
	requireErrorCode(t, readType(t, deviceConn, "error"), "forbidden")
	if eink {
		sleep := map[string]any{"minutes": 5, "keepOnline": true, "keepCharging": true, "afterDisconnect": true}
		send(t, studio, "power.get", "old-power", struct{}{})
		requireErrorCode(t, readType(t, studio, "error"), "power_unsupported")
		send(t, deviceConn, "power.ready", "ready-power", sleep)
		readType(t, deviceConn, "power.ready")
		send(t, simulator, "power.set", "denied", sleep)
		requireErrorCode(t, readType(t, simulator, "error"), "forbidden")
		send(t, studio, "power.get", "power", struct{}{})
		readType(t, studio, "power.settings")
		sleep["minutes"] = 1441
		send(t, studio, "power.set", "invalid", sleep)
		requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
		sleep["minutes"] = 0
		send(t, studio, "power.set", "never", sleep)
		powerCmd := readType(t, deviceConn, "power.set")
		send(t, deviceConn, "power.ack", powerCmd.RequestID, protocol.SleepAck{OK: false})
		requireErrorCode(t, readType(t, studio, "error"), "power_failed")
		cfg := map[string]int{"mode": 2, "fullAfter": 300, "intervalMs": 2000}
		send(t, simulator, "eink.set", "blocked", cfg)
		requireErrorCode(t, readType(t, simulator, "error"), "forbidden")
		send(t, studio, "eink.get", "old", struct{}{})
		requireErrorCode(t, readType(t, studio, "error"), "eink_unsupported")
		send(t, deviceConn, "eink.ready", "ready", cfg)
		readType(t, deviceConn, "eink.ready")
		send(t, studio, "eink.get", "read", struct{}{})
		if !strings.Contains(string(readType(t, studio, "eink.settings").Payload), `"fullAfter":300`) {
			t.Fatal("wrong settings")
		}
		for _, bad := range []any{map[string]int{"mode": 2, "fullAfter": 300}, map[string]int{"mode": 3, "fullAfter": 301, "intervalMs": 0}, map[string]int{"mode": 1, "fullAfter": 60, "intervalMs": 10}} {
			send(t, studio, "eink.set", "bad", bad)
			requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
		}
		for _, op := range []string{"eink.set", "eink.clear"} {
			var body any = cfg
			if op == "eink.clear" {
				body = struct{}{}
			}
			send(t, studio, op, "transfer", body)
			cmd := readType(t, deviceConn, op)
			send(t, deviceConn, "eink.ack", cmd.RequestID, map[string]bool{"ok": true})
			readType(t, deviceConn, "eink.ack")
			if readType(t, studio, "eink.saved").RequestID != "transfer" {
				t.Fatal("wrong ack")
			}
		}
		return
	}
	send(t, simulator, "sleep.set", "blocked", map[string]string{"bits": ""})
	requireErrorCode(t, readType(t, simulator, "error"), "forbidden")
	send(t, studio, "sleep.set", "old", map[string]string{"bits": ""})
	requireErrorCode(t, readType(t, studio, "error"), "sleep_unsupported")
	send(t, deviceConn, "sleep.ready", "ready", struct{}{})
	readType(t, deviceConn, "sleep.ready")
	for _, invalid := range []any{struct{}{}, nil, map[string]any{"bits": nil}, map[string]string{"bits": "AA=="}} {
		send(t, studio, "sleep.set", "bad", invalid)
		requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
	}
	send(t, studio, "sleep.set", "fail", map[string]string{"bits": ""})
	target := readType(t, deviceConn, "sleep.image")
	send(t, deviceConn, "sleep.ack", "stale", map[string]bool{"ok": true})
	readType(t, deviceConn, "sleep.ack")
	send(t, deviceConn, "sleep.ack", target.RequestID, map[string]bool{"ok": false})
	requireErrorCode(t, readType(t, studio, "error"), "sleep_failed")
	for _, bits := range []string{strings.Repeat("A", 64000), ""} {
		send(t, studio, "sleep.set", "picture", map[string]string{"bits": bits})
		msg := readType(t, deviceConn, "sleep.image")
		if len(msg.RequestID) != 24 || !strings.Contains(string(msg.Payload), `"bits":"`+bits+`"`) {
			t.Fatal("missing raster")
		}
		send(t, deviceConn, "sleep.ack", msg.RequestID, map[string]bool{"ok": true})
		saved := readType(t, studio, "sleep.saved")
		if saved.RequestID != "picture" || strings.Contains(string(saved.Payload), "true") != (bits != "") {
			t.Fatal("no matching confirmation")
		}
	}
	_ = deviceConn.Close()
	deadline := time.Now().Add(time.Second)
	for device.auth.deviceStatus(device.address).State == "online" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if state := getState(); state.State != "paired" || state.CodeAvailable {
		t.Fatalf("disconnected device retains its pairing: %+v", state)
	}
	send(t, studio, "device.revoke", "revoke", struct{}{})
	state, err := protocol.Decode[protocol.DeviceStatus](readType(t, studio, "device.status").Payload)
	if err != nil || state.State != "unpaired" || state.CodeAvailable {
		t.Fatalf("revoked device: %+v %v", state, err)
	}
}
