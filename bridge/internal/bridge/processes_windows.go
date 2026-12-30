//go:build windows

package bridge

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (*windowsHost) processes() ([]processSummary, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	items := make([]processSummary, 0, 256)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		items = append(items, processSummary{PID: entry.ProcessID, Name: windows.UTF16ToString(entry.ExeFile[:]), Threads: entry.Threads})
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return items, nil
}
