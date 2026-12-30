package bridge

import (
	"encoding/binary"
	"slices"
)

const (
	volumeExtentHeader = 8
	volumeExtentSize   = 24
)

func diskNumbersInExtents(data []byte) []uint32 {
	if len(data) < volumeExtentHeader {
		return nil
	}
	count := binary.LittleEndian.Uint32(data)
	if count == 0 || uint64(count) > uint64((len(data)-volumeExtentHeader)/volumeExtentSize) {
		return nil
	}
	disks := make([]uint32, count)
	for i := range disks {
		disks[i] = binary.LittleEndian.Uint32(data[volumeExtentHeader+i*volumeExtentSize:])
	}
	slices.Sort(disks)
	return slices.Compact(disks)
}
