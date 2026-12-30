//go:build windows

package bridge

import (
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsNetworkInterfaceRowsKeepIPv6ScopeAndEmptyAdapter(t *testing.T) {
	raw := new(syscall.RawSockaddrAny)
	*(*windows.RawSockaddrInet6)(unsafe.Pointer(raw)) = windows.RawSockaddrInet6{
		Family: windows.AF_INET6, Addr: netip.MustParseAddr("fe80::abcd").As16(), Scope_id: 18,
	}
	address := &windows.IpAdapterUnicastAddress{
		Address:            windows.SocketAddress{Sockaddr: raw, SockaddrLength: int32(unsafe.Sizeof(windows.RawSockaddrInet6{}))},
		OnLinkPrefixLength: 64,
	}
	name, err := windows.UTF16PtrFromString("IPv6 Ethernet")
	if err != nil {
		t.Fatal(err)
	}
	first := &windows.IpAdapterAddresses{
		IfIndex: 12, Ipv6IfIndex: 18, FriendlyName: name, OperStatus: windows.IfOperStatusUp, FirstUnicastAddress: address,
		Next: &windows.IpAdapterAddresses{IfIndex: 30, OperStatus: windows.IfOperStatusLowerLayerDown},
	}
	rows, err := windowsNetworkInterfaceRows(first)
	if err != nil || len(rows) != 2 || rows[0] != (networkInterfaceRow{Index: 18, Name: "IPv6 Ethernet", Status: "up", Address: "fe80::abcd%18/64"}) ||
		rows[1] != (networkInterfaceRow{Index: 30, Name: "Интерфейс 30", Status: "down"}) {
		t.Fatalf("unexpected interface rows: %+v (%v)", rows, err)
	}
}

func TestWindowsNetworkInterfaceSnapshotIncludesLoopback(t *testing.T) {
	rows, err := (&windowsHost{}).networkInterfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		address, _, _ := strings.Cut(row.Address, "/")
		ip, err := netip.ParseAddr(address)
		if err == nil && ip.IsLoopback() && row.Name != "" && row.Index != 0 {
			return
		}
	}
	t.Fatal("Windows IP Helper did not return a named loopback interface")
}
