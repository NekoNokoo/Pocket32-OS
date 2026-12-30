package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

func TestPortableWindowsDeviceSetup(t *testing.T) {
	exe := os.Getenv("POCKET32_BRIDGE_EXE")
	if exe == "" {
		t.Skip("set POCKET32_BRIDGE_EXE to the Bridge from the extracted portable ZIP")
	}
	dir := t.TempDir()
	t.Setenv("APPDATA", filepath.Join(dir, "Windows user config"))
	card := filepath.Join(dir, "microSD card")
	if err := os.Mkdir(card, 0700); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(dir, "live profile.json")
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	host, port, err := net.SplitHostPort(address)
	if closeErr := listener.Close(); err != nil || closeErr != nil {
		t.Fatal(errors.Join(err, closeErr))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	run := func(args ...string) error {
		t.Helper()
		out, err := exec.CommandContext(ctx, exe, args...).CombinedOutput()
		if err != nil {
			t.Logf("%s: %v\n%s", args[0], err, out)
		}
		return err
	}
	setupArgs := []string{"device-setup", "--host", host, "--port", port, "--card", card}
	if err := run(setupArgs...); err != nil {
		t.Fatal(err)
	}
	setupPath := filepath.Join(card, deviceCardSetupName)
	data, err := os.ReadFile(setupPath)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := protocol.ParseDeviceSDSetup(data)
	if err != nil || setup.Host != host || strconv.Itoa(int(setup.Port)) != port ||
		bytes.Contains(data, []byte("PRIVATE KEY")) {
		t.Fatalf("invalid public setup: %v", err)
	}
	if err := run(setupArgs...); err == nil {
		t.Fatal("duplicate setup was accepted")
	}
	after, err := os.ReadFile(setupPath)
	if err != nil || !bytes.Equal(data, after) {
		t.Fatalf("duplicate setup changed the existing card: %v", err)
	}
	if err := run("device-lan", "enable", "--listen", address, "--profile", profile); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, exe, "--port", "0", "--profile", profile)
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("Bridge stderr: %s", &stderr)
		}
	}()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(setup.CA)) {
		t.Fatal("card CA did not parse")
	}
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{
		RootCAs: roots, MinVersion: tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			pin := sha256.Sum256(state.PeerCertificates[0].Raw)
			if hex.EncodeToString(pin[:]) != setup.Pin {
				return errors.New("certificate does not match card pin")
			}
			return nil
		},
	}}
	for {
		conn, _, err := dialer.DialContext(ctx, "wss://"+address+"/ws", nil)
		if err == nil {
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			var hello protocol.Message
			if err := conn.ReadJSON(&hello); err != nil {
				t.Fatal(err)
			}
			payload, err := protocol.Decode[struct {
				Mode        string `json:"mode"`
				ActionEpoch string `json:"actionEpoch"`
			}](hello.Payload)
			if err != nil || hello.Type != "hello" || payload.Mode != "windows" || len(payload.ActionEpoch) != 32 {
				t.Fatalf("expected Windows-mode LAN hello: %s, %v", hello.Type, err)
			}
			if err := run("device-lan", "check", "--card", card, "--profile", profile); err != nil {
				t.Fatal(err)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("saved LAN endpoint did not start with the card identity: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}
