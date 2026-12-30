package relay

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRelayIsolatesHostsAndPreservesBytes(t *testing.T) {
	cert, roots := relayTestTLS(t)
	first := strings.Repeat("1", 64)
	second := strings.Repeat("2", 64)
	s, err := Listen(Config{Control: "127.0.0.1:0", Hosts: []Route{
		{ID: "desk", Listen: "127.0.0.1:0", KeyHash: fmt.Sprintf("%x", sha256.Sum256([]byte(first)))},
		{ID: "office", Listen: "127.0.0.1:0", KeyHash: fmt.Sprintf("%x", sha256.Sum256([]byte(second)))},
	}}, cert)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-served:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(time.Second):
			t.Error("relay did not stop")
		}
	})

	wrong, err := tls.Dial("tcp", s.ControlAddr(), &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	_ = wrong.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(wrong, "P32R/1 desk "+second+"\n"); err != nil {
		t.Fatal(err)
	}
	reply, err := bufio.NewReader(wrong).ReadString('\n')
	wrong.Close()
	if err != nil || reply != "P32R/1 DENIED\n" {
		t.Fatalf("another host's key must be rejected: %q %v", reply, err)
	}
	if _, err := tls.Dial("tcp", s.ControlAddr(), &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}); err == nil {
		t.Fatal("untrusted relay certificate was accepted")
	}

	registered := make([]net.Conn, 0, poolSize)
	for range poolSize {
		conn, err := tls.Dial("tcp", s.ControlAddr(), &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		if _, err := io.WriteString(conn, "P32R/1 desk "+first+"\n"); err != nil {
			t.Fatal(err)
		}
		if reply, err := bufio.NewReader(conn).ReadString('\n'); err != nil || reply != waitMessage {
			t.Fatalf("expected an idle registration: %q %v", reply, err)
		}
		registered = append(registered, conn)
	}
	for _, conn := range registered {
		_ = conn.Close()
	}

	for _, target := range []struct{ id, key string }{{"desk", first}, {"office", second}} {
		local, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { local.Close() })
		go func() {
			for {
				conn, err := local.Accept()
				if err != nil {
					return
				}
				go func() {
					defer conn.Close()
					if _, err := io.WriteString(conn, target.id+"\n"); err == nil {
						_, _ = io.Copy(conn, conn)
					}
				}()
			}
		}()
		connector, err := NewConnector(s.ControlAddr(), local.Addr().String(), target.id, target.key, roots)
		if err != nil {
			t.Fatal(err)
		}
		go connector.Run(ctx, nil)
	}
	for _, id := range []string{"desk", "office", "desk"} {
		peer, err := net.DialTimeout("tcp", s.DeviceAddr(id), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = peer.SetDeadline(time.Now().Add(4 * time.Second))
		reader := bufio.NewReader(peer)
		if got, err := reader.ReadString('\n'); err != nil || got != id+"\n" {
			peer.Close()
			t.Fatalf("wrong route for %s: %q %v", id, got, err)
		}
		payload := []byte("opaque\x00\xff\r\n")
		if _, err := peer.Write(payload); err != nil {
			t.Fatal(err)
		}
		response := make([]byte, len(payload))
		_, err = io.ReadFull(reader, response)
		peer.Close()
		if err != nil || string(response) != string(payload) {
			t.Fatalf("relay changed bytes: %q %v", response, err)
		}
	}
}

func relayTestTLS(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	server := httptest.NewTLSServer(nil)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	return server.TLS.Certificates[0], roots
}
