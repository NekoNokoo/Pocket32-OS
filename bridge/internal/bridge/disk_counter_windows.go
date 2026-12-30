//go:build windows

package bridge

import (
	"math"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var nativeWindowsDisk = windowsCounterSampler[diskThroughput]{open: openWindowsDiskQuery}

type pdhDiskQuery struct {
	*pdhQuery
	read, write uintptr
}

func openWindowsDiskQuery() windowsCounterQuery[diskThroughput] {
	api := loadWindowsPDH()
	root := windowsSystemVolumeRoot()
	if api == nil || len(root) == 0 {
		return nil
	}
	instance := logicalDiskInstance(windows.UTF16ToString(root), "")
	if instance == "" {
		instance = logicalDiskInstance("", volumeDeviceName(root))
	}
	if instance == "" {
		return nil
	}
	query := api.startQuery()
	if query == nil {
		return nil
	}
	prefix := `\LogicalDisk(` + instance + `)\Disk `
	read := query.addEnglish(prefix + "Read Bytes/sec")
	write := query.addEnglish(prefix + "Write Bytes/sec")
	if read == 0 && write == 0 {
		query.close()
		return nil
	}
	return &pdhDiskQuery{pdhQuery: query, read: read, write: write}
}

func windowsVolumeGUID(root []uint16) string {
	var guidPath [windows.MAX_PATH]uint16
	if windows.GetVolumeNameForVolumeMountPoint(&root[0], &guidPath[0], uint32(len(guidPath))) != nil {
		return ""
	}
	return strings.TrimSuffix(windows.UTF16ToString(guidPath[:]), `\`)
}

func volumeDeviceName(root []uint16) string {
	name, ok := strings.CutPrefix(windowsVolumeGUID(root), `\\?\`)
	if !ok {
		return ""
	}
	guid, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return ""
	}
	var target [512]uint16
	if _, err := windows.QueryDosDevice(guid, &target[0], uint32(len(target))); err != nil {
		return ""
	}
	return windows.UTF16ToString(target[:])
}

// PDH_FMT_COUNTERVALUE with the floating-point union stored as bits.
type pdhFormattedValue struct {
	status uint32
	_      uint32
	value  uint64
}

func (q *pdhDiskQuery) value() diskThroughput {
	return diskThroughput{read: q.rate(q.read), write: q.rate(q.write)}
}

func (q *pdhDiskQuery) rate(counter uintptr) metricValue {
	if counter == 0 {
		return metricValue{}
	}
	var result pdhFormattedValue
	status, _, _ := q.api.getFormattedCounterValue.Call(counter, pdhFormatDouble|pdhFormatNoScale|pdhFormatNoCap,
		0, uintptr(unsafe.Pointer(&result)))
	if uint32(status) != 0 || (result.status != pdhValidData && result.status != pdhNewData) {
		return metricValue{}
	}
	return bytesPerSecondMetric(math.Float64frombits(result.value))
}
