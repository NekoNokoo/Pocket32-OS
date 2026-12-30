//go:build windows

package bridge

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	dxgiErrorNotFound = 0x887a0002
	dxgiFlagSoftware  = 2
)

var createDXGIFactory1 = windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")

// IDXGIFactory1.
type dxgiFactory struct {
	vtable *struct {
		_             [2]uintptr
		release       uintptr
		_             [9]uintptr
		enumAdapters1 uintptr
	}
}

// IDXGIAdapter1.
type dxgiAdapter struct {
	vtable *struct {
		_        [2]uintptr
		release  uintptr
		_        [7]uintptr
		getDesc1 uintptr
	}
}

// DXGI_ADAPTER_DESC1.
type dxgiAdapterDesc struct {
	_                 [128]uint16
	_                 [4]uint32
	dedicatedBytes    uintptr
	_                 [2]uintptr
	luidLow, luidHigh uint32
	flags             uint32
}

func readDXGIAdapters() []vramAdapter {
	if createDXGIFactory1.Find() != nil {
		return nil
	}
	// IID_IDXGIFactory1.
	iid := windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba,
		Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory *dxgiFactory
	status, _, _ := createDXGIFactory1.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if uint32(status) != 0 || factory == nil {
		return nil
	}
	defer syscall.SyscallN(factory.vtable.release, uintptr(unsafe.Pointer(factory)))

	var adapters []vramAdapter
	for i := uintptr(0); ; i++ {
		var adapter *dxgiAdapter
		status, _, _ := syscall.SyscallN(factory.vtable.enumAdapters1, uintptr(unsafe.Pointer(factory)),
			i, uintptr(unsafe.Pointer(&adapter)))
		if uint32(status) == dxgiErrorNotFound {
			return adapters
		}
		if uint32(status) != 0 || adapter == nil {
			return nil
		}
		var desc dxgiAdapterDesc
		status, _, _ = syscall.SyscallN(adapter.vtable.getDesc1, uintptr(unsafe.Pointer(adapter)), uintptr(unsafe.Pointer(&desc)))
		syscall.SyscallN(adapter.vtable.release, uintptr(unsafe.Pointer(adapter)))
		if uint32(status) == 0 {
			adapters = append(adapters, vramAdapter{
				luidHigh: desc.luidHigh, luidLow: desc.luidLow, dedicatedBytes: uint64(desc.dedicatedBytes),
				software: desc.flags&dxgiFlagSoftware != 0,
			})
		}
	}
}
