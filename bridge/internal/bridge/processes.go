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

const processPageSize = 48

type processSummary struct {
	PID     uint32 `json:"pid"`
	Name    string `json:"name"`
	Threads uint32 `json:"threads"`
}

type processQuery struct {
	Query string  `json:"query,omitempty"`
	After *uint32 `json:"after,omitempty"`
}

type processPage struct {
	Processes []processSummary `json:"processes"`
	Next      *uint32          `json:"next,omitempty"`
}

type processProvider interface {
	processes() ([]processSummary, error)
}

func (s *Server) processList(m protocol.Message) protocol.Message {
	query, err := protocol.Decode[processQuery](m.Payload)
	if err != nil || len(query.Query) > 512 || strings.ContainsFunc(query.Query, unicode.IsControl) {
		return failure(m.RequestID, "invalid_payload", language.T("Неверный фильтр списка процессов"))
	}
	provider, supported := s.host.(processProvider)
	if !supported {
		return failure(m.RequestID, "unsupported_host", language.T("Список процессов недоступен на этом ПК"))
	}
	items, err := provider.processes()
	if err != nil {
		return failure(m.RequestID, "processes_unavailable", language.T("Не удалось прочитать список процессов"))
	}
	return protocol.NewMessage("process.list.result", m.RequestID, listProcessPage(items, query))
}

func listProcessPage(items []processSummary, query processQuery) processPage {
	filter := strings.ToLower(strings.TrimSpace(query.Query))
	matches := make([]processSummary, 0, len(items))
	for _, item := range items {
		if query.After != nil && item.PID <= *query.After {
			continue
		}
		if item.Name == "" || !utf8.ValidString(item.Name) || utf8.RuneCountInString(item.Name) > 259 ||
			strings.ContainsAny(item.Name, `/\`) || strings.ContainsFunc(item.Name, unicode.IsControl) {
			continue
		}
		if strings.Contains(strings.ToLower(item.Name), filter) {
			matches = append(matches, item)
		}
	}
	slices.SortFunc(matches, func(a, b processSummary) int { return cmp.Compare(a.PID, b.PID) })
	if len(matches) <= processPageSize {
		return processPage{Processes: matches}
	}
	return processPage{Processes: matches[:processPageSize], Next: &matches[processPageSize-1].PID}
}

func (MockHost) processes() ([]processSummary, error) {
	return []processSummary{
		{PID: 210, Name: "pocket-bridge.exe", Threads: 7},
		{PID: 480, Name: "demo-player.exe", Threads: 4},
	}, nil
}
