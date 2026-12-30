package bridge

import (
	"errors"
	"path/filepath"
	"testing"

	"pocket32.local/pocket32/protocol"
)

type startupTestHost struct {
	MockHost
	enabled, tray, fail, cancel bool
	port                        uint16
	starts                      int
}

func (h *startupTestHost) loginState() (bool, bool, error) { return h.enabled, h.tray, nil }
func (h *startupTestHost) setLogin(enabled, tray bool) error {
	if h.fail {
		return errors.New("denied")
	}
	h.enabled, h.tray = enabled, tray
	return nil
}
func (h *startupTestHost) setSensors(port uint16) { h.port = port }
func (h *startupTestHost) pickMonitor() (string, error) {
	if h.cancel {
		return "", nil
	}
	return "local-only", nil
}
func (h *startupTestHost) startMonitor(path string) error { h.starts++; return nil }

func TestStudioStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	h := &startupTestHost{}
	s := Server{host: h, store: &Store{path: path}}
	call := func(role, kind string, payload any) protocol.Message {
		m, _ := s.handle(credential{role: role}, protocol.NewMessage(kind, "req", payload))
		return m
	}
	if err := SaveHardwareMonitorPort(path, 8085); err != nil {
		t.Fatal(err)
	}
	settings := map[string]any{"login": true, "tray": true, "monitor": true, "port": 8085, "choose": true}
	for _, kind := range []string{"startup.get", "startup.save"} {
		if call("device", kind, settings).Type != "error" {
			t.Fatal("device accepted")
		}
	}
	if m := call("studio", "startup.get", struct{}{}); m.Type != "startup.state" {
		t.Fatal(string(m.Payload))
	}
	if call("studio", "startup.save", map[string]any{"path": "bad"}).Type != "error" {
		t.Fatal("path accepted")
	}
	if call("studio", "startup.save", map[string]any{}).Type != "error" {
		t.Fatal("missing keys accepted")
	}
	h.cancel = true
	if call("studio", "startup.save", settings).Type != "error" || h.enabled || h.starts != 0 {
		t.Fatal("cancel applied changes")
	}
	h.cancel = false
	h.fail = true
	if call("studio", "startup.save", settings).Type != "error" || h.starts != 0 {
		t.Fatal("login failure ignored")
	}
	if v, err := loadMonitorPreference(path); err != nil || v.Monitor != "" || v.Port != 8085 {
		t.Fatal("failed to restore settings")
	}
	h.fail = false
	m := call("studio", "startup.save", settings)
	if m.Type != "startup.state" || !h.enabled || !h.tray || h.port != 8085 || h.starts != 1 {
		t.Fatal(string(m.Payload))
	}
	if err := s.StartCompanion(); err != nil || h.starts != 2 {
		t.Fatal("saved monitor not started")
	}
	if err := SaveHardwareMonitorPort(path, 9090); err != nil {
		t.Fatal(err)
	}
	if m := call("studio", "startup.get", struct{}{}); string(m.Payload) != `{"login":true,"tray":true,"monitor":true,"port":9090}` {
		t.Fatal(string(m.Payload))
	}
	settings["login"], settings["monitor"], settings["choose"], settings["port"] = false, false, false, 0
	if m := call("studio", "startup.save", settings); m.Type != "startup.state" || h.enabled || h.port != 0 {
		t.Fatal(string(m.Payload))
	}
	if err := s.StartCompanion(); err != nil || h.starts != 2 {
		t.Fatal("disabled monitor started")
	}
}

func (h *startupTestHost) openPanel(panel string, profile string) error { return nil }

func TestDesktopTools(t *testing.T) {
	s := Server{host: &startupTestHost{}, store: &Store{path: "test"}}
	call := func(role, kind string, payload any) string {
		m, _ := s.handle(credential{role: role}, protocol.NewMessage(kind, "req", payload))
		return m.Type
	}
	for _, kind := range []string{"desktop.open", "startup.probe"} {
		if call("device", kind, map[string]any{"panel": "updates"}) != "error" {
			t.Fatal("device accepted")
		}
	}
	if call("studio", "desktop.open", map[string]string{"panel": "updates"}) != "desktop.opened" {
		t.Fatal("dialog unavailable")
	}
	if call("studio", "startup.probe", map[string]int{"port": 0}) != "error" {
		t.Fatal("port accepted")
	}
	if call("studio", "startup.probe", map[string]int{"port": 8085}) != "startup.probed" {
		t.Fatal("sensor probe unavailable")
	}
}

func (*startupTestHost) probeSensors(port uint16) bool { return port == 8085 }
