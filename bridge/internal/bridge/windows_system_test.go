package bridge

import (
	"testing"
	"unsafe"
)

func TestWindowsPowerMetrics(t *testing.T) {
	if unsafe.Sizeof(windowsPowerStatus{}) != 12 {
		t.Fatal("SYSTEM_POWER_STATUS must be 12 bytes")
	}
	for _, tt := range []struct {
		name           string
		status         windowsPowerStatus
		ok             bool
		power, battery metricValue
	}{
		{"desktop on AC", windowsPowerStatus{ac: 1, flags: 128, battery: 255}, true, metricValue{1, true}, metricValue{}},
		{"offline without a battery", windowsPowerStatus{ac: 0, flags: 128, battery: 0}, true, metricValue{}, metricValue{}},
		{"charging on AC", windowsPowerStatus{ac: 1, flags: 8, battery: 73}, true, metricValue{2, true}, metricValue{73, true}},
		{"depleted battery", windowsPowerStatus{ac: 0, flags: 4, battery: 0}, true, metricValue{0, true}, metricValue{0, true}},
		{"unknown flags with useful battery", windowsPowerStatus{ac: 255, flags: 255, battery: 91}, true, metricValue{}, metricValue{91, true}},
		{"unknown flags on AC", windowsPowerStatus{ac: 1, flags: 255, battery: 255}, true, metricValue{1, true}, metricValue{}},
		{"invalid battery percentage", windowsPowerStatus{ac: 0, flags: 1, battery: 101}, true, metricValue{0, true}, metricValue{}},
		{"failed query", windowsPowerStatus{ac: 1, flags: 8, battery: 73}, false, metricValue{}, metricValue{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := windowsPowerMetrics(tt.status, tt.ok)
			if got.power != tt.power || got.battery != tt.battery {
				t.Fatalf("got power %+v and battery %+v, want %+v and %+v", got.power, got.battery, tt.power, tt.battery)
			}
		})
	}
}

func TestWindowsUptimeKeeps64BitPrecision(t *testing.T) {
	const ticks = uint64(70*24*60+9*60+17)*60_000 + 59_999
	if got := windowsUptime(ticks); got != (metricValue{70*24*60 + 9*60 + 17, true}) {
		t.Fatalf("expected unwrapped whole minutes, got %+v", got)
	}
	if got := windowsUptime(0); got != (metricValue{0, true}) {
		t.Fatalf("expected valid zero at boot, got %+v", got)
	}
}
