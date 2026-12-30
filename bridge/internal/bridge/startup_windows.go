package bridge

import (
	"errors"
	"os"
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/language"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const loginKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const loginValue = "Pocket32 Studio"
const monitorName = "LibreHardwareMonitor.exe"

func loginCommand(tray bool) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	cmd := `"` + exe + `" --tray`
	if !tray {
		cmd += " --browser"
	}
	if len(utf16.Encode([]rune(cmd))) > 259 {
		return "", errors.New("startup command too long")
	}
	return cmd, nil
}

func (*windowsHost) loginState() (bool, bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, loginKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, true, nil
	}
	if err != nil {
		return false, true, err
	}
	defer key.Close()
	value, _, err := key.GetStringValue(loginValue)
	if errors.Is(err, registry.ErrNotExist) {
		return false, true, nil
	}
	return err == nil, !strings.HasSuffix(value, " --browser"), err
}

func (*windowsHost) setLogin(enabled, tray bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, loginKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if !enabled {
		err = key.DeleteValue(loginValue)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	cmd, err := loginCommand(tray)
	if err != nil {
		return err
	}
	return key.SetStringValue(loginValue, cmd)
}

func (h *windowsHost) setSensors(port uint16) {
	if port == 0 {
		h.monitor.Store(nil)
		return
	}
	h.monitor.Store(newHardwareMonitor(port, windowsSystemDiskNumbers))
}

func monitorExecutable(path string) (string, error) {
	if !validWindowsActionPath(path) || !strings.EqualFold(filepath.Base(path), monitorName) {
		return "", errAppChanged
	}
	resolved, err := resolveWindowsTarget(path, "application")
	if err != nil || !strings.EqualFold(resolved, path) {
		return "", errAppChanged
	}
	return resolved, nil
}
func (*windowsHost) pickMonitor() (string, error) {
	path, err := pickWindowsFile(language.T("Pocket32 — Выберите LibreHardwareMonitor.exe для запуска вместе с Pocket32"), "LibreHardwareMonitor.exe\x00LibreHardwareMonitor.exe")
	if err != nil || path == "" {
		return "", err
	}
	return monitorExecutable(path)
}
func (h *windowsHost) startMonitor(path string) error {
	resolved, err := monitorExecutable(path)
	if err != nil {
		return err
	}
	items, err := h.processes()
	if err != nil {
		return err
	}
	for _, item := range items {
		if strings.EqualFold(item.Name, monitorName) {
			return nil
		}
	}
	file, err := windows.UTF16PtrFromString(resolved)
	if err != nil {
		return err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(resolved))
	if err != nil {
		return err
	}
	// Use the ordinary Windows open verb. Any required elevation remains interactive.
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), file, nil, dir, windows.SW_SHOWMINNOACTIVE)
}

func (*windowsHost) probeSensors(port uint16) bool {
	for _, reading := range newHardwareMonitor(port, nil).read() {
		if reading.ok {
			return true
		}
	}
	return false
}
