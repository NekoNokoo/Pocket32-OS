package bridge

import (
	"cmp"
	"net/netip"
	"pocket32.local/pocket32/bridge/internal/language"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"pocket32.local/pocket32/protocol"
)

const (
	networkInterfacePageSize = 48
	maxNetworkInterfaceRows  = 16384
)

type networkInterfaceRow struct {
	Index   uint32 `json:"index"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Address string `json:"address,omitempty"`
}

type networkInterfaceQuery struct {
	Query  string `json:"query,omitempty"`
	Offset uint32 `json:"offset,omitempty"`
}

type networkInterfacePage struct {
	Interfaces []networkInterfaceRow `json:"interfaces"`
	Next       *uint32               `json:"next,omitempty"`
}

type networkInterfaceProvider interface {
	networkInterfaces() ([]networkInterfaceRow, error)
}

func (s *Server) networkInterfaceList(m protocol.Message) protocol.Message {
	query, err := protocol.Decode[networkInterfaceQuery](m.Payload)
	if err != nil || len(query.Query) > 512 || strings.ContainsFunc(query.Query, unicode.IsControl) || query.Offset > maxNetworkInterfaceRows {
		return failure(m.RequestID, "invalid_payload", language.T("Неверный фильтр сетевых интерфейсов"))
	}
	provider, supported := s.host.(networkInterfaceProvider)
	if !supported {
		return failure(m.RequestID, "unsupported_host", language.T("Сетевые интерфейсы недоступны на этом ПК"))
	}
	rows, err := provider.networkInterfaces()
	if err != nil {
		return failure(m.RequestID, "network_interfaces_unavailable", language.T("Не удалось прочитать сетевые интерфейсы"))
	}
	return protocol.NewMessage("network.interface.list.result", m.RequestID, listNetworkInterfaces(rows, query))
}

func listNetworkInterfaces(rows []networkInterfaceRow, query networkInterfaceQuery) networkInterfacePage {
	filter := strings.ToLower(strings.TrimSpace(query.Query))
	matches := make([]networkInterfaceRow, 0, len(rows))
	for _, row := range rows {
		row.Name = strings.TrimSpace(row.Name)
		if row.Name == "" || !utf8.ValidString(row.Name) || utf8.RuneCountInString(row.Name) > 256 ||
			strings.ContainsFunc(row.Name, unicode.IsControl) || !strings.Contains(strings.ToLower(row.Name), filter) {
			continue
		}
		matches = append(matches, row)
	}
	slices.SortFunc(matches, func(a, b networkInterfaceRow) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name),
			cmp.Compare(a.Index, b.Index), strings.Compare(a.Address, b.Address), strings.Compare(a.Status, b.Status))
	})
	matches = slices.Compact(matches)
	start := min(int(query.Offset), len(matches))
	end := min(start+networkInterfacePageSize, len(matches))
	page := networkInterfacePage{Interfaces: matches[start:end]}
	if end < len(matches) {
		next := uint32(end)
		page.Next = &next
	}
	return page
}

func networkInterfaceAddress(ip netip.Addr, bits uint8, scope uint32) string {
	if !ip.IsValid() || ip.IsUnspecified() {
		return ""
	}
	if ip.Is6() && scope != 0 {
		ip = ip.WithZone(strconv.FormatUint(uint64(scope), 10))
	}
	if int(bits) > ip.BitLen() {
		return ip.String()
	}
	return ip.String() + "/" + strconv.Itoa(int(bits))
}

func (MockHost) networkInterfaces() ([]networkInterfaceRow, error) {
	return []networkInterfaceRow{
		{Index: 8, Name: language.T("Демо Ethernet"), Status: "up", Address: "192.0.2.10/24"},
		{Index: 8, Name: language.T("Демо Ethernet"), Status: "up", Address: "2001:db8::10/64"},
		{Index: 11, Name: language.T("Демо Wi-Fi"), Status: "down"},
	}, nil
}
