package bridge

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

func TestLANPairingSurvivesRestartAndRevocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	fingerprint := sha256.Sum256([]byte("test TLS certificate"))
	open := func(fingerprint [sha256.Size]byte) (*DeviceEndpoint, string, func() (*websocket.Conn, string), func()) {
		t.Helper()
		store, err := OpenStore(path)
		if err != nil {
			t.Fatal(err)
		}
		core, _, err := New("127.0.0.1:47322", store, MockHost{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		remote := httptest.NewUnstartedServer(nil)
		endpoint, code, err := core.NewDeviceEndpointWithOptions(remote.Listener.Addr().String(), DeviceEndpointOptions{
			Actions: []string{"demo.ping"}, CertificateFingerprint: fingerprint,
		})
		if err != nil {
			remote.Close()
			t.Fatal(err)
		}
		remote.Config.Handler = endpoint
		remote.StartTLS()
		stop := func() {
			if err := endpoint.Close(); err != nil {
				t.Error(err)
			}
			remote.Close()
		}
		t.Cleanup(stop)
		roots := x509.NewCertPool()
		roots.AddCert(remote.Certificate())
		dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: roots}, HandshakeTimeout: time.Second}
		connect := func() (*websocket.Conn, string) {
			t.Helper()
			socket, _, err := dialer.Dial("wss"+strings.TrimPrefix(remote.URL, "https")+"/ws", nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = socket.Close() })
			_ = socket.SetReadDeadline(time.Now().Add(4 * time.Second))
			hello := expectLANMessage(t, socket, "hello", "")
			info, err := protocol.Decode[protocol.Hello](hello.Payload)
			if err != nil || len(info.ActionEpoch) != 32 {
				t.Fatalf("missing LAN action epoch: %v", err)
			}
			return socket, info.ActionEpoch
		}
		return endpoint, code, connect, stop
	}

	first, code, connect, stop := open(fingerprint)
	socket, epoch := connect()
	send(t, socket, "pair.request", "pair", map[string]string{"role": "device", "code": code, "actionEpoch": epoch})
	token := lanToken(t, expectLANMessage(t, socket, "pair.response", "pair"))
	attempt := protocol.NewMessage("action.execute", "before.restart", map[string]string{"id": "demo.ping", "actionEpoch": epoch})
	if err := socket.WriteJSON(attempt); err != nil {
		t.Fatal(err)
	}
	expectLANMessage(t, socket, "action.completed", "before.restart")
	data, err := os.ReadFile(path + ".lan-pairing.json")
	if err != nil || strings.Contains(string(data), token) {
		t.Fatalf("missing safe persistent pairing record: %v", err)
	}
	other, _, err := New("127.0.0.1:47322", first.bridge.store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := other.NewDeviceEndpointWithOptions("127.0.0.1:47323", DeviceEndpointOptions{
		CertificateFingerprint: fingerprint,
	}); err == nil {
		t.Fatal("two listeners opened the same pairing store")
	}
	stop()

	second, _, connect, stop := open(fingerprint)
	socket, newEpoch := connect()
	if newEpoch == epoch {
		t.Fatal("action epoch reused across a restart")
	}
	send(t, socket, "auth", "restored", map[string]string{"token": token})
	expectLANMessage(t, socket, "auth", "restored")
	if err := socket.WriteJSON(attempt); err != nil {
		t.Fatal(err)
	}
	requireErrorCode(t, readType(t, socket, "error"), "action_epoch")
	send(t, socket, "action.execute", "after.restart", map[string]string{"id": "demo.ping", "actionEpoch": newEpoch})
	expectLANMessage(t, socket, "action.completed", "after.restart")
	if err := second.Revoke(); err != nil {
		t.Fatal(err)
	}
	stop()

	_, _, connect, _ = open(fingerprint)
	socket, _ = connect()
	send(t, socket, "auth", "revoked", map[string]string{"token": token})
	requireErrorCode(t, readType(t, socket, "error"), "auth_failed")
}

func TestPersistentPairingSurvivesWriteFailureAndRejectsChangedScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairing.json")
	p, err := restoreDevicePairing(path, "old-scope")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.close() })
	code := "1234abcdef00"
	p.resetCodes(map[string][sha256.Size]byte{"device": sha256.Sum256([]byte(code))})
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := p.claim("device", code, p.actionEpoch); ok {
		t.Fatal("returned a token without saving its hash")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	token, client, ok := p.claim("device", code, p.actionEpoch)
	if !ok {
		t.Fatal("write failure consumed a valid pairing code")
	}
	saved := path + ".saved"
	if err := os.Rename(path, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.revokeAll(); err == nil {
		t.Fatal("announced a revocation that could not be saved")
	}
	select {
	case <-client.revoked:
		t.Fatal("failed revocation changed the live credentials")
	default:
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(saved, path); err != nil {
		t.Fatal(err)
	}
	if err := p.close(); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"new-scope", "old-scope"} {
		reopened, err := restoreDevicePairing(path, scope)
		if err != nil {
			t.Fatal(err)
		}
		_, authorized := reopened.authenticate(token)
		if err := reopened.close(); err != nil || authorized {
			t.Fatalf("restored invalid credentials in scope %q: %v", scope, err)
		}
	}
}
