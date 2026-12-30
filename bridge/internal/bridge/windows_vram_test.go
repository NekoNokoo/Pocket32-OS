package bridge

import "testing"

func TestWindowsVRAMUsesLargestHardwareAdapter(t *testing.T) {
	const gib = 1 << 30
	adapter := selectGPUAdapter([]vramAdapter{
		{luidHigh: 0, luidLow: 1, dedicatedBytes: 24 * gib, software: true},
		{luidHigh: 0, luidLow: 2, dedicatedBytes: 512 << 20},
		{luidHigh: 0xffffffff, luidLow: 3, dedicatedBytes: 20 * gib},
	})
	if adapter == nil || adapter.luidLow != 3 {
		t.Fatalf("selected %+v", adapter)
	}
	got := windowsVRAMUsage(*adapter, []vramSample{
		{"luid_0x0_0x2_phys_0", 256 << 20},
		{"luid_0x0_0x3_phys_0", 19 * gib},
		{"luid_0xffffffff_0x3_phys_0", 5 * gib},
	})
	if got != (metricValue{25, true}) {
		t.Fatalf("expected 25%% on the selected adapter, got %+v", got)
	}
}

func TestWindowsVRAMDistinguishesEmptyFromUnavailable(t *testing.T) {
	const instance = "luid_0x0_0x4_phys_0"
	adapter := vramAdapter{luidLow: 4, dedicatedBytes: 1000}
	for _, tt := range []struct {
		name    string
		samples []vramSample
		want    metricValue
	}{
		{"missing", nil, metricValue{}},
		{"invalid instance", []vramSample{{"prefix_" + instance, 5}}, metricValue{}},
		{"negative", []vramSample{{instance, -1}}, metricValue{}},
		{"zero", []vramSample{{instance, 0}}, metricValue{0, true}},
		{"full", []vramSample{{instance, 1000}}, metricValue{100, true}},
		{"unexpected capacity", []vramSample{{instance, 1001}}, metricValue{}},
		{"duplicate", []vramSample{{instance, 1}, {instance, 2}}, metricValue{}},
		{"linked", []vramSample{{instance, 100}, {"luid_0x0_0x4_phys_1", 100}}, metricValue{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := windowsVRAMUsage(adapter, tt.samples); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
