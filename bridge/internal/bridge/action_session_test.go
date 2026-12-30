package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

type blockingTestHost struct {
	MockHost
	calls   chan string
	release chan struct{}
}

func (h blockingTestHost) Allows(id string) bool { return id == "other" || h.MockHost.Allows(id) }

func (h blockingTestHost) Execute(id string) (ActionResult, error) {
	h.calls <- id
	<-h.release
	return ActionResult{}, errors.New("private file C:\\Pocket\\secrets.ps1")
}

func TestStudioAloneReceivesPublicCatalog(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	if first := nextTestFrame(t, studio); first.Type != "profile.snapshot" {
		t.Fatalf("expected profile before catalog: %s", first.Type)
	}
	next := nextTestFrame(t, studio)
	if next.Type != "action.catalog" ||
		string(next.Payload) != `{"actions":[{"id":"demo.ping","label":"Проверка связи","kind":"diagnostic"}]}` {
		t.Fatalf("expected public diagnostic catalog: %s %s", next.Type, next.Payload)
	}
	device, _ := pair(t, server, "device", codes.Device)
	readType(t, device, "profile.snapshot")
	if first := nextTestFrame(t, device); first.Type != "telemetry.snapshot" {
		t.Fatalf("device received unexpected initial message: %s", first.Type)
	}
}

func TestRunningActionKeepsDeviceResponsiveAcrossReconnect(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	host := blockingTestHost{calls: make(chan string, 3), release: make(chan struct{})}
	released := false
	defer func() {
		if !released {
			close(host.release)
		}
	}()
	server := httptest.NewUnstartedServer(nil)
	core, codes, err := New(server.Listener.Addr().String(), store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = core
	server.Start()
	t.Cleanup(server.Close)

	device, token := pair(t, server, "device", codes.Device)
	send(t, device, "action.execute", "not-on-profile", map[string]string{"id": "other"})
	requireErrorCode(t, readType(t, device, "error"), "action_not_allowed")
	send(t, device, "action.execute", "run-once", map[string]string{"id": "demo.ping"})
	started := readType(t, device, "action.started")
	if started.RequestID != "run-once" || string(started.Payload) != `{"id":"demo.ping"}` {
		t.Fatalf("unexpected progress: %+v", started)
	}
	select {
	case <-host.calls:
	case <-time.After(time.Second):
		t.Fatal("action did not start in background")
	}
	send(t, device, "heartbeat", "still-alive", struct{}{})
	if heartbeat := readType(t, device, "heartbeat"); heartbeat.RequestID != "still-alive" {
		t.Fatalf("unexpected heartbeat: %+v", heartbeat)
	}
	readType(t, device, "telemetry.snapshot")
	device.Close()

	device = dial(t, server, server.URL)
	send(t, device, "auth", "reconnect", map[string]string{"token": token})
	readType(t, device, "auth")
	send(t, device, "action.execute", "run-once", map[string]string{"id": "demo.ping"})
	readType(t, device, "action.started")
	send(t, device, "action.execute", "run-once", map[string]string{"id": "other"})
	requireErrorCode(t, readType(t, device, "error"), "request_reused")

	close(host.release)
	released = true
	result := readType(t, device, "action.failed")
	if result.RequestID != "run-once" || strings.Contains(string(result.Payload), "private") {
		t.Fatalf("unexpected failure: %+v", result)
	}
	send(t, device, "action.execute", "run-once", map[string]string{"id": "demo.ping"})
	replay := readType(t, device, "action.failed")
	if replay.Timestamp != result.Timestamp {
		t.Fatalf("replay returned a different result: %+v", replay)
	}
	select {
	case <-host.calls:
		t.Fatal("action was executed again")
	default:
	}
}

func TestPreviewRequiresStudioAndExactPayload(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	valid := json.RawMessage(`{"id":"demo.ping","revision":1}`)
	send(t, device, "action.preview", "device-preview", valid)
	requireErrorCode(t, readType(t, device, "error"), "forbidden")
	send(t, studio, "action.execute", "studio-execute", map[string]string{"id": "demo.ping"})
	requireErrorCode(t, readType(t, studio, "error"), "forbidden")
	send(t, device, "action.execute", "device-revision", valid)
	requireErrorCode(t, readType(t, device, "error"), "invalid_payload")
	for _, payload := range []string{
		`{"id":"demo.ping"}`,
		`{"id":"demo.ping","revision":0}`,
		`{"id":"demo.ping","revision":1.5}`,
		`{"id":"demo.ping","revision":9007199254740992}`,
		`{"id":"demo.ping","revision":1,"args":[]}`,
		`{"id":"demo.ping","Revision":1}`,
		`{"revision":1}`,
	} {
		send(t, studio, "action.preview", "invalid-preview", json.RawMessage(payload))
		requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
	}
}

func TestPreviewChecksCurrentPublishedProfileAndHostAllowlist(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	profile := protocol.Profile{
		Version: 1, ID: "other", Title: "Other", Orientation: "portrait", RefreshMS: 1000,
		Pages: []protocol.Page{{ID: "home", Title: "Home", Widgets: []protocol.Widget{
			{ID: "custom", Kind: "action", Label: "Custom", W: 48, H: 40, Target: "other.action"},
		}}},
	}
	send(t, studio, "profile.update", "publish-other", Record{Revision: 1, Profile: profile})
	readType(t, studio, "profile.saved")
	for _, test := range []struct {
		id       string
		revision int
		code     string
	}{
		{"demo.ping", 1, "conflict"},
		{"demo.ping", 2, "action_not_allowed"},
		{"other.action", 2, "action_not_allowed"},
	} {
		send(t, studio, "action.preview", "rejected-preview", map[string]any{"id": test.id, "revision": test.revision})
		requireErrorCode(t, readType(t, studio, "error"), test.code)
	}
}

func TestPreviewDeliversTerminalResultAndReplaysInItsOwnNamespace(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, token := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	payload := map[string]any{"id": "demo.ping", "revision": 1}
	send(t, studio, "action.preview", "shared-id", payload)
	readType(t, studio, "profile.snapshot")
	readType(t, studio, "action.catalog")
	readType(t, studio, "telemetry.snapshot")
	started := nextTestFrame(t, studio)
	if started.Type != "action.started" || started.RequestID != "shared-id" || string(started.Payload) != `{"id":"demo.ping"}` {
		t.Fatalf("unexpected preview start: %+v", started)
	}
	result := readType(t, studio, "action.completed")
	if result.RequestID != "shared-id" {
		t.Fatalf("unexpected preview result: %+v", result)
	}
	if err := studio.Close(); err != nil {
		t.Fatal(err)
	}
	studio = dial(t, server, server.URL)
	send(t, studio, "auth", "reconnect", map[string]string{"token": token})
	readType(t, studio, "auth")
	send(t, studio, "action.preview", "shared-id", payload)
	replay := readType(t, studio, "action.completed")
	if replay.Timestamp != result.Timestamp || string(replay.Payload) != string(result.Payload) {
		t.Fatalf("preview replay returned a different result: %+v", replay)
	}
	send(t, studio, "action.preview", "shared-id", map[string]any{"id": "demo.ping", "revision": 2})
	requireErrorCode(t, readType(t, studio, "error"), "request_reused")

	// Wait for the shared throttle window before checking request ID isolation.
	time.Sleep(200 * time.Millisecond)
	send(t, device, "action.execute", "shared-id", map[string]string{"id": "demo.ping"})
	deviceResult := readType(t, device, "action.completed")
	if deviceResult.RequestID != "shared-id" || deviceResult.Timestamp == result.Timestamp {
		t.Fatalf("unexpected device result: %+v", deviceResult)
	}
}

func TestPreviewAndDeviceShareTheRunningActionLimit(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	host := blockingTestHost{calls: make(chan string, maxRunningActions), release: make(chan struct{})}
	defer close(host.release)
	server := httptest.NewUnstartedServer(nil)
	core, codes, err := New(server.Listener.Addr().String(), store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = core
	server.Start()
	t.Cleanup(server.Close)

	studio, _ := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	for i := range maxRunningActions {
		requestID := fmt.Sprintf("hold-%d", i)
		if i%2 == 0 {
			send(t, studio, "action.preview", requestID, map[string]any{"id": "demo.ping", "revision": 1})
			readType(t, studio, "action.started")
		} else {
			send(t, device, "action.execute", requestID, map[string]string{"id": "demo.ping"})
			readType(t, device, "action.started")
		}
		// Leave the admitted task running past the launch cooldown.
		time.Sleep(200 * time.Millisecond)
	}
	send(t, device, "action.execute", "over-device", map[string]string{"id": "demo.ping"})
	requireErrorCode(t, readType(t, device, "error"), "action_busy")
	send(t, studio, "action.preview", "over-studio", map[string]any{"id": "demo.ping", "revision": 1})
	requireErrorCode(t, readType(t, studio, "error"), "action_busy")
}

func nextTestFrame(t *testing.T, conn *websocket.Conn) protocol.Message {
	t.Helper()
	var candidate protocol.Message
	if err := conn.ReadJSON(&candidate); err != nil {
		t.Fatal(err)
	}
	return candidate
}
