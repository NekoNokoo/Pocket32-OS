//go:build windows

package bridge

import (
	"encoding/binary"
	"errors"

	"golang.org/x/sys/windows"
)

func windowsSystemDiskNumbers() []uint32 {
	root := windowsSystemVolumeRoot()
	if len(root) == 0 {
		return nil
	}
	guid := windowsVolumeGUID(root)
	if guid == "" {
		return nil
	}
	path, err := windows.UTF16PtrFromString(guid)
	if err != nil {
		return nil
	}
	handle, err := windows.CreateFile(path, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(handle)

	// IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS is a buffered FILE_ANY_ACCESS query.
	const getVolumeDiskExtents = 0x00560000
	data := make([]byte, volumeExtentHeader+16*volumeExtentSize)
	var used uint32
	err = windows.DeviceIoControl(handle, getVolumeDiskExtents, nil, 0, &data[0], uint32(len(data)), &used, nil)
	if errors.Is(err, windows.ERROR_MORE_DATA) && used >= 4 {
		count := binary.LittleEndian.Uint32(data)
		if count <= 16 || count > 4096 {
			return nil
		}
		data = make([]byte, volumeExtentHeader+int(count)*volumeExtentSize)
		err = windows.DeviceIoControl(handle, getVolumeDiskExtents, nil, 0, &data[0], uint32(len(data)), &used, nil)
	}
	if err != nil || used > uint32(len(data)) {
		return nil
	}
	return diskNumbersInExtents(data[:used])
}
