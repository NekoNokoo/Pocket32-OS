package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/bridge/internal/bridge"
	"pocket32.local/pocket32/protocol"
)

func TestDeviceListenerRequiresExplicitIPAddressAndTLS(t *testing.T) {
	for _, options := range []deviceOptions{
		{listen: "0.0.0.0:12", cert: "server.pem", key: "key.pem"},
		{listen: "localhost:12", cert: "server.pem", key: "key.pem"},
		{listen: "127.0.0.1:12", cert: "server.pem"},
		{listen: "127.0.0.1:invalid", cert: "server.pem", key: "key.pem"},
		{allowed: []string{"demo.ping"}},
		{update: "patch.p32u"},
		{profileSwitching: true},
	} {
		if _, err := options.address(); err == nil {
			t.Fatalf("unsafe options accepted: %+v", options)
		}
	}
	if addr, err := (deviceOptions{}).address(); addr != "" || err != nil {
		t.Fatalf("default must be disabled: %q %v", addr, err)
	}
}

func TestDeviceListenerUsesOnlyTLSAndLocalAdministration(t *testing.T) {
	root := t.TempDir()
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	pair := fixture.TLS.Certificates[0]
	pemKey, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, key := filepath.Join(root, "test-cert.pem"), filepath.Join(root, "test-key.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pemKey}), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := bridge.OpenStore(filepath.Join(root, "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	server, _, err := bridge.New("127.0.0.1:47322", store, bridge.MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	options := deviceOptions{listen: "127.0.0.1:0", cert: cert, key: key}
	service, err := options.open(server)
	if err != nil {
		t.Fatal(err)
	}
	defer service.listener.Close()
	if service.api.TLSConfig.MinVersion != tls.VersionTLS12 || !strings.HasPrefix(service.url(), "wss://127.0.0.1:") {
		t.Fatal("service must advertise its actual TLS endpoint")
	}
	if _, err := (deviceOptions{listen: "127.0.0.2:0", cert: cert, key: key}).open(server); err == nil {
		t.Fatal("certificate without matching IP SAN accepted")
	}
	ctx := context.Background()
	err = service.run(ctx, func(ctx context.Context) error {
		roots := x509.NewCertPool()
		roots.AddCert(fixture.Certificate())
		dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: roots}}
		conn, _, err := dialer.DialContext(ctx, service.url(), nil)
		if err != nil {
			return err
		}
		defer conn.Close()
		var hello protocol.Message
		if err := conn.ReadJSON(&hello); err != nil {
			return err
		}
		if hello.Type != "hello" {
			t.Errorf("expected hello, got %q", hello.Type)
		}
		var output bytes.Buffer
		deviceConsole(strings.NewReader("wrong\nnew-device-code\nrevoke-device\n"), &output, func() *deviceService { return service })
		if !strings.Contains(output.String(), "LAN_DEVICE_CODE=") || !strings.Contains(output.String(), "LAN_DEVICE_REVOKED") {
			t.Error("local console did not expose pairing and revocation controls")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeviceListenerLimitsConnectionsBeforeTLS(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	bounded := &deviceListener{Listener: listener, slots: make(chan struct{}, 1)}
	next := make(chan net.Conn, 1)
	accept := func() {
		conn, _ := bounded.Accept()
		next <- conn
	}
	dial := func() net.Conn {
		t.Helper()
		conn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	go accept()
	_ = dial()
	first := <-next
	if first == nil {
		t.Fatal("first connection was refused")
	}
	defer first.Close()
	go accept()
	overflow := dial()
	_ = overflow.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := overflow.Read(make([]byte, 1)); err == nil {
		t.Fatal("unbounded pre-TLS connection")
	} else if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		t.Fatal("overflow connection was left open")
	}
	_ = first.Close()
	_ = dial()
	select {
	case conn := <-next:
		if conn == nil {
			t.Fatal("released slot was not reusable")
		}
		_ = conn.Close()
	case <-time.After(time.Second):
		t.Fatal("released slot was not reusable")
	}
}
