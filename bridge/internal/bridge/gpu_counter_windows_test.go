//go:build windows

package bridge

import (
	"math"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsPDHCounterABI(t *testing.T) {
	var item pdhFormattedItem
	var single pdhFormattedValue
	var counter pdhCounterInfoPrefix
	if unsafe.Sizeof(item) != 24 || unsafe.Offsetof(item.status) != 8 || unsafe.Offsetof(item.value) != 16 {
		t.Fatalf("PDH_FMT_COUNTERVALUE_ITEM_W: size %d, status offset %d, value offset %d",
			unsafe.Sizeof(item), unsafe.Offsetof(item.status), unsafe.Offsetof(item.value))
	}
	if unsafe.Sizeof(single) != 16 || unsafe.Offsetof(single.value) != 8 {
		t.Fatalf("PDH_FMT_COUNTERVALUE: size %d, value offset %d", unsafe.Sizeof(single), unsafe.Offsetof(single.value))
	}
	if want := 24 + 2*unsafe.Sizeof(uintptr(0)); unsafe.Offsetof(counter.fullPath) != want {
		t.Fatalf("PDH_COUNTER_INFO_W szFullPath offset: got %d, want %d", unsafe.Offsetof(counter.fullPath), want)
	}
}

func TestWindowsPDHFormattedArrayFiltersInvalidInstances(t *testing.T) {
	const count = 3
	buffer := make([]uint64, 128)
	items := unsafe.Slice((*pdhFormattedItem)(unsafe.Pointer(&buffer[0])), count)
	names := unsafe.Slice((*uint16)(unsafe.Pointer(&buffer[9])), 4*(len(buffer)-9))
	offset := 0
	for i, instance := range []string{
		"pid_1_luid_0x0_0x1234_phys_0_eng_0_engtype_3D",
		"pid_2_luid_0x0_0x1234_phys_0_eng_0_engtype_3D",
		"pid_3_luid_0x0_0x1234_phys_0_eng_0_engtype_3D",
	} {
		words, err := syscall.UTF16FromString(instance)
		if err != nil {
			t.Fatal(err)
		}
		items[i].name = &names[offset]
		offset += copy(names[offset:], words)
	}
	items[0].status, items[0].value = 0, math.Float64bits(14.25)
	items[1].status, items[1].value = 1, math.Float64bits(15.75)
	items[2].status, items[2].value = 0x800007D1, math.Float64bits(80) // PDH_CSTATUS_NO_INSTANCE

	used := uint32(72 + offset*2)
	if got := windowsGPUUsage(vramAdapter{luidLow: 0x1234}, pdhEngineSamples(buffer, used, count)); !got.ok || got.value != 30 {
		t.Fatalf("expected only valid and new data to contribute, got %+v", got)
	}
	if got := pdhEngineSamples(buffer, 64, count); len(got) != 0 {
		t.Fatalf("truncated array returned %d rows", len(got))
	}
}

func TestWindowsPDHVRAMFormattedArrayKeepsLargeValues(t *testing.T) {
	const instance = "luid_0x00000000_0x00001234_phys_0"
	const usedBytes = 10 << 30
	buffer := make([]uint64, 32)
	item := (*pdhFormattedItem)(unsafe.Pointer(&buffer[0]))
	name := (*uint16)(unsafe.Pointer(&buffer[3]))
	words, err := syscall.UTF16FromString(instance)
	if err != nil {
		t.Fatal(err)
	}
	copy(unsafe.Slice(name, len(words)), words)
	item.name, item.status, item.value = name, pdhNewData, usedBytes
	got := pdhVRAMSamples(buffer, uint32(24+2*len(words)), 1)
	if len(got) != 1 || got[0] != (vramSample{instance, usedBytes}) {
		t.Fatalf("invalid VRAM rows: %+v", got)
	}
}

func TestWindowsDXGIAdapterDescriptionABI(t *testing.T) {
	var desc dxgiAdapterDesc
	if unsafe.Offsetof(desc.dedicatedBytes) != 272 ||
		unsafe.Offsetof(desc.luidLow) != 272+3*unsafe.Sizeof(uintptr(0)) ||
		unsafe.Offsetof(desc.flags) != unsafe.Offsetof(desc.luidLow)+8 {
		t.Fatal("DXGI_ADAPTER_DESC1 field offsets do not match the SDK")
	}
}

func TestWindowsPDHLocalizedWildcardQuery(t *testing.T) {
	api := loadWindowsPDH()
	if api == nil {
		t.Fatal("Windows PDH unavailable")
	}
	// Test the same PDH API using an OS counter available without a WDDM GPU.
	query := api.openCounter(`\Processor(*)\% Processor Time`)
	if query == nil {
		t.Fatal("could not open localized wildcard processor query")
	}
	defer query.close()
	userTime := query.pdhQuery.openWildcardCounter(`\Processor(*)\% User Time`)
	if userTime == nil {
		t.Fatal("could not attach a second counter to the same query")
	}
	if !query.collect() {
		t.Fatal("could not collect first processor sample")
	}
	time.Sleep(time.Second)
	if !query.collect() {
		t.Fatal("could not collect second processor sample")
	}
	items, used, count := query.formattedItems(pdhFormatDouble | pdhFormatNoCap)
	if len(items) == 0 || count == 0 {
		t.Fatal("wildcard processor query returned no instances")
	}
	first := (*pdhFormattedItem)(unsafe.Pointer(&items[0]))
	value := math.Float64frombits(first.value)
	if first.status > 1 || math.IsNaN(value) || value < 0 || pdhBufferString(items, used, first.name) == "" {
		t.Fatalf("invalid processor row returned: status 0x%08x, value %v", first.status, value)
	}
	if next, _, rows := userTime.formattedItems(pdhFormatDouble); len(next) == 0 || rows == 0 {
		t.Fatal("second localized counter returned no instances from the same collection")
	}
}

func TestNativeWindowsGPUReportsAvailability(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	host, err := NewNativeHost("", 0)
	if err != nil {
		t.Fatal(err)
	}
	host.Sample(time.Now())
	time.Sleep(time.Second)
	metrics := host.Sample(time.Now()).Metrics
	for _, key := range []string{"gpu.percent", "gpu.vram.percent"} {
		metric := metrics[key]
		switch metric.Status {
		case "unavailable":
			if metric.Value != nil {
				t.Fatalf("unavailable %s included a number: %+v", key, metric)
			}
		case "ok":
			if metric.Value == nil || math.IsNaN(*metric.Value) || *metric.Value < 0 || *metric.Value > 100 {
				t.Fatalf("invalid %s sample: %+v", key, metric)
			}
		default:
			t.Fatalf("native telemetry omitted %s status: %+v", key, metric)
		}
	}
}
