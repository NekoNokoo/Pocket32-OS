package bridge

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const sampleSensorTree = `{"Children":[
 {"Text":"AMD Ryzen","Children":[{"Children":[
  {"Text":"Core (Tctl/Tdie)","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature","RawValue":"46,9 °C"},
  {"Text":"Package","SensorId":"/amdcpu/0/power/0","Type":"Power","RawValue":77.3}
 ]}]},
 {"Text":"AMD Radeon Graphics","Children":[{"SensorId":"/gpu-amd/0/temperature/0","Type":"Temperature","RawValue":32.1}]},
 {"Text":"AMD Radeon RX 7900 XT","Children":[
  {"SensorId":"/gpu-amd/1/temperature/0","Type":"Temperature","RawValue":65.5},
  {"SensorId":"/gpu-amd/1/temperature/7","Type":"Temperature","RawValue":"176 °F"},
  {"SensorId":"/gpu-amd/1/clock/0","Type":"Clock","RawValue":"2562,8 MHz"},
  {"SensorId":"/gpu-amd/1/power/3","Type":"Power","RawValue":"147.0 W"},
  {"SensorId":"/gpu-amd/1/fan/0","Type":"Fan","RawValue":"0 RPM"},
  {"SensorId":"/gpu-amd/1/control/0","Type":"Control","RawValue":67}
 ]},
 {"Text":"AMD Radeon RX 7900 XTX","Children":[{"SensorId":"/gpu-amd/2/temperature/0","Type":"Temperature","RawValue":94.1}]}
]}`

func TestHardwareMonitorReadsRadeonAndCPUSensors(t *testing.T) {
	monitor, closeServer := testSensorMonitor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/data.json" {
			t.Errorf("unexpected monitor request: %s %s", r.Method, r.URL.RequestURI())
		}
		_, _ = w.Write([]byte(sampleSensorTree))
	})
	defer closeServer()
	snapshot := monitor.read()
	for key, want := range map[string]float64{
		"cpu.temperature.celsius": 46.9, "cpu.package.watts": 77.3, "gpu.radeon.temperature.celsius": 65.5,
		"gpu.radeon.hotspot.celsius": 80, "gpu.radeon.frequency.mhz": 2563, "gpu.radeon.package.watts": 147,
		"gpu.radeon.fan.rpm": 0,
	} {
		if got := snapshot[key]; !got.ok || got.value != want {
			t.Errorf("%s: got %+v, want %v", key, got, want)
		}
	}
}

func TestHardwareMonitorReadsLibreHardwareMonitorFormats(t *testing.T) {
	tests := []struct {
		name        string
		temperature string
		fan         string
		wantHotSpot metricValue
		wantFan     metricValue
	}{
		{
			name:        "v0.9.4: formatted display value",
			temperature: `"Value":"176,0 °F"`,
			fan:         `"Value":"0 RPM"`,
			wantHotSpot: metricValue{80, true},
			wantFan:     metricValue{0, true},
		},
		{
			name:        "v0.9.6: formatted raw value",
			temperature: `"Value":"176,2 °F","RawValue":"80,1 °C"`,
			fan:         `"Value":"-","RawValue":" RPM"`,
			wantHotSpot: metricValue{80.1, true},
		},
		{
			name:        "numeric raw value",
			temperature: `"Value":"176.1 °F","RawValue":80.04375`,
			fan:         `"Value":"0 RPM","RawValue":0`,
			wantHotSpot: metricValue{80.04375, true},
			wantFan:     metricValue{0, true},
		},
		{
			name:        "unavailable readings",
			temperature: `"Value":"-","RawValue":null`,
			fan:         `"Value":"-"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"Children":[{"Text":"AMD Radeon RX 7900 XT","HardwareId":"/gpu-amd/1","Children":[
				{"Text":"Temperatures","Children":[{"Text":"GPU Hot Spot","SensorId":"/gpu-amd/1/temperature/7","Type":"Temperature",` + tt.temperature + `,"Children":[]}]},
				{"Text":"Fans","Children":[{"Text":"GPU Fan","SensorId":"/gpu-amd/1/fan/0","Type":"Fan",` + tt.fan + `,"Children":[]}]}
			]}]}`
			monitor, closeServer := testSensorMonitor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(body))
			})
			defer closeServer()
			got := monitor.read()
			if got[amdHotSpot] != tt.wantHotSpot || got[amdFan] != tt.wantFan {
				t.Fatalf("got Hot Spot %+v and fan %+v, want %+v and %+v",
					got[amdHotSpot], got[amdFan], tt.wantHotSpot, tt.wantFan)
			}
		})
	}
}

func TestHardwareMonitorDoesNotFollowRedirects(t *testing.T) {
	var requests atomic.Int32
	monitor, closeServer := testSensorMonitor(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "/redirect", http.StatusFound)
	})
	defer closeServer()
	if snapshot := monitor.read(); len(snapshot) != 0 || requests.Load() != 1 {
		t.Fatalf("redirect made %d requests with result %+v", requests.Load(), snapshot)
	}
}

func TestHardwareMonitorBoundsResponseSize(t *testing.T) {
	monitor, closeServer := testSensorMonitor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(sampleSensorTree + strings.Repeat(" ", maxHardwareMonitorBody)))
	})
	defer closeServer()
	if got := monitor.read(); len(got) != 0 {
		t.Fatalf("oversized HTTP response returned %+v", got)
	}
}

func TestHardwareMonitorCancelsSlowRequest(t *testing.T) {
	monitor, closeServer := testSensorMonitor(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	defer closeServer()
	monitor.client.Timeout = 50 * time.Millisecond
	if got := monitor.read(); len(got) != 0 {
		t.Fatalf("slow endpoint returned %+v", got)
	}
}

func TestHardwareMonitorDoesNotMixRadeonCards(t *testing.T) {
	withAmbiguousTarget := strings.Replace(sampleSensorTree, "RX 7900 XTX", "RX 7900 XT", 1)
	var tree sensorNode
	if err := json.Unmarshal([]byte(withAmbiguousTarget), &tree); err != nil {
		t.Fatal(err)
	}
	metrics := readHardwareSensorTree(tree, nil)
	if metrics[amdTemperature].ok || metrics[amdHotSpot].ok || !metrics[cpuTemperature].ok {
		t.Fatalf("ambiguous Radeon data leaked into snapshot: %+v", metrics)
	}
}

func TestHardwareMonitorReadsPhysicalDriveTemperatures(t *testing.T) {
	const disks = `{"Children":[
 {"SensorId":"/hdd/1/temperature/0","Type":"Temperature","Value":"51,2 °C"},
 {"SensorId":"/nvme/2/temperature/0","Type":"Temperature","RawValue":39.3},
 {"SensorId":"/ssd/3/temperature/0","Type":"Temperature","RawValue":0},
 {"SensorId":"/nvme/2/temperature/10","Type":"Temperature","RawValue":80},
 {"SensorId":"/nvme/2/temperature/11","Type":"Temperature","RawValue":95},
 {"SensorId":"/gpu-amd/2/temperature/0","Type":"Temperature","RawValue":99}
]}`
	var tree sensorNode
	if err := json.Unmarshal([]byte(disks), &tree); err != nil {
		t.Fatal(err)
	}
	monitor, closeServer := testSensorMonitor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(disks))
	})
	defer closeServer()
	monitor.systemDisks = func() []uint32 { return []uint32{2, 3} }
	got := monitor.read()
	if got[storageTemperature] != (metricValue{51.2, true}) || got[systemDiskTemperature] != (metricValue{39.3, true}) {
		t.Fatalf("expected the hottest overall and matching system drive reading: %+v", got)
	}
	got = readHardwareSensorTree(tree, []uint32{3, 5})
	if !got[storageTemperature].ok || got[systemDiskTemperature].ok {
		t.Fatalf("unavailable system drive received temperature from a different drive: %+v", got)
	}
}

func TestHardwareMonitorCacheClearsOnReadFailure(t *testing.T) {
	var requests atomic.Int32
	monitor, closeServer := testSensorMonitor(t, func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) > 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(sampleSensorTree))
	})
	defer closeServer()
	now := time.Unix(100, 0)
	if snapshot := monitor.sample(now); len(snapshot) != 0 {
		t.Fatalf("first read should return without waiting: %+v", snapshot)
	}
	await := func(wantOK bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			monitor.mu.Lock()
			busy, got := monitor.busy, monitor.values[amdHotSpot]
			monitor.mu.Unlock()
			if !busy {
				if got.ok != wantOK {
					t.Fatalf("reading %+v, want availability %v", got, wantOK)
				}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("hardware monitor read did not complete")
	}
	await(true)
	if got := monitor.sample(now.Add(time.Second))[amdHotSpot]; !got.ok || got.value != 80 || requests.Load() != 1 {
		t.Fatalf("expected cached reading, got %+v after %d requests", got, requests.Load())
	}
	monitor.sample(now.Add(3 * time.Second))
	await(false)
}

func testSensorMonitor(t *testing.T, handle http.HandlerFunc) (*hardwareMonitor, func()) {
	t.Helper()
	server := httptest.NewServer(handle)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	return newHardwareMonitor(uint16(number), nil), server.Close
}
