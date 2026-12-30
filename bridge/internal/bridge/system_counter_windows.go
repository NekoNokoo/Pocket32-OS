//go:build windows

package bridge

import "unsafe"

var (
	getTickCount64       = kernel32.NewProc("GetTickCount64")
	getSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
)

func sampleWindowsSystem() systemTelemetry {
	var status windowsPowerStatus
	powerOK := false
	if getSystemPowerStatus.Find() == nil {
		ok, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&status)))
		powerOK = ok != 0
	}
	reading := windowsPowerMetrics(status, powerOK)
	if getTickCount64.Find() == nil {
		low, high, _ := getTickCount64.Call()
		ticks := uint64(low)
		if unsafe.Sizeof(low) == 4 {
			ticks |= uint64(high) << 32
		}
		reading.uptime = windowsUptime(ticks)
	}
	return reading
}
