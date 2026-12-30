package bridge

import (
	"bufio"
	"bytes"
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
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/firmware/updatepack"
	"pocket32.local/pocket32/protocol"
)

func TestFirmwareClientLANWSS(t *testing.T) {
	probePath := os.Getenv("POCKET32_SESSION_PROBE")
	if probePath == "" {
		t.Skip("set POCKET32_SESSION_PROBE to the host firmware_session_tests executable")
	}
	imagePath := os.Getenv("POCKET32_UPDATE_TEST_IMAGE")
	verifierPath := os.Getenv("POCKET32_UPDATE_TEST_VERIFIER")
	if verifierPath != "" && imagePath == "" {
		t.Fatal("set POCKET32_UPDATE_TEST_IMAGE when using the firmware verifier")
	}
	deadline := 15 * time.Second
	var published *DeviceUpdatePackage
	var updateKey *ecdsa.PrivateKey
	var updateLimits updatepack.Limits
	if imagePath != "" {
		image, err := os.ReadFile(imagePath)
		if err != nil {
			t.Fatal(err)
		}
		info, err := updatepack.InspectApplication(image)
		if err != nil {
			t.Fatal(err)
		}
		updateKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := updatepack.Sign(image, updateKey)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "signed test update.p32u")
		if err := os.WriteFile(path, encoded, 0600); err != nil {
			t.Fatal(err)
		}
		published, err = OpenDeviceUpdatePackage(path)
		if err != nil {
			t.Fatal(err)
		}
		updateLimits = updatepack.Limits{
			CurrentRelease: published.release - 1, SlotBytes: uint32(len(image)), ChipRevision: info.MinRevision,
		}
		deadline += time.Duration((len(encoded)+protocol.UpdateChunkBytes-1)/protocol.UpdateChunkBytes) * 100 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(t.Context(), deadline)
	defer cancel()
	probe := exec.CommandContext(ctx, probePath, "--wire")
	probe.Stderr = os.Stderr
	input, err := probe.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := probe.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = input.Close()
		if err := probe.Wait(); err != nil {
			t.Errorf("firmware probe exited: %v", err)
		}
	}()
	responses := bufio.NewReader(output)
	command := func(name, payload string) string {
		t.Helper()
		if _, err := fmt.Fprintf(input, "%s%s\n", name, payload); err != nil {
			t.Fatalf("firmware probe %s: %v", name, err)
		}
		response, err := responses.ReadString('\n')
		if err != nil {
			t.Fatalf("firmware probe %s: %v", name, err)
		}
		return strings.TrimRight(response, "\r\n")
	}
	assertCommand := func(name, payload, expected string) {
		t.Helper()
		if reply := command(name, payload); reply != expected {
			t.Fatalf("firmware probe %s: got %q, want %q", name, reply, expected)
		}
	}

	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewUnstartedServer(nil)
	server, codes, err := New(local.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	local.Config.Handler = server
	local.Start()
	defer local.Close()

	remote := httptest.NewUnstartedServer(nil)
	endpoint, code, err := server.NewDeviceEndpointWithOptions(remote.Listener.Addr().String(), DeviceEndpointOptions{
		Actions: []string{"demo.ping"}, CertificateFingerprint: sha256.Sum256([]byte("C++ integration TLS identity")),
		Update: published,
	})
	if err != nil {
		t.Fatal(err)
	}
	remote.Config.Handler = endpoint
	remote.StartTLS()
	defer remote.Close()
	defer endpoint.Close()
	certificates := x509.NewCertPool()
	certificates.AddCert(remote.Certificate())
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: certificates, MinVersion: tls.VersionTLS12}}

	readIntoFirmware := func(socket *websocket.Conn, wanted, expected string) {
		t.Helper()
		_ = socket.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			kind, data, err := socket.ReadMessage()
			if err != nil || kind != websocket.TextMessage {
				t.Fatalf("WSS reading %s: message type %d, error %v", wanted, kind, err)
			}
			message, err := protocol.Decode[protocol.Message](data)
			if err != nil {
				t.Fatalf("invalid Bridge message: %v", err)
			}
			// Pass the original WebSocket payload, including any trailing newline.
			payload := fmt.Sprintf(" %d\n%s", len(data), data)
			if message.Type == wanted {
				assertCommand("receive", payload, expected)
				return
			}
			assertCommand("receive", payload, "ok")
		}
	}
	sendFromFirmware := func(socket *websocket.Conn, wanted string) {
		t.Helper()
		for {
			wire := command("packet", "")
			message, err := protocol.ParseMessage([]byte(wire))
			if err != nil || (message.Type != wanted && message.Type != "heartbeat") {
				t.Fatalf("wanted firmware packet %s, got type %s, error %v", wanted, message.Type, err)
			}
			_ = socket.SetWriteDeadline(time.Now().Add(time.Second))
			if err := socket.WriteMessage(websocket.TextMessage, []byte(wire)); err != nil {
				t.Fatal(err)
			}
			if message.Type == wanted {
				return
			}
			readIntoFirmware(socket, "heartbeat", "ok")
		}
	}
	connect := func() *websocket.Conn {
		t.Helper()
		target := "wss" + strings.TrimPrefix(remote.URL, "https") + "/ws"
		socket, _, err := dialer.DialContext(ctx, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = socket.Close() })
		assertCommand("connect", "", "ok")
		readIntoFirmware(socket, "hello", "ok")
		return socket
	}

	wrongPrefix := "0"
	if code[0] == '0' {
		wrongPrefix = "1"
	}
	assertCommand("pair", " "+wrongPrefix+code[1:], "ok")
	socket := connect()
	sendFromFirmware(socket, "pair.request")
	readIntoFirmware(socket, "error", "rejected")
	assertCommand("state", "", "needs-pairing  0 no-sample idle no-token")
	_ = socket.Close()

	assertCommand("pair", " "+code, "ok")
	socket = connect()
	sendFromFirmware(socket, "pair.request")
	readIntoFirmware(socket, "pair.response", "ok")
	readIntoFirmware(socket, "telemetry.snapshot", "ok")
	assertCommand("state", "", "online desk 0 sample idle token")

	studio, _ := pair(t, local, "studio", codes.Studio)
	defer studio.Close()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "testdata", "widget-font-profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := protocol.Decode[protocol.Profile](raw)
	if err != nil {
		t.Fatal(err)
	}
	profile.Pages[0].Widgets = append(profile.Pages[0].Widgets, protocol.Widget{
		ID: "ping", Kind: "action", Label: "Тест связи", X: 32, Y: 340, W: 220, H: 64, Target: "demo.ping",
	})
	record := store.Snapshot()
	record.Profile = profile
	send(t, studio, "profile.update", "published.font", record)
	expectLANMessage(t, studio, "profile.saved", "published.font")
	readIntoFirmware(socket, "profile.snapshot", "ok")
	assertCommand("state", "", "online font 24 sample idle token")

	assertCommand("action", " demo.ping", "ok")
	sendFromFirmware(socket, "action.execute")
	readIntoFirmware(socket, "action.completed", "ok")
	assertCommand("state", "", "online font 24 sample completed token")
	if published != nil {
		assertCommand("update.begin", fmt.Sprintf(" %d", updateLimits.CurrentRelease), "ok")
		sendFromFirmware(socket, "update.offer")
		readIntoFirmware(socket, "update.offer", "ok")
		assertCommand("update.accept", "", "ok")
		for offset := 0; offset < len(published.data); offset += protocol.UpdateChunkBytes {
			// Keep both the server's real clock and the firmware probe's clock within the request budget.
			select {
			case <-time.After(100 * time.Millisecond):
			case <-ctx.Done():
				t.Fatalf("update timed out at %d bytes: %v", offset, ctx.Err())
			}
			assertCommand("tick", "", "ok")
			sendFromFirmware(socket, "update.chunk")
			readIntoFirmware(socket, "update.chunk", "ok")
		}
		path := filepath.Join(t.TempDir(), "received test update.p32u")
		assertCommand("update.save", " "+path, "ok")
		received, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(received, published.data) {
			t.Fatalf("received %d of %d matching package bytes: %v", len(received), len(published.data), err)
		}
		if _, err := updatepack.Verify(received, &updateKey.PublicKey, updateLimits); err != nil {
			t.Fatal(err)
		}
		if verifierPath != "" {
			verifyWithFirmware(t, ctx, verifierPath, path, received, &updateKey.PublicKey, updateLimits)
		}
		t.Logf("firmware client received and reconstructed %d bytes of signed release %d", len(received), published.release)
	}
	_ = socket.Close()
	assertCommand("disconnect", "", "ok")

	socket = connect()
	sendFromFirmware(socket, "auth")
	readIntoFirmware(socket, "auth", "ok")
	readIntoFirmware(socket, "telemetry.snapshot", "ok")
	assertCommand("state", "", "online font 24 sample completed token")
	_ = socket.Close()
	assertCommand("disconnect", "", "ok")
	if err := endpoint.Revoke(); err != nil {
		t.Fatal(err)
	}

	socket = connect()
	sendFromFirmware(socket, "auth")
	readIntoFirmware(socket, "error", "rejected")
	assertCommand("state", "", "needs-pairing font 24 no-sample completed no-token")
}

func verifyWithFirmware(t *testing.T, ctx context.Context, exe, path string, encoded []byte, key *ecdsa.PublicKey, limits updatepack.Limits) {
	t.Helper()
	dir := t.TempDir()
	writeKey := func(name string, key *ecdsa.PublicKey) string {
		t.Helper()
		der, err := x509.MarshalPKIXPublicKey(key)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	current := strconv.FormatUint(uint64(limits.CurrentRelease), 10)
	revision := strconv.FormatUint(uint64(limits.ChipRevision), 10)
	run := func(path, key string, expectedExit int) {
		t.Helper()
		output, err := exec.CommandContext(ctx, exe, path, key, current, revision, "--stage").CombinedOutput()
		exitCode := 0
		if err != nil {
			var status *exec.ExitError
			if !errors.As(err, &status) {
				t.Fatal(err)
			}
			exitCode = status.ExitCode()
		}
		if exitCode != expectedExit {
			t.Fatalf("firmware verifier exit %d, want %d: %s", exitCode, expectedExit, output)
		}
	}
	public := writeKey("release.pem", key)
	run(path, public, 0)
	wrong, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	run(path, writeKey("another-release.pem", &wrong.PublicKey), 2)
	modified := bytes.Clone(encoded)
	modified[len(modified)-1] ^= 1
	changed := filepath.Join(dir, "changed firmware.p32u")
	if err := os.WriteFile(changed, modified, 0600); err != nil {
		t.Fatal(err)
	}
	run(changed, public, 3)
	t.Log("firmware staging verified with simulated slot failures, wrong key and modified image rejected")
}
