package bridge

import (
	"math"
	"strconv"
	"strings"
)

type gpuEngineSample struct {
	instance string
	percent  float64
}

type gpuEngineID struct {
	luidHigh, luidLow uint32
	physical, node    uint32
}

type graphicsReadings struct {
	usage, vram metricValue
}

func windowsGraphicsReadings(adapter *vramAdapter, engines []gpuEngineSample, memory []vramSample) graphicsReadings {
	if adapter == nil {
		return graphicsReadings{}
	}
	return graphicsReadings{windowsGPUUsage(*adapter, engines), windowsVRAMUsage(*adapter, memory)}
}

func windowsGPUUsage(adapter vramAdapter, samples []gpuEngineSample) metricValue {
	engines := make(map[gpuEngineID]float64)
	busiest := 0.0
	for _, sample := range samples {
		if sample.percent < 0 || math.IsNaN(sample.percent) || math.IsInf(sample.percent, 0) {
			continue
		}
		engine, ok := parseWindowsGPUEngine(sample.instance)
		if !ok || engine.luidHigh != adapter.luidHigh || engine.luidLow != adapter.luidLow {
			continue
		}
		engines[engine] += sample.percent
		busiest = max(busiest, engines[engine])
	}
	return metricValue{min(busiest, 100), len(engines) != 0}
}

func parseWindowsGPUEngine(instance string) (gpuEngineID, bool) {
	// The engine type is descriptive and can contain underscores. The LUID,
	// physical adapter index and engine node identify the engine across PIDs.
	parts := strings.SplitN(instance, "_", 11)
	if len(parts) != 11 || parts[0] != "pid" || parts[2] != "luid" ||
		parts[5] != "phys" || parts[7] != "eng" || parts[9] != "engtype" || parts[10] == "" {
		return gpuEngineID{}, false
	}
	if _, err := strconv.ParseUint(parts[1], 10, 32); err != nil {
		return gpuEngineID{}, false
	}
	high, okHigh := parseGPULUIDPart(parts[3])
	low, okLow := parseGPULUIDPart(parts[4])
	physical, errPhysical := strconv.ParseUint(parts[6], 10, 32)
	node, errNode := strconv.ParseUint(parts[8], 10, 32)
	if !okHigh || !okLow || errPhysical != nil || errNode != nil {
		return gpuEngineID{}, false
	}
	return gpuEngineID{high, low, uint32(physical), uint32(node)}, true
}

func parseGPULUIDPart(part string) (uint32, bool) {
	if !strings.HasPrefix(part, "0x") && !strings.HasPrefix(part, "0X") {
		return 0, false
	}
	value, err := strconv.ParseUint(part[2:], 16, 32)
	return uint32(value), err == nil
}
