package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSavedHardwareMonitorPort(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile.json")
	if got, err := selectedHardwareMonitorPort(profile, 0, false, true); err != nil || got != 0 {
		t.Fatalf("missing configuration: %d %v", got, err)
	}
	if err := runHardwareMonitor([]string{"--profile", profile, "--port", "8085"}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		port             uint16
		explicit, native bool
		want             uint16
	}{
		{0, false, true, 8085},
		{9010, true, true, 9010},
		{0, true, true, 0},
		{0, false, false, 0},
	} {
		if got, err := selectedHardwareMonitorPort(profile, tt.port, tt.explicit, tt.native); err != nil || got != tt.want {
			t.Errorf("got %d %v, want %d", got, err, tt.want)
		}
	}
	if err := runHardwareMonitor([]string{"--profile", profile, "--port", "65536"}); err == nil {
		t.Fatal("out-of-range port accepted")
	}
	if got, _ := selectedHardwareMonitorPort(profile, 0, false, true); got != 8085 {
		t.Fatal("rejected update modified the saved port")
	}
	if err := runHardwareMonitor([]string{"--profile", profile, "--port", "0"}); err != nil {
		t.Fatal(err)
	}
	if got, err := selectedHardwareMonitorPort(profile, 0, false, true); err != nil || got != 0 {
		t.Fatalf("disabled monitor: %d %v", got, err)
	}
	if err := os.WriteFile(profile+".hardware-monitor.json", []byte(`{"v":1,"port":65536}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := selectedHardwareMonitorPort(profile, 0, false, true); err == nil || got != 0 {
		t.Fatalf("corrupt preference: %d %v", got, err)
	}
}
