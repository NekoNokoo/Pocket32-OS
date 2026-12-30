package bridge

import (
	"math"
	"sync"
	"time"
)

const windowsMetricInterval = 500 * time.Millisecond

type cpuTimes struct {
	idle, kernel, user uint64
}

type windowsMetricSampler struct {
	cpu       func() (cpuTimes, bool)
	ram       func() (physicalMemory, bool)
	disk      func() (volumeSpace, bool)
	frequency func() metricValue

	mu             sync.Mutex
	updated        time.Time
	previous       cpuTimes
	hasCPU         bool
	cpuValue       metricValue
	ramValue       physicalMemory
	hasRAM         bool
	diskValue      volumeSpace
	hasDisk        bool
	frequencyValue metricValue
}

func (s *windowsMetricSampler) sample(now time.Time) map[string]Metric {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Browser sessions often tick together. One refresh keeps their deltas consistent.
	if s.updated.IsZero() || now.Sub(s.updated) >= windowsMetricInterval {
		s.updated = now
		current, available := s.cpu()
		s.cpuValue = metricValue{}
		if available && s.hasCPU {
			s.cpuValue = cpuUsage(s.previous, current)
		}
		s.previous, s.hasCPU = current, available
		s.ramValue, s.hasRAM = s.ram()
		s.diskValue, s.hasDisk = s.disk()
		if s.frequency != nil {
			s.frequencyValue = s.frequency()
		}
	}
	metrics := map[string]Metric{"cpu.percent": s.cpuValue.metric(), "cpu.frequency.mhz": s.frequencyValue.metric()}
	s.ramValue.addMetrics(metrics, s.hasRAM)
	s.diskValue.addMetrics(metrics, s.hasDisk)
	return metrics
}

func cpuUsage(previous, current cpuTimes) metricValue {
	if current.idle < previous.idle || current.kernel < previous.kernel || current.user < previous.user {
		return metricValue{}
	}
	idle, kernel, user := current.idle-previous.idle, current.kernel-previous.kernel, current.user-previous.user
	// GetSystemTimes includes idle time in kernel time.
	if kernel < idle || kernel > math.MaxUint64-user || kernel+user == 0 {
		return metricValue{}
	}
	return metricValue{100 * float64(kernel-idle+user) / float64(kernel+user), true}
}
