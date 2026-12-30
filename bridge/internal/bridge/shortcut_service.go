package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"pocket32.local/pocket32/bridge/internal/language"
	"strings"
	"sync"

	"pocket32.local/pocket32/protocol"
)

const shortcutFileVersion = 1
const maxShortcutFileBytes = 32 * 1024

type shortcutHost interface {
	SendShortcut([]string) error
}

type shortcutFile struct {
	Version int                      `json:"version"`
	Catalog protocol.ShortcutCatalog `json:"catalog"`
}

type shortcutStore struct {
	mu      sync.Mutex
	path    string
	catalog protocol.ShortcutCatalog
}

func openShortcuts(path string) (*shortcutStore, error) {
	store := &shortcutStore{path: path, catalog: protocol.ShortcutCatalog{
		Revision: 1, Shortcuts: []protocol.Shortcut{},
	}}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxShortcutFileBytes+1))
	if err != nil {
		return nil, err
	}
	saved, err := protocol.DecodeDocument[shortcutFile](data, maxShortcutFileBytes)
	if err != nil {
		return nil, err
	}
	if saved.Version != shortcutFileVersion {
		return nil, errors.New("unsupported shortcut catalog file version")
	}
	if err := validateShortcuts(saved.Catalog, nil); err != nil {
		return nil, err
	}
	store.catalog = saved.Catalog
	return store, nil
}

func (s *shortcutStore) snapshot() protocol.ShortcutCatalog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.catalog
}

func (s *shortcutStore) save(next protocol.ShortcutCatalog, host HostAdapter) (protocol.ShortcutCatalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next.Revision != s.catalog.Revision {
		return protocol.ShortcutCatalog{}, errConflict
	}
	if next.Revision == maxRevision {
		return protocol.ShortcutCatalog{}, errors.New(language.T("Достигнут предел ревизий каталога"))
	}
	if err := validateShortcuts(next, host); err != nil {
		return protocol.ShortcutCatalog{}, err
	}
	next.Revision++
	data, err := json.Marshal(shortcutFile{shortcutFileVersion, next})
	if err != nil || len(data) > maxShortcutFileBytes || writeRecord(s.path, data) != nil {
		return protocol.ShortcutCatalog{}, errShortcutStorage
	}
	s.catalog = next
	return next, nil
}

var errShortcutStorage = errors.New(language.T("Не удалось сохранить сочетания"))

func isShortcutID(value string) bool {
	return len(value) > len("shortcut.") && strings.HasPrefix(value, "shortcut.") && actionIdentifier.MatchString(value)
}

func validateShortcuts(catalog protocol.ShortcutCatalog, host HostAdapter) error {
	if catalog.Revision == 0 || catalog.Revision > maxRevision || catalog.Shortcuts == nil || len(catalog.Shortcuts) > protocol.MaxShortcuts {
		return errors.New(language.T("Каталог должен содержать до 32 сочетаний и действующую ревизию"))
	}
	seen := map[string]bool{}
	for _, item := range catalog.Shortcuts {
		if !isShortcutID(item.ID) || seen[item.ID] || (host != nil && host.Allows(item.ID)) {
			return errors.New(language.T("У каждого сочетания должен быть уникальный идентификатор"))
		}
		seen[item.ID] = true
		if item.Label == "" || strings.TrimSpace(item.Label) != item.Label || !validActionText(item.Label, 80) {
			return errors.New(language.T("Введите название сочетания длиной до 80 символов"))
		}
		if _, err := shortcutEvents(item.Keys); err != nil {
			return fmt.Errorf(language.T("Выберите от одной до четырёх разных клавиш для «%s»"), item.Label)
		}
	}
	return nil
}

func (s *Server) findShortcut(id string) (protocol.Shortcut, bool) {
	if _, ok := s.host.(shortcutHost); !ok || !isShortcutID(id) || s.host.Allows(id) {
		return protocol.Shortcut{}, false
	}
	for _, item := range s.shortcuts.snapshot().Shortcuts {
		if item.ID == id {
			return item, true
		}
	}
	return protocol.Shortcut{}, false
}

func (s *Server) manageShortcuts(client credential, m protocol.Message) protocol.Message {
	if client.role != "studio" {
		return failure(m.RequestID, "forbidden", language.T("Управление сочетаниями доступно в Studio"))
	}
	if _, ok := s.host.(shortcutHost); !ok {
		return failure(m.RequestID, "unsupported_host", language.T("Bridge не поддерживает сочетания клавиш"))
	}
	if m.Type == "shortcut.list" {
		if _, err := protocol.Decode[struct{}](m.Payload); err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Неверный формат запроса"))
		}
		return protocol.NewMessage("shortcut.catalog", m.RequestID, protocol.ShortcutOptions{
			Catalog: s.shortcuts.snapshot(), Keys: shortcutKeyNames(),
		})
	}
	update, err := protocol.Decode[protocol.ShortcutCatalog](m.Payload)
	if err != nil {
		return failure(m.RequestID, "invalid_payload", language.T("Неверный формат сочетаний"))
	}
	saved, err := s.shortcuts.save(update, s.host)
	switch {
	case errors.Is(err, errConflict):
		return failure(m.RequestID, "conflict", language.T("Каталог изменился. Загрузите актуальную версию."))
	case errors.Is(err, errShortcutStorage):
		return failure(m.RequestID, "storage_error", err.Error())
	case err != nil:
		return failure(m.RequestID, "invalid_shortcut", err.Error())
	}
	s.notify(catalogUpdated)
	return protocol.NewMessage("shortcut.saved", m.RequestID, saved)
}

func (s *Server) executeShortcut(item protocol.Shortcut) (ActionResult, error) {
	if err := s.host.(shortcutHost).SendShortcut(item.Keys); err != nil {
		return ActionResult{}, err
	}
	if s.host.Mode() == "mock" {
		return ActionResult{item.ID, language.T("Сочетание принято в Mock Mode")}, nil
	}
	return ActionResult{item.ID, language.T("Сочетание отправлено Windows")}, nil
}
