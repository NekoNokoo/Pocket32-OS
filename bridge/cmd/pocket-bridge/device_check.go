package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/bridge/internal/bridge"
	"pocket32.local/pocket32/protocol"
)

func checkDeviceLAN(ctx context.Context, profile, card, base string) (netip.AddrPort, error) {
	pref, err := bridge.LoadDeviceLANPreference(profile)
	if err != nil {
		return netip.AddrPort{}, err
	}
	if pref.Listen == "" {
		return netip.AddrPort{}, errors.New("device LAN is disabled in this Bridge profile")
	}
	address, err := bridge.ParseDeviceLANPreferenceAddress(pref.Listen)
	if err != nil {
		return netip.AddrPort{}, err
	}
	setupPath := filepath.Join(card, deviceCardSetupName)
	setup, err := readDeviceCardSetup(setupPath)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("read microSD setup %q: %w", setupPath, err)
	}
	if setup.Host != address.Addr().String() || setup.Port != address.Port() {
		return netip.AddrPort{}, fmt.Errorf("microSD address %s:%d does not match the saved Bridge address %s", setup.Host, setup.Port, address)
	}
	pair, ca, err := loadManagedDeviceIdentity(managedDeviceIdentity(base, address.Addr()), address.Addr())
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("read managed Bridge certificate: %w", err)
	}
	pin := sha256.Sum256(pair.Leaf.Raw)
	cardCA, remainder := pem.Decode([]byte(setup.CA))
	if !strings.EqualFold(setup.Pin, hex.EncodeToString(pin[:])) ||
		cardCA == nil || cardCA.Type != "CERTIFICATE" || len(bytes.TrimSpace(remainder)) != 0 || !bytes.Equal(cardCA.Bytes, ca.Raw) {
		return netip.AddrPort{}, errors.New("microSD certificate does not match the saved Bridge identity")
	}
	if err := probeDeviceWSS(ctx, address, ca, pin); err != nil {
		return netip.AddrPort{}, fmt.Errorf("check Pocket32 WSS at %s: %w", address, err)
	}
	return address, nil
}

func readDeviceCardSetup(path string) (protocol.DeviceSDSetup, error) {
	info, err := os.Stat(path)
	if err != nil {
		return protocol.DeviceSDSetup{}, err
	}
	if !info.Mode().IsRegular() {
		return protocol.DeviceSDSetup{}, errors.New("setup must be a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return protocol.DeviceSDSetup{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, protocol.MaxDeviceSDSetupBytes+1))
	if err != nil {
		return protocol.DeviceSDSetup{}, err
	}
	return protocol.ParseDeviceSDSetup(data)
}

func probeDeviceWSS(ctx context.Context, address netip.AddrPort, ca *x509.Certificate, pin [sha256.Size]byte) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	probe := websocket.Dialer{TLSClientConfig: &tls.Config{
		RootCAs: roots, MinVersion: tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 || sha256.Sum256(state.PeerCertificates[0].Raw) != pin {
				return errors.New("listener certificate does not match the microSD fingerprint")
			}
			return nil
		},
	}}
	conn, response, err := probe.DialContext(ctx, "wss://"+address.String()+"/ws", nil)
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	conn.SetReadLimit(protocol.MaxMessage)
	kind, data, err := conn.ReadMessage()
	if err != nil {
		return err
	}
	message, err := protocol.Decode[protocol.Message](data)
	if err != nil || kind != websocket.TextMessage || message.Version != protocol.Version ||
		message.Type != "hello" || message.RequestID != "" {
		return errors.New("listener did not send a Pocket32 hello")
	}
	hello, err := protocol.Decode[protocol.Hello](message.Payload)
	if err != nil || (hello.Mode != "windows" && hello.Mode != "mock") {
		return errors.New("listener sent an invalid Pocket32 hello")
	}
	return nil
}
