package bridge

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var moveFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")

func replaceRecord(source, destination string) error {
	from, err := replacePath(source)
	if err != nil {
		return err
	}
	to, err := replacePath(destination)
	if err != nil {
		return err
	}
	const replaceExisting = 0x1
	const writeThrough = 0x8
	result, _, callErr := moveFileEx.Call(
		uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), replaceExisting|writeThrough,
	)
	if result == 0 {
		return callErr
	}
	return nil
}

func replacePath(path string) (*uint16, error) {
	const extended = "\\\\?\\"
	if strings.HasPrefix(path, extended) || strings.HasPrefix(path, "\\\\.\\") {
		return syscall.UTF16PtrFromString(path)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if len(absolute) >= 248 {
		// Extended paths must be absolute and use Win32 backslashes.
		if suffix, unc := strings.CutPrefix(absolute, "\\\\"); unc {
			absolute = extended + "UNC\\" + suffix
		} else {
			absolute = extended + absolute
		}
	}
	return syscall.UTF16PtrFromString(absolute)
}
