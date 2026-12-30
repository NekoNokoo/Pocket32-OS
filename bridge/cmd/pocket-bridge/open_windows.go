package main

import (
	"fmt"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"pocket32.local/pocket32/bridge/internal/windowsshell"
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var windowsShell = sync.OnceValues(func() (*syscall.LazyDLL, error) {
	return windowsSystemDLL("shell32.dll")
})

func windowsSystemDLL(name string) (*syscall.LazyDLL, error) {
	var system [syscall.MAX_PATH]uint16
	length, _, err := kernel32.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if length == 0 {
		return nil, fmt.Errorf("GetSystemDirectoryW: %w", err)
	}
	if length >= uintptr(len(system)) {
		return nil, fmt.Errorf("Windows system directory exceeds MAX_PATH")
	}
	library := syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(system[:length]), name))
	if err := library.Load(); err != nil {
		return nil, err
	}
	return library, nil
}

func openBrowser(url string) error {
	return windowsshell.Open(url)
}
