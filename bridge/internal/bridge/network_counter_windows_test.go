//go:build windows

package bridge

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsPhysicalNetworkReadsInterfaceTable(t *testing.T) {
	var table mibIfTable2
	var row windows.MibIfRow2
	if unsafe.Offsetof(table.rows) != 8 || unsafe.Sizeof(row) != 1352 ||
		unsafe.Offsetof(row.InOctets) != 1208 || unsafe.Offsetof(row.OutOctets) != 1280 {
		t.Fatal("network table layout does not match the x64 Windows SDK")
	}
	if _, ok := readWindowsPhysicalNetwork(); !ok {
		t.Fatal("could not read the Windows interface table")
	}
}

func TestWindowsPhysicalNetworkFiltersLogicalAndInactiveRows(t *testing.T) {
	for _, tt := range []struct {
		kind, status uint32
		flags        uint8
		want         bool
	}{
		{windows.IF_TYPE_ETHERNET_CSMACD, windows.IfOperStatusUp, 1, true},
		{windows.IF_TYPE_ETHERNET_CSMACD, windows.IfOperStatusUp, 0, false},
		{windows.IF_TYPE_ETHERNET_CSMACD, windows.IfOperStatusUp, 3, false},
		{windows.IF_TYPE_ETHERNET_CSMACD, windows.IfOperStatusUp, 17, false},
		{windows.IF_TYPE_ETHERNET_CSMACD, windows.IfOperStatusDown, 1, false},
		{windows.IF_TYPE_TUNNEL, windows.IfOperStatusUp, 1, false},
		{windows.IF_TYPE_SOFTWARE_LOOPBACK, windows.IfOperStatusUp, 1, false},
	} {
		row := windows.MibIfRow2{InterfaceLuid: 1, Type: tt.kind, OperStatus: tt.status, InterfaceAndOperStatusFlags: tt.flags}
		if got := physicalNetworkLink(&row); got != tt.want {
			t.Errorf("interface type %d, status %d, flags %d: got %v, want %v", tt.kind, tt.status, tt.flags, got, tt.want)
		}
	}
}
