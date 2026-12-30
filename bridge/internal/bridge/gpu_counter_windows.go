//go:build windows

package bridge

import (
	"math"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	pdhValidData     = 0
	pdhNewData       = 1
	pdhMoreData      = 0x800007D2
	pdhFormatDouble  = 0x00000200
	pdhFormatLarge   = 0x00000400
	pdhFormatNoScale = 0x00001000
	pdhFormatNoCap   = 0x00008000

	maxPDHInfoBytes  = 16 << 10
	maxPDHArrayBytes = 4 << 20
)

// Client sessions share each system-wide PDH query through its sampler.
// The sampler serializes calls and reopens failed queries.
var nativeWindowsGraphics = windowsCounterSampler[graphicsReadings]{open: openWindowsGraphicsQuery}

type windowsPDH struct {
	openQuery, closeQuery, addEnglishCounter, getCounterInfo, removeCounter,
	addCounter, collectQueryData, getFormattedCounterArray, getFormattedCounterValue *syscall.LazyProc
}

var loadWindowsPDH = sync.OnceValue(func() *windowsPDH {
	dir, err := windowsSystemDirectory()
	if err != nil {
		return nil
	}
	dll := syscall.NewLazyDLL(filepath.Join(dir, "pdh.dll"))
	api := &windowsPDH{
		openQuery:                dll.NewProc("PdhOpenQueryW"),
		closeQuery:               dll.NewProc("PdhCloseQuery"),
		addEnglishCounter:        dll.NewProc("PdhAddEnglishCounterW"),
		getCounterInfo:           dll.NewProc("PdhGetCounterInfoW"),
		removeCounter:            dll.NewProc("PdhRemoveCounter"),
		addCounter:               dll.NewProc("PdhAddCounterW"),
		collectQueryData:         dll.NewProc("PdhCollectQueryData"),
		getFormattedCounterArray: dll.NewProc("PdhGetFormattedCounterArrayW"),
		getFormattedCounterValue: dll.NewProc("PdhGetFormattedCounterValue"),
	}
	for _, proc := range []*syscall.LazyProc{
		api.openQuery, api.closeQuery, api.addEnglishCounter, api.getCounterInfo,
		api.removeCounter, api.addCounter, api.collectQueryData, api.getFormattedCounterArray, api.getFormattedCounterValue,
	} {
		if proc.Find() != nil {
			return nil
		}
	}
	return api
})

type pdhQuery struct {
	api    *windowsPDH
	handle uintptr
}

type pdhGPUQuery struct {
	*pdhQuery
	counter uintptr
	buffer  []uint64
}

// Prefix of PDH_COUNTER_INFO_W through the localized full path.
type pdhCounterInfoPrefix struct {
	_        [6]uint32
	_        [2]uintptr
	fullPath *uint16
}

// PDH_FMT_COUNTERVALUE_ITEM_W with the bits of its value union.
// The C ABI aligns the embedded value and its union to eight bytes on all Windows targets.
type pdhFormattedItem struct {
	name   *uint16
	_      [8 - unsafe.Sizeof(uintptr(0))]byte
	status uint32
	_      uint32
	value  uint64
}

type pdhGraphicsQuery struct {
	*pdhQuery
	engines, memory *pdhGPUQuery
	adapter         *vramAdapter
	refresh         time.Time
}

func openWindowsGraphicsQuery() windowsCounterQuery[graphicsReadings] {
	api := loadWindowsPDH()
	if api == nil {
		return nil
	}
	query := api.startQuery()
	if query == nil {
		return nil
	}
	engines := query.openWildcardCounter(`\GPU Engine(*)\Utilization Percentage`)
	memory := query.openWildcardCounter(`\GPU Adapter Memory(*)\Dedicated Usage`)
	if engines == nil && memory == nil {
		query.close()
		return nil
	}
	return &pdhGraphicsQuery{pdhQuery: query, engines: engines, memory: memory}
}

func (q *pdhGraphicsQuery) value() graphicsReadings {
	now := time.Now()
	if !now.Before(q.refresh) {
		q.adapter = selectGPUAdapter(readDXGIAdapters())
		q.refresh = now.Add(10 * time.Second)
	}
	if q.adapter == nil {
		return graphicsReadings{}
	}
	engines := pdhEngineSamples(q.engines.formattedItems(pdhFormatDouble | pdhFormatNoCap))
	memory := pdhVRAMSamples(q.memory.formattedItems(pdhFormatLarge | pdhFormatNoScale | pdhFormatNoCap))
	return windowsGraphicsReadings(q.adapter, engines, memory)
}

func (api *windowsPDH) startQuery() *pdhQuery {
	var handle uintptr
	status, _, _ := api.openQuery.Call(0, 0, uintptr(unsafe.Pointer(&handle)))
	if uint32(status) != 0 {
		return nil
	}
	return &pdhQuery{api: api, handle: handle}
}

func (q *pdhQuery) addEnglish(englishPath string) uintptr {
	path, err := syscall.UTF16PtrFromString(englishPath)
	if err != nil {
		return 0
	}
	var counter uintptr
	status, _, _ := q.api.addEnglishCounter.Call(q.handle, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&counter)))
	if uint32(status) != 0 {
		return 0
	}
	return counter
}

func (api *windowsPDH) openCounter(englishPath string) *pdhGPUQuery {
	query := api.startQuery()
	if query == nil {
		return nil
	}
	counter := query.openWildcardCounter(englishPath)
	if counter == nil {
		query.close()
	}
	return counter
}

func (q *pdhQuery) openWildcardCounter(englishPath string) *pdhGPUQuery {
	// Translate the names with PdhAddEnglishCounter. Add the localized wildcard
	// with PdhAddCounter so PDH tracks instances that appear after the query opens.
	probe := q.addEnglish(englishPath)
	if probe == 0 {
		return nil
	}
	localized := q.api.localizedPath(probe)
	status, _, _ := q.api.removeCounter.Call(probe)
	if localized == "" || uint32(status) != 0 {
		return nil
	}

	path, err := syscall.UTF16PtrFromString(localized)
	if err != nil {
		return nil
	}
	var counter uintptr
	status, _, _ = q.api.addCounter.Call(q.handle, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&counter)))
	if uint32(status) != 0 {
		return nil
	}
	return &pdhGPUQuery{pdhQuery: q, counter: counter}
}

func (api *windowsPDH) localizedPath(counter uintptr) string {
	var size uint32
	status, _, _ := api.getCounterInfo.Call(counter, 0, uintptr(unsafe.Pointer(&size)), 0)
	if uint32(status) != pdhMoreData || size == 0 || size > maxPDHInfoBytes {
		return ""
	}
	buffer := make([]uint64, (size+7)/8)
	status, _, _ = api.getCounterInfo.Call(counter, 0, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&buffer[0])))
	if uint32(status) != 0 || uintptr(size) < unsafe.Sizeof(pdhCounterInfoPrefix{}) {
		return ""
	}
	info := (*pdhCounterInfoPrefix)(unsafe.Pointer(&buffer[0]))
	return pdhBufferString(buffer, size, info.fullPath)
}

func (q *pdhQuery) close() {
	q.api.closeQuery.Call(q.handle)
}

func (q *pdhQuery) collect() bool {
	status, _, _ := q.api.collectQueryData.Call(q.handle)
	return uint32(status) == 0
}

func (q *pdhGPUQuery) formattedItems(format uintptr) ([]uint64, uint32, uint32) {
	if q == nil {
		return nil, 0, 0
	}
	var size, count uint32
	status, _, _ := q.api.getFormattedCounterArray.Call(
		q.counter, format, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0,
	)
	if uint32(status) != pdhMoreData || size == 0 || size > maxPDHArrayBytes {
		return nil, 0, 0
	}
	if words := int((size + 7) / 8); words > len(q.buffer) {
		q.buffer = make([]uint64, words)
	}
	size = uint32(len(q.buffer) * 8)
	status, _, _ = q.api.getFormattedCounterArray.Call(
		q.counter, format, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&q.buffer[0])),
	)
	if uint32(status) != 0 {
		return nil, 0, 0
	}
	return q.buffer, size, count
}

func pdhEngineSamples(buffer []uint64, used, count uint32) []gpuEngineSample {
	items := pdhItems(buffer, used, count)
	samples := make([]gpuEngineSample, 0, len(items))
	for _, item := range items {
		if name := item.instance(buffer, used); name != "" {
			samples = append(samples, gpuEngineSample{name, math.Float64frombits(item.value)})
		}
	}
	return samples
}

func pdhVRAMSamples(buffer []uint64, used, count uint32) []vramSample {
	items := pdhItems(buffer, used, count)
	samples := make([]vramSample, 0, len(items))
	for _, item := range items {
		if name := item.instance(buffer, used); name != "" {
			samples = append(samples, vramSample{name, int64(item.value)})
		}
	}
	return samples
}

func pdhItems(buffer []uint64, used, count uint32) []pdhFormattedItem {
	if count == 0 || uint64(used) > uint64(len(buffer))*8 ||
		uint64(count)*uint64(unsafe.Sizeof(pdhFormattedItem{})) > uint64(used) {
		return nil
	}
	return unsafe.Slice((*pdhFormattedItem)(unsafe.Pointer(&buffer[0])), count)
}

func (item pdhFormattedItem) instance(buffer []uint64, used uint32) string {
	if item.status != pdhValidData && item.status != pdhNewData {
		return ""
	}
	return pdhBufferString(buffer, used, item.name)
}

func pdhBufferString(buffer []uint64, used uint32, name *uint16) string {
	if len(buffer) == 0 || uint64(used) > uint64(len(buffer))*8 || name == nil {
		return ""
	}
	start := uintptr(unsafe.Pointer(&buffer[0]))
	address := uintptr(unsafe.Pointer(name))
	if address < start || address-start >= uintptr(used) || address%2 != 0 {
		return ""
	}
	words := unsafe.Slice(name, (uintptr(used)-(address-start))/2)
	if end := slices.Index(words, 0); end >= 0 {
		return syscall.UTF16ToString(words[:end])
	}
	return ""
}
