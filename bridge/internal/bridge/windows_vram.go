package bridge

import "strings"

type vramAdapter struct {
	luidHigh, luidLow uint32
	dedicatedBytes    uint64
	software          bool
}

type vramSample struct {
	instance string
	used     int64
}

func selectGPUAdapter(adapters []vramAdapter) *vramAdapter {
	var primary *vramAdapter
	for i := range adapters {
		adapter := &adapters[i]
		if !adapter.software && (primary == nil || adapter.dedicatedBytes > primary.dedicatedBytes) {
			primary = adapter
		}
	}
	return primary
}

func windowsVRAMUsage(adapter vramAdapter, samples []vramSample) metricValue {
	if adapter.dedicatedBytes == 0 {
		return metricValue{}
	}
	var result metricValue
	for _, sample := range samples {
		parts := strings.Split(sample.instance, "_")
		if len(parts) != 5 || parts[0] != "luid" || parts[3] != "phys" {
			continue
		}
		high, okHigh := parseGPULUIDPart(parts[1])
		low, okLow := parseGPULUIDPart(parts[2])
		if !okHigh || !okLow || high != adapter.luidHigh || low != adapter.luidLow {
			continue
		}
		// DXGI describes a logical adapter. A linked GPU with multiple
		// physical nodes does not provide a comparable per-node capacity here.
		if parts[4] != "0" || result.ok || sample.used < 0 || uint64(sample.used) > adapter.dedicatedBytes {
			return metricValue{}
		}
		result = metricValue{100 * float64(sample.used) / float64(adapter.dedicatedBytes), true}
	}
	return result
}
