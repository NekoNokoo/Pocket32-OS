package bridge

import (
	"encoding/binary"
	"math/bits"
	"strconv"
	"strings"

	"pocket32.local/pocket32/protocol"
)

const maxLogicalCPUs = 512

const (
	windowsRelationGroup = 4
	windowsGroupHeader   = 32
	windowsGroupInfo64   = 48
)

func addWindowsCPUAvailability(metrics map[string]Metric, topology []byte, expected int) {
	// SYSTEM_LOGICAL_PROCESSOR_INFORMATION_EX, GROUP_RELATIONSHIP and the
	// PROCESSOR_GROUP_INFO entries with 64-bit KAFFINITY masks.
	if expected <= 0 || expected > maxLogicalCPUs || len(topology) < windowsGroupHeader ||
		binary.LittleEndian.Uint32(topology) != windowsRelationGroup ||
		int(binary.LittleEndian.Uint32(topology[4:])) != len(topology) {
		return
	}
	groups := int(binary.LittleEndian.Uint16(topology[10:]))
	if groups == 0 || groups > expected || groups > int(binary.LittleEndian.Uint16(topology[8:])) ||
		len(topology) != windowsGroupHeader+groups*windowsGroupInfo64 {
		return
	}
	masks := make([]uint64, groups)
	count := 0
	for group := range masks {
		entry := topology[windowsGroupHeader+group*windowsGroupInfo64:]
		maximum, active := int(entry[0]), int(entry[1])
		mask := binary.LittleEndian.Uint64(entry[40:])
		if active == 0 || active > maximum || maximum > 64 || bits.OnesCount64(mask) != active {
			return
		}
		masks[group] = mask
		count += active
	}
	if count != expected {
		return
	}
	for group, mask := range masks {
		prefix := "cpu.logical." + strconv.Itoa(group) + "."
		for mask != 0 {
			key := prefix + strconv.Itoa(bits.TrailingZeros64(mask)) + ".percent"
			if _, found := metrics[key]; !found {
				metrics[key] = (metricValue{}).metric()
			}
			mask &= mask - 1
		}
	}
}

// PROCESSOR_POWER_INFORMATION from the Windows SDK.
type processorPowerInformation struct {
	_          uint32 // Processor number.
	maxMHz     uint32
	currentMHz uint32
	_          [3]uint32 // Frequency limit and idle-state fields.
}

func cpuFrequency(processors []processorPowerInformation) metricValue {
	var fastest uint32
	for _, processor := range processors {
		if processor.maxMHz == 0 {
			return metricValue{}
		}
		fastest = max(fastest, processor.currentMHz)
	}
	return metricValue{float64(fastest), fastest != 0}
}

type processorSample struct {
	instance string
	percent  float64
	valid    bool
}

type logicalCPUMetrics map[string]metricValue

func (m logicalCPUMetrics) addMetrics(metrics map[string]Metric) {
	for key, value := range m {
		metrics[key] = value.metric()
	}
}

func (m logicalCPUMetrics) systemUsage(processorsPerGroup []int) metricValue {
	if len(m) == 0 || len(processorsPerGroup) == 0 {
		return metricValue{}
	}
	reported := make([]int, len(processorsPerGroup))
	var total float64
	for key, reading := range m {
		group, _, _ := strings.Cut(strings.TrimPrefix(key, "cpu.logical."), ".")
		index, err := strconv.Atoi(group)
		if !reading.ok || err != nil || index < 0 || index >= len(reported) {
			return metricValue{}
		}
		reported[index]++
		total += reading.value
	}
	for index, expected := range processorsPerGroup {
		if expected <= 0 || reported[index] != expected {
			return metricValue{}
		}
	}
	return metricValue{total / float64(len(m)), true}
}

func logicalCPUUsage(samples []processorSample) logicalCPUMetrics {
	metrics := make(logicalCPUMetrics, min(len(samples), maxLogicalCPUs))
	for _, sample := range samples {
		first, second, ok := strings.Cut(sample.instance, ",")
		if !ok {
			continue
		}
		key := "cpu.logical." + first + "." + second + ".percent"
		if !protocol.IsLogicalCPUSource(key) {
			continue
		}
		if _, duplicate := metrics[key]; duplicate {
			metrics[key] = metricValue{}
		} else if len(metrics) == maxLogicalCPUs {
			// Keep each snapshot within the firmware's bounded CPU cache.
			return nil
		} else if sample.valid && sample.percent >= 0 && sample.percent <= 100 {
			metrics[key] = metricValue{sample.percent, true}
		} else {
			metrics[key] = metricValue{}
		}
	}
	return metrics
}
