package windowsshell

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shellExecute   = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW")
	ole32          = windows.NewLazySystemDLL("ole32.dll")
	coInitialize   = ole32.NewProc("CoInitializeEx")
	coUninitialize = ole32.NewProc("CoUninitialize")
)

// Open delegates a file, folder or URL to the current user's Windows association.
func Open(value string) error {
	if err := shellExecute.Find(); err != nil {
		return err
	}
	if err := coInitialize.Find(); err != nil {
		return err
	}
	if err := coUninitialize.Find(); err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("open")

	// Some Shell extensions require a COM single-threaded apartment.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const apartmentThreaded = 0x2
	const disableOLE1DDE = 0x4
	status, _, _ := coInitialize.Call(0, apartmentThreaded|disableOLE1DDE)
	if int32(status) < 0 {
		return fmt.Errorf("CoInitializeEx failed: HRESULT 0x%08x", uint32(status))
	}
	defer coUninitialize.Call()
	const showNormal = 1
	result, _, _ := shellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, showNormal)
	if result <= 32 {
		return fmt.Errorf("ShellExecuteW returned code %d", result)
	}
	return nil
}
