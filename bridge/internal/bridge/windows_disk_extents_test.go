package bridge

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestVolumeExtentDiskNumbers(t *testing.T) {
	data := make([]byte, 8+3*24)
	binary.LittleEndian.PutUint32(data, 3)
	for i, number := range []uint32{2, 0, 2} {
		binary.LittleEndian.PutUint32(data[8+i*24:], number)
	}
	if got := diskNumbersInExtents(data); !slices.Equal(got, []uint32{0, 2}) {
		t.Fatalf("expected distinct disk numbers, got %v", got)
	}
	for _, short := range [][]byte{nil, data[:7], data[:len(data)-1]} {
		if got := diskNumbersInExtents(short); len(got) != 0 {
			t.Errorf("incomplete volume extents returned %v", got)
		}
	}
}
