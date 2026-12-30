package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

func TestWindowsNativeBridgeUsesSavedHardwareMonitor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/data.json" {
			t.Errorf("unexpected sensor request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"Children":[{"Text":"AMD Radeon RX 7900 XT","Children":[
			{"SensorId":"/gpu-amd/0/temperature/7","Type":"Temperature","RawValue":80}
		]}]}`)
	}))
	defer server.Close()

	profile := filepath.Join(t.TempDir(), "profile.json")
	portText := fmt.Sprint(server.Listener.Addr().(*net.TCPAddr).Port)
	if err := runHardwareMonitor([]string{"--profile", profile, "--port", portText}); err != nil {
		t.Fatal(err)
	}
	port, err := selectedHardwareMonitorPort(profile, 0, false, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", filepath.Dir(profile))
	host, err := bridge.NewNativeHost("", port)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		sample := host.Sample(time.Now())
		reading := sample.Metrics["gpu.radeon.hotspot.celsius"]
		if sample.Mode == "windows" && reading.Status == "ok" && reading.Value != nil && *reading.Value == 80 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Windows telemetry did not receive saved Hot Spot source: %+v", reading)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
