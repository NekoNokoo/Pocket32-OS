package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/language"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"pocket32.local/pocket32/protocol"
)

// Use registered local executable paths only. Never invoke an uninstall
// command, shell association, arbitrary shortcut or registry arguments.
func (h *windowsHost) launchTargets() []appTarget {
	items := map[string]appTarget{}
	add := func(path string) {
		path = filepath.FromSlash(strings.Trim(strings.TrimSpace(path), `"`))
		if !validActionTarget(path, "application") {
			return
		}
		file := filepath.Base(path)
		label := applicationText(strings.TrimSuffix(file, filepath.Ext(file)), 60)
		lower := strings.ToLower(label)
		if lower == "steam" {
			label = "Steam"
		}
		if label == "" || strings.HasPrefix(lower, "unins") || strings.HasPrefix(lower, "setup") || lower == "update" || lower == "updater" {
			return
		}
		target, err := resolveWindowsTarget(path, "application")
		if err != nil {
			return
		}
		if !strings.EqualFold(target, path) {
			return
		}
		items[strings.ToLower(target)] = appTarget{label, target}
	}
	for _, source := range []struct {
		root registry.Key
		view uint32
	}{
		{registry.LOCAL_MACHINE, registry.WOW64_64KEY},
		{registry.LOCAL_MACHINE, registry.WOW64_32KEY},
		{registry.CURRENT_USER, 0},
	} {
		for _, base := range []string{`Software\Microsoft\Windows\CurrentVersion\App Paths`, uninstallRegistryPath} {
			key, err := registry.OpenKey(source.root, base, registry.ENUMERATE_SUB_KEYS|source.view)
			if err != nil {
				continue
			}
			names, _ := key.ReadSubKeyNames(applicationScanLimit)
			for _, name := range names {
				entry, err := registry.OpenKey(key, name, registry.QUERY_VALUE|source.view)
				if err != nil {
					continue
				}
				if base == uninstallRegistryPath {
					path, _, _ := entry.GetStringValue("DisplayIcon")
					item := readDesktopApplication(entry)
					if target := registeredApplicationIcon(path, item.Name); target != "" {
						add(target)
					}
				} else {
					path, _, _ := entry.GetStringValue("")
					if strings.EqualFold(name, filepath.Base(strings.Trim(path, `"`))) {
						add(path)
					}
				}
				entry.Close()
			}
			key.Close()
		}
	}
	if steam, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		path, _, _ := steam.GetStringValue("SteamExe")
		if path == "" {
			if dir, _, err := steam.GetStringValue("SteamPath"); err == nil {
				path = filepath.Join(dir, "Steam.exe")
			}
		}
		if strings.EqualFold(filepath.Base(filepath.FromSlash(path)), "steam.exe") {
			add(path)
		}
		steam.Close()
	}
	out := make([]appTarget, 0, len(items))
	for _, a := range items {
		out = append(out, a)
	}
	return out
}

// Keep the executable open without sharing write/delete through process start.
func guardedApp(path string) (*os.File, string, error) {
	for n := 0; ; n++ {
		file, digest, err := openGuardedApp(path)
		switch {
		case err == nil:
			return file, digest, nil
		case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
			if n == 4 {
				return nil, "", errBinaryBusy
			}
			time.Sleep(time.Duration(50<<n) * time.Millisecond)
		case errors.Is(err, os.ErrNotExist):
			return nil, "", errBinaryMissing
		case errors.Is(err, os.ErrPermission):
			return nil, "", errBinaryDenied
		default:
			return nil, "", errBinaryUnavailable
		}
	}
}

func openGuardedApp(path string) (*os.File, string, error) {
	if !validActionTarget(path, "application") {
		return nil, "", errAppChanged
	}
	target, err := resolveWindowsTarget(path, "application")
	if err != nil {
		return nil, "", err
	}
	if !strings.EqualFold(target, path) {
		return nil, "", errAppChanged
	}
	ptr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return nil, "", err
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, "", err
	}
	file := os.NewFile(uintptr(handle), target)
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		file.Close()
		return nil, "", err
	}
	return file, hex.EncodeToString(hash.Sum(nil)), nil
}

func (h *windowsHost) appFingerprint(path string) (string, error) {
	file, digest, err := guardedApp(path)
	if file != nil {
		file.Close()
	}
	return digest, err
}

func (h *windowsHost) runApplication(a appGrant) (ActionResult, error) {
	if a.Shortcut != "" {
		link, current, err := openAppShortcut(a.Shortcut)
		if err != nil {
			return ActionResult{}, errLinkUnavailable
		}
		defer link.Close()
		if err := a.checkTarget(current); err != nil {
			return ActionResult{}, err
		}
	}
	file, err := approvedBinary(a)
	if err != nil {
		return ActionResult{}, err
	}
	defer file.Close()
	dir := a.WorkingDir
	if dir == "" {
		dir = filepath.Dir(a.Path)
	}
	if !h.validAppDir(dir) {
		return ActionResult{}, errWorkingDir
	}
	cmd := exec.Command(a.Path, a.Args...)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		switch {
		case errors.Is(err, windows.ERROR_ELEVATION_REQUIRED):
			return ActionResult{}, errStartElevation
		case errors.Is(err, windows.ERROR_BAD_EXE_FORMAT):
			return ActionResult{}, errStartInvalid
		case errors.Is(err, windows.ERROR_ACCESS_DENIED):
			return ActionResult{}, errStartDenied
		case errors.Is(err, os.ErrNotExist):
			return ActionResult{}, errBinaryMissing
		default:
			return ActionResult{}, errStartFailed
		}
	}
	cmd.Process.Release()
	return ActionResult{a.ID, language.T("Приложение запущено")}, nil
}
func approvedBinary(a appGrant) (*os.File, error) {
	file, digest, err := guardedApp(a.Path)
	if err != nil {
		return nil, err
	}
	if a.Digest == digest {
		return file, nil
	}
	if a.Strict || a.Signer == "" {
		file.Close()
		return nil, errBinaryChanged
	}
	if !a.acceptsBinary(digest, verifiedAppSigner(file)) {
		file.Close()
		return nil, errSignerChanged
	}
	return file, nil
}

func (h *windowsHost) appIcon(a appGrant) (protocol.ImageAsset, error) {
	file, err := approvedBinary(a)
	if err != nil {
		return protocol.ImageAsset{}, err
	}
	defer file.Close()
	if a.Manual {
		if a.Icon == nil {
			return protocol.ImageAsset{}, errWindowsActionIcon
		}
		return *a.Icon, nil
	}
	procs, err := loadWindowsIconProcs()
	if err != nil {
		return protocol.ImageAsset{}, err
	}
	return procs.extract(a.Path, a.Label)
}
