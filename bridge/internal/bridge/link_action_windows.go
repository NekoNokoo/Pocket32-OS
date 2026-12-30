//go:build windows

package bridge

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"pocket32.local/pocket32/bridge/internal/language"
	"strings"

	"golang.org/x/sys/windows"
)

func openWindowsLinkForReading(path string) (*os.File, [sha256.Size]byte, error) {
	target, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	handle, err := windows.CreateFile(target, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	file := os.NewFile(uintptr(handle), path)
	digest, err := windowsLinkDigest(file)
	if err != nil {
		file.Close()
		return nil, [sha256.Size]byte{}, err
	}
	return file, digest, nil
}

type windowsLink struct {
	path   string
	digest [sha256.Size]byte
}

func pinWindowsLink(path string) (windowsLink, error) {
	target, err := resolveWindowsTarget(path, "link")
	if err != nil {
		return windowsLink{}, err
	}
	file, digest, err := openWindowsLinkForReading(target)
	if err != nil {
		return windowsLink{}, err
	}
	file.Close()
	return windowsLink{path: target, digest: digest}, nil
}

func executeWindowsLink(ctx context.Context, id string, link windowsLink, open func(string) error) (ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	target, err := resolveWindowsTarget(link.path, "link")
	if err != nil {
		return ActionResult{}, err
	}
	if !strings.EqualFold(target, link.path) {
		return ActionResult{}, errors.New("shortcut path has changed since startup")
	}
	file, digest, err := openWindowsLinkForReading(target)
	if err != nil {
		return ActionResult{}, err
	}
	defer file.Close()
	if digest != link.digest {
		return ActionResult{}, errors.New("shortcut contents have changed since startup")
	}
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	if err := open(target); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{id, language.T("Запрос на запуск ярлыка отправлен")}, nil
}
