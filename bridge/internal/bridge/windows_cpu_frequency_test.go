package bridge

import (
	"testing"
	"time"
	"unsafe"
)

func TestWindowsCPUFrequencyUsesHighestCurrentValue(t *testing.T) {
	var row processorPowerInformation
	if unsafe.Sizeof(row) != 24 || unsafe.Offsetof(row.currentMHz) != 8 {
		t.Fatal("PROCESSOR_POWER_INFORMATION layout differs from Win32")
	}
	processors := []processorPowerInformation{
		{maxMHz: 6500, currentMHz: 1800}, {maxMHz: 4400, currentMHz: 4500}, {maxMHz: 4400},
	}
	if got := cpuFrequency(processors); got != (metricValue{4500, true}) {
		t.Fatalf("expected highest live clock, got %+v", got)
	}
	for _, rows := range [][]processorPowerInformation{nil, {{maxMHz: 5000}}, {{maxMHz: 4400, currentMHz: 4400}, {}}} {
		if got := cpuFrequency(rows); got.ok {
			t.Errorf("empty or incomplete snapshot returned %+v", got)
		}
	}
}

func TestWindowsCPUFrequencyCacheRecoversAfterUnavailableSample(t *testing.T) {
	now := time.Unix(100, 0)
	frequency := metricValue{4300, true}
	s := windowsMetricSampler{
		cpu:       func() (cpuTimes, bool) { return cpuTimes{}, false },
		ram:       func() (physicalMemory, bool) { return physicalMemory{}, false },
		disk:      func() (volumeSpace, bool) { return volumeSpace{}, false },
		frequency: func() metricValue { return frequency },
	}
	check := func(at time.Time, want metricValue) {
		t.Helper()
		got := s.sample(at)["cpu.frequency.mhz"]
		if got.Status != want.metric().Status || (got.Value != nil) != want.ok || (want.ok && *got.Value != want.value) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
	check(now, frequency)
	frequency = metricValue{}
	check(now.Add(100*time.Millisecond), metricValue{4300, true})
	check(now.Add(time.Second), frequency)
	frequency = metricValue{2000, true}
	check(now.Add(2*time.Second), frequency)
}
