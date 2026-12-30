package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Inno Setup checks this marker before changing an installed copy.
func registerInstalledBridge() (func(), error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(filepath.Base(executable), "Pocket32-Bridge.exe") && launchMode != "browser" {
		return func() {}, nil
	}
	name := syscall.StringToUTF16Ptr(`Local\Pocket32.Bridge.Installed.37cfca20`)
	handle, err := windows.CreateMutex(nil, false, name)
	if handle == 0 {
		return nil, fmt.Errorf("register installed Bridge: %w", err)
	}
	return func() { _ = windows.CloseHandle(handle) }, nil
}

func trayInstanceName(port int) *uint16 {
	return syscall.StringToUTF16Ptr("Local\\Pocket32.Bridge.Tray.37cfca20." + strconv.Itoa(port))
}

// The marker has the process token's default DACL and lives in this Windows
// session. Keep its handle only while the matching loopback listener is active.
func registerTrayInstance(port int) (func(), error) {
	const manualReset = 1
	const signaled = 1
	handle, _, err := kernel32.NewProc("CreateEventW").Call(0, manualReset, signaled, uintptr(unsafe.Pointer(trayInstanceName(port))))
	if handle == 0 {
		return nil, fmt.Errorf("CreateEventW: %w", err)
	}
	dispose := sync.OnceFunc(func() { _ = syscall.CloseHandle(syscall.Handle(handle)) })
	if errors.Is(err, syscall.ERROR_ALREADY_EXISTS) {
		dispose()
		return nil, fmt.Errorf("tray instance marker already exists on port %d", port)
	}
	return dispose, nil
}

func trayInstanceRunning(port int) bool {
	const synchronize = 0x00100000
	handle, _, _ := kernel32.NewProc("OpenEventW").Call(synchronize, 0, uintptr(unsafe.Pointer(trayInstanceName(port))))
	if handle == 0 {
		return false
	}
	defer syscall.CloseHandle(syscall.Handle(handle))
	const objectSignaled = 0
	state, _, _ := kernel32.NewProc("WaitForSingleObject").Call(handle, 0)
	return state == objectSignaled
}
