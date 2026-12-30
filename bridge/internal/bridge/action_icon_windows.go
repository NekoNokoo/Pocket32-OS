package bridge

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"pocket32.local/pocket32/protocol"
)

const windowsActionIconSize = 32

var errWindowsActionIcon = errors.New("application icon is unavailable")

func (h *windowsHost) actionIcon(id string) (protocol.ImageAsset, error) {
	action, approved := h.actions[id]
	if !approved || action.Kind != "application" || action.Path == nil {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	target, err := resolveWindowsTarget(*action.Path, action.Kind)
	if err != nil || !strings.EqualFold(target, *action.Path) {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	procs, err := loadWindowsIconProcs()
	if err != nil {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	return procs.extract(target, action.Label)
}

type windowsIconProcs struct {
	extractIconEx      *syscall.LazyProc
	destroyIcon        *syscall.LazyProc
	drawIconEx         *syscall.LazyProc
	createCompatibleDC *syscall.LazyProc
	deleteDC           *syscall.LazyProc
	createDIBSection   *syscall.LazyProc
	deleteObject       *syscall.LazyProc
	selectObject       *syscall.LazyProc
	gdiFlush           *syscall.LazyProc
}

var loadWindowsIconProcs = sync.OnceValues(func() (windowsIconProcs, error) {
	dir, err := windowsSystemDirectory()
	if err != nil {
		return windowsIconProcs{}, err
	}
	shell32 := syscall.NewLazyDLL(filepath.Join(dir, "shell32.dll"))
	user32 := syscall.NewLazyDLL(filepath.Join(dir, "user32.dll"))
	gdi32 := syscall.NewLazyDLL(filepath.Join(dir, "gdi32.dll"))
	procs := windowsIconProcs{
		extractIconEx:      shell32.NewProc("ExtractIconExW"),
		destroyIcon:        user32.NewProc("DestroyIcon"),
		drawIconEx:         user32.NewProc("DrawIconEx"),
		createCompatibleDC: gdi32.NewProc("CreateCompatibleDC"),
		deleteDC:           gdi32.NewProc("DeleteDC"),
		createDIBSection:   gdi32.NewProc("CreateDIBSection"),
		deleteObject:       gdi32.NewProc("DeleteObject"),
		selectObject:       gdi32.NewProc("SelectObject"),
		gdiFlush:           gdi32.NewProc("GdiFlush"),
	}
	for _, proc := range []*syscall.LazyProc{procs.extractIconEx, procs.destroyIcon, procs.drawIconEx,
		procs.createCompatibleDC, procs.deleteDC, procs.createDIBSection, procs.deleteObject, procs.selectObject, procs.gdiFlush} {
		if err := proc.Find(); err != nil {
			return windowsIconProcs{}, err
		}
	}
	return procs, nil
})

type iconBitmapInfoHeader struct {
	size          uint32
	width, height int32
	planes, depth uint16
	compression   uint32
	imageSize     uint32
	xPixelsPerM   int32
	yPixelsPerM   int32
	colorsUsed    uint32
	important     uint32
}

func (p windowsIconProcs) extract(target, label string) (protocol.ImageAsset, error) {
	path, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	var icon uintptr
	// Request one embedded icon from the executable's resources.
	count, _, _ := p.extractIconEx.Call(uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&icon)), 0, 1)
	if icon != 0 {
		defer p.destroyIcon.Call(icon)
	}
	if count != 1 || icon == 0 {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}

	// A memory DC created without an explicit device and its GDI flush belong to the calling thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dc, _, _ := p.createCompatibleDC.Call(0)
	if dc == 0 {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	defer p.deleteDC.Call(dc)

	const size = windowsActionIconSize
	info := struct {
		header iconBitmapInfoHeader
		colors [4]byte
	}{header: iconBitmapInfoHeader{
		size: uint32(unsafe.Sizeof(iconBitmapInfoHeader{})), width: size, height: -size,
		planes: 1, depth: 32,
	}}
	var bits unsafe.Pointer
	bitmap, _, _ := p.createDIBSection.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	defer p.deleteObject.Call(bitmap)
	if bits == nil {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	previous, _, _ := p.selectObject.Call(dc, bitmap)
	if previous == 0 || previous == ^uintptr(0) {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	defer p.selectObject.Call(dc, previous)

	// Composite transparency against white using Win32's alpha and mask handling.
	pixels := unsafe.Slice((*byte)(bits), size*size*4)
	for i := range pixels {
		pixels[i] = 255
	}
	const diNormal = 0x0003
	drawn, _, _ := p.drawIconEx.Call(dc, 0, 0, icon, size, size, 0, 0, diNormal)
	flushed, _, _ := p.gdiFlush.Call()
	if drawn == 0 || flushed == 0 {
		return protocol.ImageAsset{}, errWindowsActionIcon
	}
	return packActionIcon(label, size, size, pixels), nil
}
