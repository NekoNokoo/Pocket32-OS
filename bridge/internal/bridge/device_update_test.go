package bridge

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

func TestUpdateChunksAreScopedToPairedLAN(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewUnstartedServer(nil)
	t.Cleanup(local.Close)
	core, codes, err := New(local.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	local.Config.Handler = core
	local.Start()
	data := bytes.Repeat([]byte{0xaa}, protocol.UpdateChunkBytes+13)
	id := strings.Repeat("a", 64)
	published := &DeviceUpdatePackage{id: id, release: 2, data: data}
	remote := httptest.NewUnstartedServer(nil)
	t.Cleanup(remote.Close)
	endpoint, code, err := core.NewDeviceEndpointWithOptions(remote.Listener.Addr().String(), DeviceEndpointOptions{Update: published})
	if err != nil {
		t.Fatal(err)
	}
	remote.Config.Handler = endpoint
	remote.StartTLS()
	studio, _ := pair(t, local, "studio", codes.Studio)
	send(t, studio, "update.offer", "local-update", protocol.UpdateOfferRequest{Current: 1})
	requireErrorCode(t, readType(t, studio, "error"), "unknown_type")

	pool := x509.NewCertPool()
	pool.AddCert(remote.Certificate())
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	conn, _, err := dialer.Dial("wss"+strings.TrimPrefix(remote.URL, "https")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	readType(t, conn, "hello")
	send(t, conn, "pair.request", "pair", map[string]string{"role": "device", "code": code})
	readType(t, conn, "pair.response")

	send(t, conn, "update.offer", "current", protocol.UpdateOfferRequest{Current: 2})
	requireErrorCode(t, readType(t, conn, "error"), "update_unavailable")
	send(t, conn, "update.offer", "newer", protocol.UpdateOfferRequest{Current: 1})
	offer, err := protocol.Decode[protocol.UpdateOffer](readType(t, conn, "update.offer").Payload)
	if err != nil || offer.ID != id || !bytes.Equal(offer.Header, data[:124]) {
		t.Fatalf("unexpected offer %+v, %v", offer, err)
	}
	for _, request := range []protocol.UpdateChunkRequest{
		{ID: strings.Repeat("b", 64)}, {ID: id, Offset: 1}, {ID: id, Offset: 2 * protocol.UpdateChunkBytes},
	} {
		send(t, conn, "update.chunk", "invalid-chunk", request)
		requireErrorCode(t, readType(t, conn, "error"), "invalid_payload")
	}
	for _, offset := range []uint32{0, protocol.UpdateChunkBytes} {
		send(t, conn, "update.chunk", "read", protocol.UpdateChunkRequest{ID: id, Offset: offset})
		chunk, err := protocol.Decode[protocol.UpdateChunk](readType(t, conn, "update.chunk").Payload)
		end := min(int(offset)+protocol.UpdateChunkBytes, len(data))
		if err != nil || chunk.ID != id || chunk.Offset != offset || !bytes.Equal(chunk.Data, data[offset:end]) {
			t.Fatalf("unexpected chunk at offset %d, %v", offset, err)
		}
	}
}
