package bridge

import (
	"math"
	"testing"
	"time"
)

func TestWindowsGraphicsReadingsUseSameHardwareAdapter(t *testing.T) {
	const gib = 1 << 30
	integrated := vramAdapter{luidLow: 1}
	radeon := vramAdapter{luidHigh: 1, luidLow: 2, dedicatedBytes: 20 * gib}
	software := vramAdapter{luidLow: 3, dedicatedBytes: 24 * gib, software: true}
	engines := []gpuEngineSample{
		{"pid_1_luid_0x0_0x1_phys_0_eng_0_engtype_3D", 95},
		{"pid_2_luid_0x1_0x2_phys_0_eng_0_engtype_3D", 12},
		{"pid_3_luid_0x1_0x2_phys_0_eng_0_engtype_3D", 13},
		{"pid_4_luid_0x0_0x3_phys_0_eng_0_engtype_3D", 100},
	}
	memory := []vramSample{{"luid_0x1_0x2_phys_0", 5 * gib}}
	selected := selectGPUAdapter([]vramAdapter{software, integrated, radeon})
	got := windowsGraphicsReadings(selected, engines, memory)
	if got.usage != (metricValue{25, true}) || got.vram != (metricValue{25, true}) {
		t.Fatalf("readings must use the same Radeon LUID: %+v", got)
	}
	if got := windowsGraphicsReadings(selectGPUAdapter([]vramAdapter{software, integrated}), engines, memory); got.usage != (metricValue{95, true}) || got.vram.ok {
		t.Fatalf("zero dedicated capacity must preserve iGPU load: %+v", got)
	}
	if got := windowsGraphicsReadings(selected, engines[:1], memory); got.usage.ok || !got.vram.ok {
		t.Fatalf("another adapter's load must not substitute for missing Radeon load: %+v", got)
	}
	if got := windowsGraphicsReadings(selectGPUAdapter([]vramAdapter{software}), engines, memory); got.usage.ok || got.vram.ok {
		t.Fatalf("software-only adapter should be unavailable: %+v", got)
	}
}

func TestWindowsGPUReportsBusiestPhysicalEngine(t *testing.T) {
	got := windowsGPUUsage(vramAdapter{luidLow: 0xbeef}, []gpuEngineSample{
		{"pid_11_luid_0x00000000_0x0000BEEF_phys_0_eng_0_engtype_3D", 32},
		{"pid_21_luid_0x00000000_0x0000beef_phys_0_eng_0_engtype_3D", 27},
		{"pid_22_luid_0x00000000_0x0000beef_phys_0_eng_1_engtype_VideoDecode", 24},
		{"pid_24_luid_0x00000000_0x0000beef_phys_1_eng_0_engtype_3D", 45},
		{"pid_26_luid_0x00000001_0x0000beef_phys_0_eng_0_engtype_3D", 50},
		{"pid_29_luid_0x00000000_0x0000cafe_phys_0_eng_0_engtype_3D", 41},
	})
	if !got.ok || got.value != 59 {
		t.Fatalf("want 59 percent on one physical engine, got %+v", got)
	}
}

func TestWindowsGPUAcceptsOnlyValidEngineSamples(t *testing.T) {
	const name = "pid_0_luid_0x00000000_0x0000beef_phys_0_eng_19_engtype_Video_Encode"
	invalid := []gpuEngineSample{
		{"_Total", 80},
		{"pid_x_luid_0x00000000_0x0000beef_phys_0_eng_19_engtype_3D", 30},
		{"pid_4_luid_0x00000000_BAD_phys_0_eng_19_engtype_3D", 45},
		{"pid_4_luid_0x00000000_0x0000beef_phys_0_eng_-1_engtype_3D", 61},
		{"pid_4_luid_0x00000000_0x0000beef_phys_0_eng_19_engtype_", 66},
		{name, -1},
		{name, math.NaN()},
		{name, math.Inf(1)},
	}
	adapter := vramAdapter{luidLow: 0xbeef}
	if got := windowsGPUUsage(adapter, invalid); got.ok {
		t.Fatalf("invalid samples should be unavailable, got %+v", got)
	}
	if got := windowsGPUUsage(adapter, append(invalid, gpuEngineSample{name, 0})); !got.ok || got.value != 0 {
		t.Fatalf("a real idle sample remains available at 0, got %+v", got)
	}
}

func TestWindowsGPUCapsRoundedEngineTotal(t *testing.T) {
	got := windowsGPUUsage(vramAdapter{luidLow: 0xbeef}, []gpuEngineSample{
		{"pid_3_luid_0x00000000_0x0000beef_phys_0_eng_0_engtype_3D", 36.5},
		{"pid_9_luid_0x00000000_0x0000beef_phys_0_eng_0_engtype_3D", 63.75},
	})
	if !got.ok || got.value != 100 {
		t.Fatalf("want 100 percent maximum, got %+v", got)
	}
}

type gpuTestQuery struct {
	collected int
	fail      bool
	closed    bool
}

func (q *gpuTestQuery) collect() bool {
	q.collected++
	return !q.fail
}

func (q *gpuTestQuery) value() metricValue { return metricValue{float64(q.collected), true} }
func (q *gpuTestQuery) close()             { q.closed = true }

func TestWindowsGPUUsesOneRateSampleForConcurrentSessions(t *testing.T) {
	query := &gpuTestQuery{}
	s := windowsCounterSampler[metricValue]{open: func() windowsCounterQuery[metricValue] { return query }}
	now := time.Unix(100, 0)
	if got := s.sample(now); got.ok {
		t.Fatalf("first collection is a baseline, got %+v", got)
	}
	if got := s.sample(now.Add(999 * time.Millisecond)); got.ok {
		t.Fatalf("second collection must wait one second, got %+v", got)
	}

	results := make(chan metricValue, 8)
	for range cap(results) {
		go func() { results <- s.sample(now.Add(time.Second)) }()
	}
	for range cap(results) {
		if got := <-results; !got.ok || got.value != 2 {
			t.Fatalf("callers should use the same second collection, got %+v", got)
		}
	}
}

func TestWindowsGPURecoversFromCounterFailure(t *testing.T) {
	first, second := &gpuTestQuery{}, &gpuTestQuery{}
	attempts := 0
	s := windowsCounterSampler[metricValue]{open: func() windowsCounterQuery[metricValue] {
		attempts++
		switch attempts {
		case 1:
			return nil
		case 2:
			return first
		default:
			return second
		}
	}}
	now := time.Unix(100, 0)
	if got := s.sample(now); got.ok {
		t.Fatalf("missing counter should be unavailable, got %+v", got)
	}
	if got := s.sample(now.Add(2 * time.Second)); got.ok || attempts != 1 {
		t.Fatalf("unexpected retry during backoff, got %+v after %d attempts", got, attempts)
	}
	if got := s.sample(now.Add(10 * time.Second)); got.ok {
		t.Fatalf("new query should start with a baseline, got %+v", got)
	}
	if got := s.sample(now.Add(11 * time.Second)); !got.ok || got.value != 2 {
		t.Fatalf("second collection should now provide a reading, got %+v", got)
	}
	first.fail = true
	if got := s.sample(now.Add(12 * time.Second)); got.ok || !first.closed {
		t.Fatalf("failed collection should invalidate the reading and close the query, got %+v", got)
	}
	if got := s.sample(now.Add(22 * time.Second)); got.ok {
		t.Fatalf("a replacement query needs a new baseline, got %+v", got)
	}
	if got := s.sample(now.Add(23 * time.Second)); !got.ok || got.value != 2 {
		t.Fatalf("replacement query should recover the reading, got %+v", got)
	}
}
