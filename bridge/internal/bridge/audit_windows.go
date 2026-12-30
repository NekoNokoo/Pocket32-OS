package bridge

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func tryExclusiveFileLock(file *os.File) (bool, error) {
	var offset windows.Overlapped
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &offset)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

// Files are flushed by File.Sync and rotation uses MoveFileExW write-through.
func syncAuditDirectory(string) error { return nil }
