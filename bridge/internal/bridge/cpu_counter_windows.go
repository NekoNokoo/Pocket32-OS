//go:build windows

package bridge

import (
	"math"
	"math/bits"
	"unsafe"

	"golang.org/x/sys/windows"
)

var nativeLogicalCPU = windowsCounterSampler[logicalCPUMetrics]{open: openWindowsLogicalCPUQuery}

var (
	getActiveProcessorCount          = kernel32.NewProc("GetActiveProcessorCount")
	getLogicalProcessorInformationEx = kernel32.NewProc("GetLogicalProcessorInformationEx")
	callNtPowerInformation           = windows.NewLazySystemDLL("powrprof.dll").NewProc("CallNtPowerInformation")
)

const allProcessorGroups = 0xffff

func readWindowsCPUFrequency() metricValue {
	if getActiveProcessorCount.Find() != nil || callNtPowerInformation.Find() != nil {
		return metricValue{}
	}
	count, _, _ := getActiveProcessorCount.Call(allProcessorGroups)
	if count == 0 || count > 4096 {
		return metricValue{}
	}
	processors := make([]processorPowerInformation, count)
	const processorInformation = 11
	status, _, _ := callNtPowerInformation.Call(processorInformation, 0, 0,
		uintptr(unsafe.Pointer(&processors[0])), count*unsafe.Sizeof(processors[0]))
	if uint32(status) != 0 {
		return metricValue{}
	}
	return cpuFrequency(processors)
}

func addNativeWindowsCPUAvailability(metrics map[string]Metric) {
	// WOW64 may fold higher-numbered processors into the 32-bit affinity mask.
	if bits.UintSize != 64 || getLogicalProcessorInformationEx.Find() != nil {
		return
	}
	count, _, _ := getActiveProcessorCount.Call(allProcessorGroups)
	if count == 0 || count > maxLogicalCPUs {
		return
	}
	var length uint32
	_, _, _ = getLogicalProcessorInformationEx.Call(windowsRelationGroup, 0, uintptr(unsafe.Pointer(&length)))
	if length < windowsGroupHeader || length > windowsGroupHeader+windowsGroupInfo64*uint32(count) {
		return
	}
	buffer := make([]byte, length)
	ok, _, _ := getLogicalProcessorInformationEx.Call(windowsRelationGroup, uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&length)))
	if ok != 0 && length <= uint32(len(buffer)) {
		addWindowsCPUAvailability(metrics, buffer[:length], int(count))
	}
}

func activeWindowsCPUGroupSizes() []int {
	groups, _, _ := getActiveProcessorGroupCount.Call()
	if groups < 2 || groups > maxLogicalCPUs {
		return nil
	}
	sizes := make([]int, groups)
	for group := range sizes {
		count, _, _ := getActiveProcessorCount.Call(uintptr(group))
		sizes[group] = int(count)
	}
	return sizes
}

type pdhLogicalCPUQuery struct{ *pdhGPUQuery }

func openWindowsLogicalCPUQuery() windowsCounterQuery[logicalCPUMetrics] {
	if api := loadWindowsPDH(); api != nil {
		if query := api.openCounter(`\Processor Information(*)\% Processor Time`); query != nil {
			return &pdhLogicalCPUQuery{query}
		}
	}
	return nil
}

func (q *pdhLogicalCPUQuery) value() logicalCPUMetrics {
	buffer, used, count := q.formattedItems(pdhFormatDouble)
	items := pdhItems(buffer, used, count)
	samples := make([]processorSample, 0, len(items))
	for _, item := range items {
		name := pdhBufferString(buffer, used, item.name)
		if name != "" {
			samples = append(samples, processorSample{name, math.Float64frombits(item.value), item.status == pdhValidData || item.status == pdhNewData})
		}
	}
	return logicalCPUUsage(samples)
}
