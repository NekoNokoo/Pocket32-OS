package bridge

import (
	"context"
	"errors"
	"math"
	"pocket32.local/pocket32/bridge/internal/language"
	"time"
)

const gibibyte = 1 << 30

type Metric struct {
	Status string   `json:"status"`
	Value  *float64 `json:"value,omitempty"`
}
type Telemetry struct {
	Mode    string            `json:"mode"`
	Metrics map[string]Metric `json:"metrics"`
}

type metricValue struct {
	value float64
	ok    bool
}

func (m metricValue) metric() Metric {
	if !m.ok {
		return Metric{Status: "unavailable"}
	}
	return Metric{Status: "ok", Value: &m.value}
}

func bytesPerSecondMetric(bytesPerSecond float64) metricValue {
	if bytesPerSecond >= 0 && bytesPerSecond <= 1<<64 {
		return metricValue{bytesPerSecond / (1 << 20), true}
	}
	return metricValue{}
}

type physicalMemory struct {
	load                       uint32
	totalBytes, availableBytes uint64
}

func (m physicalMemory) addMetrics(metrics map[string]Metric, ok bool) {
	metrics["ram.percent"] = (metricValue{float64(m.load), ok && m.load <= 100}).metric()
	var total, used, available metricValue
	if ok && m.totalBytes > 0 && m.availableBytes <= m.totalBytes {
		total = metricValue{float64(m.totalBytes) / gibibyte, true}
		used = metricValue{float64(m.totalBytes-m.availableBytes) / gibibyte, true}
		available = metricValue{float64(m.availableBytes) / gibibyte, true}
	}
	metrics["ram.total.gib"] = total.metric()
	metrics["ram.used.gib"] = used.metric()
	metrics["ram.available.gib"] = available.metric()
}

type volumeSpace struct {
	totalBytes, freeBytes uint64
}

func (s volumeSpace) addMetrics(metrics map[string]Metric, ok bool) {
	valid := ok && s.freeBytes <= s.totalBytes
	metrics["disk.system.total.gib"] = (metricValue{float64(s.totalBytes) / gibibyte, valid}).metric()
	metrics["disk.system.free.gib"] = (metricValue{float64(s.freeBytes) / gibibyte, valid}).metric()
}

type ActionInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

type ActionResult struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// HostAdapter keeps platform data and the allowlisted action catalog outside
// the WebSocket transport. Sample and Execute may be called concurrently.
type HostAdapter interface {
	Mode() string
	Sample(time.Time) Telemetry
	Catalog() []ActionInfo
	Allows(string) bool
	Execute(string) (ActionResult, error)
}

type MockHost struct{}

func (MockHost) Mode() string { return "mock" }

func (m MockHost) Sample(now time.Time) Telemetry {
	step := float64(now.Unix()) / 7
	cpu := math.Round(38 + 20*math.Sin(step))
	ram := uint32(math.Round(66 + 5*math.Cos(step/3)))
	gpu := math.Round(34 + 23*math.Sin(step*0.6))
	vram := math.Round(49 + 12*math.Sin(step/2))
	metrics := map[string]Metric{
		"cpu.frequency.mhz": (metricValue{4300, true}).metric(),
		"cpu.percent":       {Status: "ok", Value: &cpu},
		"gpu.percent":       {Status: "ok", Value: &gpu},
		"gpu.vram.percent":  {Status: "ok", Value: &vram},
	}
	logicalCPUMetrics{
		"cpu.logical.0.0.percent": {cpu, true},
		"cpu.logical.0.1.percent": {57, true},
	}.addMetrics(metrics)
	hardwareSensorValues{
		cpuTemperature: {46.9, true}, cpuPackagePower: {77.3, true},
		amdTemperature: {65.5, true}, amdHotSpot: {80, true}, amdFrequency: {2563, true},
		amdPackagePower: {147, true}, amdFan: {0, true},
		storageTemperature: {51.2, true}, systemDiskTemperature: {39.3, true},
	}.addMetrics(metrics)
	const totalBytes = 32 << 30
	physicalMemory{ram, totalBytes, totalBytes * uint64(100-ram) / 100}.addMetrics(metrics, true)
	volumeSpace{1024 * gibibyte, 640 * gibibyte}.addMetrics(metrics, true)
	diskThroughput{read: metricValue{72.5, true}, write: metricValue{18.25, true}}.addMetrics(metrics)
	networkTelemetry{received: metricValue{2.25, true}, sent: metricValue{0.125, true}, link: metricValue{1, true}}.addMetrics(metrics)
	systemTelemetry{uptime: metricValue{2*24*60 + 3*60 + 7, true}, power: metricValue{2, true}, battery: metricValue{73, true}}.addMetrics(metrics)
	return Telemetry{m.Mode(), metrics}
}

func (MockHost) Catalog() []ActionInfo {
	return []ActionInfo{{ID: "demo.ping", Label: language.T("Проверка связи"), Kind: "diagnostic"}}
}

func (MockHost) Allows(id string) bool { return id == "demo.ping" }

func (m MockHost) Execute(id string) (ActionResult, error) {
	if !m.Allows(id) {
		return ActionResult{}, errors.New("action is unavailable")
	}
	return ActionResult{id, language.T("Bridge ответил")}, nil
}

func (m MockHost) ExecuteContext(ctx context.Context, id string) (ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	return m.Execute(id)
}

// SendShortcut records no operating-system input in explicit Mock Mode.
func (MockHost) SendShortcut(keys []string) error {
	_, err := shortcutEvents(keys)
	return err
}
