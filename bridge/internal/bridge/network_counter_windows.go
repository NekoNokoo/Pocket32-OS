//go:build windows

package bridge

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	getIfTable2          = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetIfTable2")
	nativeWindowsNetwork = windowsNetworkSampler{read: readWindowsPhysicalNetwork}
)

// MIB_IF_TABLE2 aligns its first MIB_IF_ROW2 at byte eight.
type mibIfTable2 struct {
	count uint32
	_     uint32
	rows  [1]windows.MibIfRow2
}

func readWindowsPhysicalNetwork() (map[uint64]networkOctets, bool) {
	// The shipped Windows x64 build uses the SDK's 8-byte row alignment.
	if unsafe.Sizeof(windows.MibIfRow2{}) != 1352 || getIfTable2.Find() != nil {
		return nil, false
	}
	var table *mibIfTable2
	status, _, _ := getIfTable2.Call(uintptr(unsafe.Pointer(&table)))
	if uint32(status) != 0 || table == nil {
		return nil, false
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	if table.count > 65536 {
		return nil, false
	}
	active := make(map[uint64]networkOctets)
	rows := unsafe.Slice(&table.rows[0], int(table.count))
	for i := range rows {
		row := &rows[i]
		if physicalNetworkLink(row) {
			active[row.InterfaceLuid] = networkOctets{row.InOctets, row.OutOctets}
		}
	}
	return active, true
}

func physicalNetworkLink(row *windows.MibIfRow2) bool {
	const hardwareInterface, filterInterface, notMediaConnected = 1, 1 << 1, 1 << 4
	flags := row.InterfaceAndOperStatusFlags
	return row.InterfaceLuid != 0 && row.OperStatus == windows.IfOperStatusUp &&
		flags&hardwareInterface != 0 && flags&(filterInterface|notMediaConnected) == 0 &&
		row.Type != windows.IF_TYPE_SOFTWARE_LOOPBACK && row.Type != windows.IF_TYPE_TUNNEL
}
