package bridge

import (
	"cmp"
	"pocket32.local/pocket32/bridge/internal/language"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"pocket32.local/pocket32/protocol"
)

const (
	applicationPageSize  = 32
	applicationScanLimit = 8192
	applicationMaxOffset = 4 * applicationScanLimit
)

type installedApplication struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	Source    string `json:"source"`
}

type applicationSnapshot struct {
	Items   []installedApplication
	Partial bool
}

type applicationQuery struct {
	Query   string `json:"query,omitempty"`
	Offset  uint32 `json:"offset,omitempty"`
	Refresh bool   `json:"refresh,omitempty"`
}

type applicationPage struct {
	Applications []installedApplication `json:"applications"`
	Next         *uint32                `json:"next,omitempty"`
	Partial      bool                   `json:"partial"`
}

type applicationProvider interface {
	installedApplications(refresh bool) (applicationSnapshot, error)
}

func (s *Server) applicationList(m protocol.Message) protocol.Message {
	query, err := protocol.Decode[applicationQuery](m.Payload)
	if err != nil || len(query.Query) > 512 || strings.ContainsFunc(query.Query, unicode.IsControl) ||
		query.Offset > applicationMaxOffset || (query.Refresh && query.Offset != 0) {
		return failure(m.RequestID, "invalid_payload", language.T("Неверный фильтр списка приложений"))
	}
	provider, supported := s.host.(applicationProvider)
	if !supported {
		return failure(m.RequestID, "unsupported_host", language.T("Список приложений недоступен на этом ПК"))
	}
	snapshot, err := provider.installedApplications(query.Refresh)
	if err != nil {
		return failure(m.RequestID, "applications_unavailable", language.T("Не удалось прочитать список приложений"))
	}
	return protocol.NewMessage("application.list.result", m.RequestID, listApplicationPage(snapshot, query))
}

func listApplicationPage(snapshot applicationSnapshot, query applicationQuery) applicationPage {
	filter := strings.ToLower(strings.TrimSpace(query.Query))
	matches := make([]installedApplication, 0, len(snapshot.Items))
	seen := make(map[installedApplication]struct{}, len(snapshot.Items))
	for _, item := range snapshot.Items {
		item.Name = applicationText(item.Name, 192)
		if item.Name == "" || (item.Source != "desktop" && item.Source != "packaged") ||
			!strings.Contains(strings.ToLower(item.Name), filter) {
			continue
		}
		item.Version = applicationText(item.Version, 48)
		item.Publisher = applicationText(item.Publisher, 128)
		if _, duplicate := seen[item]; duplicate {
			continue
		}
		seen[item] = struct{}{}
		matches = append(matches, item)
	}
	slices.SortFunc(matches, func(a, b installedApplication) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			strings.Compare(a.Name, b.Name), strings.Compare(a.Publisher, b.Publisher),
			strings.Compare(a.Version, b.Version), strings.Compare(a.Source, b.Source))
	})
	start := min(int(query.Offset), len(matches))
	end := min(start+applicationPageSize, len(matches))
	page := applicationPage{Applications: matches[start:end], Partial: snapshot.Partial}
	if end < len(matches) {
		next := uint32(end)
		page.Next = &next
	}
	return page
}

func applicationText(value string, limit int) string {
	if !utf8.ValidString(value) || strings.ContainsRune(value, '\\') || strings.ContainsFunc(value, unicode.IsControl) {
		return ""
	}
	value = strings.TrimSpace(value)
	for offset := range value {
		if limit == 0 {
			return value[:offset]
		}
		limit--
	}
	return value
}

func (MockHost) installedApplications(bool) (applicationSnapshot, error) {
	return applicationSnapshot{Items: []installedApplication{
		{Name: "Demo Player", Version: "1.2.0", Publisher: "Pocket32", Source: "desktop"},
		{Name: "Demo Notes", Version: "2.0.0", Source: "packaged"},
	}}, nil
}
