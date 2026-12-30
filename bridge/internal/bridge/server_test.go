package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

func TestStudioPublishesAndSimulatorRunsAllowedAction(t *testing.T) {
	server, codes, path := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	device, token := pair(t, server, "device", codes.Device)
	readType(t, device, "profile.snapshot")
	duplicate := dial(t, server, server.URL)
	send(t, duplicate, "pair.request", "pair-again", map[string]string{"role": "device", "code": codes.Device})
	readType(t, duplicate, "error")

	snapshot := readType(t, studio, "profile.snapshot")
	var original Record
	if err := json.Unmarshal(snapshot.Payload, &original); err != nil {
		t.Fatal(err)
	}
	stale := original
	original.Profile.Title = "Desk layout"
	send(t, studio, "profile.update", "save", original)
	ack := readType(t, studio, "profile.saved")
	update := readType(t, device, "profile.snapshot")
	var record Record
	if err := json.Unmarshal(update.Payload, &record); err != nil {
		t.Fatal(err)
	}
	if ack.RequestID != "save" || record.Revision != 2 || record.Profile.Title != "Desk layout" {
		t.Fatalf("unexpected save or broadcast: %v / %+v", ack.RequestID, record)
	}

	send(t, studio, "profile.update", "stale", stale)
	requireErrorCode(t, readType(t, studio, "error"), "conflict")
	send(t, device, "profile.update", "unauthorized", record)
	requireErrorCode(t, readType(t, device, "error"), "forbidden")
	send(t, studio, "action.execute", "wrong-role", map[string]string{"id": "demo.ping"})
	requireErrorCode(t, readType(t, studio, "error"), "forbidden")
	send(t, device, "action.execute", "arbitrary", map[string]string{"id": "demo.ping", "command": "ignored"})
	requireErrorCode(t, readType(t, device, "error"), "invalid_payload")
	send(t, device, "action.execute", "unknown", map[string]string{"id": "shell"})
	requireErrorCode(t, readType(t, device, "error"), "action_not_allowed")

	telemetry := readType(t, device, "telemetry.snapshot")
	var sample Telemetry
	if err := json.Unmarshal(telemetry.Payload, &sample); err != nil || sample.Mode != "mock" {
		t.Fatalf("invalid telemetry: %s", telemetry.Payload)
	}
	for _, key := range []string{
		"cpu.percent", "ram.percent", "gpu.percent", "gpu.vram.percent",
		"cpu.logical.0.0.percent", "cpu.logical.0.1.percent", "cpu.frequency.mhz",
		"ram.total.gib", "ram.used.gib", "ram.available.gib",
		"disk.system.total.gib", "disk.system.free.gib", "disk.system.read.mibps", "disk.system.write.mibps",
		"network.recv.mibps", "network.send.mibps", "network.link",
		"system.uptime.min", "system.power.state", "system.battery.percent",
		cpuTemperature, cpuPackagePower, amdTemperature, amdHotSpot, amdFrequency, amdPackagePower, amdFan,
		storageTemperature, systemDiskTemperature,
	} {
		if metric := sample.Metrics[key]; metric.Status != "ok" || metric.Value == nil {
			t.Fatalf("missing mock metric %s: %s", key, telemetry.Payload)
		}
	}
	send(t, device, "action.execute", "action-once", map[string]string{"id": "demo.ping"})
	first := readType(t, device, "action.completed")
	if first.RequestID != "action-once" {
		t.Fatalf("uncorrelated action: %v", first)
	}
	device.Close()
	device = dial(t, server, server.URL)
	send(t, device, "auth", "reconnect", map[string]string{"token": token})
	readType(t, device, "auth")
	send(t, device, "action.execute", "action-once", map[string]string{"id": "demo.ping"})
	second := readType(t, device, "action.completed")
	if second.Timestamp != first.Timestamp || string(second.Payload) != string(first.Payload) {
		t.Fatal("replay ran action again")
	}

	loaded, err := OpenStore(path)
	if err != nil || loaded.Snapshot().Profile.Title != "Desk layout" {
		t.Fatalf("profile lost after reopening: %v", err)
	}
}

func TestBrowserOriginAndHostAreBound(t *testing.T) {
	server, _, _ := startTestBridge(t)
	address := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	for _, origin := range []string{"", "https://example.net"} {
		w, response, err := websocket.DefaultDialer.Dial(address, http.Header{"Origin": {origin}})
		if w != nil {
			w.Close()
		}
		if err == nil || response == nil || response.StatusCode != http.StatusForbidden {
			t.Fatalf("accepted origin %q: %v", origin, err)
		}
		response.Body.Close()
	}
	req, _ := http.NewRequest("GET", server.URL+"/studio", nil)
	req.Host = "example.net"
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("accepted foreign Host: %d", response.StatusCode)
	}
}

func TestDesktopShellRecognizesBridgePages(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	const address = "127.0.0.1:47322"
	files := fstest.MapFS{"index.html": {Data: []byte("<title>Pocket Studio</title>")}}
	handler, _, err := New(address, store, MockHost{}, files)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/studio", "/simulator", "/missing"} {
		writer := httptest.NewRecorder()
		handler.ServeHTTP(writer, httptest.NewRequest(http.MethodHead, "http://"+address+route, nil))
		header := writer.Header().Get("X-Pocket32-UI")
		if route == "/missing" {
			if writer.Code != http.StatusNotFound || header != "" {
				t.Fatalf("%s returned %d and marker %q", route, writer.Code, header)
			}
		} else if writer.Code != http.StatusOK || header != "1" || writer.Body.Len() != 0 {
			t.Fatalf("%s returned %d, marker %q, body %q", route, writer.Code, header, writer.Body.String())
		}
	}
}

func startTestBridge(t *testing.T) (*httptest.Server, Codes, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profile.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	core, codes, err := New(server.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = core
	server.Start()
	t.Cleanup(server.Close)
	return server, codes, path
}

func dial(t *testing.T, server *httptest.Server, origin string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", http.Header{"Origin": {origin}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	readType(t, conn, "hello")
	return conn
}

func pair(t *testing.T, server *httptest.Server, role, code string) (*websocket.Conn, string) {
	t.Helper()
	conn := dial(t, server, server.URL)
	send(t, conn, "pair.request", "pair", map[string]string{"role": role, "code": code})
	var payload struct{ Token string }
	if err := json.Unmarshal(readType(t, conn, "pair.response").Payload, &payload); err != nil || payload.Token == "" {
		t.Fatalf("no pairing token: %v", err)
	}
	return conn, payload.Token
}

func send(t *testing.T, conn *websocket.Conn, kind, id string, payload any) {
	t.Helper()
	if err := conn.WriteJSON(protocol.NewMessage(kind, id, payload)); err != nil {
		t.Fatal(err)
	}
}

func readType(t *testing.T, conn *websocket.Conn, kind string) protocol.Message {
	t.Helper()
	for {
		var candidate protocol.Message
		if err := conn.ReadJSON(&candidate); err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		if candidate.Type == kind {
			return candidate
		}
	}
}

func requireErrorCode(t *testing.T, m protocol.Message, code string) {
	t.Helper()
	var found struct{ Code string }
	if json.Unmarshal(m.Payload, &found) != nil || found.Code != code {
		t.Fatalf("wanted %s, got %s", code, m.Payload)
	}
}

func TestStoreRejectsRecordThatCannotBeReopened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	p := protocol.DefaultProfile()
	// The incoming JSON can contain literal ampersands, which the standard
	// encoder escapes to six bytes each when it persists or sends a snapshot.
	p.Pages = make([]protocol.Page, 12)
	for i := range p.Pages {
		page := protocol.Page{ID: fmt.Sprintf("p%d", i), Title: "Page", Widgets: make([]protocol.Widget, 32)}
		for j := range page.Widgets {
			page.Widgets[j] = protocol.Widget{ID: fmt.Sprintf("w%d", j), Kind: "text", Label: strings.Repeat("&", 80), W: 48, H: 40}
		}
		p.Pages[i] = page
	}
	if err := protocol.Validate(p); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(Record{Revision: 1, Profile: p}); err == nil {
		t.Fatal("accepted record larger than the reload limit")
	}
	reopened, err := OpenStore(path)
	if err != nil || reopened.Snapshot().Revision != 1 {
		t.Fatalf("rejected update changed persisted state: %v", err)
	}
}
