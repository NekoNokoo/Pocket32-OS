package bridge

import (
	"encoding/binary"
	"math"
	"strconv"
	"testing"
)

func TestWindowsProcessorTopologyFillsOnlyMissingSamples(t *testing.T) {
	const header, groupSize = 32, 48
	buffer := make([]byte, header+2*groupSize)
	binary.LittleEndian.PutUint32(buffer[0:], 4)
	binary.LittleEndian.PutUint32(buffer[4:], uint32(len(buffer)))
	binary.LittleEndian.PutUint16(buffer[8:], 2)
	binary.LittleEndian.PutUint16(buffer[10:], 2)
	buffer[header], buffer[header+1] = 64, 2
	buffer[header+groupSize], buffer[header+groupSize+1] = 64, 1
	binary.LittleEndian.PutUint64(buffer[header+40:], 1<<1|1<<63)
	binary.LittleEndian.PutUint64(buffer[header+groupSize+40:], 1<<3)
	metrics := map[string]Metric{"cpu.logical.0.63.percent": (metricValue{81, true}).metric()}
	addWindowsCPUAvailability(metrics, buffer, 3)
	if len(metrics) != 3 || metrics["cpu.logical.0.1.percent"].Status != "unavailable" ||
		metrics["cpu.logical.1.3.percent"].Status != "unavailable" {
		t.Errorf("expected exact active positions, got %+v", metrics)
	}
	if reading := metrics["cpu.logical.0.63.percent"]; reading.Value == nil || *reading.Value != 81 {
		t.Errorf("topology replaced a real sample: %+v", reading)
	}
	for _, invalid := range []struct {
		buffer []byte
		count  int
	}{{buffer[:len(buffer)-1], 3}, {buffer, 2}} {
		metrics := make(map[string]Metric)
		addWindowsCPUAvailability(metrics, invalid.buffer, invalid.count)
		if len(metrics) != 0 {
			t.Errorf("exposed partial processor topology: %+v", metrics)
		}
	}
}

func TestLogicalCPUReadsSeparateInstances(t *testing.T) {
	metrics := logicalCPUUsage([]processorSample{
		{"_Total", 15, true}, {"0,_Total", 60, true}, {"0,0", 3, true}, {"0,7", 0, true},
		{"1,0", 92.5, true}, {"1,4", 0, false}, {"2,4", math.NaN(), true},
		{"1,05", 4, true}, {"3,0", 13, true}, {"3,0", 21, true},
	})
	if len(metrics) != 6 {
		t.Fatalf("got %d logical CPUs: %+v", len(metrics), metrics)
	}
	for key, want := range map[string]metricValue{
		"cpu.logical.0.0.percent": {3, true}, "cpu.logical.0.7.percent": {0, true}, "cpu.logical.1.0.percent": {92.5, true},
		"cpu.logical.1.4.percent": {}, "cpu.logical.2.4.percent": {}, "cpu.logical.3.0.percent": {},
	} {
		if got, ok := metrics[key]; !ok || got != want {
			t.Errorf("%s: got %+v (%v), want %+v", key, got, ok, want)
		}
	}
}

func TestLogicalCPUTopologyLimit(t *testing.T) {
	samples := make([]processorSample, maxLogicalCPUs+1)
	for i := range samples {
		samples[i] = processorSample{"0," + strconv.Itoa(i), 5, true}
	}
	if got := logicalCPUUsage(samples[:maxLogicalCPUs]); len(got) != maxLogicalCPUs {
		t.Fatalf("max-sized topology returned %d processors", len(got))
	}
	if got := logicalCPUUsage(samples); len(got) != 0 {
		t.Fatalf("oversized topology returned %d processors", len(got))
	}
}

func TestLogicalCPUSystemUsageRequiresCompleteProcessorGroups(t *testing.T) {
	samples := []processorSample{
		{"_Total", 80, true}, {"0,_Total", 90, true},
		{"0,0", 0, true}, {"0,1", 50, true}, {"1,0", 100, true},
	}
	metrics := logicalCPUUsage(samples)
	if got := metrics.systemUsage([]int{2, 1}); got != (metricValue{50, true}) {
		t.Errorf("expected a mean weighted by logical CPU count, got %+v", got)
	}
	for _, counts := range [][]int{nil, {3}, {1, 2}, {2, 2}, {2, 1, 0}} {
		if got := metrics.systemUsage(counts); got.ok {
			t.Errorf("accepted a different topology %v: %+v", counts, got)
		}
	}
	duplicate := logicalCPUUsage(append(samples, processorSample{"0,1", 50, true}))
	if got := duplicate.systemUsage([]int{2, 1}); got.ok {
		t.Errorf("accepted a duplicate instance: %+v", got)
	}
	invalid := logicalCPUUsage(append(samples[:len(samples)-1], processorSample{"1,0", 100, false}))
	if got := invalid.systemUsage([]int{2, 1}); got.ok {
		t.Errorf("accepted an unavailable processor: %+v", got)
	}
}
