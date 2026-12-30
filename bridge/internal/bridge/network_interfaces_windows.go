//go:build windows

package bridge

import (
	"errors"
	"net/netip"
	"pocket32.local/pocket32/bridge/internal/language"
	"runtime"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (*windowsHost) networkInterfaces() ([]networkInterfaceRow, error) {
	const flags = windows.GAA_FLAG_INCLUDE_ALL_INTERFACES | windows.GAA_FLAG_SKIP_ANYCAST |
		windows.GAA_FLAG_SKIP_MULTICAST | windows.GAA_FLAG_SKIP_DNS_SERVER
	const maxBufferSize = 4 << 20
	size := uint32(15000)
	for range 3 {
		buffer := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buffer[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, first, &size)
		if errors.Is(err, windows.ERROR_NO_DATA) || (err == nil && size == 0) {
			return nil, nil
		}
		if err == nil {
			rows, err := windowsNetworkInterfaceRows(first)
			runtime.KeepAlive(buffer)
			return rows, err
		}
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) || size <= uint32(len(buffer)) || size > maxBufferSize {
			return nil, err
		}
	}
	return nil, windows.ERROR_BUFFER_OVERFLOW
}

func windowsNetworkInterfaceRows(first *windows.IpAdapterAddresses) ([]networkInterfaceRow, error) {
	rows := make([]networkInterfaceRow, 0)
	for adapter := first; adapter != nil; adapter = adapter.Next {
		index := adapter.IfIndex
		if index == 0 {
			index = adapter.Ipv6IfIndex
		}
		name := windows.UTF16PtrToString(adapter.FriendlyName)
		if name == "" {
			name = language.T("Интерфейс ") + strconv.FormatUint(uint64(index), 10)
		}
		base := networkInterfaceRow{Index: index, Name: name, Status: windowsInterfaceStatus(adapter.OperStatus)}
		start := len(rows)
		for unicast := adapter.FirstUnicastAddress; unicast != nil; unicast = unicast.Next {
			if unicast.Address.Sockaddr == nil || unicast.Address.SockaddrLength <= 0 {
				continue
			}
			ip, ok := netip.AddrFromSlice(unicast.Address.IP())
			if !ok {
				continue
			}
			row := base
			var scope uint32
			if ip.Is6() {
				scope = (*windows.RawSockaddrInet6)(unsafe.Pointer(unicast.Address.Sockaddr)).Scope_id
				if adapter.Ipv6IfIndex != 0 {
					row.Index = adapter.Ipv6IfIndex
				}
			}
			row.Address = networkInterfaceAddress(ip, unicast.OnLinkPrefixLength, scope)
			if row.Address != "" {
				rows = append(rows, row)
			}
		}
		if len(rows) == start {
			rows = append(rows, base)
		}
		if len(rows) > maxNetworkInterfaceRows {
			return nil, errors.New("network interface inventory exceeds the row limit")
		}
	}
	return rows, nil
}

func windowsInterfaceStatus(value uint32) string {
	switch value {
	case windows.IfOperStatusUp:
		return "up"
	case windows.IfOperStatusDown, windows.IfOperStatusNotPresent, windows.IfOperStatusLowerLayerDown:
		return "down"
	case windows.IfOperStatusDormant:
		return "dormant"
	default:
		return "unknown"
	}
}
