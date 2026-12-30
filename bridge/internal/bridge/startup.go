package bridge

import "pocket32.local/pocket32/bridge/internal/language"

import "pocket32.local/pocket32/protocol"

type startupHost interface {
	probeSensors(uint16) bool
	loginState() (bool, bool, error)
	setLogin(enabled, tray bool) error
	setSensors(port uint16)
	pickMonitor() (string, error)
	startMonitor(path string) error
}

type startupState struct {
	Login   bool   `json:"login"`
	Tray    bool   `json:"tray"`
	Monitor bool   `json:"monitor"`
	Port    uint16 `json:"port"`
	Warning string `json:"warning,omitempty"`
}

type startupSave struct {
	Login   bool   `json:"login"`
	Tray    bool   `json:"tray"`
	Monitor bool   `json:"monitor"`
	Port    uint16 `json:"port"`
	Choose  bool   `json:"choose"`
}

// StartCompanion runs once after the primary tray instance has acquired its listener.
func (s *Server) StartCompanion() error {
	h, ok := s.host.(startupHost)
	if !ok {
		return nil
	}
	s.startupMu.Lock()
	defer s.startupMu.Unlock()
	pref, err := loadMonitorPreference(s.store.path)
	if err != nil || pref.Port == 0 || pref.Monitor == "" {
		return err
	}
	return h.startMonitor(pref.Monitor)
}

func (s *Server) manageStartup(c credential, m protocol.Message) protocol.Message {
	id := m.RequestID
	h, ok := s.host.(startupHost)
	if !ok || c.role != "studio" {
		return failure(id, "forbidden", language.T("Настройки запуска доступны только в локальной Studio для Windows"))
	}
	if !s.startupMu.TryLock() {
		return failure(id, "busy", language.T("Уже выполняется настройка запуска"))
	}
	defer s.startupMu.Unlock()
	bad := func() protocol.Message {
		return failure(id, "invalid_payload", language.T("Проверьте параметры запуска и порт"))
	}
	if m.Type == "startup.probe" {
		req, err := protocol.Decode[struct {
			Port uint16 `json:"port"`
		}](m.Payload)
		if err != nil || req.Port == 0 {
			return bad()
		}
		return protocol.NewMessage("startup.probed", id, map[string]bool{"available": h.probeSensors(req.Port)})
	}
	before, err := loadMonitorPreference(s.store.path)
	if err != nil {
		return failure(id, "settings", language.T("Не удалось прочитать настройки датчиков"))
	}
	login, tray, err := h.loginState()
	if err != nil {
		return failure(id, "settings", language.T("Не удалось проверить автозапуск Windows"))
	}
	state := startupState{Login: login, Tray: tray, Monitor: before.Monitor != "", Port: before.Port}
	if m.Type == "startup.get" {
		if _, err := protocol.Decode[struct{}](m.Payload); err != nil {
			return bad()
		}
		return protocol.NewMessage("startup.state", id, state)
	}
	v, err := protocol.Decode[startupSave](m.Payload)
	if err != nil || (v.Monitor && v.Port == 0) || (v.Choose && !v.Monitor) {
		return bad()
	}
	next := before
	next.Port = v.Port
	if !v.Monitor {
		next.Monitor = ""
	} else if v.Choose || next.Monitor == "" {
		path, err := h.pickMonitor()
		if err != nil {
			return failure(id, "monitor_path", language.T("Выберите LibreHardwareMonitor.exe на локальном диске"))
		}
		if path == "" {
			return failure(id, "cancelled", language.T("Выбор отменён. Настройки не изменены"))
		}
		next.Monitor = path
	}
	select {
	case <-c.revoked:
		return failure(id, "forbidden", language.T("Сеанс завершён"))
	default:
	}
	if next != before {
		if err := saveMonitorPreference(s.store.path, next); err != nil {
			return failure(id, "settings", language.T("Не удалось сохранить настройки датчиков"))
		}
	}
	if login != v.Login || (login && tray != v.Tray) {
		if err := h.setLogin(v.Login, v.Tray); err != nil {
			if next != before && saveMonitorPreference(s.store.path, before) != nil {
				return failure(id, "settings", language.T("Проверьте настройки датчиков после ошибки записи"))
			}
			return failure(id, "settings", language.T("Windows не удалось изменить автозапуск Pocket32"))
		}
	}
	h.setSensors(v.Port)
	state = startupState{Login: v.Login, Tray: v.Tray, Monitor: v.Monitor, Port: v.Port}
	if v.Monitor && h.startMonitor(next.Monitor) != nil {
		state.Warning = language.T("Настройки сохранены. Не удалось запустить LibreHardwareMonitor. Проверьте файл и разрешение Windows.")
	}
	return protocol.NewMessage("startup.state", id, state)
}
