package bridge

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

func TestDeviceLANWSSSeparatesRolesAndRevokes(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewUnstartedServer(nil)
	s, localCodes, err := New(local.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	local.Config.Handler = s
	local.Start()
	defer local.Close()

	remote := httptest.NewUnstartedServer(nil)
	device, code, err := s.NewDeviceEndpoint(remote.Listener.Addr().String(), []string{"demo.ping"})
	if err != nil {
		t.Fatal(err)
	}
	remote.Config.Handler = device
	remote.TLS = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
	remote.StartTLS()
	defer remote.Close()
	defer device.Revoke()

	roots := x509.NewCertPool()
	roots.AddCert(remote.Certificate())
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, HandshakeTimeout: time.Second}
	endpoint := "wss" + strings.TrimPrefix(remote.URL, "https") + "/ws"

	assertWrongHandshake := func(dialer websocket.Dialer, target string, headers http.Header, status int) {
		t.Helper()
		conn, response, err := dialer.Dial(target, headers)
		if conn != nil {
			_ = conn.Close()
		}
		if err == nil || (status != 0 && (response == nil || response.StatusCode != status)) {
			t.Fatalf("unexpected handshake result: %v", err)
		}
		if response != nil {
			_ = response.Body.Close()
		}
	}
	assertWrongHandshake(websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: x509.NewCertPool()}}, endpoint, nil, 0)
	assertWrongHandshake(dialer, endpoint, http.Header{"Origin": {local.URL}}, http.StatusForbidden)
	assertWrongHandshake(dialer, endpoint, http.Header{"Origin": {""}}, http.StatusForbidden)
	assertWrongHandshake(dialer, endpoint, http.Header{"Host": {"example.test"}}, http.StatusForbidden)
	assertWrongHandshake(dialer, strings.TrimSuffix(endpoint, "/ws")+"/studio", nil, http.StatusNotFound)
	assertWrongHandshake(dialer, endpoint+"?token=example", nil, http.StatusNotFound)
	assertWrongHandshake(websocket.Dialer{}, "ws"+strings.TrimPrefix(remote.URL, "https")+"/ws", nil, 0)

	socket := func() *websocket.Conn {
		t.Helper()
		conn, _, err := dialer.Dial(endpoint, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		expectLANMessage(t, conn, "hello", "")
		return conn
	}
	send := func(conn *websocket.Conn, kind, requestID string, payload any) {
		t.Helper()
		if err := conn.WriteJSON(protocol.NewMessage(kind, requestID, payload)); err != nil {
			t.Fatal(err)
		}
	}
	fail := func(conn *websocket.Conn, requestID, code string) {
		t.Helper()
		msg := expectLANMessage(t, conn, "error", requestID)
		if !strings.Contains(string(msg.Payload), `"code":"`+code+`"`) {
			t.Fatalf("wanted %s, got %s", code, msg.Payload)
		}
	}

	for _, attempt := range []map[string]string{
		{"role": "studio", "code": code},
		{"role": "device", "code": localCodes.Device},
	} {
		conn := socket()
		send(conn, "pair.request", "pair.bad", attempt)
		fail(conn, "pair.bad", "auth_failed")
	}

	localConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(local.URL, "http")+"/ws", http.Header{"Origin": {local.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer localConn.Close()
	_ = localConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	expectLANMessage(t, localConn, "hello", "")
	send(localConn, "pair.request", "pair.local", map[string]string{"role": "studio", "code": localCodes.Studio})
	localToken := lanToken(t, expectLANMessage(t, localConn, "pair.response", "pair.local"))
	conn := socket()
	send(conn, "auth", "auth.local-token", map[string]string{"token": localToken})
	fail(conn, "auth.local-token", "auth_failed")

	conn = socket()
	send(conn, "pair.request", "pair.device", map[string]string{"role": "device", "code": code})
	token := lanToken(t, expectLANMessage(t, conn, "pair.response", "pair.device"))
	expectLANMessage(t, conn, "profile.snapshot", "")
	expectLaunchers(t, conn, 1, "demo.ping")
	expectLANMessage(t, conn, "telemetry.snapshot", "")
	send(conn, "profile.update", "blocked", struct{}{})
	fail(conn, "blocked", "forbidden")
	send(conn, "heartbeat", "heartbeat-1", struct{}{})
	expectLANMessage(t, conn, "heartbeat", "heartbeat-1")

	record := s.store.Snapshot()
	record.Profile.Title = "Updated over local Studio"
	send(localConn, "profile.update", "published", record)
	expectLANMessage(t, localConn, "profile.saved", "published")
	msg := expectLANMessage(t, conn, "profile.snapshot", "")
	if !strings.Contains(string(msg.Payload), "Updated over local Studio") {
		t.Fatal("new published profile missing from device")
	}

	send(conn, "action.execute", "one", map[string]string{"id": "demo.ping"})
	expectLANMessage(t, conn, "action.started", "one")
	expectLANMessage(t, conn, "action.completed", "one")
	_ = conn.Close()

	conn = socket()
	send(conn, "auth", "reconnect", map[string]string{"token": token})
	expectLANMessage(t, conn, "auth", "reconnect")
	send(conn, "action.execute", "one", map[string]string{"id": "demo.ping"})
	expectLANMessage(t, conn, "action.completed", "one")
	audited, _ := readAuditEvents(t, store.path+".audit.jsonl")
	if len(audited) != 2 || audited[0].Source != "lan" || audited[1].Source != "lan" ||
		audited[0].Attempt != audited[1].Attempt {
		t.Fatalf("LAN audit should correlate a single execution after replay: %+v", audited)
	}

	device.Revoke()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
				t.Fatal("revocation left the socket open")
			}
			if websocket.IsUnexpectedCloseError(err, websocket.CloseAbnormalClosure, websocket.CloseNormalClosure) {
				t.Fatal(err)
			}
			break
		}
	}
	conn = socket()
	send(conn, "auth", "revoked", map[string]string{"token": token})
	fail(conn, "revoked", "auth_failed")
	conn = socket()
	send(conn, "pair.request", "used", map[string]string{"role": "device", "code": code})
	fail(conn, "used", "auth_failed")
	send(localConn, "heartbeat", "studio-alive", struct{}{})
	expectLANMessage(t, localConn, "heartbeat", "studio-alive")
	newCode, err := device.RenewCode()
	if err != nil {
		t.Fatal(err)
	}
	conn = socket()
	send(conn, "pair.request", "pair.again", map[string]string{"role": "device", "code": newCode})
	expectLANMessage(t, conn, "pair.response", "pair.again")
	time.Sleep(210 * time.Millisecond) // The independent request still observes the global action interval.
	send(conn, "action.execute", "one", map[string]string{"id": "demo.ping"})
	expectLANMessage(t, conn, "action.started", "one")
	expectLANMessage(t, conn, "action.completed", "one")

}

type criticalCatalog struct{ MockHost }

func (criticalCatalog) Catalog() []ActionInfo {
	return []ActionInfo{{ID: "script.local", Kind: "script"}, {ID: "macro.local", Kind: "macro"}, {ID: "link.local", Kind: "link"}}
}

func (criticalCatalog) Allows(string) bool { return true }

func TestSavedDeviceLANSkipsUnavailableActions(t *testing.T) {
	core := &Server{host: criticalCatalog{}}
	device, _, err := core.NewDeviceEndpointWithOptions("127.0.0.1:47323", DeviceEndpointOptions{
		Actions: []string{"script.local", "macro.local", "link.local", "removed.action"}, SkipUnavailableActions: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	if len(device.allowed) != 0 {
		t.Fatal("saved list admitted a restricted or unavailable action")
	}
}

func TestDeviceLANPolicyRequiresLocalConfirmationForCriticalKinds(t *testing.T) {
	s := &Server{host: criticalCatalog{}}
	for _, id := range []string{"script.local", "macro.local", "link.local"} {
		if _, _, err := s.NewDeviceEndpoint("127.0.0.1:47323", []string{id}); err == nil {
			t.Fatalf("%s was allowed without local execution confirmation", id)
		}
	}
}

func TestDeviceLANPolicyDoesNotGrantCatalogActionsByDefault(t *testing.T) {
	s := &Server{host: MockHost{}}
	device, _, err := s.NewDeviceEndpoint("127.0.0.1:47323", nil)
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := device.handle(credential{role: "device"}, protocol.NewMessage("action.execute", "blocked", map[string]string{"id": "demo.ping"}))
	if msg.Type != "error" || !strings.Contains(string(msg.Payload), "action_not_allowed") {
		t.Fatalf("expected deny by default: %+v", msg)
	}
	if _, _, err := s.NewDeviceEndpoint("127.0.0.1:47323", []string{"missing"}); err == nil {
		t.Fatal("unknown actions must fail at configuration")
	}
}

func expectLANMessage(t *testing.T, conn *websocket.Conn, kind, request string) protocol.Message {
	t.Helper()
	for range 12 {
		var msg protocol.Message
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		if msg.Type == kind && msg.RequestID == request {
			return msg
		}
		if msg.Type == "error" {
			t.Fatalf("waiting for %s: %s", kind, msg.Payload)
		}
	}
	t.Fatalf("missing %s", kind)
	return protocol.Message{}
}

func lanToken(t *testing.T, message protocol.Message) string {
	t.Helper()
	payload, err := protocol.Decode[struct {
		Role  string `json:"role"`
		Token string `json:"token"`
	}](message.Payload)
	if err != nil || len(payload.Token) != 64 {
		t.Fatal("missing token")
	}
	return payload.Token
}
