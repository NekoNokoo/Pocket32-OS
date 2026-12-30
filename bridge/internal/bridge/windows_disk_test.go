package bridge

import (
	"math"
	"testing"
)

func TestLogicalDiskInstanceMatchesSystemVolume(t *testing.T) {
	for _, tt := range []struct{ root, device, want string }{
		{`d:\`, ``, `D:`},
		{`C:\WindowsMount\`, `\Device\HarddiskVolume18`, `HarddiskVolume18`},
		{`C:\WindowsMount\`, `\Device\HarddiskVolume`, ``},
		{`C:\WindowsMount\`, `\Device\HarddiskVolume18\Windows`, ``},
		{`C:\WindowsMount\`, `\Device\Other18`, ``},
		{`C:\WindowsMount\`, `_Total`, ``},
	} {
		if got := logicalDiskInstance(tt.root, tt.device); got != tt.want {
			t.Errorf("root %q device %q: got %q, want %q", tt.root, tt.device, got, tt.want)
		}
	}
}

func TestByteThroughputUnitsAndStatus(t *testing.T) {
	for _, tt := range []struct {
		bytes float64
		want  metricValue
	}{
		{0, metricValue{0, true}},
		{(1 << 30) + (1 << 19), metricValue{1024.5, true}},
		{-1, metricValue{}},
		{math.NaN(), metricValue{}},
		{math.Inf(1), metricValue{}},
	} {
		if got := bytesPerSecondMetric(tt.bytes); got != tt.want {
			t.Errorf("bytes per second %v: got %+v, want %+v", tt.bytes, got, tt.want)
		}
	}
}
