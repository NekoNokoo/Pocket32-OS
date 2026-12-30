//go:build windows

package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/language"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getBinaryType = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetBinaryTypeW")

func resolveWindowsOpenPath(path string) (string, error) {
	resolved, info, err := resolveWindowsLocalPath(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return resolved, nil
	}
	if !info.Mode().IsRegular() || !openDocumentExtension(filepath.Ext(resolved)) {
		return "", errors.New("open target must be a document or a folder")
	}
	if err := getBinaryType.Find(); err != nil {
		return "", err
	}
	target, err := windows.UTF16PtrFromString(resolved)
	if err != nil {
		return "", err
	}
	var binaryType uint32
	if result, _, _ := getBinaryType.Call(uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(&binaryType))); result != 0 {
		return "", errors.New("open target is a Windows executable")
	}
	return resolved, nil
}

func resolveWindowsLocalPath(path string) (string, os.FileInfo, error) {
	if !validWindowsOpenPath(path) || !localWindowsDrive(path) {
		return "", nil, errors.New("target must be on a local drive")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	if !validWindowsActionPath(resolved) || !localWindowsDrive(resolved) {
		return "", nil, errors.New("target resolves outside the allowed paths")
	}
	info, err := os.Stat(resolved)
	return resolved, info, err
}

func openDocumentExtension(extension string) bool {
	switch strings.ToLower(extension) {
	case ".exe", ".com", ".bat", ".cmd", ".ps1", ".psm1", ".psd1", ".vbs", ".vbe", ".js", ".jse", ".wsf", ".wsh", ".hta",
		".msi", ".msp", ".msix", ".appx", ".msixbundle", ".appxbundle", ".scr", ".cpl", ".dll", ".ocx", ".lnk", ".url", ".pif", ".scf",
		".reg", ".msc", ".appref-ms", ".application", ".inf", ".sct", ".jar", ".py", ".pyw":
		return false
	default:
		return true
	}
}

func executeWindowsOpen(ctx context.Context, action windowsActionConfig, open func(string) error) (ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	if !validWindowsOpenTarget(action.Path, action.URL) {
		return ActionResult{}, errors.New("invalid open target")
	}
	var target string
	if action.Path != nil {
		resolved, err := resolveWindowsOpenPath(*action.Path)
		if err != nil {
			return ActionResult{}, err
		}
		if !strings.EqualFold(resolved, *action.Path) {
			return ActionResult{}, errors.New("open target has changed since startup")
		}
		target = resolved
	} else {
		target = *action.URL
	}
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	if err := open(target); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{action.ID, language.T("Запрос на открытие отправлен")}, nil
}
