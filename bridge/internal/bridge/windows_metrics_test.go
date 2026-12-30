package bridge

import (
	"testing"
	"time"
)

func TestWindowsTelemetryReusesBaselineAcrossSessions(t *testing.T) {
	now := time.Unix(100, 0)
	cpu := cpuTimes{idle: 500, kernel: 600, user: 400}
	cpuOK := true
	memory := physicalMemory{load: 42, totalBytes: 128 << 30, availableBytes: 80 << 30}
	cpuReads := 0
	s := windowsMetricSampler{
		cpu: func() (cpuTimes, bool) {
			cpuReads++
			return cpu, cpuOK
		},
		ram:  func() (physicalMemory, bool) { return memory, true },
		disk: func() (volumeSpace, bool) { return volumeSpace{}, false },
	}
	check := func(at time.Time, wantCPU *float64, wantRAM, wantUsed float64) {
		t.Helper()
		metrics := s.sample(at)
		cpu, ram := metrics["cpu.percent"], metrics["ram.percent"]
		if wantCPU == nil {
			if cpu.Status != "unavailable" || cpu.Value != nil {
				t.Fatalf("expected unavailable CPU: %+v", cpu)
			}
		} else if cpu.Status != "ok" || cpu.Value == nil || *cpu.Value != *wantCPU {
			t.Fatalf("expected CPU %v, got %+v", *wantCPU, cpu)
		}
		if ram.Status != "ok" || ram.Value == nil || *ram.Value != wantRAM {
			t.Fatalf("expected RAM %v, got %+v", wantRAM, ram)
		}
		for key, want := range map[string]float64{"ram.total.gib": 128, "ram.used.gib": wantUsed, "ram.available.gib": 128 - wantUsed} {
			if m := metrics[key]; m.Status != "ok" || m.Value == nil || *m.Value != want {
				t.Fatalf("expected %s %v, got %+v", key, want, m)
			}
		}
	}
	check(now, nil, 42, 48)
	cpu, memory.load, memory.availableBytes = cpuTimes{idle: 550, kernel: 680, user: 420}, 43, 69<<30|1<<29
	check(now.Add(50*time.Millisecond), nil, 42, 48)
	if cpuReads != 1 {
		t.Fatalf("did not reuse cached sample: %d reads", cpuReads)
	}
	half := 50.0
	check(now.Add(time.Second), &half, 43, 58.5)
	check(now.Add(1100*time.Millisecond), &half, 43, 58.5)

	cpuOK = false
	check(now.Add(2*time.Second), nil, 43, 58.5)
	cpuOK, cpu = true, cpuTimes{idle: 700, kernel: 730, user: 500}
	check(now.Add(3*time.Second), nil, 43, 58.5)
	cpu = cpuTimes{idle: 100, kernel: 200, user: 200}
	check(now.Add(4*time.Second), nil, 43, 58.5)
	check(now.Add(5*time.Second), nil, 43, 58.5)
	cpu = cpuTimes{idle: 200, kernel: 400, user: 200}
	check(now.Add(6*time.Second), &half, 43, 58.5)
}

func TestWindowsTelemetryMarksUnavailableMemory(t *testing.T) {
	s := windowsMetricSampler{
		cpu: func() (cpuTimes, bool) { return cpuTimes{}, false },
		ram: func() (physicalMemory, bool) {
			return physicalMemory{load: 101, totalBytes: 8, availableBytes: 9}, true
		},
		disk: func() (volumeSpace, bool) { return volumeSpace{}, false },
	}
	now := time.Now()
	checkUnavailable := func(metrics map[string]Metric) {
		t.Helper()
		for _, key := range []string{"ram.percent", "ram.total.gib", "ram.used.gib", "ram.available.gib"} {
			if got := metrics[key]; got.Status != "unavailable" || got.Value != nil {
				t.Fatalf("expected %s to be unavailable: %+v", key, got)
			}
		}
	}
	checkUnavailable(s.sample(now))
	s.ram = func() (physicalMemory, bool) { return physicalMemory{load: 100, totalBytes: 128 << 30}, true }
	if got := s.sample(now.Add(time.Second))["ram.available.gib"]; got.Status != "ok" || got.Value == nil || *got.Value != 0 {
		t.Fatalf("expected a measured zero: %+v", got)
	}
	s.ram = func() (physicalMemory, bool) { return physicalMemory{load: 100, totalBytes: 128 << 30}, false }
	checkUnavailable(s.sample(now.Add(2 * time.Second)))
}

func TestWindowsSystemDiskSamplesCacheAndAvailability(t *testing.T) {
	const gib = 1 << 30
	now := time.Unix(100, 0)
	volume := volumeSpace{totalBytes: 1024 * gib, freeBytes: 255*gib + gib/2}
	volumeOK, calls := true, 0
	s := windowsMetricSampler{
		cpu: func() (cpuTimes, bool) { return cpuTimes{}, false },
		ram: func() (physicalMemory, bool) { return physicalMemory{}, false },
		disk: func() (volumeSpace, bool) {
			calls++
			return volume, volumeOK
		},
	}
	check := func(at time.Time, wantTotal, wantFree float64, wantCalls int) {
		t.Helper()
		metrics := s.sample(at)
		for key, want := range map[string]float64{"disk.system.total.gib": wantTotal, "disk.system.free.gib": wantFree} {
			got := metrics[key]
			if want < 0 {
				if got.Status != "unavailable" || got.Value != nil {
					t.Errorf("expected %s unavailable, got %+v", key, got)
				}
			} else if got.Status != "ok" || got.Value == nil || *got.Value != want {
				t.Errorf("expected %s = %v, got %+v", key, want, got)
			}
		}
		if calls != wantCalls {
			t.Errorf("expected %d volume reads, got %d", wantCalls, calls)
		}
	}
	check(now, 1024, 255.5, 1)
	volume.freeBytes = 0
	check(now.Add(50*time.Millisecond), 1024, 255.5, 1)
	check(now.Add(time.Second), 1024, 0, 2)
	volumeOK = false
	check(now.Add(2*time.Second), -1, -1, 3)
	volumeOK, volume.freeBytes = true, volume.totalBytes+1
	check(now.Add(3*time.Second), -1, -1, 4)
}
