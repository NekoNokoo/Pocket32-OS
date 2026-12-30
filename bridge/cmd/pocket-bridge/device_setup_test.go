package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/bridge/internal/bridge"
	"pocket32.local/pocket32/protocol"
)

func TestPrepareDeviceCardReusesVerifiedIdentity(t *testing.T) {
	root, card, anotherCard := t.TempDir(), t.TempDir(), t.TempDir()
	address := netip.MustParseAddr("192.0.2.20")
	path, err := prepareDeviceCard(root, card, address, 47323)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(card, "pocket32-setup.json"))
	if err != nil {
		t.Fatal(err)
	}
	setup, err := protocol.ParseDeviceSDSetup(data)
	if err != nil || setup.Host != address.String() || setup.Port != 47323 {
		t.Fatalf("unexpected setup: %v", err)
	}
	if strings.Contains(string(data), "PRIVATE KEY") {
		t.Fatal("private key reached the memory card")
	}
	pair, err := tls.LoadX509KeyPair(path, path)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pin := sha256.Sum256(leaf.Raw)
	if setup.Pin != hex.EncodeToString(pin[:]) {
		t.Fatal("card is not pinned to the managed leaf certificate")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(setup.CA)) {
		t.Fatal("missing card trust root")
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: address.String()}); err != nil {
		t.Fatal(err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "192.0.2.21"}); err == nil {
		t.Fatal("certificate was accepted for a different IP")
	}
	if found, err := prepareDeviceCard(root, anotherCard, address, 47323); err != nil || found != path {
		t.Fatalf("second card did not reuse the identity: %v", err)
	}
	secondData, err := os.ReadFile(filepath.Join(anotherCard, "pocket32-setup.json"))
	if err != nil || string(secondData) != string(data) {
		t.Fatalf("second card changed the trust settings: %v", err)
	}
	if _, err := prepareDeviceCard(root, card, address, 47324); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing setup was not protected: %v", err)
	}
	if unchanged, err := os.ReadFile(filepath.Join(card, "pocket32-setup.json")); err != nil || string(unchanged) != string(data) {
		t.Fatalf("original card was modified: %v", err)
	}
}

func TestManagedDeviceOptionsRejectConflictWithManualSetup(t *testing.T) {
	for _, options := range []deviceOptions{
		{managedTLS: true},
		{listen: "192.0.2.20:47323", managedTLS: true, cert: "own.pem"},
	} {
		if _, err := options.address(); err == nil {
			t.Fatal("invalid managed TLS configuration accepted")
		}
	}
	if got, err := (deviceOptions{listen: "192.0.2.20:47323", managedTLS: true}).address(); err != nil || got != "192.0.2.20:47323" {
		t.Fatalf("valid managed TLS configuration rejected: %q, %v", got, err)
	}
}

func TestPrepareDeviceCardsConcurrently(t *testing.T) {
	root, firstCard, secondCard := t.TempDir(), t.TempDir(), t.TempDir()
	address := netip.MustParseAddr("192.0.2.20")
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, directory := range []string{firstCard, secondCard} {
		go func() {
			<-start
			_, err := prepareDeviceCard(root, directory, address, 47323)
			results <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	first, firstErr := os.ReadFile(filepath.Join(firstCard, deviceCardSetupName))
	second, secondErr := os.ReadFile(filepath.Join(secondCard, deviceCardSetupName))
	if firstErr != nil || secondErr != nil || string(first) != string(second) {
		t.Fatal("concurrent preparation produced different trust settings", firstErr, secondErr)
	}
}

func TestManagedDeviceCardAuthenticatesBridgeWSS(t *testing.T) {
	root, card := t.TempDir(), t.TempDir()
	path, err := prepareDeviceCard(root, card, netip.MustParseAddr("127.0.0.1"), 47323)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(card, deviceCardSetupName))
	if err != nil {
		t.Fatal(err)
	}
	setup, err := protocol.ParseDeviceSDSetup(data)
	if err != nil {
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
	// Use a free local port while serving the exact identity created by device-setup.
	options := deviceOptions{listen: "127.0.0.1:0", cert: path, key: path}
	service, err := options.open(server)
	if err != nil {
		t.Fatal(err)
	}
	defer service.listener.Close()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(setup.CA)) {
		t.Fatal("invalid CA from the card")
	}
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{
		RootCAs: roots, MinVersion: tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			pin := sha256.Sum256(state.PeerCertificates[0].Raw)
			if hex.EncodeToString(pin[:]) != setup.Pin {
				return errors.New("certificate does not match the card pin")
			}
			return nil
		},
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err = service.run(ctx, func(ctx context.Context) error {
		conn, _, err := dialer.DialContext(ctx, service.url(), nil)
		if err != nil {
			return err
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		var hello protocol.Message
		if err := conn.ReadJSON(&hello); err != nil {
			return err
		}
		if hello.Type != "hello" {
			return fmt.Errorf("expected Bridge hello, got %q", hello.Type)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
