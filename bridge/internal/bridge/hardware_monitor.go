package bridge

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxHardwareMonitorBody = 1 << 20

const (
	cpuTemperature        = "cpu.temperature.celsius"
	cpuPackagePower       = "cpu.package.watts"
	amdTemperature        = "gpu.radeon.temperature.celsius"
	amdHotSpot            = "gpu.radeon.hotspot.celsius"
	amdFrequency          = "gpu.radeon.frequency.mhz"
	amdPackagePower       = "gpu.radeon.package.watts"
	amdFan                = "gpu.radeon.fan.rpm"
	storageTemperature    = "disk.temperature.celsius"
	systemDiskTemperature = "disk.system.temperature.celsius"
)

type hardwareSensorValues map[string]metricValue

func (s hardwareSensorValues) addMetrics(metrics map[string]Metric) {
	for _, key := range [...]string{cpuTemperature, cpuPackagePower, amdTemperature, amdHotSpot, amdFrequency, amdPackagePower, amdFan, storageTemperature, systemDiskTemperature} {
		metrics[key] = s[key].metric()
	}
}

type hardwareMonitor struct {
	systemDisks func() []uint32
	url         string
	client      http.Client
	mu          sync.Mutex
	next        time.Time
	busy        bool
	values      hardwareSensorValues
}

func newHardwareMonitor(port uint16, systemDisks func() []uint32) *hardwareMonitor {
	return &hardwareMonitor{
		systemDisks: systemDisks,
		url:         "http://127.0.0.1:" + strconv.Itoa(int(port)) + "/data.json",
		client: http.Client{
			Timeout:       2 * time.Second,
			Transport:     &http.Transport{DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (m *hardwareMonitor) sample(now time.Time) hardwareSensorValues {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.busy && !now.Before(m.next) {
		m.next, m.busy = now.Add(3*time.Second), true
		go func() {
			values := m.read()
			m.mu.Lock()
			m.values, m.busy = values, false
			m.mu.Unlock()
		}()
	}
	return m.values
}

func (m *hardwareMonitor) read() hardwareSensorValues {
	response, err := m.client.Get(m.url)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxHardwareMonitorBody+1))
	if err != nil || len(data) > maxHardwareMonitorBody {
		return nil
	}
	var tree sensorNode
	if json.Unmarshal(data, &tree) != nil {
		return nil
	}
	var disks []uint32
	if m.systemDisks != nil {
		disks = m.systemDisks()
	}
	return readHardwareSensorTree(tree, disks)
}

type sensorNode struct {
	Text     string
	SensorID string `json:"SensorId"`
	Type     string
	RawValue json.RawMessage
	Value    string
	Children []sensorNode
}

var radeon7900XT = regexp.MustCompile(`(?i)\bRX\s+7900\s+XT\b`)

func readHardwareSensorTree(tree sensorNode, systemDisks []uint32) hardwareSensorValues {
	type radeonAdapter struct {
		preferred bool
		values    hardwareSensorValues
	}
	adapters := make(map[string]*radeonAdapter)
	values := make(hardwareSensorValues)
	setMax := func(key string, reading metricValue) {
		if reading.ok && (!values[key].ok || reading.value > values[key].value) {
			values[key] = reading
		}
	}
	var visit func(sensorNode, bool, int)
	visit = func(node sensorNode, preferred bool, depth int) {
		if depth > 16 {
			return
		}
		preferred = preferred || radeon7900XT.MatchString(node.Text)
		if parts := strings.Split(node.SensorID, "/"); len(parts) == 5 && parts[0] == "" && parts[2] != "" {
			if parts[1] == "gpu-amd" {
				adapter := adapters[parts[2]]
				if adapter == nil {
					adapter = &radeonAdapter{values: make(hardwareSensorValues)}
					adapters[parts[2]] = adapter
				}
				adapter.preferred = adapter.preferred || preferred
				if key := radeonSensorKey(parts[3]+"/"+parts[4], node.Type); key != "" {
					if reading := node.reading(); reading.ok {
						adapter.values[key] = reading
					}
				}
			} else if (parts[1] == "nvme" || parts[1] == "ssd" || parts[1] == "hdd") &&
				parts[3] == "temperature" && parts[4] == "0" && node.Type == "Temperature" {
				if number, err := strconv.ParseUint(parts[2], 10, 32); err == nil {
					// StorageDevice supplies zero when SMART has no temperature.
					if reading := node.reading(); reading.ok && reading.value != 0 {
						setMax(storageTemperature, reading)
						if slices.Contains(systemDisks, uint32(number)) {
							setMax(systemDiskTemperature, reading)
						}
					}
				}
			} else if key := cpuSensorKey(parts[1], node); key != "" {
				setMax(key, node.reading())
			}
		}
		for _, child := range node.Children {
			visit(child, preferred, depth+1)
		}
	}
	visit(tree, false, 0)
	var selected *radeonAdapter
	for _, adapter := range adapters {
		if adapter.preferred || len(adapters) == 1 {
			if selected != nil {
				return values
			}
			selected = adapter
		}
	}
	if selected != nil {
		for key, reading := range selected.values {
			values[key] = reading
		}
	}
	return values
}

func cpuSensorKey(hardware string, node sensorNode) string {
	if hardware != "amdcpu" && hardware != "intelcpu" {
		return ""
	}
	switch node.Type {
	case "Temperature":
		if node.Text == "CPU Package" || node.Text == "Core (Tdie)" || node.Text == "Core (Tctl/Tdie)" {
			return cpuTemperature
		}
	case "Power":
		if node.Text == "CPU Package" || node.Text == "Package" {
			return cpuPackagePower
		}
	}
	return ""
}

func radeonSensorKey(path, kind string) string {
	switch path {
	case "temperature/0":
		if kind == "Temperature" {
			return amdTemperature
		}
	case "temperature/7":
		if kind == "Temperature" {
			return amdHotSpot
		}
	case "clock/0":
		if kind == "Clock" {
			return amdFrequency
		}
	case "power/3":
		if kind == "Power" {
			return amdPackagePower
		}
	case "fan/0":
		if kind == "Fan" {
			return amdFan
		}
	}
	return ""
}

func (n sensorNode) reading() metricValue {
	var value float64
	if len(n.RawValue) == 0 || n.RawValue[0] == '"' {
		formatted := n.Value
		if len(n.RawValue) != 0 && json.Unmarshal(n.RawValue, &formatted) != nil {
			return metricValue{}
		}
		var ok bool
		value, ok = parseFormattedSensorValue(formatted, n.Type)
		if !ok {
			return metricValue{}
		}
	} else if string(n.RawValue) == "null" || json.Unmarshal(n.RawValue, &value) != nil {
		return metricValue{}
	}
	switch n.Type {
	case "Temperature":
		if value >= -273.15 && value <= 1000 {
			return metricValue{value, true}
		}
	case "Power", "Clock", "Fan":
		if value >= 0 && value <= 100_000 {
			if n.Type != "Power" {
				value = math.Round(value)
			}
			return metricValue{value, true}
		}
	}
	return metricValue{}
}

func parseFormattedSensorValue(text, kind string) (float64, bool) {
	parts := strings.Fields(text)
	if len(parts) != 2 || (strings.Contains(parts[0], ".") && strings.Contains(parts[0], ",")) {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(parts[0], ",", "."), 64)
	if err != nil {
		return 0, false
	}
	if kind == "Temperature" && parts[1] == "°F" {
		return (value - 32) * 5 / 9, true
	}
	units := map[string]string{"Temperature": "°C", "Power": "W", "Clock": "MHz", "Fan": "RPM"}
	return value, units[kind] == parts[1]
}
