package bridge

import (
	"fmt"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"

	"pocket32.local/pocket32/protocol"
)

func TestNetworkInterfaceAddressesAreLocalStudioOnly(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	request, err := os.ReadFile("../../../protocol/testdata/network-interfaces-request.json")
	if err != nil {
		t.Fatal(err)
	}
	query, err := protocol.Decode[networkInterfaceQuery](request)
	if err != nil {
		t.Fatal(err)
	}
	send(t, studio, "network.interface.list", "network", query)
	response := readType(t, studio, "network.interface.list.result")
	got, err := protocol.Decode[networkInterfacePage](response.Payload)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("../../../protocol/testdata/network-interfaces-result.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := protocol.Decode[networkInterfacePage](fixture)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("expected mock interface addresses, got %s (%v)", response.Payload, err)
	}
	send(t, studio, "network.interface.list", "malformed", map[string]any{"offset": -1})
	requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
	send(t, device, "network.interface.list", "network", query)
	requireErrorCode(t, readType(t, device, "error"), "forbidden")
	endpoint := &DeviceEndpoint{}
	response, _ = endpoint.handle(credential{role: "device"}, protocol.NewMessage("network.interface.list", "lan", query))
	requireErrorCode(t, response, "forbidden")
}

func TestNetworkInterfacePagesKeepUnaddressedInterfacesAndFitTheWire(t *testing.T) {
	rows := make([]networkInterfaceRow, 0, networkInterfacePageSize+3)
	for i := 0; i <= networkInterfacePageSize; i++ {
		rows = append(rows, networkInterfaceRow{Index: uint32(i + 1), Name: fmt.Sprintf("%s%03d", strings.Repeat("&", 253), i), Status: "down"})
	}
	rows = append(rows, rows[networkInterfacePageSize])
	page := listNetworkInterfaces(rows, networkInterfaceQuery{})
	if len(page.Interfaces) != networkInterfacePageSize || page.Next == nil || page.Interfaces[0].Address != "" {
		t.Fatalf("incorrect first page %+v", page)
	}
	if size := len(protocol.NewMessage("network.interface.list.result", "cursor", page).Payload); size >= 96*1024-256 {
		t.Fatalf("page exceeds message budget: %d bytes", size)
	}
	tail := listNetworkInterfaces(rows, networkInterfaceQuery{Offset: *page.Next})
	if len(tail.Interfaces) != 1 || tail.Next != nil || tail.Interfaces[0].Index != networkInterfacePageSize+1 {
		t.Fatalf("incorrect final page %+v", tail)
	}
}

func TestNetworkInterfaceAddressPreservesPrefixAndIPv6Scope(t *testing.T) {
	for _, tc := range []struct {
		ip     string
		prefix uint8
		scope  uint32
		want   string
	}{
		{"192.0.2.13", 24, 8, "192.0.2.13/24"},
		{"2001:db8::17", 0, 0, "2001:db8::17/0"},
		{"fe80::abcd", 64, 12, "fe80::abcd%12/64"},
		{"192.0.2.1", 33, 0, "192.0.2.1"},
		{"fe80::17", 255, 12, "fe80::17%12"},
		{"::", 0, 0, ""},
	} {
		if got := networkInterfaceAddress(netip.MustParseAddr(tc.ip), tc.prefix, tc.scope); got != tc.want {
			t.Errorf("unexpected address for %s: %q, want %q", tc.ip, got, tc.want)
		}
	}
}
