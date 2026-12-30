package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/bridge/internal/bridge"
	"pocket32.local/pocket32/protocol"
	"pocket32.local/pocket32/relay"
)

func TestRelayOnlyUsesDedicatedLoopbackEndpoint(t *testing.T) {
	remote := relayOptions{control: "relay.example:47400", public: "192.0.2.1:47410", host: "desk", key: "route.key"}
	for _, options := range []deviceOptions{
		{relay: remote},
		{listen: "192.168.1.8:47410", cert: "cert.pem", key: "key.pem", relay: remote},
		{listen: "127.0.0.1:0", cert: "cert.pem", key: "key.pem", advertise: true, relay: remote},
		{listen: "127.0.0.1:0", cert: "cert.pem", key: "key.pem", relay: relayOptions{public: remote.public}},
	} {
		if _, err := options.address(); err == nil {
			t.Errorf("unsafe Relay options accepted: %+v", options)
		}
	}
	options := deviceOptions{listen: "127.0.0.1:0", cert: "cert.pem", key: "key.pem", relay: remote}
	if addr, err := options.address(); addr != options.listen || err != nil {
		t.Fatalf("valid Relay options rejected: %q %v", addr, err)
	}
}

func TestRelayDeviceWSSUsesEndToEndBridgeTLS(t *testing.T) {
	control, controlPEM, _ := newRelayTestIdentity(t, 1)
	identity, certPath, keyPath := newRelayTestIdentity(t, 2)
	routeKey := strings.Repeat("a", 64)
	keyFile := filepath.Join(t.TempDir(), "route.key")
	if err := os.WriteFile(keyFile, []byte(routeKey+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hub, err := relay.Listen(relay.Config{Control: "127.0.0.1:0", Hosts: []relay.Route{
		{ID: "desk", Listen: "127.0.0.1:0", KeyHash: fmt.Sprintf("%x", sha256.Sum256([]byte(routeKey)))},
	}}, control)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	hubDone := make(chan error, 1)
	go func() { hubDone <- hub.Serve(ctx) }()
	defer func() {
		cancel()
		if err := <-hubDone; err != nil {
			t.Error(err)
		}
	}()

	path := filepath.Join(t.TempDir(), "profile.json")
	store, err := bridge.OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	core, _, err := bridge.New("127.0.0.1:47322", store, bridge.MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	options := deviceOptions{
		listen: "127.0.0.1:0", cert: certPath, key: keyPath, allowed: []string{"demo.ping"},
		relay: relayOptions{control: hub.ControlAddr(), public: hub.DeviceAddr("desk"), host: "desk", key: keyFile, ca: controlPEM},
	}
	service, err := options.open(core)
	if err != nil {
		t.Fatal(err)
	}
	if service.url() != "wss://"+hub.DeviceAddr("desk")+"/ws" || service.listener.Addr().String() == hub.DeviceAddr("desk") {
		t.Fatal("published device address must be the Relay route, while Bridge listens on loopback")
	}

	dial := func(ctx context.Context, identity tls.Certificate) (*websocket.Conn, error) {
		cert, err := x509.ParseCertificate(identity.Certificate[0])
		if err != nil {
			return nil, err
		}
		roots := x509.NewCertPool()
		roots.AddCert(cert)
		dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			HandshakeTimeout: 4 * time.Second}
		conn, response, err := dialer.DialContext(ctx, service.url(), nil)
		if err != nil && response != nil {
			_ = response.Body.Close()
		}
		return conn, err
	}

	err = service.run(ctx, func(ctx context.Context) error {
		conn, err := dial(ctx, identity)
		if err != nil {
			return err
		}
		defer conn.Close()
		if !conn.UnderlyingConn().(*tls.Conn).ConnectionState().PeerCertificates[0].SerialNumber.IsInt64() ||
			conn.UnderlyingConn().(*tls.Conn).ConnectionState().PeerCertificates[0].SerialNumber.Int64() != 2 {
			return errors.New("peer certificate must belong to Bridge")
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		readRelayTestMessage(t, conn, "hello")
		if err := conn.WriteJSON(protocol.NewMessage("pair.request", "pair", map[string]string{"role": "device", "code": service.code})); err != nil {
			return err
		}
		response := readRelayTestMessage(t, conn, "pair.response")
		body, err := protocol.Decode[struct {
			Role  string `json:"role"`
			Token string `json:"token"`
		}](response.Payload)
		if err != nil || body.Role != "device" || body.Token == "" {
			return errors.New("device was not paired end to end")
		}
		action := protocol.NewMessage("action.execute", "once", map[string]string{"id": "demo.ping"})
		if err := conn.WriteJSON(action); err != nil {
			return err
		}
		readRelayTestMessage(t, conn, "action.started")
		readRelayTestMessage(t, conn, "action.completed")
		conn.Close()
		conn, err = dial(ctx, identity)
		if err != nil {
			return err
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		readRelayTestMessage(t, conn, "hello")
		if err := conn.WriteJSON(protocol.NewMessage("auth", "resume", map[string]string{"token": body.Token})); err != nil {
			return err
		}
		readRelayTestMessage(t, conn, "auth")
		if err := conn.WriteJSON(action); err != nil {
			return err
		}
		readRelayTestMessage(t, conn, "action.completed")
		audit, err := os.ReadFile(path + ".audit.jsonl")
		if err != nil || strings.Count(string(audit), "\n") != 2 {
			return errors.New("resumed connection must not execute the same action twice")
		}
		wrong, err := dial(ctx, control)
		if wrong != nil {
			wrong.Close()
		}
		var untrusted x509.UnknownAuthorityError
		if !errors.As(err, &untrusted) {
			return fmt.Errorf("device must reject the Relay control identity: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readRelayTestMessage(t *testing.T, conn *websocket.Conn, wanted string) protocol.Message {
	t.Helper()
	for range 16 {
		var message protocol.Message
		if err := conn.ReadJSON(&message); err != nil {
			t.Fatalf("waiting for %s: %v", wanted, err)
		}
		if message.Type == wanted {
			return message
		}
		if message.Type == "error" {
			t.Fatalf("waiting for %s: %s", wanted, message.Payload)
		}
	}
	t.Fatalf("missing %s", wanted)
	return protocol.Message{}
}

func newRelayTestIdentity(t *testing.T, serial int64) (tls.Certificate, string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(serial), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	rawKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "test-cert.pem"), filepath.Join(dir, "test-key.pem")
	for path, data := range map[string][]byte{
		certPath: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		keyPath:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rawKey}),
	} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, certPath, keyPath
}
